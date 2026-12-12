package app

import (
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

func ecommerceFreeDetail(draft EcommerceDraft) bool {
	return draft.ImageType == "detail" && draft.DetailCreationMode == "free"
}

const ecommerceFreeDetailMethod = `【自由创作详情页合同】这是原创整页设计，以下规则优先于默认的逐张商品海报、参考复刻、随机配色与固定机位模板。
参考图选填，即使有长参考图也不分割、逐屏复刻或循环它；只提取适合本商品的设计灵感。依据商品图、用户已填资料、补充要求和本次知识检索完成购买叙事。知识库提供方法，不能提供当前商品未经证实的事实。逐项落实补充要求的受众、场景、风格、颜色、禁用元素与逐屏安排；冲突或缺证据的主张在质检中说明，不默默丢弃要求。
先策划一张完整长详情页，再按用户选定屏数切分，恰好一屏一项，不为凑数重复包装。按内容需要交替整件主视觉、真实局部微距、使用场景、人物、原料或结构图解、参数和信息屏；人物和信息屏可以完全没有商品。不要强制每屏出现商品、整盒或缩略包装，也不虚构未提供的剖面结构、成分、参数与功效。
visualStrategy 明确从商品本色/包装提取的主色、辅助色、中性色、文字色及比例，给出颜色值、契合当前品类的专属高级字体搭配（中文主标题字形气质、字重与字距、副标与辅助小字层级、和谐墨色，禁用呆板纯黑大粗黑体）、版心宽度、标题尺度、光向和材质；用户指定色优先。商品保持原色，参考图的颜色不得自动替换产品色系；整页在一套色板内有明暗与留白节奏，不是每屏铺满同色高饱和背景。
每屏顶层 productView 必填 whole/detail/supporting/none，分别表示整件主视觉、仅局部、商品配角、商品不出镜。按本页主题决定，不能所有页复制同一盒商品；首屏必须打造极具视觉吸引力的杂志级开篇大片，末屏用大气氛围定格自然收束，禁止纯白编号目录清单屏。每屏底部 bottomJoin 写与下一屏共用的接线合同（末屏可空）：左中右具体色值、亮度与纹理，渐变方向，上下切线附近约6%保持干净背景过渡、避免硬轮廓产品截断在切线边缘导致拼接拉丝或断裂。下一屏上沿逐字沿用上一屏 bottomJoin，背景纹理、光照和图形自然延续；不要把过渡画成横色条、页框、分隔线、上下留白或模糊遮罩。标题、人物脸、产品关键细节避开切线，保持完整可读。原生画面满版，整页直接拼接应呈现同一整体。
每张 prompt 重述整页色板和本页出镜方式。qualityChecks 核对屏数、补充要求落实位置、主色来源、各屏信息差异和所有相邻边缘。禁止生成 referenceScreen、虚构参考资源或裁片。`

func validateEcommerceFreeDetailPage(draft EcommerceDraft, page model.EcommercePlanTask, index int) error {
	if !ecommerceFreeDetail(draft) {
		return nil
	}
	switch page.ProductView {
	case "whole", "detail", "supporting", "none":
	default:
		return BadAuthRequest(fmt.Sprintf("第 %d 屏缺少商品出镜方式，请重新策划", index+1))
	}
	if len(page.BottomJoin) > 1200 || (index < draft.Count-1 && strings.TrimSpace(page.BottomJoin) == "") {
		return BadAuthRequest(fmt.Sprintf("第 %d 屏缺少完整的上下衔接设计，请重新策划", index+1))
	}
	return nil
}

func ecommerceFreeDetailImagePrompt(plan model.EcommercePlan, page model.EcommercePlanTask) string {
	subject := "商品整件为主视觉，保持真实外观与比例。"
	switch page.ProductView {
	case "none":
		subject = "本屏商品不出镜，以策划中的人物、场景、原料、图解或信息为主，不补入整件、包装或缩略商品。"
	case "detail":
		subject = "本屏仅展示策划指定的真实局部，细节就是主视觉，不补全整件，不另摆包装。"
	case "supporting":
		subject = "商品仅作配角，保持策划中的小占比，让人物、环境或信息主导，不重复中央大包装。"
	}
	for index, item := range plan.Images {
		if item.ID == page.ID && index > 0 {
			subject += "\n【上边缘衔接】" + plan.Images[index-1].BottomJoin
			break
		}
	}
	if page.BottomJoin != "" {
		subject += "\n【下边缘衔接】" + page.BottomJoin
	}
	return freeDetailWholePagePrompt(plan, page) + "\n【自由创作本屏执行】" + subject + "\n沿用整套视觉系统的商品色板、字体、版心和光向。灵感图不决定商品事实或强制布局；上下边缘10%–14%必须自然衔接：若本屏含满幅人物/实拍生活照，在贴近切线边缘时必须通过柔和光雾渐变无缝消融进共用底色，或装入微圆角画框露出连续背景底色，绝不让实拍画面硬切在底边/顶边留下明显接缝线；不加横色条、外框、页脚或空白隔断。只输出当前连续区段，不把它设计为独立海报。"
}
