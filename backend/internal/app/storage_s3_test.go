package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestDatabaseBackupStorageFreezesCredentialsAndRestrictsKeys(t *testing.T) {
	svc, _, _ := newDatabaseBackupTestService(t)
	ctx := context.Background()
	first := ossSettingValue{Enabled: true, Provider: s3Provider, Endpoint: "https://s3.example.com", Region: "us-east-1", Bucket: "original", PathPrefix: "prefix", AccessKeyID: "id", AccessKeySecret: "first-secret", CDNBaseURL: "https://cdn.example.com"}
	a, err := svc.freezeDatabaseBackupLocation(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	second := first
	second.Bucket, second.AccessKeySecret = "replacement", "second-secret"
	b, err := svc.freezeDatabaseBackupLocation(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a.Scope != "backup" || strings.Contains(a.ValueJSON, "first-secret") {
		t.Fatal("backup target was mutable or exposed credentials")
	}
	old, err := svc.databaseBackupLocation(ctx, a.ID)
	if err != nil || old.Bucket != "original" || old.AccessKeySecret != "first-secret" || old.CDNBaseURL != "" {
		t.Fatalf("snapshot lost: %v", err)
	}
	if validDatabaseBackupObject(old, "prefix/assets/user-image.png") || validDatabaseBackupObject(old, "prefix/.yingce-database-backups/../file.zip.age") || !validDatabaseBackupObject(old, "prefix/.yingce-database-backups/test-id.zip.age") {
		t.Fatal("backup namespace guard failed")
	}
	a.Scope = "platform"
	if err := svc.repo.SaveStorageLocation(a); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.databaseBackupLocation(ctx, a.ID); err == nil {
		t.Fatal("ordinary resource storage accepted as backup snapshot")
	}
}

func TestDatabaseBackupManualJobUsesPlatformDestinationAtQueueTime(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, _, admin := newDatabaseBackupTestService(t)
	initializeBackupTestKey(t, svc, admin)
	var uploadedSize atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/original/prefix/.yingce-database-backups/") {
			t.Errorf("unexpected destination: %s", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodPut:
			size, err := io.Copy(io.Discard, r.Body)
			if err != nil {
				t.Error(err)
			}
			uploadedSize.Store(size)
		case http.MethodGet:
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", uploadedSize.Load()))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte{0})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	value := ossSettingValue{Enabled: true, Provider: s3Provider, Endpoint: server.URL, Region: "us-east-1", Bucket: "original", PathPrefix: "prefix", AccessKeyID: "id", AccessKeySecret: "secret"}
	saveSetting := func(key string, value any) {
		t.Helper()
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: key, ValueJSON: string(encoded)}); err != nil {
			t.Fatal(err)
		}
	}
	saveSetting(ossSettingKey, value)
	settings := defaultDatabaseBackupSettings()
	settings.Anchor = time.Now().UTC()
	settings.Storage.Mode = "platform"
	saveSetting(databaseBackupSettingKey, settings)
	job, err := svc.StartDatabaseBackup(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	value.Bucket = "replacement"
	saveSetting(ossSettingKey, value)
	if err := svc.runDatabaseBackupTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	finished, err := svc.repo.DatabaseBackup(job.ID)
	if err != nil || finished.Status != "succeeded" || !finished.RemoteAvailable || finished.StorageLocationID != job.StorageLocationID || uploadedSize.Load() == 0 {
		t.Fatalf("backup did not use the queued destination: %+v, %v", finished, err)
	}
}

func TestDatabaseBackupUploadAndDownloadUseFrozenOrigin(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, _, _ := newDatabaseBackupTestService(t)
	payload := []byte("encrypted-backup-fixture")
	wrongSize := false
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bucket/prefix/.yingce-database-backups/test-id.zip.age" {
			t.Errorf("unexpected target %s", r.URL.Path)
		}
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			if !bytes.Equal(data, payload) {
				t.Error("upload changed payload")
			}
			w.Header().Set("ETag", `"fixture"`)
		case http.MethodGet:
			if r.Header.Get("Range") != "" {
				size := len(payload)
				if wrongSize {
					size++
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", size))
				w.WriteHeader(206)
				_, _ = w.Write(payload[:1])
			} else {
				_, _ = w.Write(payload)
			}
		case http.MethodDelete:
			deleted = true
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	location, err := svc.freezeDatabaseBackupLocation(context.Background(), ossSettingValue{Enabled: true, Provider: s3Provider, Endpoint: server.URL, Region: "us-east-1", Bucket: "bucket", PathPrefix: "prefix", AccessKeyID: "id", AccessKeySecret: "secret", CDNBaseURL: "https://unused.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "test-id.zip.age")
	if err := os.WriteFile(filename, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	key := "prefix/.yingce-database-backups/test-id.zip.age"
	if err := svc.uploadDatabaseBackup(context.Background(), location.ID, key, filename, 100); err != nil {
		t.Fatal(err)
	}
	reader, size, err := svc.downloadDatabaseBackupObject(context.Background(), location.ID, key)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	reader.Close()
	if err != nil || size != int64(len(payload)) || !bytes.Equal(data, payload) {
		t.Fatal("download mismatch")
	}
	wrongSize = true
	if err := svc.uploadDatabaseBackup(context.Background(), location.ID, key, filename, 100); err == nil {
		t.Fatal("wrong remote size accepted")
	}
	if err := svc.deleteDatabaseBackupObject(context.Background(), location.ID, "prefix/assets/other"); err == nil || deleted {
		t.Fatal("unmanaged object deletion attempted")
	}
	if err := svc.deleteDatabaseBackupObject(context.Background(), location.ID, key); err != nil || !deleted {
		t.Fatalf("managed delete failed: %v", err)
	}
	_, err = svc.prepareDatabaseBackupStorage(context.Background(), &model.User{Role: model.UserRoleUser}, BackupStorageRequest{Mode: "local"}, BackupStorageConfig{})
	if err == nil {
		t.Fatal("non-admin changed backup storage")
	}
}

func TestDatabaseBackupRateReaderPreservesSeekAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader := &backupRateReader{source: bytes.NewReader([]byte("abcdef")), ctx: ctx, bytesPerSecond: 1024}
	var seeker io.ReadSeeker = reader
	if _, err := seeker.Seek(2, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2)
	if n, err := seeker.Read(buf); err != nil || n != 2 || string(buf) != "cd" {
		t.Fatal("seekable stream failed")
	}
	cancel()
	if _, err := reader.Read(buf); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel ignored: %v", err)
	}
}

func TestS3ObjectOperationsUsePathStyleSessionTokenAndNoManagedHeaders(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.URL.Path != "/bucket/prefix/object.txt" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("X-Amz-Security-Token") != "session-token" {
			t.Errorf("X-Amz-Security-Token = %q", r.Header.Get("X-Amz-Security-Token"))
		}
		if r.Header.Get("X-Amz-Acl") != "" || r.Header.Get("X-Amz-Server-Side-Encryption") != "" {
			t.Errorf("unexpected ACL/SSE headers: %#v", r.Header)
		}
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			if string(data) != "payload" {
				t.Errorf("body = %q", data)
			}
			w.Header().Set("ETag", `"etag-value"`)
		case http.MethodGet:
			if r.Header.Get("Range") != "bytes=0-3" {
				t.Errorf("Range = %q", r.Header.Get("Range"))
			}
			w.Header().Set("Content-Range", "bytes 0-3/7")
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "payl")
		case http.MethodDelete:
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>missing</Message></Error>`)
		}
	}))
	defer server.Close()

	setting := ossSettingValue{Provider: s3Provider, Region: "us-east-1", Endpoint: server.URL, Bucket: "bucket", AccessKeyID: "access-id", AccessKeySecret: "secret-value", SessionToken: "session-token"}
	etag, err := putS3Object(setting, "prefix/object.txt", "text/plain", 7, bytes.NewReader([]byte("payload")))
	if err != nil || etag != "etag-value" {
		t.Fatalf("putS3Object() = %q, %v", etag, err)
	}
	stream, err := getS3ObjectRange(setting, "prefix/object.txt", "bytes=0-3")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if stream.StatusCode != http.StatusPartialContent || stream.ContentRange != "bytes 0-3/7" || string(data) != "payl" {
		t.Fatalf("stream = %#v, body = %q", stream, data)
	}
	if err := deleteS3Object(setting, "prefix/object.txt"); err != nil {
		t.Fatalf("deleteS3Object(404) error = %v", err)
	}
	if strings.Join(methods, ",") != "PUT,GET,DELETE" {
		t.Fatalf("methods = %v", methods)
	}
}

func TestSignedS3ObjectURLUsesSDKPresignAndSessionToken(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	value, err := signedS3ObjectURL(ossSettingValue{
		Provider: s3Provider, Region: "us-east-1", Endpoint: server.URL, Bucket: "bucket",
		AccessKeyID: "access-id", AccessKeySecret: "secret-value", SessionToken: "session-token",
	}, "folder/object.png", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/bucket/folder/object.png" || parsed.Query().Get("X-Amz-Security-Token") != "session-token" || parsed.Query().Get("X-Amz-Signature") == "" {
		t.Fatalf("presigned URL = %q", value)
	}
	if strings.Contains(value, "secret-value") {
		t.Fatal("presigned URL leaked secret key")
	}
}

func TestS3EndpointAndDigestsEnforceStorageContract(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "storage.internal")
	if _, err := validateStorageEndpoint("https://example.com/path"); err == nil {
		t.Fatal("validateStorageEndpoint() accepted a path")
	}
	if _, err := validateStorageEndpoint("http://example.com"); err == nil {
		t.Fatal("validateStorageEndpoint() accepted public HTTP")
	}
	base := ossSettingValue{Provider: s3Provider, Region: "us-east-1", Endpoint: "https://s3.example.com", Bucket: "bucket", PathPrefix: "assets", AccessKeyID: "id", AccessKeySecret: "secret"}
	rotated := base
	rotated.AccessKeySecret = "rotated"
	moved := base
	moved.PathPrefix = "other"
	if storageLocationDigest(base) != storageLocationDigest(rotated) {
		t.Fatal("credential rotation changed the location digest")
	}
	if storageTestDigest(base) == storageTestDigest(rotated) {
		t.Fatal("credential rotation did not invalidate the tested digest")
	}
	if storageLocationDigest(base) == storageLocationDigest(moved) {
		t.Fatal("location change did not create a different digest")
	}
}

func TestOSSSettingKeepsS3SecretsWhenLocationChanges(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	current := ossSettingValue{
		Provider:        s3Provider,
		Region:          "us-east-1",
		Endpoint:        "https://127.0.0.1",
		Bucket:          "old-bucket",
		AccessKeyID:     "access-id",
		AccessKeySecret: "secret-value",
		SessionToken:    "session-token",
		PathPrefix:      defaultOSSPathPrefix,
	}
	next, err := ossSettingFromRequest(OSSSettingRequest{
		Enabled:     true,
		Provider:    s3Provider,
		S3Preset:    "custom",
		Region:      "us-east-1",
		Endpoint:    "https://127.0.0.1",
		Bucket:      "new-bucket",
		AccessKeyID: "access-id",
		PathPrefix:  "changed-prefix",
	}, current)
	if err != nil {
		t.Fatal(err)
	}
	if next.AccessKeySecret != current.AccessKeySecret || next.SessionToken != current.SessionToken {
		t.Fatalf("secrets were not retained: %#v", next)
	}
}

func TestDefaultOSSPathPrefix(t *testing.T) {
	value := normalizeOSSSetting(ossSettingValue{})
	if value.PathPrefix != defaultOSSPathPrefix || defaultOSSSetting().PathPrefix != defaultOSSPathPrefix {
		t.Fatalf("default path prefix = %q, default setting = %q", value.PathPrefix, defaultOSSSetting().PathPrefix)
	}
}

func TestResourceObjectKeyPreservesOrInfersExtension(t *testing.T) {
	setting := ossSettingValue{PathPrefix: "assets"}
	now := time.Date(2026, time.August, 27, 20, 31, 0, 0, time.UTC)

	for _, test := range []struct {
		name     string
		fileName string
		mimeType string
		kind     string
		ext      string
	}{
		{name: "original filename", fileName: "photo.JPEG", mimeType: "image/jpeg", kind: "image", ext: ".jpeg"},
		{name: "mime type", mimeType: "image/png", kind: "image", ext: ".png"},
		{name: "kind fallback", kind: "video", ext: ".mp4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			objectKey := ossObjectKey(setting, "user-1", test.kind, test.fileName, test.mimeType, now)
			if !strings.HasSuffix(objectKey, test.ext) {
				t.Fatalf("object key = %q, want suffix %q", objectKey, test.ext)
			}
		})
	}
}
