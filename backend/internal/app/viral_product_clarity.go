package app

import (
	"sort"
	"strings"

	"yingce/backend/internal/viraldirector"
)

// 商品理解：识别阶段不只描述外观，还要回答"这是什么、怎么用、靠什么画面证明"，
// 并用来源标签区分可写进脚本的事实与只能作策划建议的推测。标签只给模型看，前端展示时去掉。

const viralMaxAnswers = 3

const viralInsightSchema = `,"insight":{"name":"商品名称（简短通用名，如 键盘、保温杯）","category":"类目（如 电脑外设-键盘）","identity":"一句大白话：这是什么、用来做什么","problem":"它帮用户解决的具体问题或使用前的不便","features":["产品特性：图片可见的外观、结构、材质、配色、接口、功能部件，每条一句"],"sellingPoints":["核心卖点：由可见特性或用户陈述推导的购买理由，禁止虚构性能或认证"],"usageSteps":["【可见|用户|推测】按使用顺序写一步：动作 → 接触的部件 → 可见结果"],"proofPlan":["【可见|用户|推测】卖点：用什么画面证明（引用@图片N）"],"audience":["目标人群（策划建议）"],"scenarios":["使用场景（策划建议）"],"unknowns":["直接问用户的一句话问题，答案会改变拍法或台词"]}`

const viralProductUnderstandingRule = studioEvidenceBoundary + `商品理解要求：先判断这件商品怎么被使用，再写卖点。根据实际商品和目标人群确定最有辨识度的真实优势。用户明确的使用条件、对象、顺序、部位、方向、用量、时长、次数和结果按原意保留，同款视频补充可见细节。usageSteps 每步单列，写成可核对的短句；明确给出的先后关系写为“先做什么，再做什么”。没有操作流程时允许为空，不编造操作。proofPlan 逐条说明哪项可见特征或过程能证明哪个购买理由。features、usageSteps、proofPlan 逐条标来源：【可见】实物素材能确认、【用户】用户明确陈述、【推测】仅为建议。identity 用普通消费者能听懂的话，不用营销词，不超过 40 字；problem 不超过 40 字。unknowns 只在答案会改变拍法或台词、且图片和用户补充都无法确认时才写，写成能直接回答的问题（如「杯盖是旋开还是按压？」），最多 3 个，没有就输出空数组；不要问价格、销量这类脚本可以不写的信息。看不清的关键步骤记入待确认项，禁止用同类产品的操作补全。features/sellingPoints/audience/scenarios 仅列有依据的条目，不凑数量，至多各 5 条，每条不超过 40 字。`

// 用户补充里的商品陈述按用户事实处理：新用户只会在一个输入框里描述商品，不会区分字段。
const viralSupplementFactRule = "其中用户明确陈述的商品名称、用途、使用方法、规格、材质与已有权益，视为用户提供的事实，写入相关字段并标【用户】；用户希望的效果、风格与受众属于策划要求。治疗、医疗、绝对化或无法从商品本身验证的功效说法不当作事实。"

// 写脚本时的事实口径：与识别阶段的来源标签一致。
const viralProductFactRule = "商品洞察中以【可见】【用户】开头的条目、没有标签的条目（用户在确认页手动填写）以及「用户确认的商品信息」都是已确认事实，可以写进画面与台词；【推测】条目只是策划建议，可以作为拍法，但不能写成功效承诺。unknowns 中用户没有回答的问题不得擅自确定答案，拍法上回避或使用中性动作。"

const viralProductClarityFormat = `,"productClarity":{"identity":"第几镜、用什么画面或台词让观众知道这是什么","usage":"第几镜完整展示哪个使用步骤（动作→部件→结果）","proof":"核心卖点与证明镜头的对应"}`

// viralConfirmedAnswers 把用户对待确认问题的回答整理成稳定顺序的事实列表。
func viralConfirmedAnswers(options *ViralPlanOptions) []string {
	if options == nil || len(options.Answers) == 0 {
		return nil
	}
	questions := make([]string, 0, len(options.Answers))
	for question, answer := range options.Answers {
		if strings.TrimSpace(question) != "" && strings.TrimSpace(answer) != "" {
			questions = append(questions, question)
		}
	}
	sort.Strings(questions)
	facts := make([]string, 0, len(questions))
	for _, question := range questions {
		facts = append(facts, strings.TrimSpace(question)+" "+strings.TrimSpace(options.Answers[question]))
	}
	return facts
}

func viralSelling(options *ViralPlanOptions) bool {
	return options.StudioFlow || (options.Scene == "" && options.Format == "" && (options.Mode == "studio" || options.Mode == "direct")) || options.Scene == "电商带货" || viraldirector.Formats[options.Format].Scene == "电商带货"
}

