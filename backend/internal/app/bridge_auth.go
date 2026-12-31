package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/bridge"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

const bridgePairRateLimitPerWindow = 20
const bridgePairRateWindow = 10 * time.Minute

type BridgeDeviceAuthRequest struct {
	DeviceInstanceID string `json:"deviceInstanceId"`
	DeviceName       string `json:"deviceName"`
	Platform         string `json:"platform"`
	Arch             string `json:"arch"`
	ClientVersion    string `json:"clientVersion"`
	PublicKey        string `json:"publicKey"`
	ServerInstance   string `json:"serverInstance"`
}

type BridgeDeviceAuthResponse struct {
	DeviceCode      string `json:"deviceCode"`
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
	KeyThumbprint   string `json:"keyThumbprint"`
}

type BridgePairingPreview struct {
	UserCode       string    `json:"userCode"`
	DeviceName     string    `json:"deviceName"`
	Platform       string    `json:"platform"`
	Arch           string    `json:"arch"`
	ClientVersion  string    `json:"clientVersion"`
	KeyThumbprint  string    `json:"keyThumbprint"`
	ServerInstance string    `json:"serverInstance"`
	Status         string    `json:"status"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

type BridgeTokenExchangeRequest struct {
	DeviceCode string `json:"deviceCode"`
	PublicKey  string `json:"publicKey"`
	Timestamp  int64  `json:"timestamp"`
	Signature  string `json:"signature"`
}

type BridgeTokenRefreshRequest struct {
	DeviceID     string `json:"deviceId"`
	RefreshToken string `json:"refreshToken"`
	Timestamp    int64  `json:"timestamp"`
	Signature    string `json:"signature"`
}

type BridgeTokenResponse struct {
	Status          string `json:"status"`
	DeviceID        string `json:"deviceId,omitempty"`
	DeviceName      string `json:"deviceName,omitempty"`
	AccessToken     string `json:"accessToken,omitempty"`
	RefreshToken    string `json:"refreshToken,omitempty"`
	ExpiresIn       int    `json:"expiresIn,omitempty"`
	UserID          string `json:"userId,omitempty"`
	Username        string `json:"username,omitempty"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
	UserEmail       string `json:"userEmail,omitempty"`
	ServerOrigin    string `json:"serverOrigin,omitempty"`
}

type BridgeWalletBalance struct {
	BalanceMicrocredits int64   `json:"balanceMicrocredits"`
	FrozenMicrocredits  int64   `json:"frozenMicrocredits"`
	BalanceCredits      float64 `json:"balanceCredits"`
	FrozenCredits       float64 `json:"frozenCredits"`
	CreditsEnabled      bool    `json:"creditsEnabled"`
}

type BridgeWhoAmIResponse struct {
	UserID          string               `json:"userId"`
	Username        string               `json:"username,omitempty"`
	UserDisplayName string               `json:"userDisplayName,omitempty"`
	UserEmail       string               `json:"userEmail,omitempty"`
	Role            string               `json:"role,omitempty"`
	DeviceID        string               `json:"deviceId"`
	DeviceName      string               `json:"deviceName,omitempty"`
	GrantRevision   int64                `json:"grantRevision"`
	Wallet          *BridgeWalletBalance `json:"wallet,omitempty"`
	Features        map[string]bool      `json:"features,omitempty"`
}

func (s *Service) GetBridgeDeviceWhoAmI(dev *model.BridgeDevice) (*BridgeWhoAmIResponse, error) {
	if dev == nil {
		return nil, kernel.Unauthorized("设备凭证无效")
	}
	res := &BridgeWhoAmIResponse{
		UserID:        dev.UserID,
		DeviceID:      dev.ID,
		DeviceName:    dev.Name,
		GrantRevision: dev.GrantRevision,
	}
	var user *model.User
	if u, err := s.repo.User(dev.UserID); err == nil && u != nil {
		user = u
		res.Username = u.Username
		res.UserDisplayName = u.DisplayName
		res.UserEmail = u.Email
		res.Role = string(u.Role)
	}
	if wallet, err := s.bridgeWalletForUser(user, dev.UserID); err == nil {
		res.Wallet = wallet
	}
	res.Features = map[string]bool{
		"localBridge": s.RequireFeature(platform.FeatureLocalBridge) == nil,
		"shortDrama":  s.RequireFeature(platform.FeatureShortDrama) == nil,
	}
	return res, nil
}

