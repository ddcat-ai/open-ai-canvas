package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/imagegrid"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

const (
	maxImageGridPixels        = 32 * 1024 * 1024
	maxImageGridOutputs       = 32
	unresolvedImageGridNotice = "图片已保存，但拼图边界无法可靠确认；请使用图片工具栏的分割功能选择行列，原图未被裁切。"
)

var allowedCheckpointMediaMetadataKeys = []string{
	"size", "z_index", "bounding_box", "description", "text_recognition", "background", "output_format",
}

type mediaImageGridCrop struct {
	SourceIndex int             `json:"sourceIndex"`
	Bounds      image.Rectangle `json:"bounds"`
	Rows        int             `json:"rows"`
	Columns     int             `json:"columns"`
	Index       int             `json:"index"`
}

type mediaImageGridCache struct {
	SourceIndex int
	Image       image.Image
}

func imageGridRequested(reference protocol.MediaReference) bool {
	value, ok := reference.Metadata["imageGrid"].(map[string]any)
	return ok && value["mode"] == "detect-panels"
}

// Only declared, provider-neutral metadata crosses the recovery boundary.
// Arbitrary provider metadata must not copy credentials or signed URLs into results.
func checkpointMediaReference(reference protocol.MediaReference) protocol.MediaReference {
	result := protocol.MediaReference{
		URL:      reference.URL,
		MIMEType: reference.MIMEType,
		Name:     reference.Name,
		Order:    reference.Order,
		Role:     checkpointMediaRole(reference.Role),
	}
	var metadata map[string]any
	for _, key := range allowedCheckpointMediaMetadataKeys {
		if value, exists := reference.Metadata[key]; exists {
			if metadata == nil {
				metadata = make(map[string]any)
			}
			metadata[key] = value
		}
	}
	if imageGridRequested(reference) {
		if metadata == nil {
			metadata = make(map[string]any)
		}
		metadata["imageGrid"] = map[string]any{"mode": "detect-panels"}
		if kind, ok := reference.Metadata["sourceKind"].(string); ok && (kind == "data" || kind == "image_urls" || kind == "grid_image_url") {
			metadata["sourceKind"] = kind
		}
	}
	result.Metadata = metadata
	return result
}

func checkpointMediaRole(role string) string {
	switch strings.TrimSpace(role) {
	case "grid", "extension_complete", "extension_segment":
		return strings.TrimSpace(role)
	default:
		return ""
	}
}

