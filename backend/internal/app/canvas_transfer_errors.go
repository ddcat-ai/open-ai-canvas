package app

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
)

func transferResourceError(err error) error {
	var message, reason string
	switch {
	case errors.Is(err, repository.ErrTransferResourcePending):
		reason, message = "transfer_resource_pending", "素材尚未上传完成，请等待完成后重试"
	case errors.Is(err, repository.ErrResourceObjectNotTransferable):
		reason, message = "transfer_requires_portable", "素材保存在个人存储中，请改用完整导出"
	case errors.Is(err, repository.ErrResourceObjectStorageUnknown):
		reason, message = "transfer_storage_unresolved", "无法确认素材的托管归属，请重新上传或替换素材后重试；原文件可读时也可尝试完整导出"
	case errors.Is(err, repository.ErrResourceObjectOffloadPending):
		reason, message = "transfer_resource_pending", "素材正在补传到平台存储，请等待完成后重试"
	case errors.Is(err, repository.ErrResourceObjectUnavailable), errors.Is(err, gorm.ErrRecordNotFound):
		reason, message = "transfer_resource_unavailable", "素材已失效或正在回收，请重新上传或替换该素材"
	default:
		return transferReadError(err, "素材")
	}
	result := kernel.NewAppError(409, message)
	result.Reason, result.Cause = kernel.ErrorReason(reason), err
	return result
}

func transferReadError(err error, kind string) error {
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		return err
	}
	result := kernel.WrapAppError(500, fmt.Sprintf("读取导出%s失败，请稍后重试；若持续失败请联系管理员", kind), err)
	result.Reason = "transfer_read_failed"
	return result
}

func transferExportError(err error) error {
	var dependency *canvastransfer.DependencyError
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		copy := *appErr
		copy.Cause = err
		if errors.As(err, &dependency) {
			copy.Message = dependency.Label + "：" + appErr.Message
			copy.Details = map[string]any{"resourceId": dependency.ResourceID, "nodeId": dependency.NodeID, "path": dependency.Path}
		}
		return &copy
	}
	return transferError(409, "transfer_dependency_unavailable", err.Error())
}
