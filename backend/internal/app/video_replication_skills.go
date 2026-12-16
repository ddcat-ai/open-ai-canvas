package app

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"regexp"
	"strings"
)

// Only reviewed files shipped inside the binary can supply instructions. A project,
// attachment, or model response cannot select a filesystem path or override a stage.
//
//go:embed replication_skills/replicate-*/SKILL.md
var replicationSkillFS embed.FS

var replicationSkillLibrary = loadReplicationSkills()

func loadReplicationSkills() map[string]map[string]string {
	lib := map[string]map[string]string{}
	for _, id := range []string{"product", "precise-product", "model", "precise-person", "face", "apparel", "background", "combination", "dance"} {
		raw, err := replicationSkillFS.ReadFile("replication_skills/replicate-" + id + "/SKILL.md")
		if err != nil {
			panic(err)
		}
		parts := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n## ")
		stages := map[string]string{}
		for _, part := range parts[1:] {
			title, body, _ := strings.Cut(part, "\n")
			stages[strings.TrimSpace(title)] = strings.TrimSpace(body)
		}
		for _, stage := range []string{"inspect", "plan", "generate", "review"} {
			if stages[stage] == "" {
				panic("invalid embedded replication skill: " + id + "/" + stage)
			}
		}
		lib[id] = stages
	}
	return lib
}

func replicationSkillIDs(videoType string, p VideoReplicationParameters) []string {
	if !replacementRequired(videoType, p) || videoReplicationWorkspace(p) != "video" {
		return nil
	}
	targets := videoReplicationTargets(videoType)
	var ids []string
	if len(targets) > 1 || p.ReplaceMode == "combination" {
		ids = append(ids, "combination")
	}
	for _, target := range targets {
		ids = append(ids, target)
		if target == VideoReplicationTypeProduct && p.ReplaceMode == "precise-product" || target == VideoReplicationTypeModel && p.ReplaceMode == "precise-person" {
			ids = append(ids, p.ReplaceMode)
		}
	}
	if p.Dance {
		ids = append(ids, "dance")
	}
	return ids
}

func replicationSkillText(videoType string, p VideoReplicationParameters, stage string) string {
	var lines []string
	for _, id := range replicationSkillIDs(videoType, p) {
		lines = append(lines, replicationSkillLibrary[id][stage])
	}
	return strings.Join(lines, "\n")
}

func replicationSkillTrace(videoType string, p VideoReplicationParameters) []string {
	var trace []string
	for _, id := range replicationSkillIDs(videoType, p) {
		s := replicationSkillLibrary[id]
		digest := sha256.Sum256([]byte(strings.Join([]string{s["inspect"], s["plan"], s["generate"], s["review"]}, "\n")))
		trace = append(trace, fmt.Sprintf("replicate-%s@%x", id, digest[:6]))
	}
	return trace
}

// The family switch and any administrator's custom content still take precedence.
var replicationSeedance20 = regexp.MustCompile("(?i)(?:seedance|seendance|即梦)[ _-]*2[._-]0(?:[^0-9]|$)")

func replicationSkillKnowledge(k *videoReplicationActiveKnowledge, p VideoReplicationParameters) *videoReplicationActiveKnowledge {
	if k == nil || k.ID != VideoReplicationKnowledgeSeedance || p.Viral != nil || p.ViralSource != "" || videoReplicationWorkspace(p) != "video" ||
		!replicationSeedance20.MatchString(p.Model) || strings.TrimSpace(k.Content) != strings.TrimSpace(videoReplicationKnowledgeText(videoReplicationKnowledgeSeedanceDefault)) {
		return k
	}
	return &videoReplicationActiveKnowledge{ID: k.ID, Name: "Seedance 2.0 视频复刻", Content: "使用已选 Seedance 2.0 通道的时长与输入限制。按段内相对秒数逐镜描述，先给目标在画面中的位置与数量，再给一个主要动作、接触和收尾状态。硬切后重新绑定，遮挡期间不补出主体。时间轴写正常速度的成片。只写画面，不把音轨指令、反提示词、营销模板或素材编号写进画面描述。"}
}

func replicationSkillPlanning(videoType string, p VideoReplicationParameters) string {
	if rules := replicationSkillText(videoType, p, "plan"); rules != "" {
		return "\n" + rules + "\n用每段从零开始的成片时间写出全部切点，镜头数与付费段数分开。placements 中每一项在对应镜头落实，未露出时不增加实例。prompt 只写最终画面，不写配乐、旁白、字幕或反提示词，语音和字幕由独立字段及实际输出设置控制。"
	}
	return ""
}
