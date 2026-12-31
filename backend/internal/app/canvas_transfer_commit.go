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
		state := canvasTransferCommitState{userID: userID, transferID: id, scope: scope, policy: policy, limit: limit}
		if err := state.commit(tx); err != nil {
			return err
		}
		result = state.result
		return nil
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

type canvasTransferCommitState struct {
	userID             string
	transferID         string
	scope              transferScope
	policy             RuntimePolicySetting
	limit              int64
	snapshot           canvastransfer.Snapshot
	ids                canvastransfer.IdentityMap
	target             canvastransfer.Target
	uploaded           map[string]string
	domainProjectID    string
	pins               []string
	assetIDsByResource map[string]string
	resultPayload      canvastransfer.Result
	result             CanvasTransferImportStatus
}

func (c *canvasTransferCommitState) commit(tx *repository.Repository) error {
	record, err := tx.CanvasTransferImport(c.userID, c.transferID, true)
	if err != nil {
		return NotFound("导入会话不存在")
	}
	if record.Status == "succeeded" {
		c.result, err = transferState(record)
		return err
	}
	if record.Status == "cancelled" || !record.ExpiresAt.After(time.Now()) {
		return transferError(410, "transfer_expired", "导入会话已结束或过期")
	}
	if err := c.decodeRecord(record); err != nil {
		return err
	}
	if err := c.lockTarget(tx); err != nil {
		return err
	}
	if err := c.stageResources(tx, record); err != nil {
		return err
	}
	if err := c.checkStorageQuota(tx); err != nil {
		return err
	}
	rewritten, err := c.rewriteSnapshot()
	if err != nil {
		return err
	}
	usage, err := tx.UserStructuredStorageUsage(c.userID)
	if err != nil {
		return err
	}
	if err := c.importAssets(tx, rewritten, &usage); err != nil {
		return err
	}
	for _, project := range rewritten.Projects {
		bindTransferNodeAssets(project, c.assetIDsByResource)
	}
	if err := c.linkProjectAssets(tx); err != nil {
		return err
	}
	domain := canvas.New(tx, nil)
	if c.target.CanvasID != "" {
		if err := c.mergeTargetCanvas(tx, domain, rewritten); err != nil {
			return err
		}
	} else {
		if err := c.createCanvasProjects(tx, domain, rewritten); err != nil {
			return err
		}
	}
	if err := c.finishRecord(tx, record); err != nil {
		return err
	}
	c.result, err = transferState(record)
	return err
}

func (c *canvasTransferCommitState) decodeRecord(record *model.CanvasTransferImport) error {
	if json.Unmarshal([]byte(record.SnapshotJSON), &c.snapshot) != nil ||
		json.Unmarshal([]byte(record.IdentityJSON), &c.ids) != nil ||
		json.Unmarshal([]byte(record.TargetJSON), &c.target) != nil ||
		json.Unmarshal([]byte(record.ResourcesJSON), &c.uploaded) != nil {
		return errors.New("导入会话损坏")
	}
	return nil
}

func (c *canvasTransferCommitState) lockTarget(tx *repository.Repository) error {
	if c.target.CanvasID == "" {
		return nil
	}
	if err := tx.LockCanvasMutation(c.userID, c.target.CanvasID); err != nil {
		return err
	}
	current, err := tx.CanvasProjectForUser(c.userID, c.target.CanvasID)
	if err != nil {
		return NotFound("目标画布已删除或不可编辑")
	}
	if c.target.Revision == nil || current.Revision != *c.target.Revision {
		return transferError(409, "transfer_target_conflict", "目标画布已变化，请保存并重新导入")
	}
	c.domainProjectID = current.ProjectID
	if c.domainProjectID != "" {
		if _, err := tx.ProjectForUser(c.userID, c.domainProjectID); err != nil {
			return Forbidden("目标画布的项目不可访问")
		}
	}
	return nil
}

func (c *canvasTransferCommitState) stageResources(tx *repository.Repository, record *model.CanvasTransferImport) error {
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
		for _, file := range c.snapshot.Files {
			resource, ok := resources[file.ID]
			if !ok || resource.ObjectID == "" {
				return transferError(409, "transfer_dependency_unavailable", "导出文件不可用")
			}
			if _, err := tx.CloneResourceObject(c.userID, c.ids.Resources[file.ID], resource.ObjectID); err != nil {
				return err
			}
			c.pins = append(c.pins, c.transferID+":"+file.ID)
			for _, alias := range file.Aliases {
				c.pins = append(c.pins, c.transferID+":"+alias)
			}
		}
		return nil
	}
	for _, file := range c.snapshot.Files {
		resourceID := c.uploaded[file.ID]
		if resourceID == "" {
			return BadAuthRequest("仍有媒体文件未上传，请继续导入")
		}
		resource, err := tx.ResourceForUser(c.userID, resourceID)
		if err != nil {
			return err
		}
		if resource.Status != model.ResourceStatusReady || resource.Size != file.Bytes {
			return BadAuthRequest("上传资源未就绪")
		}
		c.ids.Resources[file.ID] = resourceID
		for _, alias := range file.Aliases {
			c.ids.Resources[alias] = resourceID
		}
	}
	return nil
}

