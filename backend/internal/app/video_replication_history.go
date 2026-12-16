package app

import (
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// Re-analysis keeps the project ID and the previous output rows. /start clears
// the plan before analysis but does not replace the old storyboard until success.
// During that gap even an exact match on the old shot IDs is not a current result.
func replicationAnalysisOwnsStatus(project *model.VideoReplicationProject, p VideoReplicationParameters) bool {
	if !p.Auto || videoReplicationWorkspace(p) != "video" || !replacementRequired(project.VideoType, p) {
		return false
	}
	switch project.Status {
	case model.VideoReplicationStatusAnalyzing:
		return true
	case model.VideoReplicationStatusAnalyzed, model.VideoReplicationStatusFailed:
		return strings.TrimSpace(project.PlanJSON) == "" && project.PlanConfirmedAt == nil
	}
	return false
}

// Use the same generation boundary for synchronization and the public view.
// Leave all records intact, including versions from before run links existed.
func currentReplicationOutputs(project *model.VideoReplicationProject, runs []model.VideoReplicationShotRun, outputs []model.VideoReplicationOutput) []model.VideoReplicationOutput {
	if len(outputs) == 0 {
		return outputs
	}
	p := videoReplicationParameters(project)
	if !p.Auto || videoReplicationWorkspace(p) != "video" || !replacementRequired(project.VideoType, p) {
		return outputs
	}
	if replicationAnalysisOwnsStatus(project, p) {
		return nil
	}
	var analysis struct {
		AnalyzedAt time.Time `json:"analyzedAt"`
	}
	_ = json.Unmarshal([]byte(project.AnalysisJSON), &analysis)
	// PostgreSQL stores timestamps to microsecond precision.
	since := analysis.AnalyzedAt.Truncate(time.Microsecond)
	shots := map[string]bool{}
	if board := videoReplicationStoryboard(project); board != nil {
		for _, shot := range board.Shots {
			if shot.ID != "" {
				shots[shot.ID] = true
			}
		}
	}
	previous := map[string]bool{}
	for _, run := range runs {
		if run.Kind == "voice" || run.Kind == viralReferenceRunKind {
			continue
		}
		// Native runs share one synthetic shot ID across all storyboards.
		if run.ShotID == videoReplicationNativeShotID {
			previous[run.ID] = !run.CreatedAt.IsZero() && run.CreatedAt.Before(since)
		} else if len(shots) > 0 && run.ShotID != "" {
			previous[run.ID] = !shots[run.ShotID]
		}
	}
	current := make([]model.VideoReplicationOutput, 0, len(outputs))
	for _, output := range outputs {
		if !output.CreatedAt.IsZero() && output.CreatedAt.Before(since) {
			continue
		}
		var ids []string
		old := false
		if output.RunIDsJSON != "" && json.Unmarshal([]byte(output.RunIDsJSON), &ids) == nil {
			for _, id := range ids {
				if previous[id] {
					old = true
					break
				}
			}
		}
		if !old {
			current = append(current, output)
		}
	}
	return current
}