// viralProductClarityRule 按场景给出"观众必须看懂商品"的最低要求；剧情、品牌与自由模板创作不强制前 3 秒露品。
func viralProductClarityRule(options *ViralPlanOptions) string {
	rule := "\n【商品清晰度】"
	switch {
	case options.Scene == "同城到店":
		rule += "观众看完能说出这家店提供什么、怎么体验：至少一个镜头完整拍出一项服务或出品的过程（动作→对象→结果）。"
	case options.Format == viraldirector.DramaCommerceFormat:
		rule += "这是短剧带货，观众看完要能说出商品是什么、怎么用：商品第一次出场时由画面或台词点明它是什么；至少一次由商品的实际使用或可见特征推动剧情；剧情兑现时让观众看到使用后的结果。卖点通过角色的行动和反应体现，不停戏念卖点。"
	case options.StudioFlow && options.Format == "":
		rule += "这是自由创作/模板视频，严格遵守「已确认剧情」中规划的产品最佳出场时段（若剧情安排延后露品，严禁把商品强行塞进 0–3 秒）。商品正式出场时由画面动作或自然台词让观众看懂它是什么；至少一次完整展示真实使用过程或看得见的差异推动剧情或反差兑现；核心卖点通过可见结果与人物反应体现，不停戏念卖点。"
	case viraldirector.StoryScene(options.Scene):
		rule += "商品出现时让观众看懂它是什么、用来做什么：至少一次真实使用动作（动作→部件→结果）参与剧情，不停戏念卖点。"
	default:
		rule += "这是带货视频，观众看完必须能说出：1. 这是什么商品，前 3 秒内由画面或台词交代，不能只给外观特写；2. 怎么用，有实际步骤就按 usageSteps 看清关键操作和结果，无操作就展示实际场景与选择依据；3. 为什么买，每个核心卖点对应 proofPlan 中的一个证明画面，并在该镜头 evidence 引用@图片N。"
	}
	if viralSelling(options) {
		rule += studioProductFirst
	}
	return rule + viralOperationRule + viralProductFactRule + "productClarity 如实写出本稿的交代方式。"
}

// viralProductClarityReview 是质检对商品清晰度的检查口径，与写作要求一一对应。
// 非带货创作允许保留轻微的交代问题，带货稿必须通过商品审核。
func viralProductClarityReview(options *ViralPlanOptions) string {
	rule := "\n商品清晰度检查（问题 kind 填 product_clarity）："
	switch {
	case options.Scene == "同城到店":
		rule += "观众看完说不出这家店提供什么、怎么体验时不通过。"
	case options.Format == viraldirector.DramaCommerceFormat:
		rule += "商品出场后观众仍不知道它是什么，或没有通过使用或细节证明优势时不通过；不要求讲解卖点，不因剧情夸张否决。"
	case options.StudioFlow && options.Format == "":
		rule += "商品正式出场后观众仍看不懂它是什么，或全片缺少能证明优势的实际使用或细节时不通过；尊重已确认剧情安排的产品出场时段，不得因 0–3 秒未出现商品而否决。"
	case viraldirector.StoryScene(options.Scene):
		rule += "商品出场后观众仍看不懂它是什么、用来做什么时不通过；不要求讲解卖点。"
	default:
		rule += "观众看完说不出这是什么商品、该演示的商品没有展示关键操作与结果、或核心卖点没有对应画面时不通过；引用应补充交代的那个镜头原文，指出要补的动作或画面。"
	}
	if viralSelling(options) {
		rule += studioProductFirst + "带货稿若全片缺乏优势的具体证明、仅靠人物情绪代替结果，或核心操作与说明冲突，均为实质内容问题，必须标 content 并指出修改哪一镜。仅交代措辞不清标 product_clarity。"
	}
	return rule + "userProductFacts 与 confirmedProduct 中【可见】【用户】或无标签的条目是已确认事实，【推测】条目不是事实。"
}

func normalizeViralProductClarity(in *ViralProductClarity) *ViralProductClarity {
	if in == nil {
		return nil
	}
	out := &ViralProductClarity{Identity: videoReplicationClipRunes(strings.TrimSpace(in.Identity), 300), Usage: videoReplicationClipRunes(strings.TrimSpace(in.Usage), 300), Proof: videoReplicationClipRunes(strings.TrimSpace(in.Proof), 300)}
	if out.Identity == "" && out.Usage == "" && out.Proof == "" {
		return nil
	}
	return out
}
