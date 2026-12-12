package app

import (
	"fmt"
	"regexp"
	"strings"

	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/model"
)

// These are content-balance defaults, not a fixed page order or style preset.
func freeDetailMerchantInstructions(draft EcommerceDraft) string {
	return strings.ToLower(draft.Instruction + "\n" + draft.Description + "\n" + draft.StylePrompt)
}

var freeDetailNoPeople = regexp.MustCompile(`不要人物|不需要人物|不要模特|不出人物|不出现人物|不含人物|无人像|无人出镜|无人物|纯商品|只拍商品|只展示商品|不要场景|无场景|no (people|person|model)|product[ -]only`)
var freeDetailEveryProduct = regexp.MustCompile(`每[一]?[屏页张](都要|都需|都必须|必须|均需|都展示|都出现|都包含|都有|均展示|均出现|均包含|都放|都保留).{0,4}(商品|产品)|每[一]?[屏页张](商品|产品)(都|必须)(出镜|展示|出现)|product in every`)
var freeDetailNotEveryProduct = regexp.MustCompile(`不是|无需|不用|不必|不要|不需要|没有必要|not |don't `)
var freeDetailPersonalCare = regexp.MustCompile(`洗护|沐浴|洗发|护发|护肤|面霜|精华液|身体乳|洁面|防晒|shampoo|body wash|skincare|skin care|body lotion`)
var freeDetailInternalCopy = regexp.MustCompile(`身份与包装|包装原文主张|徽章细节|泵嘴朝向.{0,4}清晰可见|背景.{0,8}呼应|水珠瓷砖映衬|源自瓶身标签标识|品牌字.{0,20}清晰可辨`)
var freeDetailRoboticChecklist = regexp.MustCompile(`选购前[，,\s]*先看清|先看清这些|都是肉眼可辨的细节`)
var freeDetailPackagingQuestion = regexp.MustCompile(`徽章|插画|标签.{0,12}(真实|清晰|图案)|图标.{0,12}(传达|排布|信息)|瓶身.{0,12}(标注|核对)|泵嘴.{0,12}(朝向|清晰)`)

func freeDetailNeedsPerson(draft EcommerceDraft) bool {
	product := strings.ToLower(draft.Category + " " + draft.ProductName)
	return freeDetailPersonalCare.MatchString(product) && !strings.Contains(product, "宠物") && !strings.Contains(product, "pet") && !freeDetailNoPeople.MatchString(freeDetailMerchantInstructions(draft))
}

func freeDetailMerchandisingLimits(draft EcommerceDraft) (absent, whole, people int) {
	absent, whole = 1, draft.Count*3/5
	if freeDetailNeedsPerson(draft) {
		absent, whole, people = draft.Count/3, draft.Count*2/5, 1
		if draft.Count >= 9 {
			people = 2
		}
	}
	return
}

func freeDetailEveryScreenProduct(instructions string) bool {
	for _, clause := range strings.FieldsFunc(instructions, func(r rune) bool { return strings.ContainsRune("，,。.;；\n", r) }) {
		if freeDetailEveryProduct.MatchString(clause) && !freeDetailNotEveryProduct.MatchString(clause) {
			return true
		}
	}
	return false
}