func (c *canvasTransferCommitState) checkStorageQuota(tx *repository.Repository) error {
	// 克隆已在本事务写入资源行，仍需计入其他请求的有效上传预留；
	// 内部迁移是未预留的直接写入，按严格容量口径拒绝达到上限的提交。
	stored, pending, err := tx.UploadStorageSnapshotLocked(c.userID)
	if err != nil {
		return err
	}
	if stored >= c.limit || pending >= c.limit-stored {
		return transferError(403, "transfer_quota_exceeded", "账号文件容量不足")
	}
	return nil
}

func (c *canvasTransferCommitState) rewriteSnapshot() (canvastransfer.Snapshot, error) {
	rewritten, err := canvastransfer.Rewrite(c.snapshot, c.ids)
	if err != nil {
		return rewritten, err
	}
	if err := canvastransfer.ScopeResourceURLs(&rewritten, c.scope.mediaPrefix()); err != nil {
		return rewritten, err
	}
	return rewritten, nil
}

func (c *canvasTransferCommitState) importAssets(tx *repository.Repository, rewritten canvastransfer.Snapshot, usage *repository.UserStorageUsage) error {
	c.assetIDsByResource = map[string]string{}
	c.resultPayload = canvastransfer.Result{Projects: []canvastransfer.Document{}, Assets: []canvastransfer.Document{}, NodeIDs: []string{}, ConnectionIDs: []string{}}
	for _, asset := range rewritten.Assets {
		_, savedAsset, err := persistCanvasTransferAsset(tx, c.userID, asset.Payload, asset.Versions, usage, c.policy)
		if err != nil {
			return err
		}
		if data, ok := asset.Payload["data"].(map[string]any); ok {
			if key, ok := data["storageKey"].(string); ok {
				c.assetIDsByResource[key] = asset.ID
			}
		}
		c.resultPayload.Assets = append(c.resultPayload.Assets, savedAsset)
	}
	// 只有画布文件引用、没有源素材记录的上传节点也登记成接收方自己的素材。
	for _, file := range c.snapshot.Files {
		key := "resource:" + c.ids.Resources[file.ID]
		if c.assetIDsByResource[key] != "" {
			continue
		}
		payload := transferMediaAsset(newID(), c.ids.Resources[file.ID], file, c.scope.mediaPrefix())
		record, savedAsset, err := persistCanvasTransferAsset(tx, c.userID, payload, nil, usage, c.policy)
		if err != nil {
			return err
		}
		c.assetIDsByResource[key] = record.ID
		c.resultPayload.Assets = append(c.resultPayload.Assets, savedAsset)
	}
	return nil
}

func persistCanvasTransferAsset(tx *repository.Repository, userID string, payload canvastransfer.Document, versions []canvastransfer.Version, usage *repository.UserStorageUsage, policy RuntimePolicySetting) (model.Asset, canvastransfer.Document, error) {
	raw := json.RawMessage(transferJSON(payload))
	record, err := canvas.AssetFromJSON(userID, raw)
	if err != nil {
		return record, nil, err
	}
	if err := validateStructuredStorageQuotaWithPolicy(*usage, "asset", true, int64(len(raw)), policy.Resource); err != nil {
		return record, nil, err
	}
	if err := tx.UpsertAsset(&record); err != nil {
		return record, nil, err
	}
	usage.AssetCount++
	usage.AssetBytes += int64(len(record.PayloadJSON))
	for _, version := range versions {
		if err := tx.Create(&model.AssetVersion{ID: version.ID, AssetID: record.ID, Version: version.Number, Status: model.AssetVersionStatus(version.Status), DefinitionJSON: string(version.Definition), Prompt: version.Prompt}); err != nil {
			return record, nil, err
		}
		for _, representation := range version.Representations {
			if err := tx.Create(&model.AssetRepresentation{ID: newID(), AssetVersionID: version.ID, ResourceID: representation.ResourceID, MediaType: representation.MediaType, Role: representation.Role, MetadataJSON: transferJSON(representation.Metadata)}); err != nil {
				return record, nil, err
			}
		}
	}
	var savedAsset canvastransfer.Document
	if err := json.Unmarshal(canvas.ClientAssetPayload(record), &savedAsset); err != nil {
		return record, nil, err
	}
	return record, savedAsset, nil
}

