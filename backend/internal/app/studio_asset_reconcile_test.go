package app

import (
	"strings"
	"testing"
)

func TestStudioReconcileDoorway(t *testing.T) {
	for _, audio := range []bool{true, false} {
		out := viralStudioStory{Opening: "【场景：门外】【角色：小翠】站在门前", Plot: "【角色：统领】厉声喝问：“谁在门外？”【角色：小翠】吓得后退，喊道：“是我！”【场景：门内】【角色：皇上】点头。【场景：门内】【特写镜头】耳机。", Assets: []viralStudioStoryAsset{
			{Kind: "scene", Name: "门外", Prompt: "朱门"},
			{Kind: "character", Name: "皇上", VoiceOnly: true},
			{Kind: "character", Name: "统领", Prompt: "官服"},
			{Kind: "character", Name: "路人", Prompt: "青衣"},
		}}
		if !normalizeViralStudioStory(&out, audio) || !matchStudioAssets(&out, audio) || len(out.Assets) != 5 {
			t.Fatal(out)
		}
		seen := map[string]bool{}
		for _, a := range out.Assets {
			if seen[a.ID] || a.VoiceOnly || a.Prompt == "" || a.Name == "路人" {
				t.Fatal(a)
			}
			seen[a.ID] = true
			if (a.VoiceText != "") != (audio && (a.Name == "小翠" || a.Name == "统领")) {
				t.Fatal(a)
			}
			if a.Name == "门内" && !strings.Contains(a.Prompt, "空镜") {
				t.Fatal(a)
			}
			if a.Name == "小翠" && !strings.Contains(a.Prompt, "三视图") {
				t.Fatal(a)
			}
		}
	}
}

func TestStudioReconcileConstraints(t *testing.T) {
	v := viralStudioStory{Opening: "【旁白】：“夜深了。”", Plot: "【场景：屋内】灯光亮起"}
	if !matchStudioAssets(&v, true) || len(v.Assets) != 2 || !v.Assets[1].VoiceOnly || v.Assets[1].Prompt != "" {
		t.Fatal(v)
	}
	for _, text := range []string{"【角色：甲】【场景：甲】", "【角色：一】【角色：二】【角色：三】【角色：四】【角色：五】【角色：六】【角色：七】【角色：八】【角色：九】"} {
		if matchStudioAssets(&viralStudioStory{Plot: text}, true) {
			t.Fatal("invalid assets accepted")
		}
	}
}