func freeDetailMerchandisingPrompt(draft EcommerceDraft) string {
	match := ecommercecatalog.ResolveProduct(draft.Category, draft.ProductName)
	playbook := match.Playbook
	prompt := `【购买体验与画面减法，优先于知识库装饰示例】
每屏freeDetailShot补充buyerQuestion（本屏回答的一个消费者购买问题，不是描述瓶子形状或拍摄方法）与humanFraming（none/hands/portrait/half-body/full-body）。主角是人时必须填真实景别；只有手部填hands，不能伪称半身人物。每屏有独立信息增量，不靠换标题、换背景重复包装、Logo、标签、泵嘴。局部细节只在能解释实际使用便利或选购差异时占一屏，印刷徽章不是独立购买理由。
【首屏抓眼、高级字体与去模板清单】
1. 开头首屏（hook）必须足够吸引人：以一线品牌杂志封面级大片开篇，主体光影有层次与呼吸感，搭配高级主副标题与极简核心卖点微条（仅写商品可见设计或商家已确认亮点），第一眼就勾起点击与浏览欲，绝不用呆板白底图或寡淡目录开场。
2. 全套高级字体与墨色审美：根据当前商品品类定制高级字体体系并写入 visualStrategy——强调字重反差、适度字距、克制英文/数字副标与极细线条/微胶囊修饰；文字主色与整页色板和谐（如深石墨蓝、暖深炭灰、焦糖深棕、雅墨绿等），严禁整套都用生硬无设计的默认纯黑大粗黑体。
3. 严禁尴尬纯白目录清单屏：禁止出现“选购前，先看清这些”“先看清这些”“01 佩戴 / 02 操作 / 03 收音 / 04 接口 / 05 结构”这类生硬机械的纯白大字编号清单！productView=none 的屏必须做成有审美质感的画面（如真人生活氛围大片、买家分享实拍拼贴、原料/材质意境大片或精致画报排版），末屏（closing）用大气氛围定格画面、质感细节或礼遇氛围自然收束，不要做成枯燥白底要点列表。
清爽不等于所有屏纯白：整套让平静中性色承担大部分背景面积，商品本色用于商品及少量点缀；大多数文字区用无纹理浅底或低对比纯色，真实空间与干净的信息版面交替。植物只是少量点缀，不把绿色瓶子推导成每屏绿色丛林。每屏一个视觉焦点、最多一类辅助道具；避开脏灰颗粒、斑驳石材、密集枝叶、遍布水珠、重叠叶影、雾气和装饰光斑的堆叠，字后不铺纹理。保留大块无干扰负空间，画面满版不等于元素铺满。
copy只面向消费者：说清适合谁、日常怎么用、已证实的价值和选购信息。摄影描述、包装核验、证据出处放evidence/uncertainFacts，不印“包装原文主张”“背景呼应”“身份与包装”“品牌字清晰可辨”“都是肉眼可辨的细节”等内部说明。标题用自然的日常用语，不写“植物取向”“简单逻辑”等策划分析腔。不用“台面一角”“泵杆受力点”这类对购买无帮助的标注凑文字；必要引线必须指向其文字所说的实际部位。不能为增加购买欲虚构成分、气味、肤感、试验、功效、材质或尺寸；有冲突的洗发/沐浴品类先保留为洗护日常，不臆定身体部位或疗效。末屏用有格调的氛围定格与简短金句自然收束，不再放大泵嘴、重复首屏或编造优惠售后。
商品不是每屏必放：人物、生活情绪、买家实拍氛围、已确认原料或质感场景可以独立成屏，productView=none时不插入缩略瓶子；supporting时商品只是环境中的配角。正文不能靠旁边再摆一瓶才成立。上下衔接只共享简洁基底色与光向，切线上下约6%保持背景干净顺滑，避免把硬轮廓商品硬腰斩在切线边缘造成拼缝拉伸感。`
	if playbook.Typography != "" || playbook.HeroStyle != "" {
		prompt += "\n【当前品类高阶设计建议（" + match.Node.Name + "）】"
		if playbook.HeroStyle != "" {
			prompt += "\n- 首屏开篇：" + playbook.HeroStyle
		}
		if playbook.Typography != "" {
			prompt += "\n- 推荐高级字体与字色：" + playbook.Typography
		}
	}
	noPeople := freeDetailNoPeople.MatchString(freeDetailMerchantInstructions(draft))
	if draft.Count >= 6 && !noPeople {
		switch playbook.BuyerShareFit() {
		case "recommended":
			prompt += "\n- 【买家分享 / 达人实拍拼贴屏（本品类强推荐）】" + playbook.BuyerShareGuide + "。策划时优先安排 1 屏 layout=collage（informationComponent 以「买家实拍拼贴｜」开头），采用 4–6 格错落有致的杂志拍立得/微圆角生活实拍拼贴，展示不同真实生活场景中的佩戴/使用氛围与极简标签（如「买家分享」「真实上身/日常实拍」），大幅提升高级感与种草信任度；严禁虚构五星评分、销量数字、假聊天截图或刷单话术。"
		case "avoid":
			prompt += "\n- 【模块取舍】" + playbook.BuyerShareGuide + "。本品类不安排买家秀拼贴屏。"
		default:
			if playbook.BuyerShareGuide != "" {
				prompt += "\n- 【买家分享屏按需判断】" + playbook.BuyerShareGuide + "。若当前商品偏颜值/生活方式/送礼属性可安排 1 屏 layout=collage 买家实拍拼贴，偏专业实用则改用真实场景/工艺细节屏。"
			}
		}
	}
	if draft.Count >= 6 && !freeDetailEveryScreenProduct(freeDetailMerchantInstructions(draft)) {
		absent, whole, _ := freeDetailMerchandisingLimits(draft)
		prompt += fmt.Sprintf("\n本轮内容平衡验收：至少%d屏productView=none，人物/体验/生活氛围独立成立（严禁做成纯白编号文字清单）；whole整件主视觉最多%d屏，其余按需要用supporting、detail或none。这是去重复底线，不是固定屏序。", absent, whole)
	}
	if draft.Count >= 6 && freeDetailNeedsPerson(draft) {
		_, _, people := freeDetailMerchandisingLimits(draft)
		prompt += fmt.Sprintf("\n本商品是人的洗护护理用品：至少%d屏真人主导（subject=person，humanFraming=portrait/half-body/full-body），用不同日常动作和景别看到自然表情、头部或上半身与生活关系，不用只有手按泵头或空浴室替代。可用穿着家居服或浴袍的整理动作、安静的个人时光；不编造使用前后功效对比，不要求身体暴露。商品可不出镜或作配角，让人代入日常。不要用‘标签图案是否清晰、徽章传达什么、图标如何排布’作为购买问题或独立屏，标签内容只作为证据；面向人的文案不用‘植萃取向’等分析腔，不描述瓶子与毛巾如何摆拍。", people)
	}
	return prompt
}

