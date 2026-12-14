package app

import (
	"slices"
	"testing"
)

func TestStudioScoreWireForms(t *testing.T) {
	for _, scores := range []string{
		`[18,16,13,12,8,9,4,4]`,
		`{"结尾":4,"黄金三秒":18,"剧情精彩":16,"持续观看":13,"原创":12,"自然植入":8,"商品真实":9,"可拍性":4}`,
		`{"商品真实10":9,"黄金三秒20":18,"剧情精彩20":16,"持续观看15":13,"原创15":12,"自然植入10":8,"可拍性5":4,"结尾5":4}`,
		`{"黄金三秒吸引力（20分）":"18","剧情精彩程度":16,"持续观看动力":13,"创意与原创性":12,"商品融入自然度":8,"商品真实性":9,"视频生成可执行性":4,"结尾记忆点":4}`,
	} {
		var v studioVerdict
		if err := ecommerceParseJSON(`{"scores":`+scores+`,"reason":"反转清楚","blockers":[]}`, &v); err != nil || v.grade().sum() != 84 || !slices.Equal(v.Scores, []int{18, 16, 13, 12, 8, 9, 4, 4}) {
			t.Fatal(v, err)
		}
		v.Blockers = []string{"虚构功能"}
		if v.grade().sum() >= 0 {
			t.Fatal("ignored blocker")
		}
	}
}

func TestStudioScoreRejectsBadDimensions(t *testing.T) {
	for _, raw := range []string{
		`[20,20,15,15,10,10,5]`, `[20,20,15,15,10,10,5,6]`, `[20,20,15,15,10,10,5,null]`, `[20,20,15,15,10,10,5,4.5]`,
		`{"黄金三秒":18,"剧情精彩":16,"持续观看":13,"原创":12,"自然植入":8,"商品真实":9,"可拍性":4,"原创15":4}`,
		`{"黄金三秒15":15,"剧情精彩":16,"持续观看":13,"原创":12,"自然植入":8,"商品真实":9,"可拍性":4,"结尾":4}`,
	} {
		var v studioVerdict
		_ = ecommerceParseJSON(`{"scores":`+raw+`,"reason":"测试","blockers":[]}`, &v)
		if v.grade().sum() >= 0 {
			t.Fatal(raw)
		}
	}
}
