package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// Keep the complete timeline and existing audio within a single inline request.
// The original resource remains unchanged; only this analysis copy is compressed.
const videoReplicationVisionTotalBytes int64 = 12 << 20

func (s *Service) validateVideoReplicationVisionProtocol(cfg ecommerceProviderConfig) error {
	if cfg.TextProvider == nil {
		return BadAuthRequest("完整视频理解需要配置支持视频输入的文本模型")
	}
	_, err := s.nativeVideoInputCapability(*cfg.TextProvider, true)
	return err
}

func prepareVideoReplicationVisionVideo(ctx context.Context, ffmpegBin, source string, probe videoReplicationProbe, budget int64) (string, error) {
	if budget <= 0 || probe.DurationMs <= 0 {
		return "", fmt.Errorf("视频理解的时长或大小预算无效")
	}
	dir, err := os.MkdirTemp("", "yingce-video-vision-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "full-video.mp4")
	// Reserve room for audio, MP4 overhead and bitrate variability. Never trim
	// or drop the audio to force a clip under the request limit.
	bits := budget * 8 * 1000 / probe.DurationMs
	videoBits := bits*8/10 - 64000
	if videoBits < 96000 {
		return "", fmt.Errorf("完整视频超过当前内联请求容量，请减少参考视频数量")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	encode := func(targetBits int64, maxEdge, fps, audioKbps int) (int64, error) {
		scale := replicationFrameScale(maxEdge)
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-i", source,
			"-map", "0:v:0", "-map", "0:a:0?", "-vf", scale, "-r", strconv.Itoa(fps),
			"-c:v", "libx264", "-preset", "veryfast", "-b:v", strconv.FormatInt(targetBits, 10), "-maxrate", strconv.FormatInt(targetBits, 10), "-bufsize", strconv.FormatInt(targetBits*2, 10),
			"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", audioKbps), "-movflags", "+faststart", path}
		if output, err := exec.CommandContext(ctx, ffmpegBin, args...).CombinedOutput(); err != nil {
			return 0, fmt.Errorf("完整视频预处理失败：%s", clipText(string(output), 300))
		}
		normalized, err := probeVideoReplicationFile(ctx, path)
		if err != nil {
			return 0, err
		}
		// Allow ±350ms for AAC encoder priming and 10–15fps frame-boundary rounding on 30–45s clips.
		if normalized.DurationMs < probe.DurationMs-350 || normalized.DurationMs > probe.DurationMs+350 || normalized.HasAudio != probe.HasAudio {
			return 0, fmt.Errorf("完整视频预处理校验失败：时长或音轨不一致（原 %dms / 预处理 %dms）", probe.DurationMs, normalized.DurationMs)
		}
		info, err := os.Stat(path)
		if err != nil {
			return 0, err
		}
		return info.Size(), nil
	}
	size, err := encode(videoBits, 640, 15, 64)
	if err != nil {
		return "", err
	}
	if size > budget {
		// 1-pass ABR can slightly overshoot tight budgets on high-motion 30–45s clips; retry once with tighter settings.
		fallbackBits := max(int64(96000), videoBits*60/100)
		size, err = encode(fallbackBits, 480, 10, 48)
		if err != nil {
			return "", err
		}
	}
	if size > budget {
		return "", fmt.Errorf("完整视频超过当前内联请求容量，请减少参考视频数量")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(data), nil
}
