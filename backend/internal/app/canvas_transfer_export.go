package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type CanvasTransferExportRequest struct {
	CanvasIDs []string                              `json:"canvasIds"`
	Mode      string                                `json:"mode"`
	Drawings  map[string]map[string]json.RawMessage `json:"drawings,omitempty"`
}

type CanvasTransferTarget = canvastransfer.Target

type CanvasTransferExportResponse struct {
	ID           string                  `json:"id"`
	Mode         string                  `json:"mode"`
	ExpiresAt    time.Time               `json:"expiresAt"`
	Manifest     canvastransfer.Manifest `json:"manifest"`
	ProjectCount int                     `json:"projectCount"`
	AssetCount   int                     `json:"assetCount"`
	FileCount    int                     `json:"fileCount"`
	Bytes        int64                   `json:"bytes"`
	Title        string                  `json:"title"`
	Enabled      bool                    `json:"enabled"`
}

type transferResource struct {
	Resource         model.Resource `json:"resource"`
	StorageSettingID string         `json:"storageSettingId"`
	ObjectID         string         `json:"objectId"`
}

func transferError(status int, reason, message string) error {
	err := kernel.NewAppError(status, message)
	err.Reason = kernel.ErrorReason(reason)
	return err
}

func transferJSON(value any) string { raw, _ := json.Marshal(value); return string(raw) }
func transferDigest(value any) string {
	sum := sha256.Sum256([]byte(transferJSON(value)))
	return hex.EncodeToString(sum[:])
}
func transferClaim() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func (s *Service) CreateCanvasTransferExport(userID string, req CanvasTransferExportRequest, teamID ...string) (CanvasTransferExportResponse, error) {
	var result CanvasTransferExportResponse
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return result, err
	}
	userID = scope.ownerKey
	if req.Mode != "internal" && req.Mode != "portable" {
		return result, BadAuthRequest("请选择站内轻量或完整导出")
	}
	if len(req.CanvasIDs) == 0 || len(req.CanvasIDs) > 100 {
		return result, BadAuthRequest("请选择 1–100 张画布")
	}
	projects := make([]canvastransfer.Document, 0, len(req.CanvasIDs))
	for _, id := range req.CanvasIDs {
		raw, err := s.UserCanvasProject(userID, id)
		if err != nil {
			return result, err
		}
		var project canvastransfer.Document
		if err = json.Unmarshal(raw, &project); err != nil {
			return result, err
		}
		if nodes, ok := project["nodes"].([]any); ok {
			for _, value := range nodes {
				node, ok := value.(map[string]any)
				if !ok || node["type"] != "drawing" {
					continue
				}
				metadata, ok := node["metadata"].(map[string]any)
				if !ok {
					continue
				}
				drawingID, _ := metadata["drawingId"].(string)
				if document := req.Drawings[id][drawingID]; len(document) > 0 {
					var saved map[string]any
					if err := json.Unmarshal(document, &saved); err != nil {
						return result, BadAuthRequest("绘图文档无效")
					}
					metadata["drawingDocument"] = saved
					delete(metadata, "drawingPreviewUrl")
					delete(metadata, "drawingPreviewStorageKey")
					if key, ok := saved["previewStorageKey"].(string); ok {
						metadata["drawingPreviewStorageKey"] = key
					}
				}
				if metadata["drawingDocument"] == nil {
					return result, transferError(409, "transfer_dependency_unavailable", "缺少本机绘图文档，请在保存绘图的设备上导出")
				}
			}
		}
		cleaned := canvastransfer.Sanitize(project).(map[string]any)
		canvastransfer.NormalizeLocators(cleaned)
		projects = append(projects, cleaned)
	}
	resources := map[string]transferResource{}
	snapshot, err := canvastransfer.Build(projects, canvastransfer.Source{
		Assets: func(ids []string) (map[string]canvastransfer.Asset, error) {
			value, err := s.canvasTransferAssets(userID, ids)
			if err != nil {
				return nil, transferReadError(err, "资产定义")
			}
			return value, nil
		},
		Versions: func(assetIDs, ids []string) (map[string][]canvastransfer.Version, error) {
			value, err := s.canvasTransferVersions(userID, assetIDs, ids)
			if err != nil {
				return nil, transferReadError(err, "资产版本")
			}
			return value, nil
		},
		Files: func(ids []string) (map[string]canvastransfer.File, error) {
			loaded, err := s.canvasTransferResources(userID, ids, req.Mode == "internal")
			if err != nil {
				return nil, err
			}
			files := make(map[string]canvastransfer.File, len(loaded))
			for _, resource := range loaded {
				id := resource.ID
				resources[id] = transferResource{Resource: resource, StorageSettingID: resource.StorageSettingID, ObjectID: resource.ObjectID}
				files[id] = canvastransfer.File{ID: id, ObjectIdentity: repository.ResourceObjectIdentity(&resource), Path: "files/" + id, Kind: resource.Kind, MimeType: resource.MimeType, Bytes: resource.Size, Width: resource.Width, Height: resource.Height, DurationMs: resource.DurationMs}
			}
			return files, nil
		}})
	if err != nil {
		return result, transferExportError(err)
	}
	if len(transferJSON(snapshot)) > canvastransfer.MaxMetadataBytes {
		return result, BadAuthRequest("导出快照超过限制")
	}
	claim, err := transferClaim()
	if err != nil {
		return result, err
	}
	instance, err := s.repo.TransferInstanceID(newID())
	if err != nil {
		return result, err
	}
	now := time.Now().UTC()
	record := model.CanvasTransferExport{ID: newID(), UserID: userID, Mode: req.Mode, ClaimHash: transferDigest(claim), SnapshotJSON: transferJSON(snapshot), ResourcesJSON: transferJSON(resources), Enabled: true, ExpiresAt: now.Add(30 * 24 * time.Hour), CreatedAt: now}
	err = scope.storageWrite(s.repo, func(tx *repository.Repository) error {
		if err := validateTransferMetadataLimit(tx, userID, int64(len(record.SnapshotJSON)+len(record.ResourcesJSON))); err != nil {
			return err
		}
		if err := tx.Create(&record); err != nil {
			return err
		}
		pins := []model.ResourceObjectPin{}
		for id, resource := range resources {
			if resource.Resource.ObjectID == "" {
				continue
			}
			pins = append(pins, model.ResourceObjectPin{ID: record.ID + ":" + id, ObjectID: resource.Resource.ObjectID, OwnerID: userID, ExpiresAt: record.ExpiresAt})
		}
		return tx.PinResourceObjects(pins)
	})
	if err != nil {
		return result, err
	}
	manifest := canvastransfer.Manifest{Format: canvastransfer.Format, SchemaVersion: canvastransfer.SchemaVersion, Mode: req.Mode, ExportedAt: now}
	if req.Mode == "internal" {
		manifest.Ticket = &canvastransfer.Ticket{InstanceID: instance, ExportID: record.ID, Claim: claim, ExpiresAt: record.ExpiresAt}
	}
	result = CanvasTransferExportResponse{ID: record.ID, Mode: req.Mode, ExpiresAt: record.ExpiresAt, Manifest: manifest, ProjectCount: len(snapshot.Projects), AssetCount: len(snapshot.Assets), FileCount: len(snapshot.Files), Enabled: true}
	for _, file := range snapshot.Files {
		result.Bytes += file.Bytes
	}
	return result, nil
}

