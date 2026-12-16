package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"yingce/backend/internal/model"
)

// 视频生成参考图自动尺寸与宽高比合规化：
// Seedance 2.0 / 2.5、火山方舟、可灵、万相、海螺等视频模型要求参考图：
//   - 单边尺寸在 [300, 6000]（部分线路要求短边 >= 360~512、长边 <= 2560~4096、总像素在安全区间内）；
//   - 宽高比（宽 / 高）在 [0.4, 2.5] 之间。
//
// 电商商品替换中常见的横向三视图（如 2172×724，宽高比 3.0:1）、竖长详情图（如 750×3600）
// 或小尺寸白底缩略图（如 324×311）直传上游会被拒收。
// 此处在不裁切任何商品内容的前提下：
//   - 超宽 / 超高图自动居中补纯白画布收拢到 [0.45, 2.20] 安全宽高比；
//   - 过小图等比放大至短边 >= 768，超大原图等比缩小至长边 <= 2048；
//   - 已经在安全区间 [640..2560] 且宽高比在 [0.42..2.38] 内的常规图片零开销直通；
//   - 派生资源按原资源 ID 幂等缓存到用户当前存储（对象存储或本地盘），不修改用户原图。
const (
	videoReferenceImageMinSide     = 640
	videoReferenceImageTargetMin   = 768
	videoReferenceImageTargetMax   = 2048
	videoReferenceImageMaxSide     = 2560
	videoReferenceImageMinRatio    = 0.42
	videoReferenceImageMaxRatio    = 2.38
	videoReferenceImagePadRatio    = 2.20
	videoReferenceImageMaxPassSize = 10 << 20
	videoReferenceImageMaxInput    = 30 << 20
	videoReferenceImageDirectMP    = 24_000_000
	videoReferenceImageIdentityVer = "video-reference-image-fit:v1:"
)

func videoReferenceImageAllowedMime(mimeType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch base {
	case "image/jpeg", "image/jpg", "image/png", "image/webp":
		return true
	}
	return false
}

func videoReferenceImageFits(width, height int, mimeType string, sizeBytes int64) bool {
	if width < videoReferenceImageMinSide || height < videoReferenceImageMinSide {
		return false
	}
	if width > videoReferenceImageMaxSide || height > videoReferenceImageMaxSide {
		return false
	}
	if sizeBytes <= 0 || sizeBytes > videoReferenceImageMaxPassSize {
		return false
	}
	if !videoReferenceImageAllowedMime(mimeType) {
		return false
	}
	ratio := float64(width) / float64(height)
	return ratio >= videoReferenceImageMinRatio && ratio <= videoReferenceImageMaxRatio
}

// videoReferenceFitGeometry 计算无损包含原图的目标偶数画布尺寸与居中绘制区域。
func videoReferenceFitGeometry(srcW, srcH int) (canvasW, canvasH, drawW, drawH, offsetX, offsetY int) {
	if srcW < 1 {
		srcW = 1
	}
	if srcH < 1 {
		srcH = 1
	}
	virtW, virtH := float64(srcW), float64(srcH)
	ratio := virtW / virtH
	if ratio > videoReferenceImageMaxRatio {
		virtH = math.Ceil(virtW / videoReferenceImagePadRatio)
	} else if ratio < videoReferenceImageMinRatio {
		virtW = math.Ceil(virtH / videoReferenceImagePadRatio)
	}
	scale := 1.0
	maxVirt := math.Max(virtW, virtH)
	minVirt := math.Min(virtW, virtH)
	if maxVirt > videoReferenceImageTargetMax {
		scale = float64(videoReferenceImageTargetMax) / maxVirt
	} else if minVirt < videoReferenceImageTargetMin {
		scale = float64(videoReferenceImageTargetMin) / minVirt
	}
	roundEven := func(v float64) int {
		n := int(math.Round(v))
		if n < 2 {
			return 2
		}
		if n%2 != 0 {
			n++
		}
		return n
	}
	canvasW = min(videoReferenceImageMaxSide, max(videoReferenceImageMinSide, roundEven(virtW*scale)))
	canvasH = min(videoReferenceImageMaxSide, max(videoReferenceImageMinSide, roundEven(virtH*scale)))
	// 防止偶数进位导致临界比例越过 [videoReferenceImageMinRatio, videoReferenceImageMaxRatio]。
	for float64(canvasW)/float64(canvasH) > videoReferenceImageMaxRatio && canvasW > videoReferenceImageMinSide {
		if canvasH+2 <= videoReferenceImageMaxSide {
			canvasH += 2
		} else {
			canvasW -= 2
		}
	}
	for float64(canvasW)/float64(canvasH) < videoReferenceImageMinRatio && canvasH > videoReferenceImageMinSide {
		if canvasW+2 <= videoReferenceImageMaxSide {
			canvasW += 2
		} else {
			canvasH -= 2
		}
	}
	fitScale := math.Min(float64(canvasW)/float64(srcW), float64(canvasH)/float64(srcH))
	if scale < fitScale {
		fitScale = scale
	}
	drawW = max(1, min(canvasW, int(math.Round(float64(srcW)*fitScale))))
	drawH = max(1, min(canvasH, int(math.Round(float64(srcH)*fitScale))))
	offsetX = (canvasW - drawW) / 2
	offsetY = (canvasH - drawH) / 2
	return
}

