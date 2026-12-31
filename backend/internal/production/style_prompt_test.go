package production

import (
	"strings"
	"testing"
)

const oldPalaceStyle = "真人实拍短剧质感，自然景深。题材场景：古代宫廷：朱红宫墙、琉璃瓦。色彩光影：正红、明黄、墨绿，暖色侧光。服化道：织锦华服、发髻步摇。禁止：现代物件"
const palaceRenderStyle = "表现形式：真人实拍短剧质感，自然景深。色彩光影：正红、明黄、墨绿，暖色侧光"

func TestRenderStylePromptRecognizesOnlyCompiledPresetLayout(t *testing.T) {
	for _, text := range []string{oldPalaceStyle, "表现形式：" + oldPalaceStyle, palaceRenderStyle} {
		if got := RenderStylePrompt(text); got != palaceRenderStyle {
			t.Fatalf("rendered style = %q, want %q", got, palaceRenderStyle)
		}
	}
	for _, text := range []string{
		"自由画风。题材场景：山河。色彩光影：留白。服化道：青衫",
		"场记。" + oldPalaceStyle,
		oldPalaceStyle + "。另有一件红衣来自原文",
		"  素描\n画出青砖议事厅的实物  ",
	} {
		if got := RenderStylePrompt(text); got != text {
			t.Fatalf("edited free-form text %q into %q", text, got)
		}
	}
}

func TestProductionPromptsProjectStyleWithoutEditingStoryFacts(t *testing.T) {
	const source = "李浩穿棉布袍走进青砖议事厅，案头放着一块琉璃瓦。"
	settings := Settings{StylePrompt: oldPalaceStyle}
	chapters := []Chapter{{Text: source}}
	for label, prompt := range map[string]string{
		"bible":       BiblePrompt("边镇", settings, chapters, 2000, nil),
		"late assets": LateAssetPrompt("边镇", settings, []LateAsset{{Kind: "scene", Name: "议事厅"}}, chapters, "", nil),
		"script":      ScriptPrompt(ScriptContext{Settings: settings, VisualRules: oldPalaceStyle, SourceChapters: chapters}),
		"segment":     SegmentVideoPrompt(SegmentPromptInput{Style: oldPalaceStyle, VisualRules: oldPalaceStyle, Shots: []SegmentShot{{Action: source, DurationMs: 2500}}}),
		"asset":       CastImagePrompt(AssetSettings{}, "scene", "议事厅", source, oldPalaceStyle, oldPalaceStyle),
	} {
		t.Run(label, func(t *testing.T) {
			for _, want := range []string{source, "表现形式：真人实拍短剧质感，自然景深", "色彩光影：正红", "明黄", "墨绿，暖色侧光"} {
				if !strings.Contains(prompt, want) {
					t.Fatalf("missing %q in %s", want, prompt)
				}
			}
			for _, example := range []string{"朱红宫墙", "织锦华服", "现代物件"} {
				if strings.Contains(prompt, example) {
					t.Fatalf("injected preset example %q into %s", example, prompt)
				}
			}
		})
	}
	const confirmed = "原文注明仪式当天重穿织锦华服。"
	if prompt := SegmentVideoPrompt(SegmentPromptInput{Style: oldPalaceStyle, VisualRules: confirmed}); !strings.Contains(prompt, confirmed) {
		t.Fatalf("lost confirmed costume in %s", prompt)
	}
}