func (c *canvasTransferCommitState) linkProjectAssets(tx *repository.Repository) error {
	if c.domainProjectID == "" {
		return nil
	}
	for _, asset := range c.resultPayload.Assets {
		assetID, _ := asset["id"].(string)
		if err := tx.Create(&model.ProjectAssetLink{ID: newID(), ProjectID: c.domainProjectID, AssetID: assetID, CreatedAt: time.Now()}); err != nil {
			return err
		}
	}
	return nil
}

func (c *canvasTransferCommitState) mergeTargetCanvas(tx *repository.Repository, domain *canvas.Service, rewritten canvastransfer.Snapshot) error {
	raw, err := domain.UserCanvasProject(c.userID, c.target.CanvasID)
	if err != nil {
		return err
	}
	var before canvastransfer.Document
	if err = json.Unmarshal(raw, &before); err != nil {
		return err
	}
	after, nodeIDs, edgeIDs := canvastransfer.MergeProjects(before, rewritten.Projects, c.target.X, c.target.Y)
	usage, err := tx.UserStructuredStorageUsage(c.userID)
	if err != nil {
		return err
	}
	if err := validateStructuredStorageQuotaWithPolicy(usage, "canvas", false, int64(len(transferJSON(after))-len(raw)), c.policy.Resource); err != nil {
		return err
	}
	operations := canvas.DiffCanvasDocuments(before, after)
	// 复用现有每批 500 个 operations 的校验，所有批次仍在同一外层事务发布。
	for start := 0; start < len(operations); start += 500 {
		end := min(start+500, len(operations))
		if _, err = domain.ApplyUserCanvasOperations(c.userID, c.target.CanvasID, canvas.CanvasOperationsRequest{MutationID: fmt.Sprintf("canvas-transfer:%s:%d", c.transferID, start/500), BaseRevision: c.target.Revision, Operations: operations[start:end]}); err != nil {
			return err
		}
	}
	saved, err := domain.UserCanvasProject(c.userID, c.target.CanvasID)
	if err != nil {
		return err
	}
	var project canvastransfer.Document
	_ = json.Unmarshal(saved, &project)
	c.resultPayload.Projects = append(c.resultPayload.Projects, project)
	c.resultPayload.NodeIDs = nodeIDs
	c.resultPayload.ConnectionIDs = edgeIDs
	return nil
}

func (c *canvasTransferCommitState) createCanvasProjects(tx *repository.Repository, domain *canvas.Service, rewritten canvastransfer.Snapshot) error {
	for _, project := range rewritten.Projects {
		raw := json.RawMessage(transferJSON(project))
		usage, err := tx.UserStructuredStorageUsage(c.userID)
		if err != nil {
			return err
		}
		if err := validateStructuredStorageQuotaWithPolicy(usage, "canvas", true, int64(len(raw)), c.policy.Resource); err != nil {
			return err
		}
		if _, err := domain.UpsertUserCanvasProject(c.userID, raw); err != nil {
			return err
		}
		projectID, _ := project["id"].(string)
		saved, err := domain.UserCanvasProject(c.userID, projectID)
		if err != nil {
			return err
		}
		var item canvastransfer.Document
		_ = json.Unmarshal(saved, &item)
		c.resultPayload.Projects = append(c.resultPayload.Projects, item)
	}
	return nil
}

func (c *canvasTransferCommitState) finishRecord(tx *repository.Repository, record *model.CanvasTransferImport) error {
	if len(c.pins) > 0 {
		if err := tx.ReleaseResourceObjectPins(c.userID, c.pins); err != nil {
			return err
		}
	}
	record.Status = "succeeded"
	savedResult := transferJSON(c.resultPayload)
	compact := transferJSON(compactTransferSnapshot(c.snapshot))
	if err := validateTransferMetadataLimit(tx, c.userID, int64(len(savedResult)+len(compact)+2-len(record.SnapshotJSON)-len(record.IdentityJSON)-len(record.ResultJSON))); err != nil {
		return err
	}
	record.ResultJSON = savedResult
	record.IdentityJSON = "{}"
	record.SnapshotJSON = compact
	record.ResourcesJSON = "{}"
	record.Error = ""
	record.ErrorReason = ""
	return tx.UpdateCanvasTransferImport(record)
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
