package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaSegmentPropsStayWithTheirShotAcrossReferenceModes(t *testing.T) {
	shots := []model.DramaShot{
		{Position: 0, DurationMs: 3000, ImagePrompt: "掌柜靠在门前。", Action: "掌柜推开木门等回话。", Speaker: "掌柜", Dialogue: "茶叶什么价？"},
		{Position: 1, DurationMs: 4000, PropIDsJSON: `["manifest"]`, ImagePrompt: "货单放在柜上。", Action: "伙计拿起货单递给掌柜。"},
	}
	cast := map[string]model.DramaCast{
		"manifest": {ID: "manifest", Name: "货单", Kind: "prop"},
		"scale":    {ID: "scale", Name: "铜秤", Kind: "prop"},
	}
	for _, test := range []struct {
		name      string
		rows      []model.DramaSegment
		reference string
	}{
		{"自动引用本镜道具", nil, "货单（参考图1）"},
		{"手选另一份参考资料", []model.DramaSegment{{ReferenceCastIDsJSON: `["scale"]`}}, "铜秤（参考图1）"},
	} {
		t.Run(test.name, func(t *testing.T) {
			drafts := buildDramaSegmentDrafts(DramaSettings{}, dramaBibleMeta{}, shots, cast, test.rows)
			if len(drafts) != 1 {
				t.Fatalf("expected one segment, got %d", len(drafts))
			}
			prompt := production.SegmentWriterPrompt(drafts[0].input, "", nil)
			_, material, hasMaterial := strings.Cut(prompt, "【本段素材稿】\n")
			header, shotText, hasFirst := strings.Cut(material, "【00.00—03.00秒｜镜头一")
			first, second, hasSecond := strings.Cut(shotText, "【03.00—07.00秒｜镜头二")
			if !hasMaterial || !hasFirst || !hasSecond || !strings.Contains(header, test.reference) {
				t.Fatalf("missing reference or shot timing in writer input: %s", material)
			}
			if !strings.Contains(first, shots[0].Action) || strings.Contains(first, "本镜关联道具") || strings.Contains(first, "货单") || strings.Contains(first, "铜秤") {
				t.Fatalf("the opening must retain the authored action without assigning later or manually attached props: %s", first)
			}
			if !strings.Contains(second, "本镜关联道具：货单。") || !strings.Contains(second, shots[1].ImagePrompt) || !strings.Contains(second, shots[1].Action) || strings.Contains(second, "铜秤") {
				t.Fatalf("handoff must retain its own prop, starting position and transfer: %s", second)
			}
		})
	}
}
