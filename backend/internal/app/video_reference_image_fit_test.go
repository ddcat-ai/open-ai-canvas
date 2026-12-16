package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func makeSolidTestPNG(t *testing.T, w, h int, fill color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	// Mark all four extreme corners in pure red so tests can prove zero cropping.
	corner := color.NRGBA{R: 240, G: 20, B: 30, A: 255}
	for dy := 0; dy < min(12, h); dy++ {
		for dx := 0; dx < min(12, w); dx++ {
			img.SetNRGBA(dx, dy, corner)
			img.SetNRGBA(w-1-dx, dy, corner)
			img.SetNRGBA(dx, h-1-dy, corner)
			img.SetNRGBA(w-1-dx, h-1-dy, corner)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestVideoReplicationReferenceImageFitGeometryAllShapes(t *testing.T) {
	cases := []struct {
		name       string
		srcW, srcH int
		expectPadX bool
		expectPadY bool
	}{
		{name: "unicorn_thumbnail_324x311", srcW: 324, srcH: 311},
		{name: "unicorn_three_view_2172x724", srcW: 2172, srcH: 724, expectPadY: true},
		{name: "tall_detail_strip_750x3600", srcW: 750, srcH: 3600, expectPadX: true},
		{name: "tiny_thumbnail_284x197", srcW: 284, srcH: 197},
		{name: "wide_banner_1800x260", srcW: 1800, srcH: 260, expectPadY: true},
		{name: "mega_photo_6000x4000", srcW: 6000, srcH: 4000},
		{name: "borderline_21_9_714x300", srcW: 714, srcH: 300},
		{name: "extreme_strip_4000x100", srcW: 4000, srcH: 100, expectPadY: true},
		{name: "extreme_vertical_100x4000", srcW: 100, srcH: 4000, expectPadX: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cw, ch, dw, dh, ox, oy := videoReferenceFitGeometry(tc.srcW, tc.srcH)
			if !videoReferenceImageFits(cw, ch, "image/jpeg", 200_000) {
				t.Fatalf("geometry output (%dx%d, ratio=%.4f) does not satisfy videoReferenceImageFits", cw, ch, float64(cw)/float64(ch))
			}
			if cw%2 != 0 || ch%2 != 0 {
				t.Fatalf("expected even canvas dimensions, got %dx%d", cw, ch)
			}
			ratio := float64(cw) / float64(ch)
			if ratio < 0.40 || ratio > 2.50 {
				t.Fatalf("aspect ratio %.4f outside Seedance [0.4, 2.5]", ratio)
			}
			if ox < 0 || oy < 0 || ox+dw > cw || oy+dh > ch {
				t.Fatalf("drawn rect (%d,%d)+(%dx%d) overflows canvas %dx%d", ox, oy, dw, dh, cw, ch)
			}
			if tc.expectPadY && oy <= 0 {
				t.Fatalf("expected vertical white padding for wide image, got oy=%d (canvas=%dx%d draw=%dx%d)", oy, cw, ch, dw, dh)
			}
			if tc.expectPadX && ox <= 0 {
				t.Fatalf("expected horizontal white padding for tall image, got ox=%d (canvas=%dx%d draw=%dx%d)", ox, cw, ch, dw, dh)
			}
		})
	}
}

func TestVideoReplicationReferenceImageFitHydrationEndToEnd(t *testing.T) {
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://canvas.example.com")
	s := newResourceTestService(t)
	owner := "unicorn-owner"

	// 1. Exact production failure Case A: 324x311 small PNG
	img1Bytes := makeSolidTestPNG(t, 324, 311, color.NRGBA{R: 40, G: 130, B: 220, A: 255})
	res1, _, err := s.storeResource(owner, "image", "product-1.png", "image/png", int64(len(img1Bytes)), 324, 311, 0, bytes.NewReader(img1Bytes), nil, false)
	if err != nil {
		t.Fatal(err)
	}

	// 2. Exact production failure Case B: 2172x724 three-view horizontal sheet (3.0:1 > 2.5:1) with transparency
	img2Bytes := makeSolidTestPNG(t, 2172, 724, color.NRGBA{R: 50, G: 180, B: 100, A: 180})
	res2, _, err := s.storeResource(owner, "image", "product-2.png", "image/png", int64(len(img2Bytes)), 2172, 724, 0, bytes.NewReader(img2Bytes), nil, false)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Already compliant 1024x1024 JPEG -> must pass through with zero re-encoding and unchanged resource ID
	var compliantBuf bytes.Buffer
	if err := jpeg.Encode(&compliantBuf, image.NewRGBA(image.Rect(0, 0, 1024, 1024)), &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	res3, _, err := s.storeResource(owner, "image", "compliant.jpg", "image/jpeg", int64(compliantBuf.Len()), 1024, 1024, 0, bytes.NewReader(compliantBuf.Bytes()), nil, false)
	if err != nil {
		t.Fatal(err)
	}

	// Test URL delivery mode (used by Seedance 2.0 / newapi-video-generations-v1 / Volcengine Ark)
	urlInput := canvasGenerationInput{
		Mode:   "video",
		Config: providerConfig{mediaTransport: ReferenceMediaTransport{Image: "url"}},
		ReferenceImages: []providerMedia{
			{ID: "ref-1", StorageKey: "resource:" + res1.ID, Role: "reference"},
			{ID: "ref-2", StorageKey: "resource:" + res2.ID, Role: "reference"},
			{ID: "ref-3", StorageKey: "resource:" + res3.ID, Role: "reference"},
		},
	}
	if err := s.hydrateGenerationMedia(owner, &urlInput, providerMediaHydrationPolicy{requireURL: true, preferURL: true}); err != nil {
		t.Fatalf("hydrateGenerationMedia URL mode failed: %v", err)
	}

	// StorageKey must stay tied to original user resource IDs for audit & Ark portrait lookup
	if urlInput.ReferenceImages[0].StorageKey != "resource:"+res1.ID || urlInput.ReferenceImages[1].StorageKey != "resource:"+res2.ID {
		t.Fatalf("StorageKey unexpectedly mutated: %+v", urlInput.ReferenceImages)
	}
	// Compliant image must keep its exact original resource URL without creating a derivative
	if !strings.Contains(urlInput.ReferenceImages[2].URL, "/"+res3.ID+"/") && !strings.Contains(urlInput.ReferenceImages[2].URL, res3.ID) {
		t.Fatalf("compliant image was unnecessarily re-materialized: %s (orig=%s)", urlInput.ReferenceImages[2].URL, res3.ID)
	}
	// Out-of-spec images must point to fitted derivatives with compliant dimensions
	for idx, m := range urlInput.ReferenceImages[:2] {
		if !videoReferenceImageFits(m.Width, m.Height, m.MimeType, m.Bytes) {
			t.Fatalf("ref[%d] hydrated metadata still out of spec: %dx%d mime=%s bytes=%d", idx, m.Width, m.Height, m.MimeType, m.Bytes)
		}
		if strings.Contains(m.URL, "/"+res1.ID+"/") || strings.Contains(m.URL, "/"+res2.ID+"/") {
			t.Fatalf("ref[%d] still points to raw out-of-spec resource URL: %s", idx, m.URL)
		}
	}
	if urlInput.ReferenceImages[0].Width != 800 || urlInput.ReferenceImages[0].Height != 768 {
		t.Fatalf("expected 324x311 -> 800x768, got %dx%d", urlInput.ReferenceImages[0].Width, urlInput.ReferenceImages[0].Height)
	}
	if urlInput.ReferenceImages[1].Width != 2048 || urlInput.ReferenceImages[1].Height != 932 {
		t.Fatalf("expected 2172x724 -> 2048x932, got %dx%d", urlInput.ReferenceImages[1].Width, urlInput.ReferenceImages[1].Height)
	}

	// Cache idempotency check: second call must return the exact same cached Resource ID
	fittedA, err := s.ensureVideoReferenceImageResource(owner, res2)
	if err != nil {
		t.Fatal(err)
	}
	fittedB, err := s.ensureVideoReferenceImageResource(owner, res2)
	if err != nil {
		t.Fatal(err)
	}
	if fittedA.ID == res2.ID || fittedA.ID != fittedB.ID {
		t.Fatalf("expected deterministic cached derivative resource ID, got orig=%s first=%s second=%s", res2.ID, fittedA.ID, fittedB.ID)
	}

	// Test Base64 delivery mode & pixel verification (proving white letterbox bars + uncropped left/right corners)
	b64Input := canvasGenerationInput{
		Mode:   "video",
		Config: providerConfig{mediaTransport: ReferenceMediaTransport{Image: "base64"}},
		ReferenceImages: []providerMedia{
			{ID: "ref-2", StorageKey: "resource:" + res2.ID, Role: "reference"},
		},
	}
	if err := s.hydrateGenerationMedia(owner, &b64Input, providerMediaHydrationPolicy{}); err != nil {
		t.Fatalf("hydrateGenerationMedia Base64 mode failed: %v", err)
	}
	_, b64Payload, ok := strings.Cut(b64Input.ReferenceImages[0].DataURL, ",")
	if !ok {
		t.Fatalf("expected data URL, got %q", b64Input.ReferenceImages[0].DataURL)
	}
	rawJPEG, err := base64.StdEncoding.DecodeString(b64Payload)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(rawJPEG))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 2048 || decoded.Bounds().Dy() != 932 {
		t.Fatalf("decoded dimensions = %v, want 2048x932", decoded.Bounds())
	}
	// Top padding bar at (1024, 10) must be pure white (~255,255,255)
	rTop, gTop, bTop, _ := decoded.At(1024, 10).RGBA()
	if rTop>>8 < 248 || gTop>>8 < 248 || bTop>>8 < 248 {
		t.Fatalf("top letterbox padding not white: rgb=(%d,%d,%d)", rTop>>8, gTop>>8, bTop>>8)
	}
	// Left-top and right-bottom corners of the drawn 3-view strip must still carry the red corner markers (proving zero cropping!)
	_, _, _, _, ox, oy := videoReferenceFitGeometry(2172, 724)
	rCornerL, gCornerL, _, _ := decoded.At(ox+3, oy+3).RGBA()
	if rCornerL>>8 < 180 || gCornerL>>8 > 90 {
		t.Fatalf("top-left corner of 3-view content was cropped or shifted: rgb=(%d,%d)", rCornerL>>8, gCornerL>>8)
	}
	_, _, dw, dh, _, _ := videoReferenceFitGeometry(2172, 724)
	rCornerR, gCornerR, _, _ := decoded.At(ox+dw-4, oy+dh-4).RGBA()
	if rCornerR>>8 < 180 || gCornerR>>8 > 90 {
		t.Fatalf("bottom-right corner of 3-view content was cropped or shifted: rgb=(%d,%d)", rCornerR>>8, gCornerR>>8)
	}
}
