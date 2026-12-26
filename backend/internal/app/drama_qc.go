package app

import (
	"context"
	"fmt"
	"image"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// dramaFrameMetrics 是单帧画面的零依赖本地画质指标（亮度、对比度、锐度）。
type dramaFrameMetrics struct {
	meanLuma  float64
	lumaStd   float64
	sharpness float64
	thumb     []float64 // 16x16 灰度降采样，用于帧间变化度检测（识别静态 PPT 废片）
}

func analyzeDramaPNGFrame(path string) (dramaFrameMetrics, error) {
	file, err := os.Open(path)
	if err != nil {
		return dramaFrameMetrics{}, err
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		return dramaFrameMetrics{}, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 2 || h <= 2 {
		return dramaFrameMetrics{}, fmt.Errorf("frame too small: %dx%d", w, h)
	}
	// 采样网格，最多约 120x120，兼顾速度与精度（< 2ms）。
	stepX := max(1, w/120)
	stepY := max(1, h/120)
	gw := (w + stepX - 1) / stepX
	gh := (h + stepY - 1) / stepY
	gray := make([]float64, gw*gh)
	var sum, sumSq float64
	for gy := 0; gy < gh; gy++ {
		py := bounds.Min.Y + min(h-1, gy*stepY)
		for gx := 0; gx < gw; gx++ {
			px := bounds.Min.X + min(w-1, gx*stepX)
			r, g, b, _ := img.At(px, py).RGBA()
			luma := (0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8))
			gray[gy*gw+gx] = luma
			sum += luma
			sumSq += luma * luma
		}
	}
	total := float64(len(gray))
	mean := sum / total
	variance := math.Max(0, sumSq/total-mean*mean)

	// 拉普拉斯方差近似（3x3 中心差分能量）衡量锐度，过滤运动模糊帧。
	var lapSum, lapSq float64
	lapCount := 0.0
	for gy := 1; gy < gh-1; gy++ {
		for gx := 1; gx < gw-1; gx++ {
			c := gray[gy*gw+gx]
			lap := 4*c - gray[(gy-1)*gw+gx] - gray[(gy+1)*gw+gx] - gray[gy*gw+(gx-1)] - gray[gy*gw+(gx+1)]
			lapSum += lap
			lapSq += lap * lap
			lapCount++
		}
	}
	sharpness := 0.0
	if lapCount > 0 {
		lapMean := lapSum / lapCount
		sharpness = math.Max(0, lapSq/lapCount-lapMean*lapMean)
	}

	// 16x16 灰度缩略图，供帧间运动幅度检测。
	const thumbN = 16
	thumb := make([]float64, thumbN*thumbN)
	for ty := 0; ty < thumbN; ty++ {
		gy := min(gh-1, ty*gh/thumbN)
		for tx := 0; tx < thumbN; tx++ {
			gx := min(gw-1, tx*gw/thumbN)
			thumb[ty*thumbN+tx] = gray[gy*gw+gx]
		}
	}

	return dramaFrameMetrics{
		meanLuma:  mean,
		lumaStd:   math.Sqrt(variance),
		sharpness: sharpness,
		thumb:     thumb,
	}, nil
}

func dramaFrameDiff(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var diff float64
	for i := range a {
		diff += math.Abs(a[i] - b[i])
	}
	return diff / float64(len(a))
}

// pickBestDramaTailFrame 在无显式切点（自然片尾）时，于片尾 0.6 秒窗口内采样最多 5 帧，
// 综合锐度与非黑屏条件挑选最清晰稳定的一帧作为下段续接首帧；
// 若已明确指定 contentDurationMs 剪辑切点，则严格截取切点当帧，保证音画切点精确对齐。
func pickBestDramaTailFrame(ctx context.Context, ffmpegBin, input, dir string, contentDurationMs int64) (string, error) {
	if contentDurationMs <= 0 {
		candidatesDir := filepath.Join(dir, "candidates")
		if err := os.MkdirAll(candidatesDir, 0o755); err == nil {
			pattern := filepath.Join(candidatesDir, "frame-%02d.png")
			args := []string{"-hide_banner", "-loglevel", "error", "-sseof", "-0.6", "-i", input, "-vf", "fps=10", "-frames:v", "5", "-an", "-y", pattern}
			cmd := exec.CommandContext(ctx, ffmpegBin, args...)
			hideCommandWindow(cmd)
			if err := cmd.Run(); err == nil {
				matches, _ := filepath.Glob(filepath.Join(candidatesDir, "frame-*.png"))
				bestPath := ""
				bestScore := -1.0
				for idx, path := range matches {
					m, mErr := analyzeDramaPNGFrame(path)
					if mErr != nil {
						continue
					}
					// 过滤明显黑屏/纯色过渡帧，鼓励越靠近尾部的清晰帧（轻微尾部加权）。
					score := m.sharpness
					if m.meanLuma < 8 || m.lumaStd < 4 {
						score *= 0.05
					}
					recencyWeight := 1.0 + 0.06*float64(idx)
					score *= recencyWeight
					if score > bestScore {
						bestScore = score
						bestPath = path
					}
				}
				if bestPath != "" {
					return bestPath, nil
				}
			}
		}
	}

	// 显式切点或兜底：使用单帧精确抽取路径。
	output := filepath.Join(dir, "tail.png")
	fallbackArgs := []string{"-hide_banner", "-loglevel", "error"}
	if contentDurationMs > 0 {
		end := strconv.FormatFloat(float64(contentDurationMs)/1000, 'f', 3, 64)
		filter := "trim=end=" + end + ",tpad=stop_mode=clone:stop=-1,trim=start=" + end
		fallbackArgs = append(fallbackArgs, "-i", input, "-vf", filter, "-frames:v", "1")
	} else {
		fallbackArgs = append(fallbackArgs, "-sseof", "-1", "-i", input)
	}
	fallbackCmd := exec.CommandContext(ctx, ffmpegBin, append(fallbackArgs, "-an", "-update", "1", "-y", output)...)
	hideCommandWindow(fallbackCmd)
	if out, err := fallbackCmd.CombinedOutput(); err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("抽取尾帧失败：%s", truncateRunes(detail, 400))
	}
	return output, nil
}

