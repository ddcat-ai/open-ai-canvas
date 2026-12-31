package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	awss3 "github.com/aws/aws-sdk-go/service/s3"
)

func newProbeTestClient(t *testing.T, endpoint string, httpClient *http.Client) *awss3.S3 {
	t.Helper()
	sess, err := session.NewSession(aws.NewConfig().
		WithRegion("us-east-1").
		WithEndpoint(endpoint).
		WithCredentials(credentials.NewStaticCredentials("test-ak", "test-sk", "")).
		WithHTTPClient(httpClient).
		WithS3ForcePathStyle(true).
		WithDisableSSL(true))
	if err != nil {
		t.Fatal(err)
	}
	return awss3.New(sess)
}

func TestProbeS3ObjectReadsExactKeyAndTrustedChecksum(t *testing.T) {
	digest := sha256.Sum256([]byte("hello"))
	checksum := base64.StdEncoding.EncodeToString(digest[:])
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/probe-bucket/assets/one.bin" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query %q", r.URL.RawQuery)
		}
		if got := r.Header.Get("x-amz-checksum-mode"); got != "ENABLED" {
			t.Errorf("checksum mode = %q", got)
		}
		w.Header().Set("Content-Length", "5")
		w.Header().Set("ETag", `"etag-value"`)
		w.Header().Set("x-amz-checksum-sha256", checksum)
		_, _ = w.Write([]byte("hello"))
	}))
	defer server.Close()

	probe, err := probeS3Object(context.Background(), newProbeTestClient(t, server.URL, server.Client()), "probe-bucket", "assets/one.bin")
	if err != nil {
		t.Fatal(err)
	}
	if !probe.Readable || probe.Size != 5 {
		t.Fatalf("probe = %+v", probe)
	}
	if probe.ETag != "etag-value" {
		t.Fatalf("etag = %q", probe.ETag)
	}
	if probe.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("sha256 = %q", probe.SHA256)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d", requests.Load())
	}
}

func TestProbeS3ObjectSendsOriginalLeadingSlashKey(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/probe-bucket//leading/object.bin" {
			t.Errorf("path = %q, want persisted key with leading slash unchanged", r.URL.Path)
		}
		if got := r.Header.Get("x-amz-checksum-mode"); got != "ENABLED" {
			t.Errorf("checksum mode = %q", got)
		}
		w.Header().Set("Content-Length", "5")
		w.Header().Set("ETag", `"etag-value"`)
		_, _ = w.Write([]byte("hello"))
	}))
	defer server.Close()

	probe, err := ProbeS3Object(context.Background(), Settings{
		Provider: s3Provider, Endpoint: server.URL, Region: "us-east-1", Bucket: "probe-bucket",
		AccessKeyID: "test-ak", AccessKeySecret: "test-sk",
	}, "/leading/object.bin")
	if err != nil {
		t.Fatal(err)
	}
	if !probe.Readable || probe.Size != 5 || probe.ETag != "etag-value" {
		t.Fatalf("probe = %+v", probe)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d", requests.Load())
	}
}

func TestProbeS3ObjectRejectsBlankOrSlashOnlyKeysBeforeRequest(t *testing.T) {
	for _, key := range []string{"", "   ", "\t", "/", "///", " / "} {
		_, err := ProbeS3Object(context.Background(), Settings{
			Provider: s3Provider, Endpoint: "https://127.0.0.1:9", Region: "us-east-1", Bucket: "probe-bucket",
			AccessKeyID: "test-ak", AccessKeySecret: "test-sk",
		}, key)
		var probeErr *S3ObjectProbeError
		if !errors.As(err, &probeErr) || probeErr.Kind != S3ObjectProbeUnavailable {
			t.Fatalf("key %q error = %v", key, err)
		}
		if probeErr.Err != nil {
			t.Fatalf("key %q should fail validation before client creation: %v", key, probeErr.Err)
		}
	}
}

func TestProbeS3ObjectWithoutChecksumDoesNotUseETagOrMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4")
		w.Header().Set("ETag", `"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"`)
		w.Header().Set("x-amz-meta-sha256", "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824")
		_, _ = w.Write([]byte("data"))
	}))
	defer server.Close()

	probe, err := probeS3Object(context.Background(), newProbeTestClient(t, server.URL, server.Client()), "probe-bucket", "assets/two.bin")
	if err != nil {
		t.Fatal(err)
	}
	if probe.SHA256 != "" {
		t.Fatalf("etag/metadata must not become sha256: %q", probe.SHA256)
	}
	if probe.Size != 4 {
		t.Fatalf("size = %d", probe.Size)
	}
}

func TestProbeS3ObjectClassifiesTargetErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   S3ObjectProbeErrorKind
	}{
		{name: "missing", status: http.StatusNotFound, want: S3ObjectProbeNotFound},
		{name: "forbidden", status: http.StatusForbidden, want: S3ObjectProbeForbidden},
		{name: "unauthorized", status: http.StatusUnauthorized, want: S3ObjectProbeForbidden},
		{name: "gateway timeout", status: http.StatusGatewayTimeout, want: S3ObjectProbeTimeout},
		{name: "server error", status: http.StatusInternalServerError, want: S3ObjectProbeUnavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
			}))
			defer server.Close()
			_, err := probeS3Object(context.Background(), newProbeTestClient(t, server.URL, server.Client()), "probe-bucket", "assets/missing.bin")
			var probeErr *S3ObjectProbeError
			if !errors.As(err, &probeErr) {
				t.Fatalf("error = %v", err)
			}
			if probeErr.Kind != test.want {
				t.Fatalf("kind = %q, want %q", probeErr.Kind, test.want)
			}
			if probeErr.StatusCode != test.status {
				t.Fatalf("status = %d", probeErr.StatusCode)
			}
		})
	}
}

func TestProbeS3ObjectClassifiesTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	_, err := probeS3Object(ctx, newProbeTestClient(t, server.URL, server.Client()), "probe-bucket", "assets/slow.bin")
	var probeErr *S3ObjectProbeError
	if !errors.As(err, &probeErr) {
		t.Fatalf("error = %v", err)
	}
	if probeErr.Kind != S3ObjectProbeTimeout {
		t.Fatalf("kind = %q", probeErr.Kind)
	}
}

func TestProbeS3ObjectRejectsInvalidChecksum(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "2")
		w.Header().Set("x-amz-checksum-sha256", "not-base64")
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	probe, err := probeS3Object(context.Background(), newProbeTestClient(t, server.URL, server.Client()), "probe-bucket", "assets/three.bin")
	if err != nil {
		t.Fatal(err)
	}
	if probe.SHA256 != "" {
		t.Fatalf("sha256 = %q", probe.SHA256)
	}
}

func TestProbeS3ObjectKeepsPrivateHostBoundary(t *testing.T) {
	start := time.Now()
	_, err := ProbeS3Object(context.Background(), Settings{
		Provider: s3Provider, Endpoint: "https://127.0.0.1:9", Region: "us-east-1", Bucket: "probe-bucket",
		AccessKeyID: "test-ak", AccessKeySecret: "test-sk",
	}, "assets/one.bin")
	var probeErr *S3ObjectProbeError
	if !errors.As(err, &probeErr) || probeErr.Kind != S3ObjectProbeUnavailable {
		t.Fatalf("error = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("private endpoint probe should fail before network access")
	}
	if probeErr.Err == nil {
		// 错误链保留给内部诊断；响应层不会回传原始错误。
		t.Fatal("expected outbound policy cause")
	}
}
