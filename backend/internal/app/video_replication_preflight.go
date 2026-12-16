package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

func replicationPlanningRetry(project *model.VideoReplicationProject) bool {
	return project.Status == model.VideoReplicationStatusFailed && !project.Paused && project.PlanJSON == "" &&
		strings.HasPrefix(project.Error, "分段规划失败：素材与原片的关系未能确认：") &&
		strings.Contains(project.Error, "商品可见面与原片记录不符") && strings.HasSuffix(project.Error, "尚未提交视频生成")
}

func replicationRetryFingerprint(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:16])
}

func replicationAutoGenerationKey(a *VideoReplicationAnalysis, p VideoReplicationParameters) string {
	if p.SubmissionID != "" && a.ReusedForSubmission == replicationRetryFingerprint(p.SubmissionID) {
		return "auto-resume-" + a.ReusedForSubmission
	}
	return "auto-" + replicationRetryFingerprint(a.PlanDigest+"|"+a.AnalyzedAt.Format(time.RFC3339Nano))
}

// A generation stopped at the preflight gate has already paid for analysis.
// Recheck the stored evidence locally. Do not spend another analysis fee, and
// never carry an old quote or an old task authorization across submissions.
func replicationPreflightRetry(project *model.VideoReplicationProject, assets []model.VideoReplicationAsset, raw string) (*model.VideoReplicationProject, error) {
	next := *project
	next.ParametersJSON = raw
	p := videoReplicationParameters(&next)
	a, board := videoReplicationSavedAnalysis(project), videoReplicationStoryboard(project)
	reuse := replicationPlanningRetry(project)
	if project.Status != model.VideoReplicationStatusFailed || (!reuse && project.Error != replicationStaleMaterials) || project.Paused ||
		!p.Auto || p.MaxVideoTasks < 1 || (reuse && (p.SubmissionID == videoReplicationParameters(project).SubmissionID || p.AutoEstimate <= 0)) ||
		!fixedReplicationDuration(p) || !replicationPhysicalRequired(project.VideoType, p) || p.ConfirmFirst || p.SubmissionID == "" ||
		p.AutoScope == "" || p.AutoScope != replicationAutoScope(&next, p, assets) || a == nil || board == nil ||
		a.PlanDigest != videoReplicationPlanDigest(&next, assets) || a.MediaDigest != videoReplicationAnalysisDigest(assets, p) || !replicationProfilesComplete(a, assets) {
		return nil, BadAuthRequest("当前方案与素材或生成设置不一致，请重新分析。未扣除新的分析费用")
	}
	if err := checkWholeReplication(p, assets, board); err != nil {
		return nil, err
	}
	if err := checkReplicationPhysicalSubmission(&next, p, board, assets); err != nil {
		return nil, err
	}
	// Rebind machine-authored poses to the recorded source cuts. Never change
	// user directions, speech, selected assets or shot timing on resume.
	rebind := !reuse && project.VideoType == VideoReplicationTypeProduct && strings.TrimSpace(project.Prompt) == "" && project.StoryboardRevision == 1
	if rebind {
		v := a.Videos[0]
		spans := wholeReplicationSegments(v, p)
		alignReplicationSourceViews(v, spans, a.Structure, replicationFunctionProfile(a), p, "")
		reconcileReplicationPerformance(v, spans, a.Structure, a.Product, p, "")
		applyReplicationOrderedPerformance(a, spans, board)
	}
	if reuse {
		if err := validateVideoReplicationTaskCount(p, len(board.Shots)); err != nil {
			return nil, err
		}
		a.ReusedForSubmission = replicationRetryFingerprint(p.SubmissionID)
		for i := range board.Shots {
			board.Shots[i].ID = "shot_" + strings.ReplaceAll(newID(), "-", "")[:12]
		}
	}
	if rebind || reuse {
		if (board.Subtitles || board.SubtitlesAdapted) && !videoReplicationHasSubtitles(a) {
			hasStandaloneSubtitle := false
			for _, shot := range board.Shots {
				sub := strings.TrimSpace(shot.Subtitle)
				if sub != "" && sub != strings.TrimSpace(shot.Voiceover) {
					hasStandaloneSubtitle = true
					break
				}
			}
			if !hasStandaloneSubtitle {
				board.Subtitles = false
				board.SubtitlesAdapted = false
			}
		}
		analysisJSON, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		storyboardJSON, err := json.Marshal(board)
		if err != nil {
			return nil, err
		}
		next.AnalysisJSON, next.StoryboardJSON = string(analysisJSON), string(storyboardJSON)
		if err := checkReplicationPhysicalSubmission(&next, p, board, assets); err != nil {
			return nil, err
		}
	}
	return &next, nil
}

func (s *Service) resumeReplicationAfterPreflight(project *model.VideoReplicationProject, assets []model.VideoReplicationAsset, raw string) (*VideoReplicationProjectView, error) {
	next, err := replicationPreflightRetry(project, assets, raw)
	if err != nil {
		return nil, err
	}
	return s.claimReplicationPreflight(project, next, "")
}

func (s *Service) claimReplicationPreflight(project, next *model.VideoReplicationProject, batchKey string) (*VideoReplicationProjectView, error) {
	ok, err := s.repo.ResumeVideoReplicationPreflight(project, next, batchKey)
	if err != nil {
		return nil, err
	}
	if ok {
		go s.continueVideoReplicationAuto(project.UserID, project.ID)
	} else if current, err := s.repo.VideoReplicationProject(project.UserID, project.ID); err != nil || videoReplicationParameters(current).SubmissionID != videoReplicationParameters(next).SubmissionID {
		return nil, BadAuthRequest("项目状态已变化，请刷新后查看，未重复提交")
	}
	return s.VideoReplicationProject(project.UserID, project.ID)
}
