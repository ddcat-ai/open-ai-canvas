package production

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SegmentShot 是剧情段提示词需要的单镜信息。
type SegmentShot struct {
	Scene       string
	Props       []string
	ShotSize    string
	Camera      string
	ImagePrompt string
	Action      string
	VideoPrompt string
	Speaker     string
	Dialogue    string
	DurationMs  int64
	Transition  string
}

// SegmentReference 是段内出场的角色、道具或场景；Label 与提交时参考图的顺序一致（参考图1、参考图2…）。
type SegmentReference struct {
	Label          string
	AttachmentOnly bool
	Kind           string
	Name           string
	Detail         string
	Voice          string
}

// SegmentPromptInput 是组装一整段多镜头视频提示词的全部输入。
type SegmentPromptInput struct {
	Index            int
	Count            int
	Title            string
	AspectRatio      string
	StyleName        string
	Style            string
	VisualRules      string
	WorldDirection   string
	SoundMode        string
	TrailingHandleMs int64
	Language         string
	GenerateAudio    bool
	Shots            []SegmentShot
	References       []SegmentReference
	// FirstFrame 表示请求会附带上一段正片的尾帧作为本段首帧。
	FirstFrame           bool
	TailFrameAsReference bool
	// Independent 表示各段并行独立生成：不带上一段画面，段尾也不需要为下一段做硬定格。
	Independent bool
	NewScene    bool
	EndAtCut    bool
	// PauseMs 是台词后的气口，已计入镜头时长；为 0 时按默认值。
	PauseMs            int64
	CharsPerSecond     float64
	AverageShotSeconds float64
	// Performance / CameraMotion 是作品的表演强度与运镜动感 1–10（见 StoryboardSettings），0 按默认档。
	Performance  int
	CameraMotion int
	// MaxChars 是撰写正文的目标字符数上限（视频模型上限扣除系统追加的参考图说明与余量）；0 表示不限。
	MaxChars int
}

const (
	SoundOnSet     = "on_set"
	SoundAsWritten = "as_written"
	SoundSilent    = "silent"
)

func SegmentSoundDirection(generateAudio bool, mode string) string {
	switch {
	case !generateAudio || mode == SoundSilent:
		return "静音出片。画内发话按台词做口型，画外对白与旁白只作表演计时。"
	case mode == SoundAsWritten:
		return "依导演稿安排声音，按明确的声源、配乐入点与收束出声。"
	default:
		return "无背景音乐。仅生成镜头表中的人声、连续环境底声与动作音效，配乐留给全片剪辑。"
	}
}

func (in SegmentPromptInput) continuesToNextSegment() bool {
	return !in.Independent && !in.EndAtCut && in.Index < in.Count-1
}

var shotLens = map[string]string{"特写": "85mm", "近景": "50mm", "中景": "35mm", "全景": "24mm", "远景": "16mm"}

// cameraMoves 按运镜动感给出镜头表里运镜的写法：1–3 档缓慢、4–7 档按情绪、8–10 档快速。
var cameraMoves = [...]struct{ name, slow, medium, fast string }{
	{"固定", "固定机位", "固定机位", "固定机位"},
	{"推", "缓慢推近", "随情绪推近", "快速推近"},
	{"拉", "缓慢拉远", "拉远交代环境", "快速拉远"},
	{"摇", "原地缓慢横摇", "原地水平横摇", "原地快速甩摇"},
	{"横移", "机位缓慢沿直线横移", "机位平稳沿直线横移", "机位快速沿直线横移"},
	{"跟", "平稳跟拍", "跟随主体移动", "手持跟拍"},
	{"环绕", "小幅弧线环绕", "弧线环绕", "环绕运镜"},
	{"升降", "缓慢升降", "垂直升降", "大幅升降"},
	{"手持", "轻微手持", "手持跟拍，带呼吸感", "手持晃动跟拍"},
}

func cameraMoveText(level int, camera string) string {
	for _, move := range cameraMoves {
		if move.name == camera {
			switch level = normalizedDirectionLevel(level, DefaultCameraLevel); {
			case level <= 3:
				return move.slow
			case level >= 8:
				return move.fast
			default:
				return move.medium
			}
		}
	}
	return strings.TrimSpace(camera)
}

var chineseOrdinals = []string{"一", "二", "三", "四", "五", "六", "七", "八", "九", "十", "十一", "十二"}

func chineseOrdinal(index int) string {
	if index >= 0 && index < len(chineseOrdinals) {
		return chineseOrdinals[index]
	}
	return fmt.Sprint(index + 1)
}

// segmentClock 输出“05.50”样式的段内时间码。
func segmentClock(ms int64) string {
	return fmt.Sprintf("%05.2f", float64(ms)/1000)
}

func secondsText(ms int64) string {
	seconds := fmt.Sprintf("%.2f", float64(ms)/1000)
	return strings.TrimSuffix(strings.TrimRight(seconds, "0"), ".")
}

