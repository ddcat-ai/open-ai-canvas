package app

import (
	"encoding/json"
	"time"

	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/repository"
)

// RefreshCanvasTransferTarget 是用户显式重试后的版本确认，不自动覆盖首次提交的冲突。
func (s *Service) RefreshCanvasTransferTarget(userID, id string, target canvastransfer.Target, teamID ...string) (CanvasTransferImportStatus, error) {
	var result CanvasTransferImportStatus
	scope, err := s.canvasTransferScope(userID, teamID)
	if err != nil {
		return result, err
	}
	userID = scope.ownerKey
	if err := s.RequireStorageWritable(userID); err != nil {
		return result, err
	}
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
			return BadAuthRequest("导入会话已取消或过期")
		}
		var before canvastransfer.Target
		if err = json.Unmarshal([]byte(record.TargetJSON), &before); err != nil {
			return err
		}
		if target.CanvasID == "" || target.CanvasID != before.CanvasID || target.Revision == nil {
			return BadAuthRequest("重试只能确认原目标画布的最新版本")
		}
		if err := tx.LockCanvasMutation(userID, target.CanvasID); err != nil {
			return err
		}
		project, err := tx.CanvasProjectForUser(userID, target.CanvasID)
		if err != nil {
			return NotFound("目标画布不存在")
		}
		if project.Revision != *target.Revision {
			return transferError(409, "transfer_target_conflict", "目标画布已再次变化，请保存后重试")
		}
		before.Revision = target.Revision
		record.TargetJSON = transferJSON(before)
		record.Status = "prepared"
		record.Error = ""
		record.ErrorReason = ""
		if err := tx.UpdateCanvasTransferImport(record); err != nil {
			return err
		}
		result, err = transferState(record)
		return err
	})
	return result, err
}

func (s *Service) CanvasTransferFileUploadLimit() (int64, error) {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return 0, err
	}
	return megabytes(policy.Resource.ResourceUploadMB), nil
}

func validateTransferMetadataLimit(repo *repository.Repository, userID string, additional int64) error {
	used, err := repo.CanvasTransferMetadataBytes(userID)
	if err != nil {
		return err
	}
	if used+additional > 128<<20 {
		return transferError(403, "transfer_quota_exceeded", "迁移缓存超过 128 MB，请关闭旧导出包或取消未完成的导入")
	}
	return nil
}

func compactTransferSnapshot(snapshot canvastransfer.Snapshot) canvastransfer.Snapshot {
	result := canvastransfer.Snapshot{Projects: []canvastransfer.Document{}, Assets: []canvastransfer.Asset{}, Files: snapshot.Files}
	for _, project := range snapshot.Projects {
		result.Projects = append(result.Projects, canvastransfer.Document{"id": project["id"], "title": project["title"]})
	}
	return result
}
