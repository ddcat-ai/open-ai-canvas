// Package imagelimit 在完整解码图片前校验读取字节数和声明的像素数，
// 防止体积很小但宽高极大的图片在解码时一次性分配数 GB 内存。
package imagelimit

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"io"
)

const (
	// MaxPixels 沿用 app.resourceThumbnailSourcePixels 的 20 Mpx 口径，
	// 用于资源转码、封面等与缩略图同路径的图片。
	MaxPixels = 20 << 20
	// MaxReferencePixels 沿用 poselibrary.maxImagePixels 的 40 Mpx 口径，
	// 用于发给文本模型的参考图压缩。
	MaxReferencePixels = 40 << 20
)

var (
	// ErrTooManyPixels 表示图片声明的宽高乘积超过调用方给定的像素上限。
	ErrTooManyPixels = errors.New("图片像素数超过解码上限")
	// ErrTooLarge 表示读取到的图片字节数超过调用方给定的字节上限。
	ErrTooLarge = errors.New("图片字节数超过读取上限")
)

// ValidateConfig 校验 image.DecodeConfig 声明的宽高；maxPixels <= 0 表示不限制像素数。
func ValidateConfig(width, height int, maxPixels int64) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("图片宽高无效：%dx%d", width, height)
	}
	if maxPixels > 0 && int64(width) > maxPixels/int64(height) {
		return fmt.Errorf("%w：%dx%d 超过 %d 像素", ErrTooManyPixels, width, height, maxPixels)
	}
	return nil
}

// DecodeLimited 读取最多 maxBytes 字节（<=0 不限制），先用 image.DecodeConfig
// 校验声明的像素数不超过 maxPixels（<=0 不限制），通过后才完整解码。
func DecodeLimited(r io.Reader, maxBytes int64, maxPixels int64) (image.Image, string, error) {
	data, err := readLimited(r, maxBytes)
	if err != nil {
		return nil, "", err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if err := ValidateConfig(config.Width, config.Height, maxPixels); err != nil {
		return nil, "", err
	}
	decoded, decodedFormat, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if decodedFormat != format || decoded.Bounds().Dx() != config.Width || decoded.Bounds().Dy() != config.Height {
		return nil, "", errors.New("图片解码后的尺寸与声明不一致")
	}
	return decoded, decodedFormat, nil
}

func readLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return io.ReadAll(r)
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w：超过 %d 字节", ErrTooLarge, maxBytes)
	}
	return data, nil
}
