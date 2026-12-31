package repository

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
)

const APICallLogResourceReferenceKind = "请求生成内容"

// apiCallLogReferencePrefilterChunk 限制单条查询里 LIKE 条件数量，兼容 SQLite 参数上限。
const apiCallLogReferencePrefilterChunk = 100

// Snapshot references are owned by the log, so normal log retention/deletion
// releases them without retaining credentials or a second resource index.
func (r *Repository) APICallLogResourceReferences(userID string, resourceIDs []string) ([]ResourceDirectReference, error) {
	result := []ResourceDirectReference{}
	if len(resourceIDs) == 0 {
		return result, nil
	}
	candidates := make(map[string]bool, len(resourceIDs))
	escaper := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	patterns := make([]string, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		if candidates[id] {
			continue
		}
		candidates[id] = true
		patterns = append(patterns, "%"+escaper.Replace(`"`+id+`"`)+"%")
	}
	// 添加资源删除时 userID 为空。先在 SQL 里用 LIKE 预筛候选日志，
	// 避免在大日志表上逐条解析全部视频请求的超大 JSON。
	var logs []model.ApiCallLog
	seenLog := make(map[string]bool)
	for start := 0; start < len(patterns); start += apiCallLogReferencePrefilterChunk {
		end := start + apiCallLogReferencePrefilterChunk
		if end > len(patterns) {
			end = len(patterns)
		}
		conditions := make([]string, 0, end-start)
		args := make([]any, 0, end-start)
		for _, pattern := range patterns[start:end] {
			conditions = append(conditions, `generation_content_json LIKE ? ESCAPE '\'`)
			args = append(args, pattern)
		}
		query := r.db.Select("id", "generation_content_json").
			Where("capability = ? AND request_kind = ? AND generation_content_json <> ''", "video", "create")
		if userID != "" {
			query = query.Where("user_id = ?", userID)
		}
		var batch []model.ApiCallLog
		if err := query.Where("("+strings.Join(conditions, " OR ")+")", args...).Find(&batch).Error; err != nil {
			return result, err
		}
		for _, log := range batch {
			if !seenLog[log.ID] {
				seenLog[log.ID] = true
				logs = append(logs, log)
			}
		}
	}
	for _, log := range logs {
		var snapshot struct {
			Version    int `json:"version"`
			References []struct {
				ResourceID string `json:"resourceId"`
			} `json:"references"`
		}
		if len(log.GenerationContentJSON) > 256<<10 || json.Unmarshal([]byte(log.GenerationContentJSON), &snapshot) != nil || snapshot.Version != 1 {
			continue
		}
		seen := map[string]bool{}
		for _, ref := range snapshot.References {
			if candidates[ref.ResourceID] && !seen[ref.ResourceID] {
				result = append(result, ResourceDirectReference{Kind: APICallLogResourceReferenceKind, ID: log.ID, Title: "视频请求原始媒体", ResourceID: ref.ResourceID})
				seen[ref.ResourceID] = true
			}
		}
	}
	return result, nil
}

func (r *Repository) HasArkPrivateAssetResourceBinding(userID, resourceID, arkAssetID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.ArkPrivateAssetBinding{}).Where("user_id = ? AND resource_id = ? AND ark_asset_id = ? AND status = ?", userID, resourceID, arkAssetID, "active").Count(&count).Error
	return count > 0, err
}
