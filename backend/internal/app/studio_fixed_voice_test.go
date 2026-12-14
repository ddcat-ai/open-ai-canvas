package app

import "testing"

func TestStudioFixedVoiceRecovery(t *testing.T) {
	story := viralStudioStory{Plot: "3–8秒 丽嫔：“妹妹这是怎么了？”\n婉贵人内心独白（无声表演）：闭眼。\n宫女小翠走过。字幕：“静谧空间”。", Assets: []viralStudioStoryAsset{
		{ID: "asset-1", Kind: "character", Name: "婉贵人"}, {ID: "asset-2", Kind: "character", Name: "丽嫔"}, {ID: "asset-3", Kind: "character", Name: "宫女小翠"}, {ID: "asset-4", Kind: "scene", Name: "字幕"},
	}}
	story.DisplayOnly = true
	restoreNamedStudioLines(&story)
	if story.Assets[1].VoiceText != "" {
		t.Fatal("display-only speech")
	}
	story.DisplayOnly = false
	restoreNamedStudioLines(&story)
	for i, a := range story.Assets {
		if (i == 1 && (a.VoiceText != "妹妹这是怎么了？" || a.ID != "asset-2")) || (i != 1 && a.VoiceText != "") {
			t.Fatal(a)
		}
	}
	story.Assets[1].VoiceText = "已确认的台词"
	restoreNamedStudioLines(&story)
	if story.Assets[1].VoiceText != "已确认的台词" {
		t.Fatal("replaced selected speech")
	}
}
