package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// The segmentation worker is separate from generation. Only a successful, server-owned
// track bound to the source and trim range can authorize a precise replacement.
type VideoTargetPrompt struct {
	FrameMs int64 `json:"frameMs"`
	Point   *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"point,omitempty"`
	Box *VideoReplicationRegion `json:"box,omitempty"`
}
type VideoTargetTrackingInput struct {
	ResourceID string              `json:"resourceId"`
	Kind       string              `json:"kind"`
	StartMs    int64               `json:"startMs"`
	EndMs      int64               `json:"endMs"`
	Prompts    []VideoTargetPrompt `json:"prompts"`
}
type VideoTargetFrame struct {
	FrameMs  int64                   `json:"frameMs"`
	Polygons [][][]float64           `json:"polygons"`
	Box      *VideoReplicationRegion `json:"box,omitempty"`
}
type VideoTargetTracking struct {
	VideoTargetTrackingInput
	ID                string             `json:"id"`
	Status            string             `json:"status"`
	Progress          int                `json:"progress"`
	Error             string             `json:"error,omitempty"`
	FPS               float64            `json:"fps"`
	SourceDurationMs  int64              `json:"sourceDurationMs"`
	Frames            []VideoTargetFrame `json:"frames,omitempty"`
	MaskResourceID    string             `json:"maskResourceId,omitempty"`
	PreviewResourceID string             `json:"previewResourceId,omitempty"`
	CreatedAt         time.Time          `json:"createdAt"`
	OwnerProcess      string             `json:"ownerProcess"`
}

var targetTrackingSlots = make(chan struct{}, 1)
var targetTrackingProcess = newID()

func abs(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func targetWorkerURL() string { return strings.TrimRight(os.Getenv("CANVAS_TARGET_TRACKING_URL"), "/") }

func (s *Service) VideoTargetSource(ctx context.Context, userID, id string) (map[string]any, error) {
	if err := s.requireVideoReplication(); err != nil {
		return nil, err
	}
	var probe videoReplicationProbe
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return nil, err
	}
	err = s.withVideoReplicationResourceFileContext(ctx, userID, id, int64(setting.maxVideoMB())<<20, func(resource *model.Resource, path string) error {
		if resource == nil || resource.Kind != "video" {
			return BadAuthRequest("请选择参考视频")
		}
		var err error
		probe, err = probeVideoReplicationFile(ctx, path)
		return err
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"width": probe.Width, "height": probe.Height, "durationMs": probe.DurationMs, "fps": probe.FPS, "available": targetWorkerURL() != ""}, nil
}

func validateTargetTracking(input VideoTargetTrackingInput) error {
	if input.ResourceID == "" || (input.Kind != "product" && input.Kind != "person") {
		return BadAuthRequest("目标类型或参考视频无效")
	}
	if input.StartMs < 0 || input.EndMs <= input.StartMs || input.EndMs-input.StartMs > videoReplicationMaxDurationMs || input.EndMs > videoReplicationMaxSourceMs {
		return BadAuthRequest("请选择不超过 120 秒的视频区间")
	}
	if len(input.Prompts) == 0 || len(input.Prompts) > 8 {
		return BadAuthRequest("请选择 1–8 个定位画面")
	}
	unit := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1 }
	for _, p := range input.Prompts {
		if p.FrameMs < input.StartMs || p.FrameMs >= input.EndMs || (p.Point == nil) == (p.Box == nil) {
			return BadAuthRequest("定位画面或选区无效")
		}
		if p.Point != nil && (!unit(p.Point.X) || !unit(p.Point.Y)) {
			return BadAuthRequest("点击坐标无效")
		}
		if b := p.Box; b != nil && (!unit(b.X) || !unit(b.Y) || !unit(b.W) || !unit(b.H) || b.W < .02 || b.H < .02 || b.X+b.W > 1.001 || b.Y+b.H > 1.001) {
			return BadAuthRequest("请框住完整目标")
		}
	}
	return nil
}

func (s *Service) targetTrackingPath(userID, id string) (string, error) {
	if userID == "" || !videoReplicationKeyPattern.MatchString(id) {
		return "", BadAuthRequest("目标跟踪标识无效")
	}
	sum := sha256.Sum256([]byte(userID))
	return filepath.Join(s.dataDir, "target-tracking", hex.EncodeToString(sum[:]), id+".json"), nil
}
func (s *Service) saveTargetTracking(userID string, track *VideoTargetTracking) error {
	path, err := s.targetTrackingPath(userID, track.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.Marshal(track)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".track-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func (s *Service) VideoTargetTracking(userID, id string) (*VideoTargetTracking, error) {
	if err := s.requireVideoReplication(); err != nil {
		return nil, err
	}
	path, err := s.targetTrackingPath(userID, id)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, BadAuthRequest("目标跟踪不存在，请重新选择")
	}
	var track VideoTargetTracking
	if err = json.Unmarshal(raw, &track); err != nil {
		return nil, err
	}
	if _, err = s.repo.ResourceForUser(userID, track.ResourceID); err != nil {
		return nil, BadAuthRequest("参考视频已不可用，请重新上传")
	}
	if track.Status == "running" && (track.OwnerProcess != targetTrackingProcess || time.Since(track.CreatedAt) > 25*time.Minute) {
		track.Status = "failed"
		track.Error = "跟踪任务已中断，请重新选择目标"
	}
	return &track, nil
}
func (s *Service) StartVideoTargetTracking(userID string, input VideoTargetTrackingInput) (*VideoTargetTracking, error) {
	if err := s.requireVideoReplication(); err != nil {
		return nil, err
	}
	if err := validateTargetTracking(input); err != nil {
		return nil, err
	}
	if targetWorkerURL() == "" {
		return nil, BadAuthRequest("目标识别服务尚未启用，暂时无法完成全片跟踪")
	}
	resource, err := s.repo.ResourceForUser(userID, input.ResourceID)
	if err != nil || resource == nil || resource.Kind != "video" || resource.Status != model.ResourceStatusReady {
		return nil, BadAuthRequest("参考视频不可用，请重新上传")
	}
	if err := s.videoReplicationKindDisabled(VideoReplicationParameters{ReplaceMode: map[string]string{"product": "precise-product", "person": "precise-person"}[input.Kind]}); err != nil {
		return nil, err
	}
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return nil, err
	}
	if resource.Size > int64(setting.maxVideoMB())<<20 {
		return nil, BadAuthRequest(fmt.Sprintf("参考视频不能超过 %d MB", setting.maxVideoMB()))
	}
	select {
	case targetTrackingSlots <- struct{}{}:
	default:
		return nil, BadAuthRequest("目标识别正在处理其他视频，请稍后重试")
	}
	track := &VideoTargetTracking{VideoTargetTrackingInput: input, ID: newID(), Status: "running", Progress: 1, CreatedAt: time.Now(), OwnerProcess: targetTrackingProcess}
	if err := s.saveTargetTracking(userID, track); err != nil {
		<-targetTrackingSlots
		return nil, err
	}
	copy := *track
	go func() {
		defer func() { <-targetTrackingSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		err := s.computeTargetTracking(ctx, userID, &copy)
		if err != nil {
			slog.Error("video target tracking failed", "tracking_id", copy.ID, "error", err)
			copy.Status = "failed"
			copy.Error = "目标跟踪未完成，请换清晰画面重试；如持续失败，请联系管理员检查识别服务"
		} else {
			copy.Status = "succeeded"
			copy.Progress = 100
		}
		if err := s.saveTargetTracking(userID, &copy); err != nil {
			slog.Error("video target tracking persistence failed", "tracking_id", copy.ID, "error", err)
		}
	}()
	return track, nil
}

func (s *Service) computeTargetTracking(ctx context.Context, userID string, track *VideoTargetTracking) error {
	return s.withVideoReplicationResourceFile(userID, track.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
		probe, err := probeVideoReplicationFile(ctx, path)
		if err != nil {
			return err
		}
		if track.EndMs > probe.DurationMs+60 || probe.FPS <= 0 || probe.FPS > 120 {
			return BadAuthRequest("视频时长或帧率不支持")
		}
		track.EndMs = min(track.EndMs, probe.DurationMs)
		track.SourceDurationMs = probe.DurationMs
		track.FPS = probe.FPS
		track.Progress = 5
		if err = s.saveTargetTracking(userID, track); err != nil {
			return err
		}
		// Build multipart on disk: never hold the uploaded video in backend memory.
		body, err := os.CreateTemp(filepath.Dir(path), "track-upload-*")
		if err != nil {
			return err
		}
		defer body.Close()
		defer os.Remove(body.Name())
		writer := multipart.NewWriter(body)
		part, err := writer.CreateFormFile("video", "source.mp4")
		if err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(part, file)
		file.Close()
		if err != nil {
			return err
		}
		input, _ := json.Marshal(track.VideoTargetTrackingInput)
		if err = writer.WriteField("input", string(input)); err != nil {
			return err
		}
		if err = writer.Close(); err != nil {
			return err
		}
		if _, err = body.Seek(0, io.SeekStart); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetWorkerURL()+"/track", body)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+os.Getenv("CANVAS_TARGET_TRACKING_TOKEN"))
		client := &http.Client{Timeout: 20 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		response, err := client.Do(req)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("target worker status %d", response.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(response.Body, 64<<20))
		if err != nil {
			return err
		}
		if len(raw) >= 64<<20 {
			return fmt.Errorf("target result exceeds limit")
		}
		archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return err
		}
		found := map[string]string{}
		for _, entry := range archive.File {
			if entry.Name != "result.json" && entry.Name != "mask.mp4" && entry.Name != "preview.jpg" {
				continue
			}
			if entry.UncompressedSize64 > 32<<20 {
				return fmt.Errorf("target entry too large")
			}
			reader, err := entry.Open()
			if err != nil {
				return err
			}
			target := filepath.Join(filepath.Dir(path), "tracking-"+entry.Name)
			out, err := os.Create(target)
			if err != nil {
				reader.Close()
				return err
			}
			_, copyErr := io.Copy(out, io.LimitReader(reader, 32<<20))
			closeErr := out.Close()
			reader.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			found[entry.Name] = target
		}
		if len(found) != 3 {
			return fmt.Errorf("incomplete target result")
		}
		result, err := os.ReadFile(found["result.json"])
		if err != nil {
			return err
		}
		var decoded struct {
			FPS    float64            `json:"fps"`
			Frames []VideoTargetFrame `json:"frames"`
		}
		if err = json.Unmarshal(result, &decoded); err != nil {
			return err
		}
		if err = validateTargetFrames(decoded.Frames, decoded.FPS, track.StartMs, track.EndMs); err != nil {
			return err
		}
		if math.Abs(decoded.FPS-probe.FPS) > .1 {
			return fmt.Errorf("target frame rate differs from source")
		}
		track.FPS = decoded.FPS
		track.Frames = decoded.Frames
		mask, err := s.saveVideoReplicationFile(userID, found["mask.mp4"], "目标跟踪蒙版.mp4", "video", 0, 0, track.EndMs-track.StartMs, "target-mask:"+track.ID)
		if err != nil {
			return err
		}
		preview, err := s.saveVideoReplicationFile(userID, found["preview.jpg"], "目标选区.jpg", "image", 0, 0, 0, "target-preview:"+track.ID)
		if err != nil {
			return err
		}
		track.MaskResourceID = mask.ID
		track.PreviewResourceID = preview.ID
		return nil
	})
}
func validateTargetFrames(frames []VideoTargetFrame, fps float64, start, end int64) error {
	if math.IsNaN(fps) || math.IsInf(fps, 0) || fps <= 0 || fps > 120 || len(frames) == 0 || len(frames) > 14401 {
		return fmt.Errorf("invalid target frames")
	}
	visible := false
	last := start - 1
	for i, f := range frames {
		if f.FrameMs <= last || f.FrameMs < start || f.FrameMs >= end+int64(1000/fps)+1 {
			return fmt.Errorf("invalid frame time")
		}
		expected := start + int64(math.Round(float64(i)*1000/fps))
		if abs(f.FrameMs-expected) > 2 {
			return fmt.Errorf("missing or misaligned target frame")
		}
		last = f.FrameMs
		if len(f.Polygons) > 32 {
			return fmt.Errorf("too many contours")
		}
		if (len(f.Polygons) > 0) != (f.Box != nil) {
			return fmt.Errorf("target bounds and contours disagree")
		}
		for _, poly := range f.Polygons {
			if len(poly) < 3 || len(poly) > 512 {
				return fmt.Errorf("invalid contour")
			}
			for _, p := range poly {
				if len(p) != 2 {
					return fmt.Errorf("invalid point")
				}
				for _, v := range p {
					if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
						return fmt.Errorf("invalid coordinate")
					}
				}
			}
			visible = true
		}
		if f.Box != nil {
			b := f.Box
			if math.IsNaN(b.X+b.Y+b.W+b.H) || math.IsInf(b.X+b.Y+b.W+b.H, 0) || b.X < 0 || b.Y < 0 || b.W <= 0 || b.H <= 0 || b.X+b.W > 1.001 || b.Y+b.H > 1.001 {
				return fmt.Errorf("invalid bounds")
			}
		}
	}
	if !visible || frames[0].FrameMs != start || math.Abs(float64(len(frames))*1000/fps-float64(end-start)) > 1000/fps+2 {
		return fmt.Errorf("incomplete tracking coverage")
	}
	return nil
}

func (s *Service) requireVideoTargetTracking(project *model.VideoReplicationProject, params VideoReplicationParameters) (*VideoTargetTracking, error) {
	if params.ReplaceMode != "precise-product" && params.ReplaceMode != "precise-person" {
		return nil, nil
	}
	track, err := s.VideoTargetTracking(project.UserID, params.TargetTrackingID)
	if err != nil {
		return nil, err
	}
	wantKind := "product"
	if params.ReplaceMode == "precise-person" {
		wantKind = "person"
	}
	wantEnd := params.TrimEndMs
	if wantEnd == 0 {
		wantEnd = track.SourceDurationMs
	}
	if track.Status != "succeeded" || track.Kind != wantKind || track.MaskResourceID == "" || track.StartMs != params.TrimStartMs || wantEnd <= 0 || abs(track.EndMs-wantEnd) > 60 {
		return nil, BadAuthRequest("目标跟踪与当前视频范围不一致，请重新框选")
	}
	assets, err := s.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		return nil, err
	}
	videoID := ""
	for _, asset := range assets {
		if asset.Category == model.VideoReplicationAssetReferenceVideo {
			if videoID == "" || asset.IsPrimary {
				videoID = asset.ResourceID
			}
		}
	}
	if videoID != track.ResourceID {
		return nil, BadAuthRequest("参考视频已更换，请重新框选")
	}
	if !videoReplicationEditMode(params) {
		return nil, BadAuthRequest("精准替换需要支持参考视频的模型")
	}
	if _, err = s.repo.ResourceForUser(project.UserID, track.MaskResourceID); err != nil {
		return nil, BadAuthRequest("目标蒙版不可用，请重新框选")
	}
	return track, nil
}
