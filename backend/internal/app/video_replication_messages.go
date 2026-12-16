package app

import (
	"strings"

	"yingce/backend/internal/model"
)

// Map diagnostics on the response copy, after sync and verdict processing.
// Historical jobs keep their original error and never need a data migration.
func replicationPublicMessages(project *model.VideoReplicationProject) {
	project.Error = replicationPublicMessage(project.Error)
	if project.Status == model.VideoReplicationStatusAnalyzing {
		// A progress message about a timed out attempt is not a terminal error.
		project.Stage = sanitizeUserVisibleError(project.Stage)
	} else {
		project.Stage = replicationPublicMessage(project.Stage)
	}
	project.PauseReason = replicationPublicMessage(project.PauseReason)
}

func replicationPublicMessage(raw string) string {
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	timeout := strings.Contains(lower, "超时") || strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "timed out")
	if timeout && (strings.Contains(raw, "素材与原片") || strings.Contains(raw, "素材匹配")) {
		return "素材匹配超时，尚未提交视频生成。请稍后重试。"
	}
	if friendly := videoReplicationFriendlyError(raw); friendly != strings.TrimSpace(raw) {
		return friendly
	}
	if strings.Contains(raw, "；上游：") || taskErrorInfrastructurePattern.MatchString(raw) ||
		taskErrorNetworkPattern.MatchString(raw) || safeTaskDiagnosticMessage(raw) != truncateRunes(strings.TrimSpace(raw), 240) {
		if timeout {
			return "模型响应超时，请稍后重试。"
		}
		if hint := actionableUpstreamReason(raw); hint != "" {
			return hint
		}
		return "模型服务暂时不可用，请稍后重试。"
	}
	return sanitizeUserVisibleError(raw)
}
