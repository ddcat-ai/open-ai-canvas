package app

import (
	"slices"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestStudioCommerceEvidence(t *testing.T) {
	for category, id := range map[string]int{"耳机": 1110, "玩具": 1114, "服装": 1101} {
		b := studioResearchBoards(ViralInsight{Category: category})
		if !slices.Contains(b, id) || !slices.Contains(b, 1009) {
			t.Fatal(b)
		}
	}
	now := time.Now()
	ts := now.Add(-time.Hour).Unix()
	var rows []studioExample
	for _, board := range []int{1002, 1006, 1009, 1110} {
		title := "小剧场"
		if board == 1110 {
			title = "耳机小剧场"
		}
		item, ok := studioBoardEntry(model.DouyinVideo{Title: title, Board: board, Published: &ts}, ViralInsight{Category: "耳机"}, now)
		if !ok || board > 1005 && strings.Contains(item.Site, "榜第") {
			t.Fatal(item)
		}
		rows = append(rows, item)
	}
	studioSort(rows, now)
	if !rows[0].Match || !rows[0].Commerce || !studioMarketingArticle("耳机网络营销推广策略") {
		t.Fatal(rows)
	}
}
func TestStudioCommerceDialogue(t *testing.T) {
	shots := []ViralScriptShot{{Delivery: "丽嫔：(加重语气) “……你连看都不看一眼？”"}, {Delivery: "“即刻消除噪音”"}, {Voiceover: "原句", Delivery: "“你连看都不看一眼？”"}}
	studioRecoverDialogue(shots, "丽嫔：“妹妹，你连看都不看一眼？”")
	if !strings.Contains(shots[0].Voiceover, "你连看") || strings.Contains(shots[0].Delivery, "你连看") || shots[1].Voiceover != "" || shots[2].Voiceover != "原句" {
		t.Fatal(shots)
	}
	if !strings.Contains(studioCommerceRhythm(30, true, ""), "27–30") || strings.Contains(studioCommerceRhythm(30, true, "late"), "第10秒前") || strings.Contains(studioCommerceRhythm(15, false, ""), "第一句短台词") {
		t.Fatal("timing")
	}
}
