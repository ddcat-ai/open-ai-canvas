package app

import (
	"regexp"
	"strings"

	"yingce/backend/internal/model"
)

var videoReplicationTransportError = regexp.MustCompile(`(?i)(?:\b(?:post|get|put|patch|delete|head)\s+["']?https?://|\bdial (?:tcp|udp)\b|\bread tcp\b|\bwrite tcp\b|\bnet/http\b|\bproxyconnect\b)`)
var videoReplicationErrorCredential = regexp.MustCompile(`(?i)(?:\b(?:authorization|proxy-authorization|x-api-key|api[_-]?key|access[_-]?token|session[_-]?token|pass\x77ord|secret)\s*[:=]|\bbearer\s+\S+|\bsk-[a-z0-9]{8,})`)
var viralScriptErrorPhase = regexp.MustCompile(`^(?:全片结构规划|镜头 [0-9]{1,4}–[0-9]{1,4} 编写|完整脚本校验)(?:未通过)?[：:]`)

// Format both newly reported failures and persisted errors from older releases.
// Keep the known business step without exposing HTTP request URLs or sensitive headers.
func videoReplicationFriendlyError(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return ""
	}
	prefix, detail := "", message
	for _, step := range []string{"视频理解", "商品/模特识别", "分镜重构", "分段规划", "视频生成", "脚本生成", "生成", "成片合成", "合成", "分析"} {
		for _, colon := range []string{"：", ":"} {
			candidate := step + "失败" + colon
			if strings.HasPrefix(message, candidate) {
				prefix = step + "失败："
				detail = strings.TrimSpace(strings.TrimPrefix(message, candidate))
				break
			}
		}
		if prefix != "" {
			break
		}
	}
	if prefix == "脚本生成失败：" {
		if phase := viralScriptErrorPhase.FindString(detail); phase != "" {
			prefix += strings.TrimRight(phase, "：:") + "："
			detail = strings.TrimSpace(strings.TrimPrefix(detail, phase))
		}
	}
	lower := strings.ToLower(providerErrorURL.ReplaceAllString(detail, ""))
	var friendly string
	switch {
	case strings.Contains(lower, "cannot fetch content") || strings.Contains(lower, "did not respond"):
		friendly = "模型服务无法下载参考视频（访问超时），请稍后重试"
	case strings.Contains(lower, "too many images"):
		friendly = "参考视频画面数量超过模型单次上限，请缩短参考视频或减少参考视频数量后重试"
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "429"):
		friendly = "模型服务繁忙，请稍后重试"
	case strings.Contains(lower, "context deadline exceeded") || strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out"):
		friendly = "模型服务响应超时，请稍后重试"
	case strings.Contains(lower, "context canceled"):
		friendly = "模型请求已取消"
	case strings.Contains(lower, "no such host"):
		friendly = "模型服务地址无法解析，请联系管理员检查渠道配置"
	case strings.Contains(lower, "x509:") || strings.Contains(lower, "certificate"):
		friendly = "模型服务证书校验失败，请联系管理员检查渠道配置"
	case strings.Contains(lower, "eof") || strings.Contains(lower, "connection reset") || strings.Contains(lower, "broken pipe") || strings.Contains(lower, "连接提前关闭"):
		friendly = "与模型服务的连接中断，请稍后重试"
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "network is unreachable") || strings.Contains(lower, "no route to host"):
		friendly = "无法连接模型服务，请稍后重试或联系管理员检查渠道配置"
	case videoReplicationTransportError.MatchString(detail) || providerErrorURL.MatchString(detail) || videoReplicationErrorCredential.MatchString(detail):
		friendly = "模型服务请求失败，请稍后重试或联系管理员检查渠道配置"
	default:
		// Local validation and already-normalized provider errors remain actionable.
		return message
	}
	return prefix + friendly
}

func videoReplicationProjectUserErrors(project *model.VideoReplicationProject) {
	project.Error = videoReplicationFriendlyError(project.Error)
	project.Stage = videoReplicationFriendlyError(project.Stage)
	project.PauseReason = videoReplicationFriendlyError(project.PauseReason)
}
