package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func newS3BufferLimitTestSetting(serverURL string) Settings {
	return Settings{
		Provider:        s3Provider,
		Region:          "us-east-1",
		Endpoint:        serverURL,
		Bucket:          "bucket",
		AccessKeyID:     "access-id",
		AccessKeySecret: "secret-value",
		Runtime:         RuntimePolicy{MaxBufferedUploadSize: 16},
	}
}

// 长度未知时超出缓冲上限的内容此前会被 LimitReader 静默截断后上传成功。
func TestPutS3ObjectRejectsUnknownLengthBodyAboveBufferLimit(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	_, err := putS3Object(context.Background(), newS3BufferLimitTestSetting(server.URL), "users/u-1/file.bin", "application/octet-stream", -1, io.NopCloser(strings.NewReader(strings.Repeat("x", 17))))
	if err == nil {
		t.Fatal("putS3Object accepted an unknown-length body above the buffer limit")
	}
	if requests.Load() != 0 {
		t.Fatalf("server received %d request(s), want 0", requests.Load())
	}
}

// 上限内的未知长度内容仍应正常上传，避免拒绝范围扩大。
func TestPutS3ObjectAcceptsUnknownLengthBodyAtBufferLimit(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("ETag", `"etag"`)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	if _, err := putS3Object(context.Background(), newS3BufferLimitTestSetting(server.URL), "users/u-1/file.bin", "application/octet-stream", -1, io.NopCloser(strings.NewReader(strings.Repeat("x", 16)))); err != nil {
		t.Fatalf("putS3Object rejected an unknown-length body at the buffer limit: %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("server received %d request(s), want 1", requests.Load())
	}
}
