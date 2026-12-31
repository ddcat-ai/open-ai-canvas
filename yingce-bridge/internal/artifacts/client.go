package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"context"

	"yingce/bridge/internal/protocol"
)

func safeFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	if base == "" || base == "." || base == ".." {
		return "artifact.bin"
	}
	return base
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// DownloadToCache fetches a signed artifact URL into <homeDir>/artifact-cache/<id>/<filename>.
// Reuses the cached file immediately when SHA-256 already matches (avoids re-downloading large videos).
func DownloadToCache(ctx context.Context, homeDir string, ref protocol.ArtifactRef) (string, error) {
	if strings.TrimSpace(ref.DownloadURL) == "" {
		return "", errors.New("产物缺少下载链接")
	}
	safeName := safeFilename(ref.Filename)
	cacheDir := filepath.Join(homeDir, "artifact-cache", safeFilename(ref.ArtifactID))
	dest := filepath.Join(cacheDir, safeName)
	if ref.SHA256 != "" {
		if sum, _, err := fileSHA256(dest); err == nil && strings.EqualFold(sum, ref.SHA256) {
			return dest, nil
		}
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("下载跨设备产物失败: HTTP %d", resp.StatusCode)
	}
	tmp := dest + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, protocol.MaxArtifactBytes+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return "", copyErr
		}
		return "", closeErr
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if ref.SHA256 != "" && !strings.EqualFold(sum, ref.SHA256) {
		_ = os.Remove(tmp)
		return "", errors.New("产物 SHA-256 校验不一致")
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dest, nil
}

// UploadFile streams a local output file to a short-lived server upload slot with SHA-256 verification.
func UploadFile(ctx context.Context, target protocol.ArtifactRef, localPath, contentType string) (protocol.ArtifactRef, error) {
	if strings.TrimSpace(target.UploadURL) == "" {
		return protocol.ArtifactRef{}, errors.New("缺少产物上传地址")
	}
	sum, size, err := fileSHA256(localPath)
	if err != nil {
		return protocol.ArtifactRef{}, err
	}
	f, err := os.Open(localPath)
	if err != nil {
		return protocol.ArtifactRef{}, err
	}
	defer f.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.UploadURL, f)
	if err != nil {
		return protocol.ArtifactRef{}, err
	}
	req.ContentLength = size
	req.Header.Set("X-Artifact-SHA256", sum)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	} else {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return protocol.ArtifactRef{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return protocol.ArtifactRef{}, fmt.Errorf("上传产物失败: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			ID        string `json:"id"`
			Filename  string `json:"filename"`
			MimeType  string `json:"mimeType"`
			SizeBytes int64  `json:"sizeBytes"`
			SHA256    string `json:"sha256"`
		} `json:"data"`
		Msg string `json:"msg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return protocol.ArtifactRef{}, err
	}
	if env.Code != 0 {
		return protocol.ArtifactRef{}, errors.New(env.Msg)
	}
	return protocol.ArtifactRef{
		ArtifactID: env.Data.ID,
		Filename:   env.Data.Filename,
		MimeType:   env.Data.MimeType,
		SizeBytes:  env.Data.SizeBytes,
		SHA256:     env.Data.SHA256,
	}, nil
}
