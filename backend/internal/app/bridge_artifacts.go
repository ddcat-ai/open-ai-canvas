package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type BridgeArtifactView struct {
	model.BridgeArtifact
	DownloadURL string `json:"downloadUrl,omitempty"`
}

func (s *Service) bridgeArtifactsRoot() string {
	return filepath.Join(s.dataDir, "bridge-artifacts")
}

func (s *Service) bridgeArtifactKey() ([]byte, error) {
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(s.dataDir, ".bridge-artifact-key")
	if raw, err := os.ReadFile(keyPath); err == nil && len(raw) >= 32 {
		return raw[:32], nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, buf, 0o600); err != nil {
		return nil, err
	}
	return buf, nil
}

func (s *Service) signBridgeDownloadToken(artifactID, targetDeviceID string, expUnix int64) (string, error) {
	key, err := s.bridgeArtifactKey()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = fmt.Fprintf(mac, "yingce-bridge-dl/v1\x00%s\x00%s\x00%d", artifactID, targetDeviceID, expUnix)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (s *Service) verifyBridgeDownloadToken(artifactID, targetDeviceID, sigHex string, expUnix int64) error {
	if expUnix <= time.Now().UTC().Unix() {
		return kernel.Forbidden("产物下载链接已过期")
	}
	expected, err := s.signBridgeDownloadToken(artifactID, targetDeviceID, expUnix)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected), []byte(strings.TrimSpace(sigHex))) {
		return kernel.Forbidden("产物下载签名无效")
	}
	return nil
}

func sanitizeArtifactFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	if base == "" || base == "." || base == ".." {
		return "artifact.bin"
	}
	var b strings.Builder
	for _, r := range base {
		if r == '/' || r == '\\' || r == 0 || r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "artifact.bin"
	}
	if len([]rune(out)) > 160 {
		ext := filepath.Ext(out)
		out = string([]rune(out)[:140]) + ext
	}
	return out
}

func (s *Service) resolveBridgeArtifactPath(storageKey string) (string, error) {
	root := filepath.Clean(s.bridgeArtifactsRoot())
	full := filepath.Clean(filepath.Join(root, storageKey))
	if !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", errors.New("invalid artifact storage path")
	}
	return full, nil
}

// CreateBridgeArtifactUploadIntent reserves a short-lived upload slot for a paired device to push outputs.
func (s *Service) CreateBridgeArtifactUploadIntent(userID, sourceDeviceID, jobID, filename, mimeType, publicOrigin string) (*model.BridgeArtifact, bridge.ArtifactRef, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, bridge.ArtifactRef{}, err
	}
	safeName := sanitizeArtifactFilename(filename)
	id := "braf_" + newID()
	rawToken, err := bridge.GenerateOpaqueToken("bup_", 24)
	if err != nil {
		return nil, bridge.ArtifactRef{}, err
	}
	now := time.Now().UTC()
	exp := now.Add(bridge.ArtifactTokenTTL)
	storageKey := filepath.Join(userID, id)
	row := &model.BridgeArtifact{
		ID:             id,
		UserID:         userID,
		SourceDeviceID: strings.TrimSpace(sourceDeviceID),
		JobID:          strings.TrimSpace(jobID),
		Filename:       safeName,
		MimeType:       strings.TrimSpace(mimeType),
		StorageKey:     storageKey,
		Status:         "pending_upload",
		UploadHash:     bridge.HashToken(rawToken),
		UploadExpires:  &exp,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.CreateBridgeArtifact(row); err != nil {
		return nil, bridge.ArtifactRef{}, err
	}
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	uploadURL := fmt.Sprintf("%s/api/bridge/v1/artifacts/%s/upload?token=%s", origin, url.PathEscape(id), url.QueryEscape(rawToken))
	ref := bridge.ArtifactRef{
		ArtifactID: id,
		Filename:   safeName,
		MimeType:   row.MimeType,
		UploadURL:  uploadURL,
	}
	return row, ref, nil
}

// UploadBridgeArtifactByToken streams artifact bytes into isolated local staging with SHA-256 verification.
func (s *Service) UploadBridgeArtifactByToken(artifactID, rawToken string, body io.Reader, expectedSHA256, contentType string) (*model.BridgeArtifact, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	row, err := s.repo.BridgeArtifactByID(strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("产物槽位不存在")
	}
	if err != nil {
		return nil, err
	}
	if row.Status == "deleted" {
		return nil, kernel.NotFound("产物已删除")
	}
	if row.UploadExpires == nil || time.Now().UTC().After(*row.UploadExpires) {
		return nil, kernel.Forbidden("上传令牌已过期")
	}
	if row.UploadHash == "" || bridge.HashToken(strings.TrimSpace(rawToken)) != row.UploadHash {
		return nil, kernel.Forbidden("上传令牌无效")
	}
	fullPath, err := s.resolveBridgeArtifactPath(row.StorageKey)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o700); err != nil {
		return nil, err
	}
	tmpPath := fullPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	hasher := sha256.New()
	limited := io.LimitReader(body, bridge.MaxArtifactBytes+1)
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), limited)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return nil, copyErr
		}
		return nil, closeErr
	}
	if written > bridge.MaxArtifactBytes {
		_ = os.Remove(tmpPath)
		return nil, kernel.BadAuthRequest("产物文件超过 256MB 上限")
	}
	sum := hex.EncodeToString(hasher.Sum(nil))
	if exp := strings.ToLower(strings.TrimSpace(expectedSHA256)); exp != "" && exp != sum {
		_ = os.Remove(tmpPath)
		return nil, kernel.BadAuthRequest("产物 SHA-256 校验失败")
	}
	if err := os.Rename(tmpPath, fullPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	mt := strings.TrimSpace(contentType)
	if mt == "" {
		mt = row.MimeType
	}
	if mt == "" {
		mt = mime.TypeByExtension(filepath.Ext(row.Filename))
	}
	if mt == "" {
		mt = "application/octet-stream"
	}
	now := time.Now().UTC()
	if err := s.repo.UpdateBridgeArtifactFields(row.ID, map[string]any{
		"status":       "ready",
		"size_bytes":   written,
		"sha256":       sum,
		"mime_type":    mt,
		"upload_hash":  "",
		"completed_at": now,
		"updated_at":   now,
	}); err != nil {
		return nil, err
	}
	return s.repo.BridgeArtifactByID(row.ID)
}

