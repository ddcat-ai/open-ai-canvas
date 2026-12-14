package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/model"
)

// ViralDirectorPlan makes creative intent reviewable alongside the actual shots.
// It is not a score or a guarantee of the upstream model's visual performance.
type ViralDirectorPlan struct {
	Parts           []studioPart `json:"parts,omitempty"`
	Tone            string       `json:"tone"`
	Pacing          string       `json:"pacing"`
	HookFirstFrame  string       `json:"hookFirstFrame"`
	HookBy3s        string       `json:"hookBy3s"`
	HookProductLink string       `json:"hookProductLink"`
	HookPayoff      string       `json:"hookPayoff"`
	PropPolicy      string       `json:"propPolicy"`
	// OpeningStyle 写开场出现方式（钩子机制 + 主体入画方式）；EditStyle 写按产品与参考片定的剪辑节奏和转场清单。
	OpeningStyle string `json:"openingStyle,omitempty"`
	EditStyle    string `json:"editStyle,omitempty"`
}

func normalizeViralDirector(in *ViralDirectorPlan) *ViralDirectorPlan {
	if in == nil {
		return nil
	}
	out := *in
	for _, field := range []*string{&out.Tone, &out.Pacing, &out.HookFirstFrame, &out.HookBy3s, &out.HookProductLink, &out.HookPayoff, &out.PropPolicy, &out.OpeningStyle, &out.EditStyle} {
		*field = videoReplicationClipRunes(strings.TrimSpace(*field), 400)
	}
	return &out
}

func viralValidSubtitleStyle(style string) bool {
	switch style {
	case "", "auto", "clean", "editorial", "bold":
		return true
	}
	return false
}

func viralValidSubtitleFont(font string) bool {
	switch font {
	case "", "auto", "sans", "serif":
		return true
	}
	return false
}

// Only newly directed batches require the new contract; old saved scripts can
// still be edited without fabricating a director plan for them.
func validateViralDirection(script ViralScript, inputs *ViralScriptInputs) error {
	if inputs == nil || inputs.DirectorVersion == "" {
		return nil
	}
	if err := validateViralNarrative(script, inputs); err != nil {
		return err
	}
	d := script.Director
	if d == nil {
		return fmt.Errorf("脚本缺少导演方案：请补齐产品调性、前三秒钩子、兑现与道具依据")
	}
	for _, field := range []struct{ label, value string }{
		{"产品调性", d.Tone}, {"节奏安排", d.Pacing}, {"开场第一帧", d.HookFirstFrame},
		{"三秒内事件", d.HookBy3s}, {"钩子与商品的关联", d.HookProductLink}, {"后续兑现", d.HookPayoff}, {"道具依据", d.PropPolicy},
	} {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("导演方案缺少%s，请补齐后再生成", field.label)
		}
	}
	if inputs.DirectorVersion >= viralDirectorDesignVersion {
		if strings.TrimSpace(d.OpeningStyle) == "" || strings.TrimSpace(d.EditStyle) == "" {
			return fmt.Errorf("导演方案缺少开场出现方式或剪辑方式，请补齐后再生成")
		}
		if script.TextDesign == nil || !viralValidTextFont(script.TextDesign.Font) {
			return fmt.Errorf("脚本缺少按产品选择的字体与排版方案")
		}
	}
	if len(script.Shots) == 0 || script.Shots[0].Start != 0 {
		return fmt.Errorf("开场镜头须从第一帧开始")
	}
	if !viralImageMention.MatchString(d.HookProductLink) || strings.TrimSpace(script.Shots[0].Evidence) == "" {
		return fmt.Errorf("开场须写明商品素材关联（@图片N）和首镜证据，不能只写氛围或特效")
	}
	for i, shot := range script.Shots {
		if strings.TrimSpace(shot.Performance) == "" {
			return fmt.Errorf("镜头 %d 缺少人物触发、微反应与行动；无人出镜请明确注明", i+1)
		}
		if i < len(script.Shots)-1 && strings.TrimSpace(shot.Transition) == "" {
			return fmt.Errorf("镜头 %d 缺少结束态到下一镜首帧的衔接", i+1)
		}
		voice := strings.TrimSpace(shot.Voiceover)
		if voice == "" {
			continue
		}
		if inputs.DisplayOnly || !inputs.GenerateAudio {
			return fmt.Errorf("镜头 %d 的无口播设定与台词冲突，请清空口播", i+1)
		}
		if strings.TrimSpace(shot.Delivery) == "" {
			return fmt.Errorf("镜头 %d 有台词但缺少情境语气、重音与停顿", i+1)
		}
	}
	return nil
}

