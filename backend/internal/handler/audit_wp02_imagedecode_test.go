package handler

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"yingce/backend/internal/imagelimit"
)

// wp02PNGHeaderOnly 生成只有签名与 IHDR 的 PNG：DecodeConfig 能读出声明宽高，
// 但没有 IDAT 像素数据，image.Decode 会在分配位图前失败。
func wp02PNGHeaderOnly(width, height uint32) []byte {
	const pngSignature = "\x89PNG\r\n\x1a\n"
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // color type: truecolor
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

func TestTranscodeRejectsOversizedPNGBeforeDecode(t *testing.T) {
	raw := wp02PNGHeaderOnly(20000, 20000)
	if len(raw) > 1024 {
		t.Fatalf("fixture must stay tiny, got %d bytes", len(raw))
	}
	if _, err := transcodeImageToJPEG(bytes.NewReader(raw)); !errors.Is(err, imagelimit.ErrTooManyPixels) || !strings.Contains(err.Error(), "像素") {
		t.Fatalf("transcodeImageToJPEG() error = %v, want pixel limit error", err)
	}
}

func TestTryServeImageTranscodedFallsBackForOversizedPNG(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	raw := wp02PNGHeaderOnly(20000, 20000)
	if tryServeImageTranscoded(context, bytes.NewReader(raw), "image/png", int64(len(raw)), "jpeg") {
		t.Fatal("oversized PNG must not be served as transcoded JPEG")
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("fallback path wrote %d bytes", recorder.Body.Len())
	}
}