func (s *Service) BuildBridgeArtifactDownloadRef(userID, artifactID, targetDeviceID, publicOrigin string) (bridge.ArtifactRef, error) {
	row, err := s.repo.BridgeArtifactForUser(userID, strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridge.ArtifactRef{}, kernel.NotFound("跨设备产物不存在")
	}
	if err != nil {
		return bridge.ArtifactRef{}, err
	}
	if row.Status != "ready" {
		return bridge.ArtifactRef{}, kernel.NewAppError(409, "产物尚未上传完成")
	}
	exp := time.Now().UTC().Add(bridge.ArtifactTokenTTL).Unix()
	sig, err := s.signBridgeDownloadToken(row.ID, targetDeviceID, exp)
	if err != nil {
		return bridge.ArtifactRef{}, err
	}
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	dlURL := fmt.Sprintf("%s/api/bridge/v1/artifacts/%s/download?device=%s&exp=%d&sig=%s",
		origin, url.PathEscape(row.ID), url.QueryEscape(targetDeviceID), exp, url.QueryEscape(sig))
	return bridge.ArtifactRef{
		ArtifactID:  row.ID,
		Filename:    row.Filename,
		MimeType:    row.MimeType,
		SizeBytes:   row.SizeBytes,
		SHA256:      row.SHA256,
		DownloadURL: dlURL,
		ResourceID:  row.ResourceID,
	}, nil
}

func (s *Service) OpenBridgeArtifactBySignedDownload(artifactID, targetDeviceID, expRaw, sig string) (*model.BridgeArtifact, *os.File, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, nil, err
	}
	expUnix, err := strconv.ParseInt(strings.TrimSpace(expRaw), 10, 64)
	if err != nil {
		return nil, nil, kernel.Forbidden("下载链接参数无效")
	}
	if err := s.verifyBridgeDownloadToken(strings.TrimSpace(artifactID), strings.TrimSpace(targetDeviceID), sig, expUnix); err != nil {
		return nil, nil, err
	}
	row, err := s.repo.BridgeArtifactByID(strings.TrimSpace(artifactID))
	if err != nil || row.Status != "ready" {
		return nil, nil, kernel.NotFound("产物不存在或未就绪")
	}
	fullPath, err := s.resolveBridgeArtifactPath(row.StorageKey)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return nil, nil, err
	}
	return row, f, nil
}

func (s *Service) OpenBridgeArtifactForUser(userID, artifactID string) (*model.BridgeArtifact, *os.File, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, nil, err
	}
	row, err := s.repo.BridgeArtifactForUser(userID, strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, kernel.NotFound("产物不存在")
	}
	if err != nil {
		return nil, nil, err
	}
	if row.Status != "ready" {
		return nil, nil, kernel.NewAppError(409, "产物尚未上传完成")
	}
	fullPath, err := s.resolveBridgeArtifactPath(row.StorageKey)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return nil, nil, err
	}
	return row, f, nil
}

func (s *Service) ListBridgeArtifacts(userID string, limit int) ([]BridgeArtifactView, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	rows, err := s.repo.BridgeArtifactsForUser(userID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]BridgeArtifactView, 0, len(rows))
	for _, r := range rows {
		view := BridgeArtifactView{BridgeArtifact: r}
		if r.Status == "ready" {
			view.DownloadURL = "/api/bridge/artifacts/" + url.PathEscape(r.ID) + "/download"
		}
		out = append(out, view)
	}
	return out, nil
}

func (s *Service) DeleteBridgeArtifact(userID, artifactID string) error {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return err
	}
	row, err := s.repo.BridgeArtifactForUser(userID, strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kernel.NotFound("产物不存在")
	}
	if err != nil {
		return err
	}
	fullPath, err := s.resolveBridgeArtifactPath(row.StorageKey)
	if err != nil {
		return err
	}
	if rmErr := os.Remove(fullPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		return rmErr
	}
	return s.repo.UpdateBridgeArtifactFields(row.ID, map[string]any{
		"status":     "deleted",
		"updated_at": time.Now().UTC(),
	})
}
