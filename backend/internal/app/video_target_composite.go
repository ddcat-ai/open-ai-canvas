package app

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	"yingce/backend/internal/model"
)

// Composite the generated subject through the real segmentation mask. A prompt
// alone cannot guarantee that unselected people and products remain unchanged.
func (s *Service) compositeVideoTarget(ctx context.Context, userID string, output model.VideoReplicationOutput) (string, error) {
	project, err := s.repo.VideoReplicationProject(userID, output.ProjectID)
	if err != nil {
		return "", err
	}
	params := videoReplicationParameters(project)
	track, err := s.requireVideoTargetTracking(project, params)
	if err != nil {
		return "", err
	}
	if track == nil {
		return output.ResourceID, nil
	}
	identity := "target-composite:v2:" + output.ID + ":" + output.ResourceID + ":" + track.ID
	var result string
	err = s.withVideoReplicationResourceFileContext(ctx, userID, output.ResourceID, videoReplicationMaxVideoBytes*4, func(_ *model.Resource, generated string) error {
		probe, err := probeVideoReplicationFile(ctx, generated)
		if err != nil {
			return err
		}
		duration := track.EndMs - track.StartMs
		// 跟踪绑定原始区间，合成与已确认的整秒分析、生成计划对齐。
		if matchesFixedReplicationDuration(params, int(duration/1000)) {
			duration = int64(params.TargetSeconds) * 1000
		}
		if delta := probe.DurationMs - duration; delta > 500 || delta < -500 {
			return BadAuthRequest("生成视频与原片时长不一致，无法准确应用目标蒙版，请重新生成")
		}
		return s.withVideoReplicationResourceFileContext(ctx, userID, track.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, source string) error {
			return s.withVideoReplicationResourceFileContext(ctx, userID, track.MaskResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, mask string) error {
				bin, err := renderFfmpegBinary()
				if err != nil {
					return err
				}
				path := filepath.Join(filepath.Dir(generated), "precise-composite.mp4")
				w, h := probe.Width/2*2, probe.Height/2*2
				fit := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", w, h, w, h)
				// 灰度蒙版转成 YUV 后色度平面恒为中值，maskedmerge 会混合整帧色度。改用同一透明度覆盖所有分量。
				filter := fmt.Sprintf("[0:v]setpts=PTS-STARTPTS,%s,fps=%.6f,format=yuv420p[base];"+
					"[1:v]setpts=PTS-STARTPTS,%s,fps=%.6f,tpad=stop_mode=clone:stop_duration=0.5,format=yuv420p[edit];"+
					"[2:v]setpts=PTS-STARTPTS,%s,fps=%.6f,format=gray,lut=y='if(gt(val,127),255,0)'[mask];"+
					"[edit][mask]alphamerge[cut];[base][cut]overlay=format=yuv420:alpha=straight[out]", fit, track.FPS, fit, track.FPS, fit, track.FPS)
				args := []string{"-y", "-v", "error", "-ss", fmt.Sprintf("%.3f", float64(track.StartMs)/1000), "-i", source, "-i", generated, "-i", mask, "-filter_complex_threads", "1", "-filter_complex", filter, "-map", "[out]"}
				switch params.AudioMode {
				case "keep":
					args = append(args, "-map", "0:a?")
				case "mute":
					args = append(args, "-an")
				default:
					args = append(args, "-map", "1:a?")
				}
				args = append(args, "-t", fmt.Sprintf("%.3f", float64(duration)/1000), "-c:v", "libx264", "-preset", "fast", "-crf", "18", "-threads", "2", "-c:a", "aac", "-movflags", "+faststart", path)
				processCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				defer cancel()
				if err = exec.CommandContext(processCtx, bin, args...).Run(); err != nil {
					return fmt.Errorf("目标蒙版合成失败: %w", err)
				}
				resource, err := s.saveVideoReplicationFile(userID, path, "精准替换.mp4", "video", w, h, duration, identity)
				if err != nil {
					return err
				}
				result = resource.ID
				return nil
			})
		})
	})
	return result, err
}