// inspectDramaVideoQC 对刚生成的段视频执行零额外模型成本的本地硬质检：
// 1. 严重缺时（实际时长不足目标的 40%，目标 >= 3 秒时校验）；
// 2. 全黑/纯色废片（采样首/中/尾 3 帧亮度与方差全部极低）；
// 3. 静止 PPT 废片（首/中/尾 3 帧几乎零像素变化）。
// 返回空串表示通过质检；探测异常时不误杀正常视频。
func inspectDramaVideoQC(ffmpegBin, input string, expectedSeconds int) string {
	durationMs := probeMediaDurationMs(input)
	if expectedSeconds >= 3 && durationMs > 0 && durationMs < int64(expectedSeconds)*400 {
		return fmt.Sprintf("生成的视频仅 %.1f 秒，明显短于目标 %d 秒", float64(durationMs)/1000, expectedSeconds)
	}
	if durationMs <= 0 {
		durationMs = int64(max(expectedSeconds, 2)) * 1000
	}
	dir, err := os.MkdirTemp("", "yingce-drama-qc-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(dir)

	stamps := []float64{
		float64(durationMs) * 0.15 / 1000,
		float64(durationMs) * 0.50 / 1000,
		float64(durationMs) * 0.85 / 1000,
	}
	metrics := make([]dramaFrameMetrics, 0, len(stamps))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for i, ts := range stamps {
		outPath := filepath.Join(dir, fmt.Sprintf("qc-%d.png", i))
		cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-loglevel", "error", "-ss", strconv.FormatFloat(ts, 'f', 3, 64), "-i", input, "-frames:v", "1", "-an", "-y", outPath)
		hideCommandWindow(cmd)
		if cmd.Run() != nil {
			continue
		}
		if m, mErr := analyzeDramaPNGFrame(outPath); mErr == nil {
			metrics = append(metrics, m)
		}
	}
	if len(metrics) < 2 {
		return ""
	}
	allBlank := true
	for _, m := range metrics {
		if m.meanLuma >= 10 || m.lumaStd >= 4 {
			allBlank = false
			break
		}
	}
	if allBlank {
		return "生成的视频画面全黑或无有效内容"
	}
	maxDiff := 0.0
	for i := 1; i < len(metrics); i++ {
		if d := dramaFrameDiff(metrics[i-1].thumb, metrics[i].thumb); d > maxDiff {
			maxDiff = d
		}
	}
	if len(metrics) == 3 {
		if d := dramaFrameDiff(metrics[0].thumb, metrics[2].thumb); d > maxDiff {
			maxDiff = d
		}
	}
	if maxDiff < 0.8 {
		return "生成的视频画面几乎静止，疑似未产生有效动态"
	}
	return ""
}