func normalizeVideoReferenceImageFile(path, declaredMime string, fileSize int64) ([]byte, int, int, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, false, err
	}
	defer f.Close()

	probe := make([]byte, 128<<10)
	n, _ := io.ReadFull(f, probe)
	probe = probe[:n]
	orientation := exifOrientation(probe)
	detectedMime := normalizedMediaMimeType(declaredMime, probe)

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, 0, 0, false, err
	}
	config, _, cfgErr := image.DecodeConfig(f)
	decodePath := path
	if cfgErr != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > 100_000_000 {
		// Go 标准库无法直接解码的格式（如 TIFF/BMP/HEIC）尝试用单线程 ffmpeg 转成有界临时图；
		// 若仍无法解码（例如单元测试里的合成占位字节），原样直通交给后续路径处理。
		transcoded, ok := transcodeVideoReferencePreview(path)
		if !ok {
			return nil, 0, 0, false, nil
		}
		decodePath = transcoded
		orientation = 1
		tf, openErr := os.Open(decodePath)
		if openErr != nil {
			return nil, 0, 0, false, nil
		}
		defer tf.Close()
		config, _, cfgErr = image.DecodeConfig(tf)
		if cfgErr != nil || config.Width < 1 || config.Height < 1 {
			return nil, 0, 0, false, nil
		}
	} else if int64(config.Width)*int64(config.Height) > videoReferenceImageDirectMP {
		// 超高像素（如 48MP 相机原图）先由单线程 ffmpeg 在磁盘缩至有界预览，避免在 API / Worker 堆内存分配大 RGBA。
		if transcoded, ok := transcodeVideoReferencePreview(path); ok {
			decodePath = transcoded
			orientation = 1
			tf, openErr := os.Open(decodePath)
			if openErr == nil {
				defer tf.Close()
				if previewCfg, _, previewErr := image.DecodeConfig(tf); previewErr == nil && previewCfg.Width > 0 && previewCfg.Height > 0 {
					config = previewCfg
				}
			}
		}
	}

	srcW, srcH := config.Width, config.Height
	if orientation >= 5 && orientation <= 8 {
		srcW, srcH = srcH, srcW
	}
	if decodePath == path && orientation <= 1 && videoReferenceImageFits(srcW, srcH, detectedMime, fileSize) {
		return nil, srcW, srcH, false, nil
	}

	df, err := os.Open(decodePath)
	if err != nil {
		return nil, 0, 0, false, err
	}
	defer df.Close()
	srcImg, _, err := image.Decode(df)
	if err != nil {
		return nil, 0, 0, false, nil
	}
	if orientation >= 2 && orientation <= 8 {
		srcImg = applyExifOrientation(srcImg, orientation)
	}
	bounds := srcImg.Bounds()
	if bounds.Dx() < 1 || bounds.Dy() < 1 {
		return nil, 0, 0, false, nil
	}
	canvasW, canvasH, drawW, drawH, offsetX, offsetY := videoReferenceFitGeometry(bounds.Dx(), bounds.Dy())
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(canvas, image.Rect(offsetX, offsetY, offsetX+drawW, offsetY+drawH), srcImg, bounds, draw.Over, nil)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 92}); err != nil {
		return nil, 0, 0, false, err
	}
	return out.Bytes(), canvasW, canvasH, true, nil
}

func transcodeVideoReferencePreview(path string) (string, bool) {
	bin, err := renderFfmpegBinary()
	if err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	preview := filepath.Join(filepath.Dir(path), "video-reference-preview.jpg")
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1", "-i", path, "-vf", replicationFrameScale(videoReferenceImageMaxSide), "-frames:v", "1", "-threads", "1", "-q:v", "2", "-y", preview)
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return preview, true
}

func (s *Service) ensureVideoReferenceImageResource(userID string, resource *model.Resource) (*model.Resource, error) {
	if s == nil || s.repo == nil || userID == "" || resource == nil {
		return resource, nil
	}
	if resource.Kind != "image" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(resource.MimeType)), "image/") {
		return resource, nil
	}
	if resource.Width > 0 && resource.Height > 0 && videoReferenceImageFits(resource.Width, resource.Height, resource.MimeType, resource.Size) {
		return resource, nil
	}
	identity := videoReferenceImageIdentityVer + resource.ID
	uploadKey := normalizedResourceUploadKey([]string{identity})
	if cached, err := s.resourceForUploadKey(userID, uploadKey); err == nil && cached != nil && cached.Status == model.ResourceStatusReady {
		return cached, nil
	}

	stream, err := s.openResourceRange(resource.UserID, resource, "")
	if err != nil {
		return nil, err
	}
	defer stream.Body.Close()

	dir, err := os.MkdirTemp("", "yingce-video-ref-fit-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	inputPath := filepath.Join(dir, "input"+videoReplicationExt(resource.MimeType))
	file, err := os.Create(inputPath)
	if err != nil {
		return nil, err
	}
	written, copyErr := io.Copy(file, io.LimitReader(stream.Body, videoReferenceImageMaxInput+1))
	closeErr := file.Close()
	if copyErr != nil {
		return nil, copyErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if written > videoReferenceImageMaxInput {
		return nil, BadAuthRequest(fmt.Sprintf("参考图片超过 %d MB", videoReferenceImageMaxInput>>20))
	}

	fittedBytes, outW, outH, changed, err := normalizeVideoReferenceImageFile(inputPath, resource.MimeType, written)
	if err != nil {
		return nil, err
	}
	if !changed {
		if outW > 0 && outH > 0 && (resource.Width <= 0 || resource.Height <= 0) {
			copyRes := *resource
			copyRes.Width, copyRes.Height = outW, outH
			return &copyRes, nil
		}
		return resource, nil
	}

	fitted, _, err := s.storeResource(
		userID,
		"image",
		"video-reference-fit.jpg",
		"image/jpeg",
		int64(len(fittedBytes)),
		outW,
		outH,
		0,
		bytes.NewReader(fittedBytes),
		uploadKey,
		false,
	)
	if err != nil {
		return nil, err
	}
	return fitted, nil
}