func validateFreeDetailMerchandising(draft EcommerceDraft, plan model.EcommercePlan) error {
	var issues []string
	questions := map[string]bool{}
	whole, absent, people := 0, 0, 0
	instructions := freeDetailMerchantInstructions(draft)
	for i, page := range plan.Images {
		shot := page.FreeDetailShot
		if shot == nil {
			continue // The basic quality contract reports missing shots.
		}
		question := ecommerceDesignNormalize(shot.BuyerQuestion)
		if len([]rune(question)) < 6 || questions[question] {
			issues = append(issues, fmt.Sprintf("第%d屏需要独立、具体的buyerQuestion，不能重复或只描述拍摄", i+1))
		}
		questions[question] = true
		if freeDetailNeedsPerson(draft) && freeDetailPackagingQuestion.MatchString(shot.BuyerQuestion) {
			issues = append(issues, fmt.Sprintf("第%d屏把包装印刷核对当作购买动机，改为人的日常体验、已确认价值或真实选购问题", i+1))
		}
		if !strings.Contains("|none|hands|portrait|half-body|full-body|", "|"+shot.HumanFraming+"|") || shot.HumanFraming == "" {
			issues = append(issues, fmt.Sprintf("第%d屏humanFraming须为none/hands/portrait/half-body/full-body之一", i+1))
		}
		if shot.Subject == "person" && shot.HumanFraming == "none" {
			issues = append(issues, fmt.Sprintf("第%d屏人物主角缺少人物景别", i+1))
		}
		if shot.Subject == "person" && (shot.HumanFraming == "portrait" || shot.HumanFraming == "half-body" || shot.HumanFraming == "full-body") {
			people++
		}
		switch page.ProductView {
		case "whole":
			whole++
		case "none":
			absent++
		}
		for _, phrase := range freeDetailInternalCopy.FindAllString(page.Copy, -1) {
			if !strings.Contains(instructions, strings.ToLower(phrase)) {
				issues = append(issues, fmt.Sprintf("第%d屏文案含内部设计/包装说明%q，改为消费者能理解的实际价值", i+1, phrase))
			}
		}
		for _, phrase := range freeDetailRoboticChecklist.FindAllString(page.Copy, -1) {
			if !strings.Contains(instructions, strings.ToLower(phrase)) {
				issues = append(issues, fmt.Sprintf("第%d屏出现生硬目录腔%q，改为高级感生活氛围、实拍分享或质感细节收束，禁止纯白编号清单屏", i+1, phrase))
			}
		}
	}
	if draft.Count >= 6 {
		minAbsent, maxWhole, minPeople := freeDetailMerchandisingLimits(draft)
		if !freeDetailEveryScreenProduct(instructions) && (absent < minAbsent || whole > maxWhole) {
			issues = append(issues, fmt.Sprintf("商品陈列过密：至少%d屏none独立表达人物/体验/选购信息，whole最多%d屏；不要在信息屏另塞包装", minAbsent, maxWhole))
		}
		if freeDetailNeedsPerson(draft) && people < minPeople {
			issues = append(issues, fmt.Sprintf("洗护用品缺少真人代入：至少%d屏subject=person且humanFraming为portrait/half-body/full-body；手部按泵和空浴室不算真人主视觉", minPeople))
		}
	}
	if len(issues) > 0 {
		return fmt.Errorf("%w：%s", errFreeDetailQuality, strings.Join(issues, "；"))
	}
	return nil
}

func freeDetailMerchandisingExecution(page model.EcommercePlanTask) string {
	if page.FreeDetailShot == nil || page.FreeDetailShot.BuyerQuestion == "" {
		return ""
	}
	shot := page.FreeDetailShot
	text := "【消费者阅读与干净画面】本屏回答：" + shot.BuyerQuestion + "。只保留一个视觉焦点与一类必要道具，大块平静负空间；文字背后干净、无纹理。植物/水珠/叶影不叠加铺满，不用脏灰颗粒、斑驳石台、密集枝叶或雾气制造高级感。上下衔接处约6%延续简洁背景底色与柔和光向，避免硬轮廓商品截断在切线边缘造成拉丝断裂。"
	if shot.Layout == "collage" {
		text += "\n【买家分享/达人实拍拼贴版式】采用杂志感 4–6 格错落有致的微圆角/拍立得生活实拍拼贴，每格呈现不同真实使用或穿搭瞬间，人物表情松弛自然、光线真实通透、卡片间距整齐且有呼吸留白；上方或侧方精致主副标题高级克制，绝不画假五星评分、假聊天框或廉价促销贴纸。"
	}
	if shot.Subject == "person" && shot.HumanFraming != "none" && shot.HumanFraming != "hands" {
		text += "\n真人是主视觉，人物景别=" + shot.HumanFraming + "；保留头部、自然表情和对应身体范围，呈现策划中的日常动作，不能裁成只有手拿商品。穿着符合日常场景，不生成使用前后功效证明。"
	}
	return text
}