// SegmentVideoPrompt 把一个剧情段组装成可整段生成的多镜头视频提示词：
// 段头（承接、时长、画幅、风格）、视觉与首帧、场景与站位、角色参考、声音，以及按段内时间码切分的每个镜头。
// 尾帧续接时段末镜头预留收势作为下一段的接续基准；并行出片（Independent）不留。
func SegmentVideoPrompt(in SegmentPromptInput) string {
	var b strings.Builder
	style := RenderStylePrompt(firstNonEmpty(in.Style, in.StyleName, "写实电影感"))
	styleName := firstNonEmpty(in.StyleName, style)
	unnamedSentence := strings.TrimSpace(in.StyleName) == "" && strings.ContainsAny(style, "，。；！？")
	if unnamedSentence || utf8.RuneCountInString(styleName) > maxStyleNameRunes || strings.ContainsAny(styleName, "\r\n|｜") {
		styleName = "自定义画风"
	}
	language := firstNonEmpty(in.Language, "中文")
	var total int64
	var characterSpeech, narration bool
	for _, shot := range in.Shots {
		total += shot.DurationMs
		if strings.TrimSpace(shot.Dialogue) != "" {
			if speaker := strings.TrimSpace(shot.Speaker); speaker == "" || IsNarrator(speaker) {
				narration = true
			} else {
				characterSpeech = true
			}
		}
	}
	withRef := func(ref SegmentReference) string {
		if ref.Label != "" {
			return ref.Name + "（" + ref.Label + "）"
		}
		return ref.Name
	}

	audioMode := "有声·无台词"
	switch {
	case !in.GenerateAudio || in.SoundMode == SoundSilent:
		audioMode = "静音画面"
	case characterSpeech:
		audioMode = language + "对白"
	case narration:
		audioMode = language + "旁白"
	}
	fmt.Fprintf(&b, "第%d段视频《%s》\n", in.Index+1, firstNonEmpty(in.Title, "剧情段"))
	fmt.Fprintf(&b, "%s秒｜%s｜%s｜%s｜无字幕｜%d个镜头\n", secondsText(total+in.TrailingHandleMs), firstNonEmpty(in.AspectRatio, "9:16"), styleName, audioMode, len(in.Shots))

	b.WriteString("\n【视觉与首帧】\n")
	if len(in.Shots) > 0 {
		first := in.Shots[0]
		if in.NewScene {
			b.WriteString("换场按本段首镜重新建立空间。")
		}
		switch {
		case in.TailFrameAsReference:
			fmt.Fprintf(&b, "视频请求将以第%d段尾帧作开场参考图。本段起幅：", in.Index)
		case in.FirstFrame:
			fmt.Fprintf(&b, "视频请求将以第%d段尾帧作首帧。本段起幅：", in.Index)
		case in.Index > 0 && in.Independent:
			b.WriteString("本段独立生成，起幅依据本段文字：")
		case in.Index > 0:
			b.WriteString("首帧（未附上段画面，按文字描述）：")
		default:
			b.WriteString("首帧：")
		}
		b.WriteString(strings.TrimSpace(firstNonEmpty(first.ImagePrompt, first.Action)) + "。\n")
	}
	if style != styleName {
		fmt.Fprintf(&b, "画风：%s\n", style)
	}
	if rules := strings.TrimSpace(RenderStylePrompt(in.VisualRules)); rules != "" && rules != style {
		b.WriteString(rules + "。\n")
	}
	if in.WorldDirection != "" {
		b.WriteString("【作品世界锚卡】\n" + in.WorldDirection + "\n")
	}
	for _, ref := range in.References {
		if ref.Kind == "image" {
			if ref.Label != "" {
				fmt.Fprintf(&b, "补充参考：%s（%s），结合本段剧情使用该图的视觉信息，不凭图片名称增加角色或台词。\n", ref.Name, ref.Label)
			} else if ref.AttachmentOnly {
				fmt.Fprintf(&b, "随段附图：%s，按本段动作使用其视觉特征。\n", ref.Name)
			} else {
				fmt.Fprintf(&b, "文字参考：%s，结合本段剧情使用这张图片所代表的视觉设定，不凭图片名称增加角色或台词。\n", ref.Name)
			}
		}
	}

	b.WriteString("\n【场景布局、人物站位与机位轴线】\n")
	scenes := []string{}
	for _, ref := range in.References {
		if ref.Kind == "scene" {
			line := withRef(ref)
			if detail := strings.TrimSpace(ref.Detail); detail != "" {
				line += "：" + detail
			}
			scenes = append(scenes, line)
		}
	}
	if len(scenes) == 0 {
		seen := map[string]bool{}
		for _, shot := range in.Shots {
			if name := strings.TrimSpace(shot.Scene); name != "" && !seen[name] {
				seen[name] = true
				scenes = append(scenes, name)
			}
		}
	}
	if len(scenes) > 0 {
		b.WriteString("空间锁定：" + strings.Join(scenes, "；") + "。\n")
	}
	b.WriteString("按各镜的起幅、动作和机位呈现可见主体，沿地标保持轴线、画面左右与运动方向。角色参考图只用于核对出镜时的外形，画外来声保持在画外。\n")

	characters, props := []SegmentReference{}, []SegmentReference{}
	for _, ref := range in.References {
		switch ref.Kind {
		case "character":
			characters = append(characters, ref)
		case "prop":
			props = append(props, ref)
		}
	}
	if len(characters) > 0 {
		b.WriteString("\n【角色与参考图】\n")
		for _, ref := range characters {
			line := withRef(ref)
			if detail := strings.TrimSpace(ref.Detail); detail != "" {
				line += "：" + detail
			}
			if ref.Label != "" || ref.AttachmentOnly {
				line += "。外貌、服装与发型严格以参考图为准"
			} else {
				line += "。外貌、服装与发型按文字设定保持一致"
			}
			b.WriteString(line + "。\n")
		}
	}

	if len(props) > 0 {
		b.WriteString("\n【道具与参考图】\n道具按各镜的关联与动作入画。以下设定供出镜时核对外形。\n")
		for _, ref := range props {
			line := withRef(ref)
			if detail := strings.TrimSpace(ref.Detail); detail != "" {
				line += "：" + detail
			}
			if ref.Label != "" || ref.AttachmentOnly {
				line += "。外形与材质以参考图为准"
			} else {
				line += "。外形与材质按文字设定保持一致"
			}
			b.WriteString(line + "。\n")
		}
	}

	b.WriteString("\n【声音】\n" + SegmentSoundDirection(in.GenerateAudio, in.SoundMode) + "\n")
	if in.GenerateAudio && in.SoundMode != SoundSilent && characterSpeech {
		b.WriteString("画内发话时口型与台词同步，画外声源保持画外。\n")
		for _, ref := range characters {
			if voice := strings.TrimSpace(ref.Voice); voice != "" {
				b.WriteString(ref.Name + "：" + voice + "\n")
			}
		}
	}

	var cursor int64
	for index, shot := range in.Shots {
		start, end := cursor, cursor+shot.DurationMs
		cursor = end
		heading := firstNonEmpty(shot.ShotSize, "镜头")
		move := cameraMoveText(in.CameraMotion, shot.Camera)
		if move != "" && shot.Camera != "固定" {
			heading += "·" + shot.Camera
		}
		fmt.Fprintf(&b, "\n【%s—%s秒｜镜头%s：%s】\n", segmentClock(start), segmentClock(end), chineseOrdinal(index), heading)
		framing := strings.TrimSpace(shotLens[shot.ShotSize] + shot.ShotSize)
		if move != "" {
			framing = strings.TrimSpace(framing + "，" + move)
		}
		if framing != "" {
			b.WriteString(strings.TrimPrefix(framing, "，") + "。\n")
		}
		if len(shot.Props) > 0 {
			b.WriteString("本镜关联道具：" + strings.Join(shot.Props, "、") + "。\n")
		}
		if index > 0 && shot.Transition == TransitionBlack {
			b.WriteString("本镜从黑场淡入。\n")
		} else if index > 0 && shot.Transition == TransitionWhite {
			b.WriteString("本镜以短暂闪白切入。\n")
		}
		if index > 0 && strings.TrimSpace(shot.ImagePrompt) != "" {
			b.WriteString("起幅：" + strings.TrimSpace(shot.ImagePrompt) + "\n")
		}
		if action := strings.TrimSpace(shot.Action); action != "" {
			b.WriteString(action + "\n")
		}
		if motion := strings.TrimSpace(shot.VideoPrompt); motion != "" && motion != strings.TrimSpace(shot.Action) {
			b.WriteString(motion + "\n")
		}
		if dialogue := strings.TrimSpace(shot.Dialogue); dialogue != "" {
			speaker := strings.TrimSpace(shot.Speaker)
			if speaker == "" || IsNarrator(speaker) {
				speaker = "旁白"
			}
			fmt.Fprintf(&b, "%s：“%s”\n", speaker, dialogue)
		}
		if index == len(in.Shots)-1 && in.continuesToNextSegment() {
			fmt.Fprintf(&b, "末%s秒动作收住、镜头停稳，作为第%d段的接续基准。保留本镜结束状态与声尾。\n", secondsText(min(800, shot.DurationMs)), in.Index+2)
		}
	}
	if in.TrailingHandleMs > 0 {
		fmt.Fprintf(&b, "\n原分镜于 %s 秒结束。其后至 %s 秒延续末镜自然余韵，作为剪辑尾柄。保留上述切点和对白结束时间。\n", secondsText(total), secondsText(total+in.TrailingHandleMs))
	}
	return strings.TrimRight(b.String(), "\n")
}
