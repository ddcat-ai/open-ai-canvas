package app

import (
	"fmt"
	"strings"
	"yingce/backend/internal/viraldirector"
)

const viralNarrativeVersion = "2026-11-14.1"

type ViralNarrativeBeat struct {
	Role   string `json:"role"`
	Shot   int    `json:"shot"`
	Action string `json:"action"`
}

func normalizeViralNarrative(beats []ViralNarrativeBeat) []ViralNarrativeBeat {
	if len(beats) > 6 {
		beats = beats[:6]
	}
	beats = append([]ViralNarrativeBeat(nil), beats...)
	for i := range beats {
		beats[i].Role = videoReplicationClipRunes(strings.TrimSpace(beats[i].Role), 40)
		beats[i].Action = videoReplicationClipRunes(strings.Join(strings.Fields(beats[i].Action), " "), 400)
	}
	return beats
}

func viralNarrativeRule(format string) string {
	roles := viraldirector.Structure(format)
	if len(roles) == 0 {
		return ""
	}
	return "\n【本片叙事结构，优先于参考片和通用模板】" + strings.Join(roles, " → ") + "。先按此结构规划事件，再写镜头。输出顶层 narrative 数组，恰好三项，role 依次为上述三个原文标签，shot 为承载该事件的镜头序号（从1开始），action 写该镜头实际发生的具体行动与因果。首项指向首镜，末项指向实际兑现镜头，结尾回扣同一结果；序号非递减，极短片可共用镜头。不得只改标签、复述卖点或三项写同一动作；shots 对应镜头必须实际拍出这些事件。痛点解决的变化必须在同一可比较条件下观察，未核实的功效不能充当解决结果；可用真实使用便利、可见操作或明确待验证的演示，不编造疗效。"
}

func validateViralNarrative(script ViralScript, inputs *ViralScriptInputs) error {
	if inputs == nil || inputs.DirectorVersion < viralNarrativeVersion {
		return nil
	}
	roles := viraldirector.Structure(inputs.Format)
	if len(roles) == 0 {
		return nil
	}
	if len(script.Narrative) != len(roles) {
		return fmt.Errorf("%s脚本须包含完整叙事结构：%s", viralFormatLabel(inputs.Format), strings.Join(roles, " → "))
	}
	seen, previous := map[string]bool{}, 1
	for i, beat := range script.Narrative {
		key := strings.Join(strings.Fields(beat.Action), "")
		if beat.Role != roles[i] || beat.Shot < previous || beat.Shot < 1 || beat.Shot > len(script.Shots) || len([]rune(key)) < 6 || seen[key] {
			return fmt.Errorf("%s的「%s」须指向按顺序存在的镜头，并写出不同的具体行动", viralFormatLabel(inputs.Format), roles[i])
		}
		seen[key], previous = true, beat.Shot
	}
	if script.Narrative[0].Shot != 1 {
		return fmt.Errorf("叙事结构须从首镜展开")
	}
	return nil
}
