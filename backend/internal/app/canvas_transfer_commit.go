package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) CommitCanvasTransferImport(userID, id string, teamID ...string) (CanvasTransferImportStatus, error) {
	var result CanvasTransferImportStatus
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return result, err
	}
	userID = scope.ownerKey
	if err := s.RequireStorageWritable(userID); err != nil {
		return result, err
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return result, err
	}
	limit, err := s.storedFileLimit(userID, policy)
	if err != nil {
		return result, err
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	err = scope.storageWrite(s.repo, func(tx *repository.Repository) error {
		record, err := tx.CanvasTransferImport(userID, id, true)
		if err != nil {
			return NotFound("导入会话不存在")
		}
		if record.Status == "succeeded" {
			result, err = transferState(record)
			return err
		}
		if record.Status == "cancelled" || !record.ExpiresAt.After(time.Now()) {
			return transferError(410, "transfer_expired", "导入会话已结束或过期")
		}
		var snapshot canvastransfer.Snapshot
		var ids canvastransfer.IdentityMap
		var target canvastransfer.Target
		var uploaded map[string]string
		var domainProjectID string
		if json.Unmarshal([]byte(record.SnapshotJSON), &snapshot) != nil || json.Unmarshal([]byte(record.IdentityJSON), &ids) != nil || json.Unmarshal([]byte(record.TargetJSON), &target) != nil || json.Unmarshal([]byte(record.ResourcesJSON), &uploaded) != nil {
			return errors.New("导入会话损坏")
		}
		if target.CanvasID != "" {
			if err := tx.LockCanvasMutation(userID, target.CanvasID); err != nil {
				return err
			}
			current, err := tx.CanvasProjectForUser(userID, target.CanvasID)
			if err != nil {
				return NotFound("目标画布已删除或不可编辑")
			}
			if target.Revision == nil || current.Revision != *target.Revision {
				return transferError(409, "transfer_target_conflict", "目标画布已变化，请保存并重新导入")
			}
			domainProjectID = current.ProjectID
			if domainProjectID != "" {
				if _, err := tx.ProjectForUser(userID, domainProjectID); err != nil {
					return Forbidden("目标画布的项目不可访问")
				}
			}
		}
		pins := []string{}
		if record.Mode == "internal" {
			export, err := tx.CanvasTransferExport(record.ExportID, true)
			if err != nil {
				return err
			}
			if !export.Enabled || !export.ExpiresAt.After(time.Now()) {
				return transferError(410, "transfer_expired", "导出包已关闭或过期")
			}
			var resources map[string]transferResource
			if err = json.Unmarshal([]byte(export.ResourcesJSON), &resources); err != nil {
				return err
			}
			for _, file := range snapshot.Files {
				resource, ok := resources[file.ID]
				if !ok || resource.ObjectID == "" {
					return transferError(409, "transfer_dependency_unavailable", "导出文件不可用")
				}
				if _, err := tx.CloneResourceObject(userID, ids.Resources[file.ID], resource.ObjectID); err != nil {
					return err
				}
				pins = append(pins, id+":"+file.ID)
				for _, alias := range file.Aliases {
					pins = append(pins, id+":"+alias)
				}
			}
		} else {
			for _, file := range snapshot.Files {
				resourceID := uploaded[file.ID]
				if resourceID == "" {
					return BadAuthRequest("仍有媒体文件未上传，请继续导入")
				}
				resource, err := tx.ResourceForUser(userID, resourceID)
				if err != nil {
					return err
				}
				if resource.Status != model.ResourceStatusReady || resource.Size != file.Bytes {
					return BadAuthRequest("上传资源未就绪")
				}
				ids.Resources[file.ID] = resourceID
				for _, alias := range file.Aliases {
					ids.Resources[alias] = resourceID
				}
			}
		}
		used, err := tx.UserStoredFileBytes(userID)
		if err != nil {
			return err
		}
		if used > limit {
			return transferError(403, "transfer_quota_exceeded", "账号文件容量不足")
		}
		rewritten, err := canvastransfer.Rewrite(snapshot, ids)
		if err != nil {
			return err
		}
		if err := canvastransfer.ScopeResourceURLs(&rewritten, scope.mediaPrefix()); err != nil {
			return err
		}
		assetIDsByResource := map[string]string{}
		resultPayload := canvastransfer.Result{Projects: []canvastransfer.Document{}, Assets: []canvastransfer.Document{}, NodeIDs: []string{}, ConnectionIDs: []string{}}
		// 同一事务和存储锁内累计新增用量，覆盖清单资产与文件补建素材，避免逐条扫描资产表。
		usage, err := tx.UserStructuredStorageUsage(userID)
		if err != nil {
			return err
		}
		for _, asset := range rewritten.Assets {
			raw := json.RawMessage(transferJSON(asset.Payload))
			record, err := canvas.AssetFromJSON(userID, raw)
			if err != nil {
				return err
			}
			if err := validateStructuredStorageQuotaWithPolicy(usage, "asset", true, int64(len(raw)), policy.Resource); err != nil {
				return err
			}
			if err := tx.UpsertAsset(&record); err != nil {
				return err
			}
			usage.AssetCount++
			usage.AssetBytes += int64(len(record.PayloadJSON))
			for _, version := range asset.Versions {
				if err := tx.Create(&model.AssetVersion{ID: version.ID, AssetID: asset.ID, Version: version.Number, Status: model.AssetVersionStatus(version.Status), DefinitionJSON: string(version.Definition), Prompt: version.Prompt}); err != nil {
					return err
				}
				for _, representation := range version.Representations {
					if err := tx.Create(&model.AssetRepresentation{ID: newID(), AssetVersionID: version.ID, ResourceID: representation.ResourceID, MediaType: representation.MediaType, Role: representation.Role, MetadataJSON: transferJSON(representation.Metadata)}); err != nil {
						return err
					}
				}
			}
			if data, ok := asset.Payload["data"].(map[string]any); ok {
				if key, ok := data["storageKey"].(string); ok {
					assetIDsByResource[key] = asset.ID
				}
			}
			var savedAsset canvastransfer.Document
			if err := json.Unmarshal(canvas.ClientAssetPayload(record), &savedAsset); err != nil {
				return err
			}
			resultPayload.Assets = append(resultPayload.Assets, savedAsset)
		}
		// 只有画布文件引用、没有源素材记录的上传节点也登记成接收方自己的素材。
		for _, file := range snapshot.Files {
			key := "resource:" + ids.Resources[file.ID]
			if assetIDsByResource[key] != "" {
				continue
			}
			payload := transferMediaAsset(newID(), ids.Resources[file.ID], file, scope.mediaPrefix())
			raw := json.RawMessage(transferJSON(payload))
			record, err := canvas.AssetFromJSON(userID, raw)
			if err != nil {
				return err
			}
			if err := validateStructuredStorageQuotaWithPolicy(usage, "asset", true, int64(len(raw)), policy.Resource); err != nil {
				return err
			}
			if err := tx.UpsertAsset(&record); err != nil {
				return err
			}
			usage.AssetCount++
			usage.AssetBytes += int64(len(record.PayloadJSON))
			assetIDsByResource[key] = record.ID
			var savedAsset canvastransfer.Document
			if err := json.Unmarshal(canvas.ClientAssetPayload(record), &savedAsset); err != nil {
				return err
			}
			resultPayload.Assets = append(resultPayload.Assets, savedAsset)
		}
		for _, project := range rewritten.Projects {
			bindTransferNodeAssets(project, assetIDsByResource)
		}
		if domainProjectID != "" {
			for _, asset := range resultPayload.Assets {
				assetID, _ := asset["id"].(string)
				if err := tx.Create(&model.ProjectAssetLink{ID: newID(), ProjectID: domainProjectID, AssetID: assetID, CreatedAt: time.Now()}); err != nil {
					return err
				}
			}
		}
		domain := canvas.New(tx, nil)
		if target.CanvasID != "" {
			raw, err := domain.UserCanvasProject(userID, target.CanvasID)
			if err != nil {
				return err
			}
			var before canvastransfer.Document
			if err = json.Unmarshal(raw, &before); err != nil {
				return err
			}
			after, nodeIDs, edgeIDs := canvastransfer.MergeProjects(before, rewritten.Projects, target.X, target.Y)
			usage, err := tx.UserStructuredStorageUsage(userID)
			if err != nil {
				return err
			}
			if err := validateStructuredStorageQuotaWithPolicy(usage, "canvas", false, int64(len(transferJSON(after))-len(raw)), policy.Resource); err != nil {
				return err
			}
			operations := canvas.DiffCanvasDocuments(before, after)
			// 复用现有每批 500 个 operations 的校验，所有批次仍在同一外层事务发布。
			for start := 0; start < len(operations); start += 500 {
				end := min(start+500, len(operations))
				if _, err = domain.ApplyUserCanvasOperations(userID, target.CanvasID, canvas.CanvasOperationsRequest{MutationID: fmt.Sprintf("canvas-transfer:%s:%d", id, start/500), BaseRevision: target.Revision, Operations: operations[start:end]}); err != nil {
					return err
				}
			}
			saved, err := domain.UserCanvasProject(userID, target.CanvasID)
			if err != nil {
				return err
			}
			var project canvastransfer.Document
			_ = json.Unmarshal(saved, &project)
			resultPayload.Projects = append(resultPayload.Projects, project)
			resultPayload.NodeIDs = nodeIDs
			resultPayload.ConnectionIDs = edgeIDs
		} else {
			for _, project := range rewritten.Projects {
				raw := json.RawMessage(transferJSON(project))
				usage, err := tx.UserStructuredStorageUsage(userID)
				if err != nil {
					return err
				}
				if err := validateStructuredStorageQuotaWithPolicy(usage, "canvas", true, int64(len(raw)), policy.Resource); err != nil {
					return err
				}
				if _, err := domain.UpsertUserCanvasProject(userID, raw); err != nil {
					return err
				}
				projectID, _ := project["id"].(string)
				saved, err := domain.UserCanvasProject(userID, projectID)
				if err != nil {
					return err
				}
				var item canvastransfer.Document
				_ = json.Unmarshal(saved, &item)
				resultPayload.Projects = append(resultPayload.Projects, item)
			}
		}
		if len(pins) > 0 {
			if err := tx.ReleaseResourceObjectPins(userID, pins); err != nil {
				return err
			}
		}
		record.Status = "succeeded"
		savedResult := transferJSON(resultPayload)
		compact := transferJSON(compactTransferSnapshot(snapshot))
		if err := validateTransferMetadataLimit(tx, userID, int64(len(savedResult)+len(compact)+2-len(record.SnapshotJSON)-len(record.IdentityJSON)-len(record.ResultJSON))); err != nil {
			return err
		}
		record.ResultJSON = savedResult
		record.IdentityJSON = "{}"
		record.SnapshotJSON = compact
		record.ResourcesJSON = "{}"
		record.Error = ""
		record.ErrorReason = ""
		if err := tx.UpdateCanvasTransferImport(record); err != nil {
			return err
		}
		result, err = transferState(record)
		return err
	})
	if err != nil {
		original := err
		_ = scope.write(s.repo, func(tx *repository.Repository) error {
			record, lookupErr := tx.CanvasTransferImport(userID, id, true)
			if lookupErr != nil || record.Status == "succeeded" || record.Status == "cancelled" {
				return lookupErr
			}
			record.Status = "failed"
			record.Error = "导入未完成，请重试"
			record.ErrorReason = "transfer_failed"
			var appErr *kernel.AppError
			if errors.As(original, &appErr) {
				record.Error = appErr.Message
				record.ErrorReason = string(appErr.Reason)
			}
			return tx.UpdateCanvasTransferImport(record)
		})
	}
	return result, err
}

func transferMediaAsset(id, resourceID string, file canvastransfer.File, prefix string) canvastransfer.Document {
	url := prefix + resourceID + "/file"
	kind := file.Kind
	if kind != "image" && kind != "video" && kind != "audio" && kind != "model" {
		kind = "model"
	}
	data := canvastransfer.Document{"storageKey": "resource:" + resourceID, "bytes": file.Bytes, "mimeType": file.MimeType, "width": file.Width, "height": file.Height, "durationMs": file.DurationMs, "url": url, "fileName": file.ID}
	if kind == "image" {
		data["dataUrl"] = url
	}
	return canvastransfer.Document{"id": id, "kind": kind, "title": "导入素材", "tags": []any{}, "coverUrl": "", "data": data}
}

func bindTransferNodeAssets(value any, byResource map[string]string) {
	switch item := value.(type) {
	case map[string]any:
		if key, ok := item["storageKey"].(string); ok && byResource[key] != "" && item["assetId"] == nil {
			item["assetId"] = byResource[key]
		}
		for _, child := range item {
			bindTransferNodeAssets(child, byResource)
		}
	case []any:
		for _, child := range item {
			bindTransferNodeAssets(child, byResource)
		}
	}
}