func (s *Service) prepareTaskImageGrids(ctx context.Context, task *model.Task, config providerConfig, checkpoint *mediaCheckpoint) error {
	if checkpoint.Mode != "image" {
		return nil
	}
	if checkpoint.ImageGridPrepared {
		for index, source := range checkpoint.SourceImages {
			if source.ResourceID != "" {
				if _, err := s.taskImageGridSource(task, index, source.ResourceID); err != nil {
					return &mediaRecoveryError{stage: "register", cause: err}
				}
			}
		}
		return nil
	}
	requested := false
	for _, item := range checkpoint.Items {
		requested = requested || imageGridRequested(item.Reference)
	}
	if !requested {
		return nil
	}
	// Output ordinals are immutable once any ordinary output has a resource.
	for index := range checkpoint.Items {
		resource, err := s.resourceForUploadKey(task.UserID, mediaUploadKey(task.ID, index))
		if err != nil {
			return &mediaRecoveryError{stage: "register", retryable: true, cause: err}
		}
		if resource != nil || checkpoint.Items[index].ResourceID != "" {
			checkpoint.ImageGridPrepared = true
			return s.saveMediaCheckpoint(task, checkpoint, "register")
		}
	}
	items := make([]mediaCheckpointItem, 0, len(checkpoint.Items))
	for index := range checkpoint.Items {
		item := &checkpoint.Items[index]
		if !imageGridRequested(item.Reference) {
			items = append(items, *item)
			continue
		}
		// A preparation retry may occur after retaining the source but before
		// freezing all output ordinals. Prefer that immutable copy over the CDN.
		sourceResource, err := s.resourceForUploadKey(task.UserID, mediaUploadKey(task.ID, -index-1))
		if err != nil {
			return &mediaRecoveryError{stage: "register", retryable: true, cause: err}
		}
		if sourceResource != nil && sourceResource.Status == model.ResourceStatusReady {
			sourceResource, err = s.taskImageGridSource(task, index, sourceResource.ID)
			if err != nil {
				return &mediaRecoveryError{stage: "register", cause: err}
			}
			source := mediaCheckpointItem{ResourceID: sourceResource.ID}
			if index < len(checkpoint.SourceImages) {
				source = checkpoint.SourceImages[index]
				source.ResourceID = sourceResource.ID
			}
			if !s.mediaTempExists(source.TempName) {
				if err := s.restoreImageGridSourceTemp(task, index, &source); err != nil {
					return err
				}
			}
			item.TempName, item.MIMEType = source.TempName, sourceResource.MimeType
			if source.ContentSHA256 != "" {
				digest, hashErr := hashImageGridSource(s.mediaTempPath(item.TempName))
				if hashErr != nil || digest != source.ContentSHA256 {
					return &mediaRecoveryError{stage: "local_save", cause: errors.New("原拼图内容与冻结的分格计划不一致")}
				}
			}
		}
		if !s.mediaTempExists(item.TempName) {
			if item.Reference.URL == "" {
				return &mediaRecoveryError{stage: "download", cause: errors.New("原拼图暂存文件已过期且没有下载地址")}
			}
			config, err = s.resolveProviderConfig(config, task)
			if err != nil {
				return &mediaRecoveryError{stage: "download", cause: err}
			}
			item.TempName, item.MIMEType, err = s.downloadTaskMedia(ctx, config, item.Reference.URL, "image")
			if err != nil {
				return &mediaRecoveryError{stage: "download", retryable: retryableMediaRecovery(err), cause: err}
			}
			if err := s.saveMediaCheckpoint(task, checkpoint, "download"); err != nil {
				return err
			}
		}
		picture, err := decodeLocalImage(ctx, s.mediaTempPath(item.TempName))
		if ctx.Err() != nil {
			return &mediaRecoveryError{stage: "download", retryable: true, cause: ctx.Err()}
		}
		plan, detected := imagegrid.Plan{}, false
		if err == nil {
			plan, detected = imagegrid.Detect(picture)
		}
		if !detected {
			policy := item.Reference.Metadata["imageGrid"].(map[string]any)
			policy["status"] = "not-detected"
			if item.Reference.Role == "grid" {
				policy["notice"] = unresolvedImageGridNotice
				if logErr := s.log(task.UserID, task.ID, "warn", unresolvedImageGridNotice, ""); logErr != nil {
					return logErr
				}
			}
			items = append(items, *item)
			continue
		}
		if len(items)+len(plan.Cells)+len(checkpoint.Items)-index-1 > maxImageGridOutputs {
			return &mediaRecoveryError{stage: "checkpoint", cause: errors.New("拆图结果超过32张保存上限，原结果已保留")}
		}
		if len(checkpoint.SourceImages) == 0 {
			checkpoint.SourceImages = make([]mediaCheckpointItem, len(checkpoint.Items))
		}
		// A separate negative ordinal namespace retains the original without making
		// it a creative output or changing billing/task identity.
		if sourceResource == nil || sourceResource.Status != model.ResourceStatusReady {
			started := time.Now()
			var fallbackCause error
			sourceResource, fallbackCause, err = s.storeTaskMediaFile(task, -index-1, s.mediaTempPath(item.TempName), item.MIMEType, "image", sourceResource)
			if fallbackCause != nil {
				s.logMediaStage(*task, "upload", started, fallbackCause)
				s.logMediaStage(*task, "local_fallback", started, nil)
			}
			if err != nil {
				return &mediaRecoveryError{stage: "upload", retryable: retryableMediaRecovery(err), cause: err}
			}
		}
		sourceResource, err = s.taskImageGridSource(task, index, sourceResource.ID)
		if err != nil {
			return &mediaRecoveryError{stage: "register", cause: err}
		}
		source := *item
		source.ResourceID = sourceResource.ID
		source.ContentSHA256, err = hashImageGridSource(s.mediaTempPath(item.TempName))
		if err != nil {
			return &mediaRecoveryError{stage: "local_save", cause: err}
		}
		checkpoint.SourceImages[index] = source
		if err := s.saveMediaCheckpoint(task, checkpoint, "register"); err != nil {
			return err
		}
		for tileIndex, bounds := range plan.Cells {
			reference := checkpointMediaReference(item.Reference)
			reference.URL, reference.Role = "", ""
			items = append(items, mediaCheckpointItem{
				Reference:     reference,
				MIMEType:      "image/png",
				ImageGridCrop: &mediaImageGridCrop{SourceIndex: index, Bounds: bounds, Rows: plan.Rows, Columns: plan.Columns, Index: tileIndex},
			})
		}
	}
	checkpoint.Items, checkpoint.ImageGridPrepared = items, true
	return s.saveMediaCheckpoint(task, checkpoint, "download")
}

