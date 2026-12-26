package imagelimit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
)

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

func TestDecodeLimitedRejectsOversizedPixelsFromHeader(t *testing.T) {
	raw := wp02PNGHeaderOnly(20000, 20000)
	_, _, err := DecodeLimited(bytes.NewReader(raw), 0, MaxPixels)
	if !errors.Is(err, ErrTooManyPixels) {
		t.Fatalf("DecodeLimited() error = %v, want ErrTooManyPixels", err)
	}
}

func TestDecodeLimitedRejectsOversizedBytes(t *testing.T) {
	_, _, err := DecodeLimited(bytes.NewReader(make([]byte, 33)), 32, MaxPixels)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("DecodeLimited() error = %v, want ErrTooLarge", err)
	}
}

func TestDecodeLimitedAcceptsSmallPNG(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	source.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	decoded, format, err := DecodeLimited(bytes.NewReader(encoded.Bytes()), int64(encoded.Len()), MaxPixels)
	if err != nil {
		t.Fatalf("DecodeLimited() error = %v", err)
	}
	if format != "png" || decoded.Bounds().Dx() != 2 || decoded.Bounds().Dy() != 2 {
		t.Fatalf("DecodeLimited() = %s %v", format, decoded.Bounds())
	}
}

func TestValidateConfigRejectsNonPositiveAndOversized(t *testing.T) {
	if err := ValidateConfig(0, 10, MaxPixels); err == nil {
		t.Fatal("zero width must be rejected")
	}
	if err := ValidateConfig(10, 0, MaxPixels); err == nil {
		t.Fatal("zero height must be rejected")
	}
	if err := ValidateConfig(20000, 20000, MaxPixels); !errors.Is(err, ErrTooManyPixels) {
		t.Fatalf("ValidateConfig(20000, 20000) error = %v, want ErrTooManyPixels", err)
	}
	if err := ValidateConfig(1000, 1000, MaxPixels); err != nil {
		t.Fatalf("ValidateConfig(1000, 1000) error = %v", err)
	}
}