var viralVoiceLabel = regexp.MustCompile(`【@音频\d+[^】]*】|@音频\d+`)
var viralSpeakerLabel = regexp.MustCompile(`(?m)^[\t ]*[“"'「『]*[\t ]*(?:[（(\[【](?:男主|女主|旁白|男声|女声|角色[0-9一二三四五六七八九十]+)[）)\]】][\t ]*[:：]?|(?:男主|女主|旁白|男声|女声|角色[0-9一二三四五六七八九十]+)[\t ]*[:：])[\t ]*`)

// Only explicit speaker labels at a line start are metadata. Ordinary speech
// such as "注意：..." must retain both its words and the colon pause.
func viralSpokenDialogue(text string) string {
	return viralSpeakerLabel.ReplaceAllString(viralVoiceLabel.ReplaceAllString(text, ""), "")
}

// Budget the spoken line before synthesis; this is not measured speech alignment.
// Twelve units per second allow four CJK syllables or two spaced words, with
// separate time for entering/leaving the line and pauses inside it.
func viralDialogueFits(text string, seconds float64) bool {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return false
	}
	return viralDialogueUnits(text) <= viralDialogueMaxUnits(text, seconds)
}

func viralDialogueMaxUnits(text string, seconds float64) int {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0
	}
	spoken := strings.TrimFunc(viralSpokenDialogue(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	// Terminal punctuation shares the release allowance; an interior punctuation
	// group is one pause, even for an ellipsis or combined question/exclamation.
	pause, group := 0.0, 0.0
	for _, r := range spoken {
		switch r {
		case ',', '，', '、', ':', '：':
			group = max(group, 0.15)
		case '.', '。', ';', '；', '?', '？', '!', '！', '…', '\n':
			group = max(group, 0.25)
		default:
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				pause += group
				group = 0
			}
		}
	}
	return max(0, int(math.Floor((seconds-0.25-pause)*12+1e-9)))
}

func viralDialogueUnits(text string) int {
	cjk, words, inWord := 0, 0, false
	for _, r := range viralSpokenDialogue(text) {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			cjk++
			inWord = false
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				words++
			}
			inWord = true
		} else if r != '\'' && r != '’' && r != '-' {
			inWord = false
		}
	}
	return cjk*3 + words*6
}

type ViralCaptionCue struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
}

type ViralCaptionPlan struct {
	Style    string            `json:"style"`
	Font     string            `json:"font,omitempty"`
	Cues     []ViralCaptionCue `json:"cues"`
	Design   *ViralTextDesign  `json:"design,omitempty"`
	Overlays []ViralOverlayCue `json:"overlays,omitempty"`
}