func (s *Service) WriteCanvasTransferExport(userID, id string, writer io.Writer, teamID ...string) error {
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return err
	}
	userID = scope.ownerKey
	record, err := s.repo.CanvasTransferExport(id, false)
	if err != nil {
		return err
	}
	if record.UserID != userID {
		return NotFound("导出包不存在")
	}
	if !record.Enabled || !record.ExpiresAt.After(time.Now()) {
		return transferError(http.StatusGone, "transfer_expired", "导出包已关闭或过期")
	}
	if record.Mode != "portable" {
		return BadAuthRequest("站内轻量包请重新生成领取凭证")
	}
	var snapshot canvastransfer.Snapshot
	var resources map[string]transferResource
	if json.Unmarshal([]byte(record.SnapshotJSON), &snapshot) != nil || json.Unmarshal([]byte(record.ResourcesJSON), &resources) != nil {
		return fmt.Errorf("导出快照损坏")
	}
	return canvastransfer.WritePortable(writer, snapshot, func(file canvastransfer.File) (io.ReadCloser, error) {
		stored, ok := resources[file.ID]
		if !ok {
			return nil, NotFound("导出文件不存在")
		}
		resource := stored.Resource
		resource.StorageSettingID = stored.StorageSettingID
		stream, err := s.openResourceRange(userID, &resource, "")
		if err != nil {
			return nil, err
		}
		return stream.Body, nil
	})
}

func (s *Service) CloseCanvasTransferExport(userID, id string, teamID ...string) error {
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return err
	}
	return scope.write(s.repo, func(tx *repository.Repository) error { return tx.DisableCanvasTransferExport(scope.ownerKey, id) })
}

func (s *Service) CanvasTransferExports(userID string, teamID ...string) ([]CanvasTransferExportResponse, error) {
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return nil, err
	}
	userID = scope.ownerKey
	records, err := s.repo.CanvasTransferExports(userID)
	if err != nil {
		return nil, err
	}
	result := []CanvasTransferExportResponse{}
	for _, record := range records {
		var snapshot canvastransfer.Snapshot
		if err := json.Unmarshal([]byte(record.SnapshotJSON), &snapshot); err != nil {
			return nil, err
		}
		item := CanvasTransferExportResponse{ID: record.ID, Mode: record.Mode, ExpiresAt: record.ExpiresAt, Enabled: record.Enabled, ProjectCount: len(snapshot.Projects), AssetCount: len(snapshot.Assets), FileCount: len(snapshot.Files)}
		if len(snapshot.Projects) > 0 {
			item.Title, _ = snapshot.Projects[0]["title"].(string)
		}
		for _, file := range snapshot.Files {
			item.Bytes += file.Bytes
		}
		result = append(result, item)
	}
	return result, nil
}
