package app

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type CanvasTransferImportRequest struct {
	RequestID string                  `json:"requestId"`
	Manifest  canvastransfer.Manifest `json:"manifest"`
	Target    canvastransfer.Target   `json:"target"`
}

type CanvasTransferImportStatus struct {
	ID             string                 `json:"id"`
	Mode           string                 `json:"mode"`
	Status         string                 `json:"status"`
	ExpiresAt      time.Time              `json:"expiresAt"`
	Files          []canvastransfer.File  `json:"files"`
	CompletedFiles []string               `json:"completedFiles"`
	ProjectCount   int                    `json:"projectCount"`
	AssetCount     int                    `json:"assetCount"`
	Target         canvastransfer.Target  `json:"target"`
	Result         *canvastransfer.Result `json:"result,omitempty"`
	Error          string                 `json:"error,omitempty"`
	Reason         string                 `json:"reason,omitempty"`
}

func transferState(record *model.CanvasTransferImport) (CanvasTransferImportStatus, error) {
	var snapshot canvastransfer.Snapshot
	var completed map[string]string
	var target canvastransfer.Target
	if json.Unmarshal([]byte(record.SnapshotJSON), &snapshot) != nil || json.Unmarshal([]byte(record.ResourcesJSON), &completed) != nil || json.Unmarshal([]byte(record.TargetJSON), &target) != nil {
		return CanvasTransferImportStatus{}, errors.New("导入会话损坏")
	}
	result := CanvasTransferImportStatus{ID: record.ID, Mode: record.Mode, Status: record.Status, ExpiresAt: record.ExpiresAt, Files: snapshot.Files, CompletedFiles: []string{}, ProjectCount: len(snapshot.Projects), AssetCount: len(snapshot.Assets), Target: target, Error: record.Error, Reason: record.ErrorReason}
	for id := range completed {
		result.CompletedFiles = append(result.CompletedFiles, id)
	}
	if record.Mode == "internal" || record.Status == "succeeded" {
		for _, file := range snapshot.Files {
			result.CompletedFiles = append(result.CompletedFiles, file.ID)
		}
	}
	if record.Status == "succeeded" {
		result.Result = &canvastransfer.Result{}
		if err := json.Unmarshal([]byte(record.ResultJSON), result.Result); err != nil {
			return result, err
		}
		result.AssetCount = len(result.Result.Assets)
	}
	return result, nil
}

