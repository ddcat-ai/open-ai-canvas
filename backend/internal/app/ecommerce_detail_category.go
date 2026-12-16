package app

import (
	"fmt"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/model"
)

// The user may supply only photographs during recognition. Do not assert a
// category before the vision model has inspected the product.
func detailCategoryOutline(draft EcommerceDraft) string {
	match := ecommercecatalog.ResolveDetail(draft.Category, draft.ProductName)
	if match.Node.ID == "na" {
		return "先从商品图明确售卖对象、具体品类和使用者。区分主件、配件、组合、数字内容和服务；按该品类最影响选购的问题逐屏编排，每项写清一个问题、可见依据和不同的主画面。"
	}
	return detailCategorySchedule(draft, match)
}

func detailCategorySchedule(draft EcommerceDraft, match ecommercecatalog.Match) string {
	brief := ecommercecatalog.DetailFor(match)
	var out strings.Builder
	fmt.Fprintf(&out, "【按品类编排%d屏】%s。", draft.Count, match.Node.Path)
	if match.Node.ID == "na" {
		out.WriteString("目录未精确命中，先根据商品图和商家资料判断实际品类、用途及用户，再自行提炼该商品的选购问题。")
	}
	if brief.NonPhysical {
		out.WriteString("不强制实体出镜。用实际界面、内容片段、服务情境、流程或交付范围呈现。没有原始界面时只用抽象图解，不伪造截图、权益和结果；信息图解用none，已提供画面局部可用detail。")
	}
	out.WriteString("以下为候选，不是商品事实或固定模板。按最细类目、商家逐屏编辑、实拍证据及联网发现的购买疑问调整优先级；不适用、缺证据或相互重复时改为本品的另一个真实问题。不得照印下列策划词。")
	topics := strings.Split(brief.Topics, "、")
	if len(topics) < 3 {
		topics = []string{brief.Topics, "使用环境与对象", "选购依据与差异"}
	}
	// Split only when the requested length permits. Vary both the question
	// and the evidence with each pass over the product's decision points.
	lenses := []string{"以具体情境说明为什么需要", "选一处可核对的局部解释实际好处", "用不同动作或流程说明变化", "以尺度或适配关系回答顾虑", "用真实替代情境说明选择差异", "用已知条件界定适用范围"}
	for i := 0; i < draft.Count; i++ {
		fmt.Fprintf(&out, "\n第%d屏：", i+1)
		if draft.AutoPackage != nil && i < len(draft.AutoPackage.Slots) {
			slot := draft.AutoPackage.Slots[i]
			if strings.TrimSpace(slot.Title+slot.Description) != "" {
				out.WriteString("按本屏商家大纲，保留指定主题与呈现方式。")
				continue
			}
		}
		switch {
		case draft.Count == 1:
			out.WriteString("从" + brief.Topics + "中选最有证据的核心利益，用一个主画面完成商品识别与选购。")
		case i == 0:
			out.WriteString("从" + brief.Topics + "选辨识度最高的瞬间开篇，突出本品独有的形态或价值。")
		case i == draft.Count-1:
			out.WriteString("回应开篇，围绕" + topics[len(topics)-1] + "或尚未解答的选购问题自然收束，换焦点和构图。")
		default:
			j := i - 1
			out.WriteString(topics[j%len(topics)] + "，" + lenses[min(j/len(topics), len(lenses)-1)] + "。")
		}
	}
	return out.String()
}

// Also check non-product sections: changing only copy, camera or layout must
// not disguise reuse of the same visual or the same supporting evidence.
func validateDetailCategoryShots(draft EcommerceDraft, plan model.EcommercePlan) error {
	if freeDetailExplicitPresentation(draft) {
		return nil
	}
	visuals := map[string]int{}
	pairs := map[string]int{}
	var issues []string
	for i, page := range plan.Images {
		shot := page.FreeDetailShot
		if shot == nil {
			continue
		}
		focus := ecommerceDesignNormalize(shot.Focus)
		if focus == "" || focus == "无" || focus == "商品" || focus == "产品" || focus == "细节" || focus == "场景" {
			issues = append(issues, fmt.Sprintf("第%d屏focus需写明本品具体部位、动作、场景或交付内容", i+1))
		}
		visual := ecommerceDesignNormalize(page.MainVisual)
		key := focus + "|" + ecommerceDesignNormalize(shot.Evidence)
		if prev := visuals[visual]; visual != "" && prev != 0 {
			issues = append(issues, fmt.Sprintf("第%d屏与第%d屏主画面相同，改用另一个选购问题和画面", i+1, prev))
		} else if prev := pairs[key]; prev != 0 && page.ProductView == "none" {
			issues = append(issues, fmt.Sprintf("第%d屏与第%d屏焦点和依据重复，改用不同体验或信息", i+1, prev))
		}
		visuals[visual], pairs[key] = i+1, i+1
	}
	if len(issues) > 0 {
		return fmt.Errorf("%w：%s", errFreeDetailQuality, strings.Join(issues, "；"))
	}
	return nil
}