func (s *Service) GetBridgeWalletBalance(dev *model.BridgeDevice) (*BridgeWalletBalance, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if dev == nil || dev.Status != "active" {
		return nil, kernel.Unauthorized("设备未授权")
	}
	user, err := s.repo.User(dev.UserID)
	if err != nil {
		return nil, err
	}
	return s.bridgeWalletForUser(user, dev.UserID)
}

func (s *Service) bridgeWalletForUser(user *model.User, userID string) (*BridgeWalletBalance, error) {
	if s.RequireFeature(FeatureCredits) != nil {
		return &BridgeWalletBalance{CreditsEnabled: false}, nil
	}
	if user == nil {
		u, err := s.repo.User(userID)
		if err != nil {
			return nil, err
		}
		user = u
	}
	account, err := s.repo.CreditAccount(user.ID)
	if err != nil {
		return nil, err
	}
	return &BridgeWalletBalance{
		BalanceMicrocredits: account.AvailableMicrocredits,
		FrozenMicrocredits:  account.ReservedMicrocredits,
		BalanceCredits:      float64(account.AvailableMicrocredits) / float64(CreditScale),
		FrozenCredits:       float64(account.ReservedMicrocredits) / float64(CreditScale),
		CreditsEnabled:      true,
	}, nil
}

type BridgeReleaseArtifact struct {
	Platform  string `json:"platform"`
	Arch      string `json:"arch"`
	Label     string `json:"label"`
	Format    string `json:"format"`
	Filename  string `json:"filename"`
	URL       string `json:"url"`
	SizeLabel string `json:"sizeLabel,omitempty"`
}

type BridgeReleaseManifest struct {
	Version        string                  `json:"version"`
	BaseURL        string                  `json:"baseUrl"`
	InstallScript  string                  `json:"installScript"`
	WindowsScript  string                  `json:"windowsScript"`
	ChecksumsURL   string                  `json:"checksumsUrl"`
	DownloadReady  bool                    `json:"downloadReady"`
	UnsignedNotice string                  `json:"unsignedNotice,omitempty"`
	Artifacts      []BridgeReleaseArtifact `json:"artifacts"`
}

func (s *Service) requireLocalBridgeEnabled() error {
	return s.RequireFeature(platform.FeatureLocalBridge)
}

func hashRemoteIP(ip string) string {
	sum := sha256.Sum256([]byte("bridge-ip:" + strings.TrimSpace(ip)))
	return hex.EncodeToString(sum[:16])
}

func sanitizeBridgeText(raw string, maxLen int, fallback string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return fallback
	}
	if len([]rune(clean)) > maxLen {
		return string([]rune(clean)[:maxLen])
	}
	return clean
}

func (s *Service) CreateBridgeDeviceAuth(req BridgeDeviceAuthRequest, remoteIP, serverOrigin string) (*BridgeDeviceAuthResponse, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	pub := strings.TrimSpace(req.PublicKey)
	thumb, err := bridge.KeyThumbprint(pub)
	if err != nil {
		return nil, kernel.BadAuthRequest("设备 Ed25519 公钥无效")
	}
	instanceID := sanitizeBridgeText(req.DeviceInstanceID, 80, "")
	if len(instanceID) < 8 {
		return nil, kernel.BadAuthRequest("设备实例标识无效")
	}
	ipHash := hashRemoteIP(remoteIP)
	recent, err := s.repo.CountRecentBridgePairings(ipHash, time.Now().UTC().Add(-bridgePairRateWindow))
	if err != nil {
		return nil, err
	}
	if recent >= bridgePairRateLimitPerWindow {
		return nil, kernel.NewAppError(429, "配对请求过于频繁，请稍后重试")
	}
	deviceCode, err := bridge.GenerateOpaqueToken("ycdc_", 32)
	if err != nil {
		return nil, err
	}
	userCode, err := bridge.GenerateUserCode()
	if err != nil {
		return nil, err
	}
	origin := strings.TrimRight(strings.TrimSpace(req.ServerInstance), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	}
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL")), "/")
	}
	now := time.Now().UTC()
	session := &model.BridgePairingSession{
		ID:               newID(),
		DeviceCodeHash:   bridge.HashToken(deviceCode),
		UserCodeHash:     bridge.HashToken(bridge.NormalizeUserCode(userCode)),
		DeviceInstanceID: instanceID,
		DeviceName:       sanitizeBridgeText(req.DeviceName, 120, "我的电脑"),
		Platform:         sanitizeBridgeText(strings.ToLower(req.Platform), 32, "unknown"),
		Arch:             sanitizeBridgeText(strings.ToLower(req.Arch), 32, "unknown"),
		ClientVersion:    sanitizeBridgeText(req.ClientVersion, 32, "0.1.0"),
		PublicKey:        pub,
		KeyThumbprint:    thumb,
		ServerInstance:   origin,
		RemoteIPHash:     ipHash,
		ExpiresAt:        now.Add(bridge.PairingSessionTTL),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.repo.CreateBridgePairing(session); err != nil {
		return nil, err
	}
	verifyURI := "/bridge/pair?code=" + userCode
	if origin != "" {
		verifyURI = origin + verifyURI
	}
	return &BridgeDeviceAuthResponse{
		DeviceCode:      deviceCode,
		UserCode:        userCode,
		VerificationURI: verifyURI,
		ExpiresIn:       int(bridge.PairingSessionTTL.Seconds()),
		Interval:        3,
		KeyThumbprint:   thumb,
	}, nil
}

