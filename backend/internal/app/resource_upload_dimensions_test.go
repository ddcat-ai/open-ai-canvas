package app

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/iotest"

	"yingce/backend/internal/model"
)

const (
	previewImageWidth  = 512
	previewImageHeight = 512
	actualImageWidth   = 800
	actualImageHeight  = 600
)

func assertOriginalDimensions(t *testing.T, resource *model.Resource, width, height int) {
	t.Helper()
	if resource.Width != width || resource.Height != height {
		t.Fatalf("original dimensions = %dx%d, want %dx%d", resource.Width, resource.Height, width, height)
	}
}

func assertStoredResourceBytes(t *testing.T, s *Service, resource *model.Resource, want []byte) {
	t.Helper()
	_, body, err := s.OpenResource(resource.UserID, resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	got, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("stored bytes changed: got %d bytes, want %d", len(got), len(want))
	}
}

func TestUploadResourceUsesDecodedOriginalDimensions(t *testing.T) {
	s := newResourceTestService(t)
	png := testPNG(t, actualImageWidth, actualImageHeight)
	resource, err := s.UploadResource("user", contentUploadHeader(t, png), "image", previewImageWidth, previewImageHeight, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalDimensions(t, resource, actualImageWidth, actualImageHeight)
	assertStoredResourceBytes(t, s, resource, png)
}

func TestUploadResourceFileUsesDecodedOriginalDimensions(t *testing.T) {
	s := newResourceTestService(t)
	png := testPNG(t, actualImageWidth, actualImageHeight)
	resource, err := s.UploadResourceFile("user", "picture.png", int64(len(png)), "image", previewImageWidth, previewImageHeight, 0, bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalDimensions(t, resource, actualImageWidth, actualImageHeight)
	assertStoredResourceBytes(t, s, resource, png)
}

func TestImportResourceURLUsesDecodedOriginalDimensions(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	png := testPNG(t, actualImageWidth, actualImageHeight)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	}))
	defer server.Close()

	s := newResourceTestService(t)
	resource, err := s.ImportResourceURL("user", server.URL+"/picture.png", "image", previewImageWidth, previewImageHeight, 0, "identity")
	if err != nil {
		t.Fatal(err)
	}
	assertOriginalDimensions(t, resource, actualImageWidth, actualImageHeight)
	assertStoredResourceBytes(t, s, resource, png)
}

func TestRetryStoredResourceReplacesPreviewDimensions(t *testing.T) {
	s := newResourceTestService(t)
	png := testPNG(t, actualImageWidth, actualImageHeight)
	resource, err := s.UploadResource("user", contentUploadHeader(t, png), "image", previewImageWidth, previewImageHeight, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟历史失败行：首次上传只留下客户端预览尺寸，重试时以本次原图字节为准。
	resource.Status = model.ResourceStatusFailed
	resource.Width, resource.Height = previewImageWidth, previewImageHeight
	if err := s.repo.SaveResource(resource); err != nil {
		t.Fatal(err)
	}
	retried, err := s.retryStoredResource("user", resource, "image", "image/png", int64(len(png)), bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if retried.ID != resource.ID || retried.Status != model.ResourceStatusReady {
		t.Fatalf("retried resource = %+v", retried)
	}
	assertOriginalDimensions(t, retried, actualImageWidth, actualImageHeight)
	assertStoredResourceBytes(t, s, retried, png)
}

func TestUploadResourceKeepsUnknownDimensionsWhenUndecodable(t *testing.T) {
	s := newResourceTestService(t)
	// 只有 PNG 文件头，MIME 仍是 image/png，但格式解码器无法确定原图尺寸。
	truncated := []byte("\x89PNG\r\n\x1a\n")
	resource, err := s.UploadResourceFile("user", "picture.png", int64(len(truncated)), "image", previewImageWidth, previewImageHeight, 0, bytes.NewReader(truncated))
	if err != nil {
		t.Fatal(err)
	}
	if resource.Kind != "image" || resource.MimeType != "image/png" {
		t.Fatalf("undecodable image classified as kind=%s mime=%s", resource.Kind, resource.MimeType)
	}
	assertOriginalDimensions(t, resource, 0, 0)
	assertStoredResourceBytes(t, s, resource, truncated)
}

func TestUploadResourceFileKeepsVideoDimensions(t *testing.T) {
	s := newResourceTestService(t)
	video := []byte("\x00\x00\x00\x18ftyp0000")
	resource, err := s.UploadResourceFile("user", "clip.mp4", int64(len(video)), "video", 1920, 1080, 0, bytes.NewReader(video))
	if err != nil {
		t.Fatal(err)
	}
	if resource.Kind != "video" {
		t.Fatalf("video classified as kind=%s", resource.Kind)
	}
	assertOriginalDimensions(t, resource, 1920, 1080)
}

func TestProbeImageDimensionsReadsBoundedPrefixAndReplaysWholeStream(t *testing.T) {
	total := resourceImageProbeBytes * 2
	source := bytes.NewReader(make([]byte, total))
	width, height, replay, err := probeImageDimensions(source)
	if err != nil {
		t.Fatal(err)
	}
	if width != 0 || height != 0 {
		t.Fatalf("non-image bytes decoded as %dx%d", width, height)
	}
	if source.Len() != total-resourceImageProbeBytes {
		t.Fatalf("probe consumed %d bytes, want %d", total-source.Len(), resourceImageProbeBytes)
	}
	data, err := io.ReadAll(replay)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != total {
		t.Fatalf("replay length = %d, want %d", len(data), total)
	}
}

func TestProbeImageDimensionsPreservesReaderFailure(t *testing.T) {
	want := errors.New("upload stream interrupted")
	_, _, _, err := probeImageDimensions(io.MultiReader(bytes.NewReader([]byte("prefix")), iotest.ErrReader(want)))
	if !errors.Is(err, want) {
		t.Fatalf("probe error = %v, want %v", err, want)
	}
}