func viralDirectorExecution(script ViralScript, start, end int) string {
	var sections []string
	if script.Director != nil && start == 0 {
		d := script.Director
		sections = append(sections, "品牌与叙事："+strings.Join([]string{d.Tone, d.Pacing, d.HookFirstFrame, d.HookBy3s, d.HookProductLink, d.HookPayoff, d.PropPolicy}, "；"))
	}
	for _, shot := range script.Shots {
		if shot.End <= float64(start) || shot.Start >= float64(end) {
			continue
		}
		line := fmt.Sprintf("%g-%g秒：表演=%s", shot.Start-float64(start), shot.End-float64(start), shot.Performance)
		if shot.Transition != "" {
			line += "；镜头交接=" + shot.Transition
		}
		sections = append(sections, line)
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n## 导演执行\n" + strings.Join(sections, "\n")
}

func validateViralCaptionSubmission(script ViralScript, inputs *ViralScriptInputs, request ViralGenerateInput) error {
	if inputs == nil || !inputs.Subtitles || inputs.DisplayOnly {
		return nil
	}
	if !inputs.GenerateAudio {
		return fmt.Errorf("字幕已开启但脚本不生成口播，请启用声音或关闭字幕")
	}
	if !viralValidSubtitleStyle(inputs.SubtitleStyle) {
		return fmt.Errorf("字幕样式无效，请返回脚本设置重新选择")
	}
	if !viralValidSubtitleFont(inputs.SubtitleFont) {
		return fmt.Errorf("字幕字体无效，请返回脚本设置重新选择")
	}
	start := 0
	for i, segment := range request.Segments {
		end := start + segment.Seconds
		for _, shot := range script.Shots {
			if shot.End <= float64(start) || shot.Start >= float64(end) || strings.TrimSpace(shot.Voiceover) == "" {
				continue
			}
			if !strings.Contains(segment.Prompt, strings.TrimSpace(shot.Voiceover)) {
				return fmt.Errorf("第 %d 段提示词已改动脚本台词；字幕按已保存台词生成，请先保存脚本修改", i+1)
			}
		}
		start = end
	}
	return nil
}

func buildViralCaptionPlan(script ViralScript, inputs *ViralScriptInputs) *ViralCaptionPlan {
	if inputs == nil {
		return nil
	}
	plan := &ViralCaptionPlan{Style: firstNonEmpty(inputs.SubtitleStyle, "auto"), Font: firstNonEmpty(inputs.SubtitleFont, "auto"), Cues: []ViralCaptionCue{}, Design: normalizeViralTextDesign(script.TextDesign)}
	if inputs.Subtitles && !inputs.DisplayOnly && inputs.GenerateAudio {
		for _, shot := range script.Shots {
			spoken := strings.TrimSpace(viralVoiceLabel.ReplaceAllString(shot.Voiceover, ""))
			for _, cue := range videoReplicationSubtitleCues(spoken, int64(shot.Start*1000), int64((shot.End-shot.Start)*1000)) {
				plan.Cues = append(plan.Cues, ViralCaptionCue{StartMs: cue.StartMs, EndMs: cue.StartMs + cue.DurationMs, Text: cue.Text})
			}
		}
	}
	if inputs.TextOverlays {
		plan.Overlays = viralOverlayCues(script.Shots)
	}
	if len(plan.Cues) == 0 && len(plan.Overlays) == 0 {
		return nil
	}
	return plan
}

func requireCaptionRenderer(ctx context.Context, font, style string) error {
	ffmpeg, err := renderFfmpegBinary()
	if err != nil {
		return fmt.Errorf("字幕合成环境不可用")
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-filters")
	output, err := cmd.Output()
	if err != nil || !strings.Contains(string(output), "ass") {
		return fmt.Errorf("当前合成环境不支持 ASS 字幕，请联系管理员")
	}
	if _, err := viralCaptionFamily(font, style); err != nil {
		return fmt.Errorf("当前合成环境缺少所选中文字体，请联系管理员")
	}
	return nil
}

// viralTextNeedsCompose：脚本要在后期叠加字幕或花字时，成片必须经过 FFmpeg 合成。
func viralTextNeedsCompose(script ViralScript, inputs *ViralScriptInputs) bool {
	return buildViralCaptionPlan(script, inputs) != nil
}

func viralCaptionASS(plan *ViralCaptionPlan, width, height int) (string, error) {
	if plan == nil || (len(plan.Cues) == 0 && len(plan.Overlays) == 0) {
		return "", nil
	}
	family, bold, err := viralTextFace(viralSubtitleFont(plan))
	if err != nil {
		return "", err
	}
	size := max(32, height/24)
	outline, margin := 2, max(54, height/16)
	switch viralSubtitleStyle(plan) {
	case "editorial":
		size, outline, margin = max(29, height/29), 1, max(80, height/10)
		if bold < 0 {
			bold = 0
		}
	case "bold":
		size, outline, margin = max(38, height/19), 3, max(60, height/15)
	}
	overlayStyles, err := viralOverlayStyles(plan.Design, plan.Overlays, width, height)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nScaledBorderAndShadow: yes\nWrapStyle: 2\n\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n", width, height)
	fmt.Fprintf(&out, "Style: Default,%s,%d,&H00FFFFFF,&H00FFFFFF,&HCC101010,&H66000000,%d,0,1,%d,0,2,%d,%d,%d,1\n", family, size, bold, outline, margin, margin, margin)
	out.WriteString(overlayStyles)
	out.WriteString("\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for _, cue := range plan.Cues {
		if cue.EndMs <= cue.StartMs || strings.TrimSpace(cue.Text) == "" {
			continue
		}
		fmt.Fprintf(&out, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", viralASSTime(cue.StartMs), viralASSTime(cue.EndMs), escapeViralASS(cue.Text))
	}
	for _, cue := range plan.Overlays {
		if cue.EndMs <= cue.StartMs || strings.TrimSpace(cue.Text) == "" {
			continue
		}
		out.WriteString(viralOverlayEvent(cue))
	}
	return out.String(), nil
}

func viralCaptionFamily(font, style string) (string, error) {
	_, serif := viralCaptionFamilyName(font, style)
	candidates := []struct{ family, path string }{}
	if serif {
		candidates = append(candidates,
			struct{ family, path string }{"Noto Serif CJK SC", filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "noto", "NotoSerifCJK-Regular.ttc")},
			struct{ family, path string }{"Noto Serif CJK SC", filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "noto-cjk", "NotoSerifCJK-Regular.ttc")},
			struct{ family, path string }{"Noto Serif CJK SC", filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "truetype", "noto", "NotoSerifCJK-Regular.ttc")},
			struct{ family, path string }{"SimSun", `C:\Windows\Fonts\simsun.ttc`},
		)
	} else {
		candidates = append(candidates,
			struct{ family, path string }{"Noto Sans CJK SC", filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "noto", "NotoSansCJK-Regular.ttc")},
			struct{ family, path string }{"Noto Sans CJK SC", filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "noto-cjk", "NotoSansCJK-Regular.ttc")},
			struct{ family, path string }{"Noto Sans CJK SC", filepath.Join(string(os.PathSeparator), "usr", "share", "fonts", "truetype", "noto", "NotoSansCJK-Regular.ttc")},
			struct{ family, path string }{"Microsoft YaHei", `C:\Windows\Fonts\msyh.ttc`},
			struct{ family, path string }{"Microsoft YaHei", `C:\Windows\Fonts\msyh.ttf`},
		)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate.path); err == nil && info.Size() > 0 {
			return candidate.family, nil
		}
	}
	return "", fmt.Errorf("selected CJK subtitle font is unavailable")
}

