package app

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func agentChannelAdministrator(repo *repository.Repository, userID string) (*model.User, error) {
	actor, err := agentWorkspaceActor(repo, userID)
	if err != nil {
		return nil, err
	}
	return actor, (&Service{repo: repo}).RequireAdmin(actor)
}

func cloudAgentAdminChannelRead(repo *repository.Repository, userID string, _ *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	if _, err := agentChannelAdministrator(repo, userID); err != nil {
		return nil, err
	}
	var args agentDirectoryQuery
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if err := args.normalize(); err != nil {
		return nil, err
	}
	rows, total, err := repo.AdminSystemChannels(args.Search, "", 20, (args.Page-1)*20)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		items = append(items, map[string]any{"channelId": row.ID, "name": row.Name, "enabled": row.Enabled, "concurrencyLimit": row.ConcurrencyLimit, "sortOrder": row.SortOrder, "expectedUpdatedAt": row.UpdatedAt})
	}
	return map[string]any{"channels": items, "total": total, "page": args.Page}, nil
}

type agentChannelPatch struct {
	ChannelID         string    `json:"channelId"`
	ExpectedUpdatedAt time.Time `json:"expectedUpdatedAt"`
	Name              *string   `json:"name"`
	Enabled           *bool     `json:"enabled"`
	ConcurrencyLimit  *int      `json:"concurrencyLimit"`
	SortOrder         *int      `json:"sortOrder"`
}

func parseAgentChannelPatch(call cloudAgentCall) (agentChannelPatch, error) {
	var args agentChannelPatch
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return args, cloudAgentJSONArgumentError(err)
	}
	if err := validateCloudAgentID(args.ChannelID, "渠道 ID", 80); err != nil {
		return args, err
	}
	if args.ExpectedUpdatedAt.IsZero() {
		return args, BadAuthRequest("请先读取渠道的编辑版本")
	}
	if args.Name != nil && (strings.TrimSpace(*args.Name) == "" || utf8.RuneCountInString(*args.Name) > 100) {
		return args, BadAuthRequest("渠道名应为 1–100 个字")
	}
	if args.ConcurrencyLimit != nil && (*args.ConcurrencyLimit < 0 || *args.ConcurrencyLimit > maxChannelConcurrencyLimit) {
		return args, BadAuthRequest("并发应为 0–999，0 表示跟随全局")
	}
	if args.SortOrder != nil {
		if err := validateChannelSortOrder(*args.SortOrder); err != nil {
			return args, err
		}
	}
	return args, nil
}

func agentChannelChanges(repo *repository.Repository, args agentChannelPatch) (*model.ModelChannel, cloudAgentApprovalPreview, error) {
	var preview cloudAgentApprovalPreview
	row, err := repo.AdminSystemChannel(args.ChannelID)
	if err != nil {
		return nil, preview, err
	}
	if !row.UpdatedAt.Equal(args.ExpectedUpdatedAt) {
		return nil, preview, creationConflict("渠道已变更，请重新读取后提交审批")
	}
	item := cloudAgentApprovalPreviewItem{Operation: "update_channel", NodeTitle: row.Name, NodeTypeLabel: "系统渠道", Summary: row.ID}
	change := func(label string, before, after any) {
		item.Fields = append(item.Fields, label)
		item.Details = append(item.Details, fmt.Sprintf("%s　%v → %v", label, before, after))
	}
	if args.Name != nil && strings.TrimSpace(*args.Name) != row.Name {
		name := strings.TrimSpace(*args.Name)
		change("名称", row.Name, name)
		row.Name = name
	}
	if args.Enabled != nil && *args.Enabled != row.Enabled {
		labels := map[bool]string{true: "启用", false: "停用"}
		change("状态", labels[row.Enabled], labels[*args.Enabled])
		row.Enabled = *args.Enabled
	}
	if args.ConcurrencyLimit != nil && *args.ConcurrencyLimit != row.ConcurrencyLimit {
		change("并发（0 跟随全局）", row.ConcurrencyLimit, *args.ConcurrencyLimit)
		row.ConcurrencyLimit = *args.ConcurrencyLimit
	}
	if args.SortOrder != nil && *args.SortOrder != row.SortOrder {
		change("排序", row.SortOrder, *args.SortOrder)
		row.SortOrder = *args.SortOrder
	}
	if len(item.Fields) == 0 {
		return nil, preview, BadAuthRequest("没有需要保存的渠道变更")
	}
	preview = cloudAgentApprovalPreview{Kind: "admin_channel", Title: "修改系统模型渠道", Description: "此变更影响使用该渠道的用户与后续任务。", Items: []cloudAgentApprovalPreviewItem{item}}
	return row, preview, nil
}

func previewAgentChannelUpdate(repo *repository.Repository, userID string, _ *CloudAgentPageContext, call cloudAgentCall, _ *Service) (cloudAgentApprovalPreview, error) {
	if _, err := agentChannelAdministrator(repo, userID); err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	args, err := parseAgentChannelPatch(call)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	_, preview, err := agentChannelChanges(repo, args)
	return preview, err
}

func applyAgentChannelUpdate(repo *repository.Repository, userID string, _ *CloudAgentPageContext, call cloudAgentCall, _ *Service) (any, error) {
	args, err := parseAgentChannelPatch(call)
	if err != nil {
		return nil, err
	}
	var receipt map[string]any
	err = repo.Transaction(func(tx *repository.Repository) error {
		if _, err := agentChannelAdministrator(tx, userID); err != nil {
			return err
		}
		if err := tx.LockChannelConfiguration(userID, []string{args.ChannelID}); err != nil {
			return err
		}
		actor, err := agentChannelAdministrator(tx, userID)
		if err != nil {
			return err
		}
		row, preview, err := agentChannelChanges(tx, args)
		if err != nil {
			return err
		}
		if err := tx.SaveSystemChannelVersion(row, args.ExpectedUpdatedAt); errors.Is(err, repository.ErrTaskStateConflict) {
			return creationConflict("渠道已变更，请重新读取后提交审批")
		} else if err != nil {
			return err
		}
		if err := (&Service{repo: tx}).appendAdminAudit(actor, "agent.channel.update", "channel", row.ID, "小影审批修改系统渠道", preview.Items); err != nil {
			return err
		}
		preview.Status = "applied"
		receipt = map[string]any{"title": row.Name, "channelId": row.ID, "preview": preview}
		return nil
	})
	return receipt, err
}
