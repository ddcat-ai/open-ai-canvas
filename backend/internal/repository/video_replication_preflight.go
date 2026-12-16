package repository

import (
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/model"
)

// Only one retry can transition the same failed revision.
// The regular auto lease and re-quote still run before any video is submitted.
func (r *Repository) ResumeVideoReplicationPreflight(prev, next *model.VideoReplicationProject, batchKey string) (bool, error) {
	now := time.Now().UTC()
	q := r.db.Model(&model.VideoReplicationProject{}).
		Where("id = ? AND user_id = ? AND status = ? AND paused = ? AND error = ?", prev.ID, prev.UserID, model.VideoReplicationStatusFailed, false, prev.Error).
		Where("parameters_json = ? AND storyboard_revision = ? AND analysis_json = ? AND prompt = ? AND video_type = ?", prev.ParametersJSON, prev.StoryboardRevision, prev.AnalysisJSON, prev.Prompt, prev.VideoType).
		Where("(auto_lease_until IS NULL OR auto_lease_until < ?) AND (analysis_lease_until IS NULL OR analysis_lease_until < ?)", now, now).
		Where("storyboard_json = ?", prev.StoryboardJSON)
	if batchKey == "" {
		q = q.Where("NOT EXISTS (SELECT 1 FROM video_replication_shot_runs WHERE project_id = ?)", prev.ID)
	} else {
		prefix := batchKey + ":"
		q = q.Where("plan_json = ''").
			Where("(SELECT status FROM video_replication_outputs WHERE project_id = ? AND user_id = ? ORDER BY created_at DESC LIMIT 1) = 'quality_failed'", prev.ID, prev.UserID).
			Where("NOT EXISTS (SELECT 1 FROM video_replication_outputs WHERE project_id = ? AND status NOT IN ('quality_failed','succeeded','failed','cancelled'))", prev.ID).
			Where("NOT EXISTS (SELECT 1 FROM video_replication_shot_runs WHERE project_id = ? AND (status NOT IN ('succeeded','failed','cancelled') OR substr(idempotency_key,1,?) = ?))", prev.ID, len(prefix), prefix)
	}
	result := q.Updates(map[string]any{"status": model.VideoReplicationStatusAnalyzed, "stage": "正在核对已保存的方案并提交生成", "error": "", "updated_at": now, "progress": 100,
		"parameters_json": next.ParametersJSON, "analysis_json": next.AnalysisJSON, "storyboard_json": next.StoryboardJSON, "storyboard_revision": gorm.Expr("storyboard_revision + 1"), "execution_json": "", "plan_json": "", "plan_confirmed_at": nil, "pause_reason": ""})
	return result.RowsAffected == 1, result.Error
}