func (s *Service) PreviewBridgePairing(userID, rawUserCode string) (*BridgePairingPreview, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录影绘账号")
	}
	code := bridge.NormalizeUserCode(rawUserCode)
	if !bridge.IsValidUserCode(code) {
		return nil, kernel.BadAuthRequest("配对码格式无效，应为 XXXX-XXXX")
	}
	session, err := s.repo.BridgePairingByUserCodeHash(bridge.HashToken(code))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("未找到对应的配对请求，请确认客户端已启动且配对码未过期")
	}
	if err != nil {
		return nil, err
	}
	status := "pending"
	now := time.Now().UTC()
	switch {
	case session.ConsumedAt != nil:
		status = "consumed"
	case session.DeniedAt != nil:
		status = "denied"
	case session.ApprovedAt != nil:
		status = "approved"
	case !now.Before(session.ExpiresAt):
		status = "expired"
	}
	return &BridgePairingPreview{
		UserCode:       code,
		DeviceName:     session.DeviceName,
		Platform:       session.Platform,
		Arch:           session.Arch,
		ClientVersion:  session.ClientVersion,
		KeyThumbprint:  session.KeyThumbprint,
		ServerInstance: session.ServerInstance,
		Status:         status,
		ExpiresAt:      session.ExpiresAt,
	}, nil
}

func (s *Service) DecideBridgePairing(userID, rawUserCode, decision, deviceName string) (*BridgePairingPreview, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录影绘账号")
	}
	code := bridge.NormalizeUserCode(rawUserCode)
	if !bridge.IsValidUserCode(code) {
		return nil, kernel.BadAuthRequest("配对码格式无效")
	}
	decision = strings.ToLower(strings.TrimSpace(decision))
	if decision != "approve" && decision != "deny" {
		return nil, kernel.BadAuthRequest("decision 必须为 approve 或 deny")
	}
	now := time.Now().UTC()
	var updated *model.BridgePairingSession
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var session model.BridgePairingSession
		if err := tx.First(&session, "user_code_hash = ?", bridge.HashToken(code)).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.NotFound("配对请求不存在或已失效")
			}
			return err
		}
		if session.ConsumedAt != nil || session.ApprovedAt != nil || session.DeniedAt != nil {
			return kernel.NewAppError(409, "该配对请求已处理，请勿重复提交")
		}
		if !now.Before(session.ExpiresAt) {
			return kernel.NewAppError(410, "配对码已过期，请在客户端重新发起绑定")
		}
		if decision == "deny" {
			session.UserID = userID
			session.DeniedAt = &now
			session.UpdatedAt = now
			if err := tx.Save(&session).Error; err != nil {
				return err
			}
			updated = &session
			return nil
		}
		finalName := sanitizeBridgeText(deviceName, 120, session.DeviceName)
		var existing model.BridgeDevice
		findErr := tx.First(&existing, "user_id = ? AND device_instance_id = ?", userID, session.DeviceInstanceID).Error
		switch {
		case findErr == nil:
			if existing.PublicKey != session.PublicKey {
				// Rebind replaces the key explicitly upon user confirmation in Web pairing flow.
				existing.PublicKey = session.PublicKey
				existing.KeyThumbprint = session.KeyThumbprint
			}
			existing.Name = finalName
			existing.Platform = session.Platform
			existing.Arch = session.Arch
			existing.ClientVersion = session.ClientVersion
			existing.ProtocolVersion = bridge.ControlProtocolVersion
			existing.Status = bridge.DeviceStatusActive
			existing.Paused = false
			existing.RevokedAt = nil
			existing.RevokeReason = ""
			existing.UpdatedAt = now
			if err := tx.Save(&existing).Error; err != nil {
				return err
			}
			session.ApprovedDeviceID = existing.ID
		case errors.Is(findErr, gorm.ErrRecordNotFound):
			dev := model.BridgeDevice{
				ID:               "brd_" + newID(),
				UserID:           userID,
				DeviceInstanceID: session.DeviceInstanceID,
				KeyThumbprint:    session.KeyThumbprint,
				PublicKey:        session.PublicKey,
				Name:             finalName,
				Platform:         session.Platform,
				Arch:             session.Arch,
				ClientVersion:    session.ClientVersion,
				ProtocolVersion:  bridge.ControlProtocolVersion,
				Status:           bridge.DeviceStatusActive,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := tx.Create(&dev).Error; err != nil {
				return err
			}
			session.ApprovedDeviceID = dev.ID
		default:
			return findErr
		}
		session.UserID = userID
		session.DeviceName = finalName
		session.ApprovedAt = &now
		session.UpdatedAt = now
		if err := tx.Save(&session).Error; err != nil {
			return err
		}
		updated = &session
		return nil
	})
	if err != nil {
		return nil, err
	}
	status := "denied"
	if decision == "approve" {
		status = "approved"
	}
	return &BridgePairingPreview{
		UserCode:       code,
		DeviceName:     updated.DeviceName,
		Platform:       updated.Platform,
		Arch:           updated.Arch,
		ClientVersion:  updated.ClientVersion,
		KeyThumbprint:  updated.KeyThumbprint,
		ServerInstance: updated.ServerInstance,
		Status:         status,
		ExpiresAt:      updated.ExpiresAt,
	}, nil
}

