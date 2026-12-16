package app

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"

	"yingce/backend/internal/model"
)

// 比较三个真实时间点的缩略画面。只报告可观测的相同画面，不能从像素变化推断目标替换成功。
func compareVideoReplicationFrames(ctx context.Context, ffmpeg, source, output string, start, end, duration int64) (VideoReplicationQualityCheck, error) {
	frame := func(path string, at int64) ([]byte, error) {
		cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-threads", "1", "-filter_threads", "1", "-ss", fmt.Sprintf("%.3f", float64(at)/1000), "-i", path, "-map", "0:v:0", "-frames:v", "1", "-vf", replicationPaddedFrame(96, 96), "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
		pixels, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		if len(pixels) != 96*96*3 {
			return nil, fmt.Errorf("未读到完整对照帧")
		}
		return pixels, nil
	}
	same := 0
	for _, pct := range []int64{5, 50, 95} {
		a, err := frame(source, start+(end-start)*pct/100)
		if err != nil {
			return VideoReplicationQualityCheck{}, err
		}
		b, err := frame(output, duration*pct/100)
		if err != nil {
			return VideoReplicationQualityCheck{}, err
		}
		if bytes.Equal(a, b) {
			same++
		}
	}
	check := VideoReplicationQualityCheck{Name: "原片与成片抽帧对照", Status: "review", Detail: "已对照开头、中段和结尾的画面，具体替换效果待核对。"}
	if same == 3 {
		check.Status = "warn"
		check.Detail = "三个抽样位置的缩略画面均与原片相同，请核对替换目标是否发生变化。"
	}
	return check, nil
}

// Materialize the source once. The thumbnail comparison and the full visual
// review must see exactly the same clip, even across a slow object-store link.
func (s *Service) reviewReplicationMedia(ctx context.Context, project *model.VideoReplicationProject, params VideoReplicationParameters, output string, duration int64) []VideoReplicationQualityCheck {
	frame := VideoReplicationQualityCheck{Name: "原片与成片抽帧对照", Status: "skipped", Detail: "无法完成自动抽帧，请播放原片和成片核对。"}
	visual := replacementChecks(videoReplicationTargets(project.VideoType), nil, duration)
	assets, err := s.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		return append([]VideoReplicationQualityCheck{frame}, visual...)
	}
	var source model.VideoReplicationAsset
	for _, a := range assets {
		if a.Category == model.VideoReplicationAssetReferenceVideo && (source.ResourceID == "" || a.IsPrimary) {
			source = a
		}
	}
	span := videoReplicationEffectiveDurationMs(params, source.DurationMs)
	bin, err := renderFfmpegBinary()
	if err != nil || source.ResourceID == "" || span <= 0 || duration <= 0 {
		return append([]VideoReplicationQualityCheck{frame}, visual...)
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	err = s.withVideoReplicationResourceFileContext(ctx, project.UserID, source.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
		frameCtx, stop := context.WithTimeout(ctx, time.Minute)
		defer stop()
		if checked, err := compareVideoReplicationFrames(frameCtx, bin, path, output, params.TrimStartMs, params.TrimStartMs+span, duration); err == nil {
			frame = checked
		}
		visual = s.reviewReplicationTargets(ctx, project, params, assets, bin, path, output, span, duration)
		return nil
	})
	if err != nil {
		frame.Detail = "无法读取参考视频，请播放原片和成片核对。"
	}
	return append([]VideoReplicationQualityCheck{frame}, visual...)
}
