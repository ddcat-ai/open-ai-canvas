package app

import (
	"strings"

	agenttool "yingce/backend/internal/agent/tool"
)

type cloudAgentActionContract struct {
	RequiredTool string `json:"requiredTool,omitempty"`
	Label        string `json:"label,omitempty"`
}

func cloudAgentActionContractFor(prompt string, page *CloudAgentPageContext) cloudAgentActionContract {
	text := strings.Join(strings.Fields(strings.TrimSpace(prompt)), "")
	if text == "" {
		return cloudAgentActionContract{}
	}
	if cloudAgentActionContractQuestion(text) || cloudAgentActionContractNegated(text) {
		return cloudAgentActionContract{}
	}
	if cloudAgentActionContractDirectDramaWrite(text) {
		return cloudAgentActionContract{RequiredTool: agenttool.DramaProjectCreate, Label: "把正文写入短剧制作台"}
	}
	if cloudAgentActionContractDirectDramaCreate(text) {
		return cloudAgentActionContract{RequiredTool: agenttool.DramaProjectCreate, Label: "创建短剧作品"}
	}
	if page != nil && page.Kind == "drama" && cloudAgentActionContractDirectEpisodeCreate(text) {
		return cloudAgentActionContract{RequiredTool: agenttool.DramaEpisodeCreate, Label: "新增短剧集"}
	}
	return cloudAgentActionContract{}
}

// cloudAgentActionContractForRun 按本 run 的真实可用性收口必需工具契约。
//
// cloudAgentActionContractFor 只看提示词与页面上下文，推导出的必需工具可能在本 run 根本
// 不可用：read_only 不给写工具、工具集不含、页面上下文不支持。留着这样的契约会让这一轮
// 注定失败或随机失败（模型碰巧去调那个工具才过），收尾闸（completeCloudAgentPiRun /
// runtime scheduler）会在模型没调用时把整轮判失败。
//
// 判定口径与发给模型的工具集同源（cloudAgentToolAllowed → cloudAgentToolScope →
// agenttool.Policy.Allowed），因此「不可用」就是「模型这一轮拿不到这个工具」：
// 不可用时不设契约，该 run 本来就做不了这个操作，契约无意义。工具确实可用时契约原样保留，
// 必需工具治理不变。
func cloudAgentActionContractForRun(req CloudAgentRequest) cloudAgentActionContract {
	contract := cloudAgentActionContractFor(req.Prompt, req.PageContext)
	if contract.RequiredTool == "" {
		return contract
	}
	if !cloudAgentToolAllowed(req, contract.RequiredTool) {
		return cloudAgentActionContract{}
	}
	return contract
}

func cloudAgentActionContractQuestion(text string) bool {
	for _, marker := range []string{"能不能", "可不可以", "可以吗", "能否", "可否", "是否", "怎么", "如何", "为什么", "什么是", "了解", "介绍", "建议", "想法", "方向"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return strings.HasSuffix(text, "吗") || strings.HasSuffix(text, "？") || strings.HasSuffix(text, "?")
}

func cloudAgentActionContractNegated(text string) bool {
	for _, marker := range []string{
		"不要写入", "别写入", "不写入", "无需写入", "不用写入",
		"不要创建", "别创建", "不创建", "无需创建", "不用创建",
		"不要添加", "别添加", "不添加", "无需添加", "不用添加",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func cloudAgentActionContractDirectDramaWrite(text string) bool {
	if !strings.Contains(text, "短剧") || !strings.Contains(text, "写入") {
		return false
	}
	return strings.Contains(text, "制作台") || strings.Contains(text, "制作") || strings.Contains(text, "项目")
}

func cloudAgentActionContractDirectDramaCreate(text string) bool {
	if !strings.Contains(text, "短剧") {
		return false
	}
	if strings.Contains(text, "做成短剧") || strings.Contains(text, "导入短剧") || strings.Contains(text, "生成短剧") {
		return true
	}
	return strings.ContainsAny(text, "创建新建建立") && strings.Contains(text, "短剧")
}

func cloudAgentActionContractDirectEpisodeCreate(text string) bool {
	if !strings.ContainsAny(text, "新增添加新建增加写入加") || (!strings.Contains(text, "集") && !strings.Contains(text, "章")) {
		return false
	}
	return true
}

func cloudAgentActionContractSatisfied(state *cloudAgentRuntime) bool {
	if state == nil || state.Request.ActionContract.RequiredTool == "" {
		return true
	}
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") != "tool" {
			continue
		}
		call, ok := cloudAgentPageObservationCall(state, stringField(message, "tool_call_id"))
		if !ok || call.Function.Name != state.Request.ActionContract.RequiredTool {
			continue
		}
		var result map[string]any
		if decodeErr := decodeCloudAgentJSONObject(stringField(message, "content"), &result); decodeErr != nil || result == nil {
			continue
		}
		status := stringField(result, "status")
		if status == "applied" || status == "completed" || status == "success" || status == "succeeded" {
			return true
		}
	}
	return false
}

func cloudAgentRequiredActionNudge(state *cloudAgentRuntime) map[string]any {
	label := "完成用户要求的实际操作"
	tool := "目标工具"
	latest := ""
	if state != nil {
		if state.Request.ActionContract.Label != "" {
			label = state.Request.ActionContract.Label
		}
		if state.Request.ActionContract.RequiredTool != "" {
			tool = state.Request.ActionContract.RequiredTool
		}
		latest = state.Request.Prompt
	}
	return cloudAgentRuntimeMessage(cloudAgentRuntimeContext{
		Kind:              cloudAgentContextRequiredAction,
		PendingTitle:      label,
		Detail:            "用户要求完成真实页面或业务操作。请调用 " + tool + "，工具返回真实成功结果后再结束本轮。若缺少必要信息，请先向用户提问。",
		LatestUserMessage: latest,
	})
}

func cloudAgentPiRequiredActionNudge(state *cloudAgentRuntime) string {
	return stringField(cloudAgentRequiredActionNudge(state), "content")
}
