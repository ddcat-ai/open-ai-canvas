package app

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

func studioResearchBoards(insight ViralInsight) []int {
	boards := []int{1009, 1006, 1007, 1008, 1001, 1002, 1003, 1004, 1005}
	text := insight.Name + " " + insight.Category
	leaf := viralSearchCategoryKeyword(insight.Category)
	aliases := map[int]string{1101: "服装 男装 穿搭 童装", 1104: "美容 防晒", 1106: "洗发水 洗发露 沐浴露 洗衣液", 1108: "婴儿车 宝宝", 1110: "耳机 音箱 相机 手机 电脑", 1114: "玩具 拼图", 1119: "养宠 猫咪 狗狗"}
	var matches []int
	for id, terms := range subjectBoards {
		if id == 1009 {
			continue
		}
		for _, term := range append(terms[:], strings.Fields(aliases[id])...) {
			if term != "" && (strings.Contains(text, term) || (len([]rune(leaf)) >= 2 && strings.Contains(term, leaf))) {
				matches = append(matches, id)
				break
			}
		}
	}
	slices.Sort(matches)
	return append(matches[:min(2, len(matches))], boards...)
}

func studioMarketingArticle(title string) bool {
	for _, word := range []string{"营销推广策略", "广告投流", "广告投放", "代运营", "招商加盟", "软文推广"} {
		if strings.Contains(title, word) {
			return true
		}
	}
	return false
}

func studioCommerceRhythm(seconds int, speech bool, pace string) string {
	hook := min(3, seconds)
	payoff := max(hook, seconds-min(4, max(1, seconds/10)))
	rule := fmt.Sprintf("总长%d秒。短剧带货从真实使用倒推人物目标和阻碍。0–%d秒用一个能看懂的意外动作改变局势，让观众知道谁将失去什么，第一帧兑现所选Hook。创意决定冲突，风格落实到构图和表演，技能落实到具体动作。", seconds, hook)
	if seconds >= 10 {
		rule += fmt.Sprintf("约每%d秒有新信息、选择或后果，避免同一表情反复切镜。约%d–%d秒用人物行动或一句回话兑现开场悬念，商品仍在使用或交接，避免摆拍淡出。", max(2, min(5, seconds/7)), payoff, seconds)
	}
	if seconds >= 15 && normalizeViralProductEntryPace(pace) == "" {
		rule += fmt.Sprintf("自动节奏下建议第%d秒前让商品参与冲突，至少半片用于真实操作、细节与对手反应。明确指定的亮相时间优先。", max(5, seconds/3))
	}
	if speech && seconds >= 10 {
		rule += "有声对手戏用第一句短台词挑起争端，中间用反问或抢答推动使用，尾句回扣第一句，每句都改变对方行动。用户要求默剧时改用动作。"
	} else if !speech {
		rule += "无口播，全靠动作与对方反应完成反转。"
	}
	return rule + "拿掉商品仍能解决冲突就重构情节。用可核实的细节解释购买理由，不能用消音、特效或表演暗示未经证实的功效。参考仅借鉴手法，说明哪条有效案例影响了哪一拍，无关案例忽略。纯展示或科普遵守用户形式，不强加角色。"
}

var studioSpokenQuote = regexp.MustCompile(`[“"]([^“”"\n]+)[”"]`)

// Recover misplaced lines only when the confirmed story contains the words.
func studioRecoverDialogue(shots []ViralScriptShot, plot string) {
	for i := range shots {
		s := &shots[i]
		if strings.TrimSpace(s.Voiceover) != "" || strings.Contains(s.Delivery, "无声") || strings.Contains(s.Delivery, "无对白") {
			continue
		}
		quotes := studioSpokenQuote.FindAllStringSubmatch(s.Delivery, -1)
		if len(quotes) != 1 {
			continue
		}
		words := strings.Trim(quotes[0][1], " …")
		if words == "" || !strings.Contains(plot, words) {
			continue
		}
		s.Voiceover = quotes[0][0]
		s.Delivery = strings.TrimSpace(strings.Replace(s.Delivery, quotes[0][0], "", 1))
	}
}