func viralCaptionFamilyName(font, style string) (string, bool) {
	serif := font == "serif" || (font == "auto" && style == "editorial")
	if serif {
		return "Noto Serif CJK SC", true
	}
	return "Noto Sans CJK SC", false
}

func viralASSTime(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	cs := (ms % 1000) / 10
	seconds := ms / 1000
	return fmt.Sprintf("%d:%02d:%02d.%02d", seconds/3600, seconds/60%60, seconds%60, cs)
}

func escapeViralASS(value string) string {
	value = strings.NewReplacer("\\", "\\\\", "{", "\\{", "}", "\\}", "\r", "", "\n", "\\N").Replace(value)
	if utf8.RuneCountInString(value) > 80 {
		value = string([]rune(value)[:80])
	}
	return value
}

func storyboardViralCaptions(project *model.VideoReplicationProject) *ViralCaptionPlan {
	if project == nil {
		return nil
	}
	var storyboard VideoReplicationStoryboard
	if json.Unmarshal([]byte(project.StoryboardJSON), &storyboard) != nil || storyboard.ViralCaptions == nil {
		return nil
	}
	if !videoReplicationParameters(project).Subtitles && len(storyboard.ViralCaptions.Overlays) == 0 {
		return nil
	}
	return storyboard.ViralCaptions
}
