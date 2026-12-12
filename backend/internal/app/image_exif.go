package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"io"
)

// exifOrientation reads the EXIF Orientation tag (0x0112) from a JPEG byte slice.
// Returns 1 when no orientation tag is present or the input is not a JPEG.
func exifOrientation(data []byte) int {
	if len(data) < 12 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	offset := 2
	for offset+4 <= len(data) {
		if data[offset] != 0xFF {
			return 1
		}
		for offset < len(data) && data[offset] == 0xFF {
			offset++
		}
		if offset >= len(data) {
			return 1
		}
		marker := data[offset]
		offset++
		// SOS (0xDA) or EOI (0xD9) ends the header segments.
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		// Standalone markers without length field (RST0..RST7, TEM).
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if offset+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[offset : offset+2]))
		if segLen < 2 || offset+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen >= 16 {
			payload := data[offset+2 : offset+segLen]
			if bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
				if orientation := parseTIFFOrientation(payload[6:]); orientation >= 1 && orientation <= 8 {
					return orientation
				}
			}
		}
		offset += segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch {
	case tiff[0] == 'I' && tiff[1] == 'I':
		bo = binary.LittleEndian
	case tiff[0] == 'M' && tiff[1] == 'M':
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	ifdOffset := int(bo.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}
	entryCount := int(bo.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entryOffset := ifdOffset + 2
	for i := 0; i < entryCount; i++ {
		if entryOffset+12 > len(tiff) {
			return 1
		}
		tag := bo.Uint16(tiff[entryOffset : entryOffset+2])
		if tag == 0x0112 {
			typ := bo.Uint16(tiff[entryOffset+2 : entryOffset+4])
			count := bo.Uint32(tiff[entryOffset+4 : entryOffset+8])
			if typ == 3 && count >= 1 {
				return int(bo.Uint16(tiff[entryOffset+8 : entryOffset+10]))
			}
			return 1
		}
		entryOffset += 12
	}
	return 1
}

func applyExifOrientation(src image.Image, orientation int) image.Image {
	if src == nil || orientation <= 1 || orientation > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src
	}
	dstW, dstH := w, h
	if orientation >= 5 && orientation <= 8 {
		dstW, dstH = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			var dx, dy int
			switch orientation {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, c)
		}
	}
	return dst
}

func decodeImageConfigWithEXIF(data []byte) (image.Config, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return cfg, format, err
	}
	if orientation := exifOrientation(data); orientation >= 5 && orientation <= 8 {
		cfg.Width, cfg.Height = cfg.Height, cfg.Width
	}
	return cfg, format, nil
}

func decodeImageWithEXIF(data []byte) (image.Image, string, error) {
	src, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, format, err
	}
	if orientation := exifOrientation(data); orientation >= 2 && orientation <= 8 {
		return applyExifOrientation(src, orientation), format, nil
	}
	return src, format, nil
}

// normalizeImageBytesEXIF re-encodes a JPEG with non-trivial EXIF orientation (2..8)
// into upright pixels so vision models, image providers, and external URL consumers
// never see rotated product photos. Non-JPEG or already-upright images are returned untouched.
func normalizeImageBytesEXIF(data []byte, mimeType string) ([]byte, string, int, int, bool) {
	orientation := exifOrientation(data)
	if orientation <= 1 || orientation > 8 {
		return data, mimeType, 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 80_000_000 {
		return data, mimeType, 0, 0, false
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, mimeType, 0, 0, false
	}
	upright := applyExifOrientation(src, orientation)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, upright, &jpeg.Options{Quality: 95}); err != nil {
		return data, mimeType, 0, 0, false
	}
	b := upright.Bounds()
	return out.Bytes(), "image/jpeg", b.Dx(), b.Dy(), true
}

// peekAndNormalizeJPEGUpload inspects an uploaded JPEG stream for EXIF rotation.
// For orientation 1 (normal) or non-JPEG files, it rewinds without reading the whole file.
func peekAndNormalizeJPEGUpload(file io.ReadSeeker, size int64, mimeType string) (io.ReadSeeker, int64, int, int, bool) {
	if file == nil || mimeType != "image/jpeg" || size <= 0 || size > 20<<20 {
		return file, size, 0, 0, false
	}
	// Read up to 128 KiB to inspect APP1 EXIF without buffering large normal files.
	probe := make([]byte, min(size, 128<<10))
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return file, size, 0, 0, false
	}
	n, _ := io.ReadFull(file, probe)
	_, _ = file.Seek(0, io.SeekStart)
	if exifOrientation(probe[:n]) <= 1 {
		return file, size, 0, 0, false
	}
	all, err := io.ReadAll(io.LimitReader(file, (20<<20)+1))
	_, _ = file.Seek(0, io.SeekStart)
	if err != nil || int64(len(all)) > 20<<20 {
		return file, size, 0, 0, false
	}
	normalized, _, w, h, changed := normalizeImageBytesEXIF(all, mimeType)
	if !changed {
		return file, size, 0, 0, false
	}
	return bytes.NewReader(normalized), int64(len(normalized)), w, h, true
}
