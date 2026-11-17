package repository

import (
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// Viral writes share the existing revision and refuse mutation while generation
// is active. JSON updates need no schema migration and never touch replace rows.
func (r *Repository) UpdateViralVideoProject(userID, id string, revision int, values map[string]any) (bool, error) {
	values["updated_at"], values["storyboard_revision"] = time.Now(), revision+1
	res := r.db.Model(&model.VideoReplicationProject{}).
		Where("id = ? AND user_id = ? AND video_type = ? AND storyboard_revision = ? AND status NOT IN ?", id, userID, "viral", revision, []string{model.VideoReplicationStatusAnalyzing, model.VideoReplicationStatusGenerating, model.VideoReplicationStatusComposing}).
		Where("NOT EXISTS (SELECT 1 FROM video_replication_shot_runs WHERE project_id = ? AND status IN ?)", id, []string{model.VideoReplicationRunSubmitting, model.VideoReplicationRunQueued, model.VideoReplicationRunRunning}).Updates(values)
	return res.RowsAffected == 1, res.Error
}

func (r *Repository) ClaimViralVideoAnalysis(userID, id string, revision int, lease time.Time, analysisJSON, stage string) (bool, error) {
	return r.UpdateViralVideoProject(userID, id, revision, map[string]any{
		"status": model.VideoReplicationStatusAnalyzing, "stage": stage, "progress": 5, "error": "", "analysis_json": analysisJSON,
		"storyboard_json": "", "plan_json": "", "plan_confirmed_at": nil, "analysis_lease_until": lease,
	})
}

func (r *Repository) InvalidateViralVideoPlan(userID, id, analysisJSON string) error {
	return r.db.Model(&model.VideoReplicationProject{}).Where("id = ? AND user_id = ? AND video_type = ?", id, userID, "viral").Updates(map[string]any{
		"plan_json": "", "plan_confirmed_at": nil, "storyboard_json": "", "storyboard_revision": gorm.Expr("storyboard_revision + 1"), "updated_at": time.Now(),
		"analysis_json": analysisJSON, "status": model.VideoReplicationStatusDraft, "stage": "素材已变更，请重新识别商品", "progress": 0, "error": "",
	}).Error
}
