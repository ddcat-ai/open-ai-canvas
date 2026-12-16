package app

import (
	"fmt"
	"slices"
	"strings"
)

// A filming proposal is not an observation. Keep the original recognition
// and user edits intact, but do not promote generated test ideas to facts.
const studioEvidenceBoundary = `
【事实与拍法分开】用户说明和同款实拍优先。商品图中的文字仅说明商品如何标注，不能当作已做过的实验；附赠工具不证明耐用性、兼容性或极限性能。识别生成的卖点、场景和证明方案只是创意建议，即使被标为可见也须回到原始素材核对。单图可拍正常使用或结构细节，不得据此编造耐刮、撞击、浸水、功效对比或内部机理等测试。科普可以直接解释看得见的结构如何方便使用，无依据的结论换成有证据的细节。保留用户指定操作，不强加演示。
`

// Separate model suggestions from primary evidence, including recognition
// snapshots saved before the evidence rules were introduced. Preserve user
// edits by comparing with the original recognition, not by guessing labels.
func studioWritingInsight(in, recognized ViralInsight) ViralInsight {
	keep := func(rows, original []string, observed bool) []string {
		var out []string
		for _, row := range rows {
			s := strings.TrimSpace(row)
			if s == "" {
				continue
			}
			user := strings.HasPrefix(s, "【用户】") || !slices.Contains(original, row)
			if user && !strings.HasPrefix(s, "【推测】") {
				out = append(out, s)
				continue
			}
			if !observed || strings.HasPrefix(s, "【推测】") || strings.HasPrefix(s, "【用户/文案】") {
				continue
			}
			// Don't show an inference as a feature just because its source
			// sentence began with a visible object.
			if _, _, ok := strings.Cut(s, "暗示"); ok || strings.Contains(s, "由此推断") || strings.Contains(s, "说明它") || strings.Contains(s, "可推测") {
				continue
			}
			out = append(out, s)
		}
		return out
	}
	in.Features = keep(in.Features, recognized.Features, true)
	in.UsageSteps = keep(in.UsageSteps, recognized.UsageSteps, true)
	in.ProofPlan = keep(in.ProofPlan, recognized.ProofPlan, false)
	in.SellingPoints = keep(in.SellingPoints, recognized.SellingPoints, false)
	if len(in.Features) > 0 || len(in.UsageSteps) > 0 {
		if in.Identity == recognized.Identity {
			in.Identity = ""
		}
		if in.Problem == recognized.Problem {
			in.Problem = ""
		}
	}
	return in
}

const studioFactRewrite = "仅以原素材的可见细节、用户确认事实、同款实拍为依据，另写完整剧情。不要重复争议卖点或用词，不构造实验。先选一个真实可见的具体结构，提出顾客实际会问的选择问题，用近景和一个日常动作给答案。无演示时不下性能结论，保持原商品不改变形态。科普的扫描仅用放大框圈出已可见细节，不显示材质分层、分子、数值或检测结果。没有用户确认的参数、价格和功效一概不写。保留指定风格、出场时机、资产标记和精确时长。"

// Scores are preferences among complete, independently verified drafts.
// A veto, absent verdict, missing evidence or invalid scores are never rescued.
func (g studioGrade) editable() bool {
	return g.sum() >= studioPass && g.Scores[0] > 8 && g.Scores[4] > 5 && g.Scores[5] >= 7
}

func (g studioGrade) revision() string {
	notes := []string{videoReplicationClipRunes(g.Reason, 350)}
	if g.sum() >= 0 {
		if g.Scores[0] < 14 {
			notes = append(notes, "首帧用与实际需求有关的动作或反差，三秒内交代观众关心的问题。")
		}
		if g.Scores[4] < 8 {
			notes = append(notes, "选择一个能从原始材料核实的优势，给出使用过程或可见细节，让它直接决定结局和购买理由。")
		}
		if g.Scores[5] < 9 {
			notes = append(notes, "删除推测的机理与性能测试，严格按实物、用户说明和同款演示改写。")
		}
	}
	return strings.Join(notes, "\n")
}

type studioReviewedDraft struct {
	story viralStudioStory
	grade studioGrade
}

func (b *studioReviewedDraft) keep(story viralStudioStory, g studioGrade) {
	if !g.editable() {
		return
	}
	if b.grade.editable() {
		product := g.Scores[4] + g.Scores[5]
		prior := b.grade.Scores[4] + b.grade.Scores[5]
		if product < prior || (product == prior && g.sum() <= b.grade.sum()) {
			return
		}
	}
	b.story, b.grade = story, g
}

// Restore only uniquely identified cast/scene labels already present in the
// actual shot. Never put a product in a frame to satisfy the opening contract.
func studioRestoreShotLinks(script *ViralScript, materials []map[string]string, productRef string) {
	if len(script.Shots) == 0 {
		return
	}
	names := map[string]string{}
	for _, m := range materials {
		desc := m["description"]
		if !strings.HasPrefix(desc, "【人物】") && !strings.HasPrefix(desc, "【场景】") {
			continue
		}
		name, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(desc, "【人物】"), "【场景】"), "，")
		name = strings.TrimSpace(name)
		if !ok || len([]rune(name)) < 2 || !viralImageMention.MatchString(m["ref"]) {
			continue
		}
		if _, dup := names[name]; dup {
			names[name] = ""
			continue
		}
		names[name] = m["ref"]
	}
	for _, m := range materials {
		ref := m["ref"]
		match := viralImageMention.FindStringSubmatch(ref)
		if match == nil || match[0] != ref || viralScriptUsesPlanningReferences(script.Shots, []string{match[1]}) {
			continue
		}
		for name, link := range names {
			if link != ref {
				continue
			}
			for i, shot := range script.Shots {
				if !strings.Contains(shot.Visual, name) || strings.Contains(shot.Visual, "不出镜") || strings.Contains(shot.Visual, "画外") || strings.Contains(shot.Visual, "未出场") {
					continue
				}
				script.Shots[i].Visual = viralVisualWithLockedImages(shot.Visual, ref)
				break
			}
		}
	}
	d := script.Director
	if d == nil || productRef == "" || strings.TrimSpace(d.HookProductLink) == "" {
		return
	}
	match := viralImageMention.FindStringSubmatch(productRef)
	if match == nil || !viralScriptUsesPlanningReferences(script.Shots, []string{match[1]}) {
		return
	}
	if viralImageMention.MatchString(d.HookProductLink) && !viralScriptUsesPlanningReferences([]ViralScriptShot{{Visual: d.HookProductLink}}, []string{match[1]}) {
		return
	}
	if !viralImageMention.MatchString(d.HookProductLink) {
		d.HookProductLink = fmt.Sprintf("%s（对应商品%s，按分镜时段入画）", d.HookProductLink, productRef)
	}
	if strings.TrimSpace(script.Shots[0].Evidence) == "" && strings.TrimSpace(d.HookBy3s) != "" {
		script.Shots[0].Evidence = videoReplicationClipRunes("开场事件："+d.HookBy3s+"；后续呼应："+viralImageMention.ReplaceAllString(d.HookProductLink, "商品"), 300)
	}
}
