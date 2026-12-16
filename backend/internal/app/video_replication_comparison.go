package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/videocompare"
)

// Each API process admits one export. This is independent of paid generation and
// does not change the project, outputs, resources, tasks, or billing records.
var videoComparisonSlot = make(chan struct{}, 1)

type VideoComparisonDownload struct {
	Path    string
	Name    string
	cleanup func()
}

func (d *VideoComparisonDownload) Close() { d.cleanup() }

func (s *Service) PrepareVideoReplicationComparison(ctx context.Context, userID, projectID, outputID string) (*VideoComparisonDownload, error) {
	return s.exportVideoReplicationComparison(ctx, userID, projectID, outputID, nil)
}

// StreamVideoReplicationComparison invokes start synchronously on the first media bytes.
// The caller may still send a normal error response until that point.
func (s *Service) StreamVideoReplicationComparison(ctx context.Context, userID, projectID, outputID string, start func(name string) io.Writer) error {
	if start == nil {
		return fmt.Errorf("缺少对比视频接收器")
	}
	_, err := s.exportVideoReplicationComparison(ctx, userID, projectID, outputID, start)
	return err
}

type comparisonStreamWriter struct {
	name  string
	start func(string) io.Writer
	dst   io.Writer
}

func (w *comparisonStreamWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if w.dst == nil {
		w.dst = w.start(w.name)
		if w.dst == nil {
			return 0, io.ErrClosedPipe
		}
	}
	return w.dst.Write(p)
}

func (s *Service) exportVideoReplicationComparison(ctx context.Context, userID, projectID, outputID string, start func(string) io.Writer) (*VideoComparisonDownload, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" {
		return nil, Forbidden("请先登录")
	}
	if err := s.RequireFeature(FeatureVideoWorkbench); err != nil {
		return nil, err
	}
	project, err := s.repo.VideoReplicationProject(userID, projectID)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	assets, err := s.repo.VideoReplicationAssets(userID, projectID)
	if err != nil {
		return nil, err
	}
	outputs, err := s.repo.VideoReplicationOutputs(userID, projectID)
	if err != nil {
		return nil, err
	}
	var referenceID, generatedID string
	for _, asset := range assets {
		if asset.Category == model.VideoReplicationAssetReferenceVideo && (referenceID == "" || asset.IsPrimary) {
			referenceID = asset.ResourceID
		}
	}
	for _, output := range outputs {
		if output.ID != outputID {
			continue
		}
		view := replicationOutputView(output)
		if view.PreviewReady || view.Status == "succeeded" || view.Status == "quality_failed" {
			generatedID = view.ResourceID
		}
		break
	}
	if generatedID == "" {
		return nil, videoReplicationNotFound(gorm.ErrRecordNotFound)
	}
	if referenceID == "" {
		return nil, BadAuthRequest("缺少原视频，无法下载对比视频")
	}
	for _, id := range []string{referenceID, generatedID} {
		resource, err := s.Resource(userID, id)
		if err != nil {
			return nil, videoReplicationNotFound(err)
		}
		if resource.Status != model.ResourceStatusReady {
			return nil, BadAuthRequest("对比视频素材尚未就绪")
		}
		if !strings.HasPrefix(resource.MimeType, "video/") {
			return nil, BadAuthRequest("对比素材必须是视频")
		}
	}
	select {
	case videoComparisonSlot <- struct{}{}:
	default:
		return nil, NewAppError(http.StatusTooManyRequests, "对比视频正在合成，请稍后重试")
	}
	defer func() { <-videoComparisonSlot }()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	bin, err := renderFfmpegBinary()
	if err != nil {
		return nil, NewAppError(http.StatusServiceUnavailable, "暂时无法合成对比视频，请稍后重试")
	}
	dir, err := os.MkdirTemp("", "yingce-comparison-")
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	keepFile := false
	defer func() {
		if !keepFile {
			cleanup()
		}
	}()
	params := videoReplicationParameters(project)
	name := fmt.Sprintf("%s-对比.mp4", project.Title)
	output := filepath.Join(dir, "comparison.mp4")
	reference, generated := filepath.Join(dir, "reference"), filepath.Join(dir, "generated")
	options := videocompare.Options{StartMs: params.TrimStartMs, EndMs: params.TrimEndMs}
	group, readCtx := errgroup.WithContext(ctx)
	prepare := func(id, path string, limit int64, target *videocompare.Media) {
		group.Go(func() error {
			if err := s.copyVideoComparisonResource(readCtx, userID, id, path, limit); err != nil {
				return err
			}
			probe, err := probeVideoReplicationFile(readCtx, path)
			if err != nil {
				return err
			}
			*target = videocompare.Media{Width: probe.Width, Height: probe.Height, DurationMs: probe.DurationMs, HasAudio: probe.HasAudio}
			return nil
		})
	}
	prepare(referenceID, reference, videoReplicationMaxVideoBytes, &options.Reference)
	prepare(generatedID, generated, 256<<20, &options.Generated)
	// Wait also joins the cancelled peer before its directory can be removed.
	err = group.Wait()
	if err == nil {
		if start != nil {
			err = videocompare.Stream(ctx, bin, reference, generated, &comparisonStreamWriter{name: name, start: start}, options)
		} else {
			err = videocompare.Render(ctx, bin, reference, generated, output, options)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Warn("video comparison export failed", "project", projectID, "error", err)
		return nil, NewAppError(http.StatusUnprocessableEntity, "对比视频合成失败，请确认原视频和成片可以播放后重试")
	}
	if start != nil {
		return nil, nil
	}
	keepFile = true
	return &VideoComparisonDownload{Path: output, Name: name, cleanup: cleanup}, nil
}
func (s *Service) copyVideoComparisonResource(ctx context.Context, userID, id, path string, limit int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	resource, body, err := s.openResourceContext(ctx, userID, id)
	if err != nil {
		return err
	}
	defer body.Close()
	stop := context.AfterFunc(ctx, func() { _ = body.Close() })
	defer stop()
	if !strings.HasPrefix(resource.MimeType, "video/") {
		return BadAuthRequest("对比素材必须是视频")
	}
	if resource.Size > limit {
		return BadAuthRequest("视频文件过大，无法合成对比视频")
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(file, io.LimitReader(body, limit+1))
	closeErr := file.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written == 0 || (resource.Size > 0 && written < resource.Size) {
		return io.ErrUnexpectedEOF
	}
	if written > limit {
		return BadAuthRequest("视频文件过大，无法合成对比视频")
	}
	return nil
}