func (s *Service) mediaTempExists(name string) bool {
	path := s.mediaTempPath(name)
	if path == "" {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func hashImageGridSource(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// taskImageGridSource binds only the original image stored under this task's
// negative upload ordinal and verifies user ownership and MIME invariants.
func (s *Service) taskImageGridSource(task *model.Task, index int, resourceID string) (*model.Resource, error) {
	if task == nil || task.ID == "" || task.UserID == "" || resourceID == "" || index < 0 || index >= maxImageGridOutputs {
		return nil, errors.New("原拼图资源绑定参数无效")
	}
	resource, err := s.repo.ResourceForUser(task.UserID, resourceID)
	if err != nil {
		return nil, err
	}
	expectedKey := mediaUploadKey(task.ID, -index-1)
	if resource.UserID != task.UserID || resource.Status != model.ResourceStatusReady || resource.Kind != "image" || !strings.HasPrefix(resource.MimeType, "image/") || resource.UploadKey == nil || expectedKey == nil || *resource.UploadKey != *expectedKey {
		return nil, errors.New("原拼图资源归属或校验标识不匹配")
	}
	return resource, nil
}

func (s *Service) restoreImageGridSourceTemp(task *model.Task, index int, source *mediaCheckpointItem) error {
	resource, err := s.taskImageGridSource(task, index, source.ResourceID)
	if err != nil {
		return &mediaRecoveryError{stage: "download", retryable: true, cause: err}
	}
	stream, err := s.openResourceRange(resource.UserID, resource, "")
	if err != nil {
		return &mediaRecoveryError{stage: "download", retryable: true, cause: err}
	}
	defer stream.Body.Close()
	file, err := s.newMediaTemp(resource.Size)
	if err != nil {
		return &mediaRecoveryError{stage: "local_save", cause: err}
	}
	n, copyErr := io.Copy(file, io.LimitReader(stream.Body, resource.Size+1))
	if copyErr == nil {
		copyErr = file.Sync()
	}
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n != resource.Size {
		os.Remove(file.Name())
		return &mediaRecoveryError{stage: "local_save", retryable: true, cause: errors.Join(copyErr, closeErr, errors.New("原拼图副本读取不完整"))}
	}
	source.TempName = filepath.Base(file.Name())
	return nil
}

func (s *Service) stageTaskImageGridTile(ctx context.Context, task *model.Task, checkpoint *mediaCheckpoint, item *mediaCheckpointItem, cache **mediaImageGridCache) error {
	if s.mediaTempExists(item.TempName) {
		return nil
	}
	crop := item.ImageGridCrop
	if crop == nil || crop.SourceIndex < 0 || crop.SourceIndex >= len(checkpoint.SourceImages) {
		return &mediaRecoveryError{stage: "checkpoint", cause: errors.New("原拼图切片来源无效")}
	}
	if *cache == nil || (*cache).SourceIndex != crop.SourceIndex {
		source := &checkpoint.SourceImages[crop.SourceIndex]
		if !s.mediaTempExists(source.TempName) {
			if err := s.restoreImageGridSourceTemp(task, crop.SourceIndex, source); err != nil {
				return err
			}
			if err := s.saveMediaCheckpoint(task, checkpoint, "download"); err != nil {
				return err
			}
		}
		digest, err := hashImageGridSource(s.mediaTempPath(source.TempName))
		if err != nil || source.ContentSHA256 == "" || digest != source.ContentSHA256 {
			return &mediaRecoveryError{stage: "local_save", cause: errors.New("原拼图内容与冻结的分格计划不一致")}
		}
		picture, err := decodeLocalImage(ctx, s.mediaTempPath(source.TempName))
		if err != nil {
			return &mediaRecoveryError{stage: "local_save", cause: err}
		}
		*cache = &mediaImageGridCache{SourceIndex: crop.SourceIndex, Image: picture}
	}
	picture := (*cache).Image
	if crop.Bounds.Empty() || !crop.Bounds.In(picture.Bounds()) || crop.Rows < 2 || crop.Rows > 3 || crop.Columns != crop.Rows || crop.Index < 0 || crop.Index >= crop.Rows*crop.Columns {
		return &mediaRecoveryError{stage: "checkpoint", cause: errors.New("原拼图切片区域无效")}
	}
	tile := image.NewNRGBA(image.Rect(0, 0, crop.Bounds.Dx(), crop.Bounds.Dy()))
	draw.Draw(tile, tile.Bounds(), picture, crop.Bounds.Min, draw.Src)
	policy, err := s.RuntimePolicy()
	if err != nil {
		return err
	}
	limit := min(megabytes(policy.Resource.GeneratedFileMB), mediaStagingBudget)
	file, err := s.newMediaTemp(limit)
	if err != nil {
		return &mediaRecoveryError{stage: "local_save", cause: err}
	}
	writer := &imageGridLimitedWriter{Writer: file, Remaining: limit}
	encodeErr := png.Encode(writer, tile)
	if encodeErr == nil {
		encodeErr = file.Truncate(limit - writer.Remaining)
	}
	if encodeErr == nil {
		encodeErr = file.Sync()
	}
	closeErr := file.Close()
	if encodeErr != nil || closeErr != nil {
		os.Remove(file.Name())
		return &mediaRecoveryError{stage: "local_save", cause: errors.Join(encodeErr, closeErr)}
	}
	item.TempName, item.MIMEType = filepath.Base(file.Name()), "image/png"
	return s.saveMediaCheckpoint(task, checkpoint, "local_save")
}

type imageGridLimitedWriter struct {
	Writer    io.Writer
	Remaining int64
}

func (writer *imageGridLimitedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > writer.Remaining {
		return 0, errors.New("图片处理结果超过保存限制")
	}
	n, err := writer.Writer.Write(data)
	writer.Remaining -= int64(n)
	return n, err
}

func decodeLocalImage(ctx context.Context, path string) (image.Image, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	config, _, err := image.DecodeConfig(file)
	if err == nil {
		if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > maxImageGridPixels {
			return nil, errors.New("图片尺寸超过本地处理限制")
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		picture, _, err := image.Decode(file)
		return picture, err
	}
	if !errors.Is(err, image.ErrFormat) {
		return nil, err
	}
	binary, err := renderFfmpegBinary()
	if err != nil {
		return nil, err
	}
	decodeContext, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	command := exec.CommandContext(decodeContext, binary, "-hide_banner", "-loglevel", "error", "-max_pixels", strconv.Itoa(maxImageGridPixels), "-i", path, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "pipe:1")
	hideCommandWindow(command)
	var output bytes.Buffer
	command.Stdout = &imageGridLimitedWriter{Writer: &output, Remaining: maxImageGridPixels*4 + 1<<20}
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("本地图片解码失败：%w", err)
	}
	config, _, err = image.DecodeConfig(bytes.NewReader(output.Bytes()))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > maxImageGridPixels {
		return nil, errors.New("图片解码尺寸无效或超过处理限制")
	}
	picture, _, err := image.Decode(bytes.NewReader(output.Bytes()))
	return picture, err
}

func appendImageGridResultMetadata(output map[string]interface{}, item mediaCheckpointItem, checkpoint *mediaCheckpoint) {
	if item.Reference.Role != "" {
		output["role"] = item.Reference.Role
	}
	metadata := checkpointMediaReference(item.Reference).Metadata
	if len(metadata) == 0 {
		return
	}
	if policy, ok := item.Reference.Metadata["imageGrid"].(map[string]any); ok {
		if target, ok := metadata["imageGrid"].(map[string]any); ok {
			for _, key := range []string{"status", "notice"} {
				if value, ok := policy[key].(string); ok {
					target[key] = value
				}
			}
		}
	}
	if crop := item.ImageGridCrop; crop != nil && crop.SourceIndex >= 0 && crop.SourceIndex < len(checkpoint.SourceImages) {
		source := checkpoint.SourceImages[crop.SourceIndex]
		metadata["imageGrid"] = map[string]any{
			"mode":    "detect-panels",
			"status":  "tile",
			"rows":    crop.Rows,
			"columns": crop.Columns,
			"index":   crop.Index,
			"bounds":  crop.Bounds,
		}
		metadata["sourceGrid"] = map[string]any{
			"resourceId": source.ResourceID,
			"storageKey": "resource:" + source.ResourceID,
		}
	}
	output["metadata"] = metadata
}

func checkpointImageGridSources(checkpoint *mediaCheckpoint) []interface{} {
	result := []interface{}{}
	for _, source := range checkpoint.SourceImages {
		if source.ResourceID == "" {
			continue
		}
		url := resourceFileURL(source.ResourceID)
		result = append(result, map[string]any{
			"resourceId": source.ResourceID,
			"storageKey": "resource:" + source.ResourceID,
			"url":        url,
			"dataUrl":    url,
			"role":       "grid",
		})
	}
	return result
}