func (s *Service) ExchangeBridgeDeviceToken(req BridgeTokenExchangeRequest) (*BridgeTokenResponse, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.DeviceCode) == "" || strings.TrimSpace(req.PublicKey) == "" || strings.TrimSpace(req.Signature) == "" {
		return nil, kernel.BadAuthRequest("缺少设备码或签名证明")
	}
	now := time.Now().UTC()
	if diff := now.Unix() - req.Timestamp; diff > 120 || diff < -120 {
		return nil, kernel.Unauthorized("设备签名时间戳已过期，请校准系统时钟")
	}
	var resp *BridgeTokenResponse
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var session model.BridgePairingSession
		if err := tx.First(&session, "device_code_hash = ?", bridge.HashToken(req.DeviceCode)).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.NotFound("配对会话不存在")
			}
			return err
		}
		if session.PublicKey != strings.TrimSpace(req.PublicKey) {
			return kernel.Unauthorized("设备公钥与配对请求不一致")
		}
		msg := bridge.PairingExchangeMessage(req.DeviceCode, session.ServerInstance, req.Timestamp)
		if err := bridge.VerifySignature(session.PublicKey, msg, req.Signature); err != nil {
			return kernel.Unauthorized("设备签名校验失败")
		}
		if session.ConsumedAt != nil {
			return kernel.NewAppError(409, "配对码已被兑换，请重新发起绑定")
		}
		if session.DeniedAt != nil {
			resp = &BridgeTokenResponse{Status: "denied"}
			return nil
		}
		if !now.Before(session.ExpiresAt) {
			resp = &BridgeTokenResponse{Status: "expired"}
			return nil
		}
		if session.ApprovedAt == nil || session.ApprovedDeviceID == "" {
			resp = &BridgeTokenResponse{Status: "pending"}
			return nil
		}
		accessToken, err := bridge.GenerateOpaqueToken("ycba_", 32)
		if err != nil {
			return err
		}
		refreshToken, err := bridge.GenerateOpaqueToken("ycbr_", 32)
		if err != nil {
			return err
		}
		accessExp := now.Add(bridge.AccessTokenTTL)
		refreshExp := now.Add(bridge.RefreshTokenTTL)
		if err := tx.Model(&model.BridgeDevice{}).Where("id = ?", session.ApprovedDeviceID).Updates(map[string]any{
			"access_token_hash":        bridge.HashToken(accessToken),
			"access_token_expires_at":  accessExp,
			"refresh_token_hash":       bridge.HashToken(refreshToken),
			"refresh_token_expires_at": refreshExp,
			"refresh_rotated_at":       now,
			"updated_at":               now,
		}).Error; err != nil {
			return err
		}
		session.ConsumedAt = &now
		session.UpdatedAt = now
		if err := tx.Save(&session).Error; err != nil {
			return err
		}
		var devName string
		var devRow model.BridgeDevice
		if err := tx.Select("name").First(&devRow, "id = ?", session.ApprovedDeviceID).Error; err == nil {
			devName = devRow.Name
		}
		var userRow model.User
		var username, displayName, email string
		if err := tx.Select("username", "display_name", "email").First(&userRow, "id = ?", session.UserID).Error; err == nil {
			username = userRow.Username
			displayName = userRow.DisplayName
			email = userRow.Email
		}
		resp = &BridgeTokenResponse{
			Status:          "approved",
			DeviceID:        session.ApprovedDeviceID,
			DeviceName:      devName,
			AccessToken:     accessToken,
			RefreshToken:    refreshToken,
			ExpiresIn:       int(bridge.AccessTokenTTL.Seconds()),
			UserID:          session.UserID,
			Username:        username,
			UserDisplayName: displayName,
			UserEmail:       email,
			ServerOrigin:    session.ServerInstance,
		}
		return nil
	})
	return resp, err
}

