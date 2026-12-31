package app

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
)

const wp02FakeImageMagic = "WP02HUGEPNG"

var (
	wp02FakeImageOnce        sync.Once
	wp02FakeImageDecodeCalls atomic.Int64
)

// wp02RegisterFakeImage 注册一个只在测试里出现的图片格式：DecodeConfig 报告
// 20000x20000，Decode 只记调用次数。用于断言像素上限检查发生在完整解码之前，
// 同时避免真的按巨大宽高分配位图。
func wp02RegisterFakeImage() {
	wp02FakeImageOnce.Do(func() {
		image.RegisterFormat("wp02-huge", wp02FakeImageMagic,
			func(io.Reader) (image.Image, error) {
				wp02FakeImageDecodeCalls.Add(1)
				return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
			},
			func(io.Reader) (image.Config, error) {
				return image.Config{Width: 20000, Height: 20000, ColorModel: color.RGBAModel}, nil
			})
	})
}

func wp02FakeHugeImage() []byte {
	return append([]byte(wp02FakeImageMagic), bytes.Repeat([]byte{0}, 512)...)
}

// wp02PNGHeaderOnly 生成只有签名与 IHDR 的 PNG：DecodeConfig 能读出声明宽高，
// 但没有 IDAT 像素数据，完整解码会在分配位图前失败。
func wp02PNGHeaderOnly(width, height uint32) []byte {
	const pngSignature = "\x89PNG\r\n\x1a\n"
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8
	ihdr[9] = 2
	var out bytes.Buffer
	out.WriteString(pngSignature)
	_ = binary.Write(&out, binary.BigEndian, uint32(len(ihdr)))
	out.WriteString("IHDR")
	out.Write(ihdr)
	crc := crc32.NewIEEE()
	crc.Write([]byte("IHDR"))
	crc.Write(ihdr)
	_ = binary.Write(&out, binary.BigEndian, crc.Sum32())
	return out.Bytes()
}

func TestCompressImageForTextModelRejectsOversizedPixelsBeforeDecode(t *testing.T) {
	wp02RegisterFakeImage()
	wp02FakeImageDecodeCalls.Store(0)
	data := wp02FakeHugeImage()
	got := compressImageForTextModel(data, "image/png", 1)
	if got.Compressed || got.MIME != "image/png" || !bytes.Equal(got.Data, data) {
		t.Fatalf("oversized pixels must be left unchanged, got %+v", got)
	}
	if calls := wp02FakeImageDecodeCalls.Load(); calls != 0 {
		t.Fatalf("image.Decode called %d times before pixel check", calls)
	}
}

func TestLayeredGenerationLayeringWithoutDescriptionsUsesAutoPlanning(t *testing.T) {
	profile := &ImageCapabilityConfig{
		LayeredGeneration: ImageLayeringCapabilityConfig{
			Supported: true,
			MinLayers: 3,
			MaxLayers: 6,
		},
	}
	input := canvasGenerationInput{
		Mode:            "image",
		ImageCapability: profile,
		Layering:        &canvasImageLayering{LayerCount: 4},
	}
	plan, layered, err := layeredGenerationRequest(input)
	if err != nil || !layered {
		t.Fatalf("layeredGenerationRequest() = %#v, %v, %v; want auto planning", plan, layered, err)
	}
	if plan.LayerCount != 4 || plan.LayerDescriptions != nil {
		t.Fatalf("plan = %#v; want 4 layers and nil descriptions", plan)
	}
}

func TestValidateLayeredImageResultRejectsOversizedPNG(t *testing.T) {
	input := canvasGenerationInput{
		Mode: "image",
		ImageCapability: &ImageCapabilityConfig{
			LayeredGeneration: ImageLayeringCapabilityConfig{Supported: true, MinLayers: 1, MaxLayers: 1},
		},
		Layering: &canvasImageLayering{LayerCount: 1, LayerDescriptions: []string{"背景"}},
	}
	raw := wp02PNGHeaderOnly(30000, 30000)
	result := map[string]interface{}{
		"images": []map[string]string{{"dataUrl": dataURL("image/png", raw)}},
	}
	err := validateLayeredImageResult(input, result)
	if err == nil || !strings.Contains(err.Error(), "分层图片像素量超过处理上限") {
		t.Fatalf("validateLayeredImageResult() error = %v, want pixel limit error", err)
	}
}

func TestValidateLayeredImageResultAcceptsSmallValidPNG(t *testing.T) {
	input := canvasGenerationInput{
		Mode: "image",
		ImageCapability: &ImageCapabilityConfig{
			LayeredGeneration: ImageLayeringCapabilityConfig{Supported: true, MinLayers: 1, MaxLayers: 1},
		},
		Layering: &canvasImageLayering{LayerCount: 1, LayerDescriptions: []string{"背景"}},
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	result := map[string]interface{}{
		"images": []map[string]string{{"dataUrl": dataURL("image/png", encoded.Bytes())}},
	}
	if err := validateLayeredImageResult(input, result); err != nil {
		t.Fatalf("valid layered PNG rejected: %v", err)
	}
}

func TestDramaDraftCoverRejectsOversizedPixelsBeforeDecode(t *testing.T) {
	wp02RegisterFakeImage()
	svc, db := jianyingExportFixture(t)
	raw := wp02FakeHugeImage()
	if err := db.Create(&model.Resource{
		ID: "cover", UserID: "owner", Kind: "image", Status: model.ResourceStatusReady,
		Provider: "local", ObjectKey: "cover.png", MimeType: "image/png", Size: int64(len(raw)),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.dataDir, "resources", "cover.png"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	wp02FakeImageDecodeCalls.Store(0)
	if got := svc.dramaDraftCover("owner", "cover"); got != nil {
		t.Fatalf("oversized cover must be skipped, got %d bytes", len(got))
	}
	if calls := wp02FakeImageDecodeCalls.Load(); calls != 0 {
		t.Fatalf("image.Decode called %d times before pixel check", calls)
	}
}

func TestGeminiImageDataURLsDoesNotExposeRawErrorPayload(t *testing.T) {
	_, err := geminiImageDataURLs(map[string]interface{}{
		"error": map[string]interface{}{"message": "upstream secret detail"},
	})
	if err == nil {
		t.Fatal("error payload must not be treated as a successful image response")
	}
	if strings.Contains(err.Error(), "upstream secret detail") {
		t.Fatalf("raw upstream error message leaked: %v", err)
	}
}
