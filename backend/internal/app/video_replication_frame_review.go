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
		cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-ss", fmt.Sprintf("%.3f", float64(at)/1000), "-i", path, "-map", "0:v:0", "-frames:v", "1", "-vf", "scale=96:96", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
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

func (s *Service) videoReplicationFrameReview(ctx context.Context, project *model.VideoReplicationProject, outputPath string, duration int64) VideoReplicationQualityCheck {
	unavailable := VideoReplicationQualityCheck{Name: "原片与成片抽帧对照", Status: "skipped", Detail: "无法完成自动抽帧，请播放原片和成片核对。"}
	assets, err := s.repo.VideoReplicationAssets(project.UserID, project.ID)
	if err != nil {
		return unavailable
	}
	bin, err := renderFfmpegBinary()
	if err != nil {
		return unavailable
	}
	params := videoReplicationParameters(project)
	for _, asset := range assets {
		if asset.Category != model.VideoReplicationAssetReferenceVideo || !asset.IsPrimary {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		var result VideoReplicationQualityCheck
		err = s.withVideoReplicationResourceFile(project.UserID, asset.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
			end := asset.DurationMs
			if params.TrimEndMs > 0 {
				end = min(end, params.TrimEndMs)
			}
			if end <= params.TrimStartMs || duration <= 0 {
				return fmt.Errorf("无效的样本时长")
			}
			var compareErr error
			result, compareErr = compareVideoReplicationFrames(ctx, bin, path, outputPath, params.TrimStartMs, end, duration)
			return compareErr
		})
		if err == nil {
			return result
		}
		return unavailable
	}
	return unavailable
}
