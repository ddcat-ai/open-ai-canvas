package app

import (
	"strings"

	"yingce/backend/internal/model"
)

// formatDramaUserError 把后端技术报错或上游原始故障翻译为面向创作者的清晰文案，
// 避免在主界面暴露“JSON”“Unmarshal”“HTTP 524”“原任务”“synopsis”等开发者术语；
// 原始诊断详情仍完整保留在作业历史（JobDetailModal）中供排查。
func formatDramaUserError(raw string, kind string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	// 已经面向创作者说明的明确业务指引直接保留（预算、积分、时长档位、画幅限制、模型配置等）。
	for _, keep := range []string{
		"预算", "积分", "画幅", "分辨率", "至少需要", "时长上限", "未附图", "手写",
		"定稿台词", "原文已修改", "素材类型已修改", "已被删除", "角色本体", "重新选择参考",
		"声音样本", "正在自动", "请换模型", "联系管理员", "安全审核", "安全规范",
		"通道较繁忙", "未能完成整理", "自动切换备用模型",
	} {
		if strings.Contains(text, keep) && !strings.Contains(text, "JSON") && !strings.Contains(text, "json") {
			return text
		}
	}

	lower := strings.ToLower(text)

	// 1. 内容安全审核拦截
	if strings.Contains(lower, "content_policy") || strings.Contains(lower, "sensitive_words") ||
		strings.Contains(lower, "content_filter") || strings.Contains(lower, "safety") ||
		strings.Contains(text, "敏感") || strings.Contains(text, "审核未通过") || strings.Contains(text, "违规") {
		if kind == "cast_failed" || kind == "images" {
			return "该角色或场景的画面描述触发了模型安全规范，请调整外观描述或换用其他图片模型后重试"
		}
		return "画面描述触发了模型安全规范，建议温和改写镜头描述或换用其他模型后重试"
	}

	// 2. LLM 非 JSON / 格式损坏 / 空返回
	if strings.Contains(text, "JSON") || strings.Contains(lower, "json") ||
		strings.Contains(text, "解析失败") || strings.Contains(text, "格式异常") ||
		strings.Contains(text, "格式错误") || strings.Contains(text, "没有返回文本") ||
		strings.Contains(text, "没有可用镜头") || strings.Contains(text, "没有识别到角色") ||
		strings.Contains(text, "技能选章") || strings.Contains(lower, "unmarshal") ||
		strings.Contains(lower, "invalid character") {
		switch kind {
		case "bible", "paused":
			return "作品设定整理受模型输出波动影响未能完成，点「重试」可重新整理，或换用更稳定的文本模型"
		case "plan":
			return "分集大纲整理受模型输出波动影响未能完成，点「重试」可继续，或在设置中改用按章分集"
		case "episode_error", "script":
			return "本集剧本分镜受模型输出波动影响未能完成整理，点「重试」或换用其他文本模型即可恢复"
		case "prompt":
			return "本段视频提示词受模型输出波动影响未能生成完整内容，点「重试」或换用其他文本模型"
		default:
			return "生成结果格式受模型波动影响，点「重试」可自动重新生成，或切换更稳定的模型"
		}
	}

	// 3. 限流 / 拥堵 / 上游 5xx / 超时 / 断连
	if strings.Contains(lower, "429") || strings.Contains(lower, "rate_limit") || strings.Contains(lower, "too many requests") || strings.Contains(text, "限流") || strings.Contains(text, "繁忙") {
		return "当前生成通道较拥挤，自动重试尚未恢复，请稍后点「重试」或切换备用模型"
	}
	if strings.Contains(lower, "502") || strings.Contains(lower, "503") || strings.Contains(lower, "504") ||
		strings.Contains(lower, "524") || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "connection reset") || strings.Contains(lower, "eof") || strings.Contains(text, "超时") ||
		strings.Contains(text, "不可达") || strings.Contains(text, "断开") {
		return "生成服务响应超时或出现临时波动，请点「重试」继续，或切换其他可用模型"
	}

	// 4. 通用上游失败 / 去掉生硬前缀
	cleaned := strings.TrimPrefix(text, "作品改编失败：")
	cleaned = strings.ReplaceAll(cleaned, "，请查看原任务或重新改编本集", "，点「重试」可重新生成")
	if strings.Contains(lower, "task_failed") || strings.Contains(lower, "internal error") || strings.Contains(lower, "upstream") {
		return "模型服务临时异常导致本次生成未完成，请点「重试」或更换模型"
	}
	return cleaned
}

// isDramaContentPolicyFailure 判断上游失败是否属于内容安全拦截。
func isDramaContentPolicyFailure(task *model.Task, call model.ApiCallLog) bool {
	code := strings.ToLower(strings.TrimSpace(call.ErrorCode))
	switch code {
	case "content_policy", "content_policy_violation", "sensitive_words_detected", "safety", "content_filter":
		return true
	}
	if task == nil {
		return false
	}
	lower := strings.ToLower(task.Error)
	return strings.Contains(lower, "content_policy") || strings.Contains(lower, "sensitive_words") ||
		strings.Contains(lower, "content_filter") || strings.Contains(lower, "safety") ||
		strings.Contains(task.Error, "敏感词") || strings.Contains(task.Error, "安全审核")
}
