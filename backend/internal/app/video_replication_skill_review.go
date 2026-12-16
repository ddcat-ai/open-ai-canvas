package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Keep counts on the vision wire only. Corrupt counts must not discard
// otherwise usable timestamps or make an older, counts-free report pass.
type replicationSkillReview struct {
	replicationTargetReport
	Pairs json.RawMessage `json:"pairs"`
}

// ecommerceCoerce skips unexported embedded structs. Decode this wire
// object as JSON so target, compared, sheets and issues survive together
// with the raw pair counts, including explicit negative observations.
func (r *replicationSkillReview) UnmarshalJSON(data []byte) error {
	type wire replicationSkillReview
	var v wire
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*r = replicationSkillReview(v)
	return nil
}

const replicationPairInstructions = `逐格独立核实数量和原位占用。pairs 与 sheets 一一对应，每组用一个字符串，按阅读顺序写 9 项，空格分隔，格式为 原片可见的指定实例数/成片可见的新实例数 加一位状态。
商品先对比原片实物、成片实物与新品图的轮廓、肢体、外壳和独有部件，再查数量。开箱时查内托、手中与盒盖遮挡后刚露出的实物。演示时先找前景底边、角落的小机身和发光源，再查地面或墙面图案。新品印在盒上、投影主题正确或嘴部发亮，都不能证明实物已换。原实物仍在优先报 R，issues 写明位置和旧特征，优先保留不同镜头的残留、机身朝向和出光问题。
平面印刷随盒面一起移动、无独立厚度和支撑，不能计入任一侧实物数。两边仅有包装时，即使新包装印了多个新商品，正确替换也只写 0/0C，旧印刷残留写 0/0R。原片仅有包装、成片真的新增了独立实物才写 0/1A。看不清平面还是实物写 ?。同一包装与实物同框只计实物。
P=每件新目标逐一接替对应旧目标，位置、手持关系和动作轨迹相符，数量相等且大于零。E=两边都无目标，写 0/0E。C=只看到包装、卡片或反射等载体，相关外观已正确替换，写 0/0C。以上依次对应 sheets 的 1、0、1。
A=旧物未被接替却另加新品，或多出副本。R=仍有旧物、旧部件、旧图文或旧功能效果中的专属图案。D=错位、误换非目标。L=漏掉或删掉目标。F=功能演示缺失或互动不符。O=商品朝向、出口或作用位置错误。T=演示主题错误。其他明确偏差用 X。以上均对应 sheets 的 X。看不清或无法对齐写 ?，不得猜成通过。
框选或指定范围仅数选中实例，未选同款保持原样。每个类别单独配对，按实际数量允许多件。包装图片、字幕、倒影和同一主体的部件不重复计为实物，但旧样残留须报 R。服饰按穿着者计，人脸按指定脸计，背景按可见场景计。原位按相同镜头中的空间关系和动作判断，允许自然运动、形状差异和合理时序偏移。对照旧位置后再扫全画面找共存，原位置还有旧物且旁边另有新品，即使数量写成 1/1 也必须报 A。`

var replicationPairPattern = regexp.MustCompile(`^([0-9]{1,4})/([0-9]{1,4})([PECARDLXFOT])$`)

// Return a sheet verdict independently of the model's own summary.
func replicationPairVerdict(cell string) (byte, string) {
	m := replicationPairPattern.FindStringSubmatch(cell)
	if m == nil {
		return '?', ""
	}
	before, _ := strconv.Atoi(m[1])
	after, _ := strconv.Atoi(m[2])
	switch m[3] {
	case "A":
		return 'X', "新增副本或新旧目标同时出现"
	case "R":
		return 'X', "旧目标、部件或关联效果仍有残留"
	case "D":
		return 'X', "目标位置不符或误换了其他对象"
	case "L":
		return 'X', "原位置的目标缺失"
	case "F":
		return 'X', "商品功能演示缺失或与原片互动不符"
	case "O":
		return 'X', "商品朝向、出口或作用区域错位"
	case "T":
		return 'X', "演示中的图案或内容不符合新商品主题"
	case "X":
		return 'X', "画面存在替换偏差"
	case "E", "C":
		if before != 0 || after != 0 {
			return '?', ""
		}
		if m[3] == "C" {
			return '1', ""
		}
		return '0', ""
	}
	if before != after {
		return 'X', fmt.Sprintf("原片目标 %d 个，成片新目标 %d 个，数量不符", before, after)
	}
	if before == 0 {
		return '?', ""
	}
	return '1', ""
}

// Recover the sampling time used by videoReplicationReviewSheets. Do not
// invent a continuous interval between sparse samples.
func replicationPairSample(w replicationReviewWindow, index int) float64 {
	span := w.End - w.Start
	return float64(w.Start+int64(index)*max(1, span-min(75, span/10))/int64(w.Count*9-1)) / 1000
}

func (r replicationSkillReview) checkedReport(w replicationReviewWindow) replicationTargetReport {
	out := r.replicationTargetReport
	var groups []string
	if w.Count < 1 || len(out.Sheets) != w.Count || json.Unmarshal(r.Pairs, &groups) != nil || len(groups) != w.Count {
		out.Compared = false
		return out
	}
	out.Sheets = append([]string(nil), out.Sheets...)
	for i, group := range groups {
		cells := strings.Fields(group)
		if len(cells) != 9 || len(out.Sheets[i]) != 9 {
			out.Compared = false
			continue
		}
		verdicts := []byte(out.Sheets[i])
		for j, cell := range cells {
			status, detail := replicationPairVerdict(cell)
			if status == '?' || status != verdicts[j] {
				out.Compared = false
			}
			if status != 'X' {
				continue
			}
			verdicts[j] = 'X'
			at := replicationPairSample(w, i*9+j)
			covered := false
			for _, issue := range out.Issues {
				if issue.Start >= float64(w.Start)/1000 && issue.Start <= at && at <= issue.End && issue.End <= float64(w.End)/1000+0.1 && strings.TrimSpace(issue.Evidence) != "" {
					covered = true
					break
				}
			}
			// Do not exhaust the summary budget before checking later cuts.
			if !covered {
				out.Issues = append(out.Issues, videoReplicationProductIssue{Start: at, End: at, Evidence: detail})
			}
		}
		out.Sheets[i] = string(verdicts)
	}
	return out
}