func (s *Service) PrepareCanvasTransferImport(userID string, req CanvasTransferImportRequest, teamID ...string) (CanvasTransferImportStatus, error) {
	var result CanvasTransferImportStatus
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return result, err
	}
	userID = scope.ownerKey
	if err := s.RequireStorageWritable(userID); err != nil {
		return result, err
	}
	if req.RequestID == "" || len(req.RequestID) > 100 {
		return result, BadAuthRequest("导入请求标识无效")
	}
	if req.Manifest.Format != canvastransfer.Format || req.Manifest.SchemaVersion != canvastransfer.SchemaVersion {
		return result, BadAuthRequest("不支持的画布迁移格式")
	}
	digest := transferDigest(req)
	if existing, err := s.repo.CanvasTransferImportByRequest(userID, req.RequestID); err == nil {
		if existing.Digest != digest {
			return result, transferError(409, "transfer_request_reused", "同一请求不能导入不同内容")
		}
		return transferState(existing)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return result, err
	}
	if req.Target.CanvasID != "" {
		project, err := s.repo.CanvasProjectForUser(userID, req.Target.CanvasID)
		if err != nil {
			return result, NotFound("目标画布不存在或不可编辑")
		}
		if req.Target.Revision == nil || *req.Target.Revision != project.Revision {
			return result, transferError(409, "transfer_target_conflict", "目标画布已变化，请保存并刷新后导入")
		}
	}
	var snapshot canvastransfer.Snapshot
	var exportID string
	resources := map[string]transferResource{}
	if req.Manifest.Mode == "internal" {
		ticket := req.Manifest.Ticket
		if ticket == nil {
			return result, BadAuthRequest("缺少领取凭证")
		}
		instance, err := s.repo.TransferInstanceID(newID())
		if err != nil {
			return result, err
		}
		if ticket.InstanceID != instance {
			return result, transferError(409, "transfer_instance_mismatch", "站内包来自另一个站点，请使用完整导出")
		}
		record, err := s.repo.CanvasTransferExport(ticket.ExportID, false)
		if err != nil {
			return result, NotFound("导出包不存在或凭证无效")
		}
		if subtle.ConstantTimeCompare([]byte(record.ClaimHash), []byte(transferDigest(ticket.Claim))) != 1 {
			return result, Forbidden("领取凭证无效")
		}
		if !record.Enabled || !record.ExpiresAt.After(time.Now()) {
			return result, transferError(410, "transfer_expired", "导出包已关闭或过期")
		}
		if record.Mode != "internal" {
			return result, BadAuthRequest("导出模式不一致")
		}
		if json.Unmarshal([]byte(record.SnapshotJSON), &snapshot) != nil || json.Unmarshal([]byte(record.ResourcesJSON), &resources) != nil {
			return result, errors.New("导出快照损坏")
		}
		exportID = record.ID
	} else if req.Manifest.Mode == "portable" && req.Manifest.Snapshot != nil && req.Manifest.Ticket == nil {
		snapshot = *req.Manifest.Snapshot
		for _, file := range snapshot.Files {
			if _, err := hex.DecodeString(file.SHA256); err != nil || len(file.SHA256) != 64 {
				return result, BadAuthRequest("完整包缺少有效文件摘要")
			}
		}
	} else {
		return result, BadAuthRequest("导出模式无效")
	}
	if err := canvastransfer.NormalizeSnapshotLocators(&snapshot); err != nil {
		return result, BadAuthRequest("资产版本定义无效")
	}
	if err := canvastransfer.ValidateSnapshot(snapshot); err != nil {
		return result, transferError(400, "transfer_dependency_unavailable", err.Error())
	}
	now := time.Now().UTC()
	ids := canvastransfer.NewIdentityMap(snapshot, newID)
	record := model.CanvasTransferImport{ID: newID(), UserID: userID, RequestID: req.RequestID, Digest: digest, ExportID: exportID, Mode: req.Manifest.Mode, Status: "prepared", SnapshotJSON: transferJSON(snapshot), IdentityJSON: transferJSON(ids), ResourcesJSON: "{}", TargetJSON: transferJSON(req.Target), ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now, UpdatedAt: now}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return result, err
	}
	limit, err := s.storedFileLimit(userID, policy)
	if err != nil {
		return result, err
	}
	err = scope.storageWrite(s.repo, func(tx *repository.Repository) error {
		if err := validateTransferMetadataLimit(tx, userID, int64(len(record.SnapshotJSON)+len(record.IdentityJSON))); err != nil {
			return err
		}
		active, err := tx.CountActiveCanvasTransferImports(userID)
		if err != nil {
			return err
		}
		if active >= 10 {
			return transferError(429, "transfer_session_limit", "未完成的导入过多，请先继续或取消已有导入")
		}
		if err := tx.Create(&record); err != nil {
			return err
		}
		if record.Mode == "internal" {
			source, err := tx.CanvasTransferExport(exportID, true)
			if err != nil {
				return err
			}
			if !source.Enabled || !source.ExpiresAt.After(now) {
				return transferError(410, "transfer_expired", "导出包已关闭或过期")
			}
			for id, resource := range resources {
				if resource.ObjectID == "" {
					return transferError(409, "transfer_dependency_unavailable", "文件未受平台托管")
				}
				if err := tx.PinResourceObject(&model.ResourceObjectPin{ID: record.ID + ":" + id, ObjectID: resource.ObjectID, OwnerID: userID, ExpiresAt: record.ExpiresAt}); err != nil {
					return err
				}
			}
			used, err := tx.UserStoredFileBytes(userID)
			if err != nil {
				return err
			}
			if used > limit {
				return transferError(403, "transfer_quota_exceeded", "账号文件容量不足")
			}
		}
		return nil
	})
	if err != nil {
		if existing, lookupErr := s.repo.CanvasTransferImportByRequest(userID, req.RequestID); lookupErr == nil && existing.Digest == digest {
			return transferState(existing)
		}
		return result, err
	}
	return transferState(&record)
}

func (s *Service) CanvasTransferImportStatus(userID, id string, teamID ...string) (CanvasTransferImportStatus, error) {
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return CanvasTransferImportStatus{}, err
	}
	userID = scope.ownerKey
	record, err := s.repo.CanvasTransferImport(userID, id, false)
	if err != nil {
		return CanvasTransferImportStatus{}, NotFound("导入会话不存在")
	}
	return transferState(record)
}

func (s *Service) CanvasTransferImportList(userID string, teamID ...string) ([]CanvasTransferImportStatus, error) {
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return nil, err
	}
	userID = scope.ownerKey
	records, err := s.repo.CanvasTransferImports(userID)
	if err != nil {
		return nil, err
	}
	result := []CanvasTransferImportStatus{}
	for index := range records {
		value, err := transferState(&records[index])
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, nil
}

