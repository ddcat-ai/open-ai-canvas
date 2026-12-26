package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	qiniuStorage "github.com/qiniu/go-sdk/v7/storage"
)

func TestIsObjectNotFound(t *testing.T) {
	cases := []struct {
		provider string
		status   int
		want     bool
	}{
		{aliyunOSSProvider, http.StatusNotFound, true},
		{tencentCOSProvider, http.StatusNotFound, true},
		{qiniuKodoProvider, http.StatusNotFound, true},
		{qiniuKodoProvider, 612, true},
		{aliyunOSSProvider, 612, false},
		{qiniuKodoProvider, http.StatusInternalServerError, false},
	}
	for _, item := range cases {
		if got := isObjectNotFound(item.provider, item.status); got != item.want {
			t.Errorf("isObjectNotFound(%q, %d) = %v, want %v", item.provider, item.status, got, item.want)
		}
	}
}

func TestDeleteOSSObjectContextTreatsQiniu612AsDeleted(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	previousHost := qiniuStorage.ZoneHuadong.RsHost
	t.Cleanup(func() { qiniuStorage.ZoneHuadong.RsHost = previousHost })

	var gotMethod, gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		w.WriteHeader(612)
	}))
	defer server.Close()
	qiniuStorage.ZoneHuadong.RsHost = server.URL

	setting := Settings{Provider: qiniuKodoProvider, Region: "z0", Bucket: "bucket", AccessKeyID: "access-id", AccessKeySecret: "secret-value"}
	if err := DeleteOSSObjectContext(context.Background(), setting, "prefix/object.txt"); err != nil {
		t.Fatalf("DeleteOSSObjectContext() error = %v, want nil for qiniu 612", err)
	}
	if gotMethod != http.MethodPost || !strings.HasPrefix(gotPath, "/delete/") {
		t.Fatalf("request = %s %s, want POST /delete/<entry>", gotMethod, gotPath)
	}
	if gotAuth == "" {
		t.Fatal("qiniu delete request is missing Authorization")
	}
}

func TestDeleteOSSObjectContextDoesNotTreatAliyun612AsDeleted(t *testing.T) {
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		w.WriteHeader(612)
	}))
	defer server.Close()

	setting := Settings{Provider: aliyunOSSProvider, Endpoint: server.URL, Bucket: "bucket", AccessKeyID: "access-id", AccessKeySecret: "secret-value"}
	err := DeleteOSSObjectContext(context.Background(), setting, "prefix/object.txt")
	if err == nil || !strings.Contains(err.Error(), "612") {
		t.Fatalf("DeleteOSSObjectContext() error = %v, want HTTP 612 failure for aliyun", err)
	}
}