func (s *Service) RefreshBridgeDeviceToken(req BridgeTokenRefreshRequest) (*BridgeTokenResponse, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if diff := now.Unix() - req.Timestamp; diff > 120 || diff < -120 {
		return nil, kernel.Unauthorized("设备签名时间戳已过期")
	}
	tokenHash := bridge.HashToken(strings.TrimSpace(req.RefreshToken))
	var resp *BridgeTokenResponse
	var shouldDisconnect string
	var authErr error
	err := s.repo.WithBridgeTx(func(tx *gorm.DB) error {
		var dev model.BridgeDevice
		if err := tx.First(&dev, "id = ?", strings.TrimSpace(req.DeviceID)).Error; err != nil {
			authErr = kernel.Unauthorized("设备凭证无效")
			return nil
		}
		if dev.Status != bridge.DeviceStatusActive {
			authErr = kernel.Unauthorized("设备已被撤销，请重新绑定")
			return nil
		}
		msg := bridge.TokenRefreshMessage(dev.ID, tokenHash, req.Timestamp)
		if err := bridge.VerifySignature(dev.PublicKey, msg, req.Signature); err != nil {
			authErr = kernel.Unauthorized("设备签名校验失败")
			return nil
		}
		if dev.RefreshTokenHash == "" || dev.RefreshTokenHash != tokenHash {
			// Commit revocation instead of returning an error that would roll back the DB transaction.
			if err := tx.Model(&model.BridgeDevice{}).Where("id = ?", dev.ID).Updates(map[string]any{
				"status":             bridge.DeviceStatusRevoked,
				"revoked_at":         now,
				"revoke_reason":      "refresh_token_reuse",
				"access_token_hash":  "",
				"refresh_token_hash": "",
				"updated_at":         now,
			}).Error; err != nil {
				return err
			}
			shouldDisconnect = dev.ID
			authErr = kernel.Unauthorized("检测到刷新令牌异常复用，设备已安全撤销，请重新绑定")
			return nil
		}
		if dev.RefreshTokenExpiresAt != nil && now.After(*dev.RefreshTokenExpiresAt) {
			authErr = kernel.Unauthorized("刷新令牌已过期，请重新绑定")
			return nil
		}
		accessToken, err := bridge.GenerateOpaqueToken("ycba_", 32)
		if err != nil {
			return err
		}
		refreshToken, err := bridge.GenerateOpaqueToken("ycbr_", 32)
		if err != nil {
			return err
		}
		accessExp := now.Add(bridge.AccessTokenTTL)
		refreshExp := now.Add(bridge.RefreshTokenTTL)
		if err := tx.Model(&model.BridgeDevice{}).Where("id = ?", dev.ID).Updates(map[string]any{
			"access_token_hash":        bridge.HashToken(accessToken),
			"access_token_expires_at":  accessExp,
			"refresh_token_hash":       bridge.HashToken(refreshToken),
			"refresh_token_expires_at": refreshExp,
			"refresh_rotated_at":       now,
			"updated_at":               now,
		}).Error; err != nil {
			return err
		}
		resp = &BridgeTokenResponse{
			Status:       "refreshed",
			DeviceID:     dev.ID,
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			ExpiresIn:    int(bridge.AccessTokenTTL.Seconds()),
			UserID:       dev.UserID,
		}
		return nil
	})
	if shouldDisconnect != "" {
		s.bridgeHub().Disconnect(shouldDisconnect, "refresh_token_reuse")
	}
	if authErr != nil {
		return nil, authErr
	}
	return resp, err
}

