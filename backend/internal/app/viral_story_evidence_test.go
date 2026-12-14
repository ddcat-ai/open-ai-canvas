package app

import "testing"

func TestStudioAssetsFromPlot(t *testing.T) {
	for _, tc := range []struct {
		plot                   string
		audio                  bool
		images, scenes, voices int
	}{
		{"商品旋转展示", false, 0, 0, 0},
		{"【角色：阿明】在【场景：车站】等车，转到【场景：家里】。", true, 1, 2, 0},
		{"【角色：阿明】【角色：小雨】【阿明】：“走啦！”【阿明】：“等一下。”【旁白】：“列车出发。”", true, 2, 0, 2},
		{"【角色：小雨】【小雨】：“快点。”", false, 1, 0, 0},
		{"【旁白】：“天亮了。”", true, 0, 0, 1},
	} {
		s := viralStudioStory{Plot: tc.plot}
		for _, n := range []string{"阿明", "小雨", "旁白", "无关人物", "家里", "车站"} {
			kind := "character"
			if n == "家里" || n == "车站" {
				kind = "scene"
			}
			s.Assets = append(s.Assets, viralStudioStoryAsset{Name: n, Kind: kind, VoiceText: "杜撰"})
		}
		if tc.images+tc.voices+tc.scenes == 0 {
			s.Assets = nil
		}
		if !matchStudioAssets(&s, tc.audio) {
			t.Fatal(tc)
		}
		var i, j, k int
		for _, a := range s.Assets {
			if a.Kind == "scene" {
				j++
			} else if !a.VoiceOnly {
				i++
			}
			if a.VoiceText != "" {
				k++
			}
			if a.VoiceText == "杜撰" {
				t.Fatal(a)
			}
		}
		if i != tc.images || j != tc.scenes || k != tc.voices {
			t.Fatal(tc, s.Assets)
		}
	}
	if matchStudioAssets(&viralStudioStory{Plot: "【角色：小雨】"}, true) {
		t.Fatal("missing character")
	}
}