func (s *Service) UploadCanvasTransferFile(userID, id, fileID string, header *multipart.FileHeader, teamID ...string) (CanvasTransferImportStatus, error) {
	var result CanvasTransferImportStatus
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return result, err
	}
	userID = scope.ownerKey
	if err := s.RequireStorageWritable(userID); err != nil {
		return result, err
	}
	record, err := s.repo.CanvasTransferImport(userID, id, false)
	if err != nil {
		return result, NotFound("导入会话不存在")
	}
	if record.Mode != "portable" || record.Status == "cancelled" || record.Status == "succeeded" || !record.ExpiresAt.After(time.Now()) {
		return result, BadAuthRequest("导入会话已结束或过期")
	}
	var snapshot canvastransfer.Snapshot
	_ = json.Unmarshal([]byte(record.SnapshotJSON), &snapshot)
	var dependency *canvastransfer.File
	for index := range snapshot.Files {
		if snapshot.Files[index].ID == fileID {
			dependency = &snapshot.Files[index]
			break
		}
	}
	if dependency == nil || header == nil || dependency.Bytes != header.Size {
		return result, BadAuthRequest("上传文件不属于该导入会话或大小不符")
	}
	stream, err := header.Open()
	if err != nil {
		return result, err
	}
	defer stream.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(stream, dependency.Bytes+1))
	if err != nil {
		return result, err
	}
	if size != dependency.Bytes || hex.EncodeToString(hash.Sum(nil)) != dependency.SHA256 {
		return result, BadAuthRequest("上传文件摘要不匹配")
	}
	if _, err = stream.Seek(0, io.SeekStart); err != nil {
		return result, err
	}
	resource, err := s.UploadResourceFile(userID, fileID, dependency.Bytes, dependency.Kind, dependency.Width, dependency.Height, dependency.DurationMs, stream, "canvas-transfer:"+id+":"+fileID)
	if err != nil {
		return result, err
	}
	err = scope.write(s.repo, func(tx *repository.Repository) error {
		record, err := tx.CanvasTransferImport(userID, id, true)
		if err != nil {
			return err
		}
		if record.Status == "succeeded" {
			return nil
		}
		if record.Status == "cancelled" || !record.ExpiresAt.After(time.Now()) {
			return BadAuthRequest("导入会话已取消或过期")
		}
		var files map[string]string
		var ids canvastransfer.IdentityMap
		if json.Unmarshal([]byte(record.ResourcesJSON), &files) != nil || json.Unmarshal([]byte(record.IdentityJSON), &ids) != nil {
			return errors.New("导入会话损坏")
		}
		files[fileID] = resource.ID
		ids.Resources[fileID] = resource.ID
		for _, alias := range dependency.Aliases {
			ids.Resources[alias] = resource.ID
		}
		record.ResourcesJSON = transferJSON(files)
		record.IdentityJSON = transferJSON(ids)
		record.Status = "importing"
		return tx.UpdateCanvasTransferImport(record)
	})
	if err != nil {
		return result, err
	}
	return s.CanvasTransferImportStatus(scope.actorID, id, scope.teamID)
}

func (s *Service) CancelCanvasTransferImport(userID, id string, teamID ...string) (CanvasTransferImportStatus, error) {
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return CanvasTransferImportStatus{}, err
	}
	userID = scope.ownerKey
	err = scope.write(s.repo, func(tx *repository.Repository) error {
		record, err := tx.CanvasTransferImport(userID, id, true)
		if err != nil {
			return err
		}
		if record.Status == "succeeded" {
			return nil
		}
		record.Status = "cancelled"
		var snapshot canvastransfer.Snapshot
		_ = json.Unmarshal([]byte(record.SnapshotJSON), &snapshot)
		record.SnapshotJSON = transferJSON(compactTransferSnapshot(snapshot))
		record.IdentityJSON = "{}"
		pins := []string{}
		for _, file := range snapshot.Files {
			pins = append(pins, id+":"+file.ID)
			for _, alias := range file.Aliases {
				pins = append(pins, id+":"+alias)
			}
		}
		if err := tx.ReleaseResourceObjectPins(userID, pins); err != nil {
			return err
		}
		return tx.UpdateCanvasTransferImport(record)
	})
	if err != nil {
		return CanvasTransferImportStatus{}, err
	}
	return s.CanvasTransferImportStatus(scope.actorID, id, scope.teamID)
}