func (s *Service) AuthenticateBridgeDevice(accessToken string) (*model.BridgeDevice, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	token := strings.TrimSpace(accessToken)
	if !strings.HasPrefix(token, "ycba_") {
		return nil, kernel.Unauthorized("缺少有效的设备访问凭证")
	}
	dev, err := s.repo.BridgeDeviceByAccessTokenHash(bridge.HashToken(token))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.Unauthorized("设备访问凭证无效或已失效")
	}
	if err != nil {
		return nil, err
	}
	if dev.Status != bridge.DeviceStatusActive {
		return nil, kernel.Unauthorized("设备已被撤销")
	}
	if dev.AccessTokenExpiresAt != nil && time.Now().UTC().After(*dev.AccessTokenExpiresAt) {
		return nil, kernel.Unauthorized("设备访问凭证已过期，请刷新令牌")
	}
	return dev, nil
}

func (s *Service) BridgeLatestRelease() BridgeReleaseManifest {
	version := strings.TrimSpace(os.Getenv("CANVAS_BRIDGE_VERSION"))
	if version == "" {
		version = "2.1.0"
	}
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("CANVAS_BRIDGE_DOWNLOAD_BASE_URL")), "/")
	if baseURL == "" {
		baseURL = "https://cdn.yingpix.com/yingpix/releases/bridge-v" + version
	}
	downloadReady := true
	return BridgeReleaseManifest{
		Version:       version,
		BaseURL:       baseURL,
		InstallScript: fmt.Sprintf("%s/install.sh", baseURL),
		WindowsScript: fmt.Sprintf("%s/install.ps1", baseURL),
		ChecksumsURL:  fmt.Sprintf("%s/SHA256SUMS", baseURL),
		DownloadReady: downloadReady,
		UnsignedNotice: func() string {
			if strings.EqualFold(strings.TrimSpace(os.Getenv("CANVAS_BRIDGE_SIGNED")), "true") {
				return ""
			}
			return "内测阶段安装包尚未配置商业代码签名，首次运行时 macOS Gatekeeper / Windows SmartScreen 可能提示确认，请核对 SHA256SUMS 后运行。"
		}(),
		Artifacts: []BridgeReleaseArtifact{
			{
				Platform:  "windows",
				Arch:      "amd64",
				Label:     "Windows 可执行程序 (64 位)",
				Format:    ".exe",
				Filename:  fmt.Sprintf("yingpix-bridge_%s_windows_amd64.exe", version),
				URL:       fmt.Sprintf("%s/yingpix-bridge_%s_windows_amd64.exe", baseURL, version),
				SizeLabel: "约 14 MB",
			},
			{
				Platform:  "darwin",
				Arch:      "arm64",
				Label:     "macOS Apple 芯片 (M1–M4)",
				Format:    ".tar.gz",
				Filename:  fmt.Sprintf("yingpix-bridge_%s_darwin_arm64.tar.gz", version),
				URL:       fmt.Sprintf("%s/yingpix-bridge_%s_darwin_arm64.tar.gz", baseURL, version),
				SizeLabel: "约 5.2 MB",
			},
			{
				Platform:  "darwin",
				Arch:      "amd64",
				Label:     "macOS Intel 芯片",
				Format:    ".tar.gz",
				Filename:  fmt.Sprintf("yingpix-bridge_%s_darwin_amd64.tar.gz", version),
				URL:       fmt.Sprintf("%s/yingpix-bridge_%s_darwin_amd64.tar.gz", baseURL, version),
				SizeLabel: "约 5.7 MB",
			},
			{
				Platform:  "linux",
				Arch:      "amd64",
				Label:     "Linux 64 位 / GPU 算力机",
				Format:    ".tar.gz",
				Filename:  fmt.Sprintf("yingpix-bridge_%s_linux_amd64.tar.gz", version),
				URL:       fmt.Sprintf("%s/yingpix-bridge_%s_linux_amd64.tar.gz", baseURL, version),
				SizeLabel: "约 5.6 MB",
			},
		},
	}
}
