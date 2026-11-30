package production

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// SegmentWriterSystemPrompt 让文本模型把一个剧情段写成可直接投喂多镜头视频模型的完整视频提示词。
func SegmentWriterSystemPrompt() string {
	return "你是 AI 短剧的分镜导演兼表演指导，专门为多镜头视频生成模型撰写整段视频提示词。" +
		"从本段观众需要察觉的变化选择表演、机位与声音，保持角色和道具状态一致。" + writingSkillPolicy + "只输出可发送给视频模型的提示词正文。"
}

// WritingSkill 是用户选定的视频提示词写作技能：技能文件全文作为写作方法交给文本模型。
type WritingSkill struct {
	Name      string
	Path      string
	VersionID string
	Content   string
	Files     []WritingSkillFile
}

type WritingSkillFile struct {
	Path    string
	Content string
}

func (shot SegmentShot) ContinuityRecord() string {
	var record []string
	for _, field := range []struct{ label, text string }{
		{"场景", shot.Scene}, {"景别", shot.ShotSize}, {"运镜", shot.Camera}, {"起幅", shot.ImagePrompt}, {"动作", shot.Action}, {"运动或收势", shot.VideoPrompt},
	} {
		if value := strings.TrimSpace(field.text); value != "" {
			record = append(record, field.label+"："+value)
		}
	}
	if line := strings.TrimSpace(shot.Dialogue); line != "" {
		record = append(record, firstNonEmpty(shot.Speaker, "旁白")+"：“"+line+"”")
	}
	return strings.Join(record, "\n")
}

// SegmentWriterPrompt 给出写作格式与本段素材，时间码与台词以镜头表生成的素材稿为准。
func SegmentWriterPrompt(in SegmentPromptInput, previousEnding string, skill *WritingSkill) string {
	var b strings.Builder
	draft := SegmentVideoPrompt(in)
	fmt.Fprintf(&b, "请根据本段素材稿撰写第 %d 段的视频提示词（全集共 %d 段）。\n\n", in.Index+1, in.Count)
	if in.MaxChars > 0 {
		fmt.Fprintf(&b, "【篇幅】正文最多 %d 个字符（含标点、空格与换行）。先给段标题、参数行、每镜时间码、定稿台词与必要的资产引用留足篇幅。余量用于关键动作、机位和承接，合并重复的外貌与环境描写。\n\n", in.MaxChars)
	}
	b.WriteString(writingSkillBlock(skill, "把适用的表演、调度和视频模型写法融入素材稿的既定镜头块。保留本段参数行、镜序和时间码，执行【输出格式】与【硬性规则】。"))
	fmt.Fprintf(&b, "【表演与运镜】\n%s\n%s\n本段机位已由分镜定稿。运镜档位只调节已选运动的速度与幅度，固定镜保持原构图。\n\n", PerformanceRule(in.Performance), CameraMotionRule(in.CameraMotion))
	if in.CharsPerSecond > 0 {
		fmt.Fprintf(&b, "排镜的对白容量按每秒约%s字、句末余量%s秒估算。估值只供核对镜长，不抄入正文。停连、轻重、抢话和留白跟着本场意图走。\n", formatDecimal(in.CharsPerSecond), formatDecimal(float64(in.PauseMs)/1000))
	}
	available := make([]string, 0, len(in.References))
	var attachments []string
	for _, reference := range in.References {
		if reference.Label != "" {
			available = append(available, reference.Label)
		} else if reference.AttachmentOnly {
			attachments = append(attachments, reference.Name)
		}
	}
	switch {
	case len(attachments) > 0:
		fmt.Fprintf(&b, "【可发送参考图】随段附图的资产有%s。正文用资产名称、造型和可见特征指代，图片按普通附件发送，勿用写作技能示例中的图片编号。其余素材按文字设定使用。\n\n", strings.Join(attachments, "、"))
	case len(available) == 0:
		b.WriteString("【可发送参考图】本段不会附带参考图。所有角色、道具和场景只能依据下方文字设定，不得写任何“参考图N”。\n\n")
	default:
		fmt.Fprintf(&b, "【可发送参考图】本段只会附带%s。只有这些编号可以写成“参考图N”；没有编号的素材只能按文字设定使用，禁止补造编号。\n\n", strings.Join(available, "、"))
	}
	b.WriteString(`【输出格式】
沿用素材稿的段标题，下一行逐字复制参数行。按需在段首交代共用的空间、光线、造型与声源。各镜以【起—止秒｜镜头名】开头。

【硬性规则】
分镜决定镜序、时间码、可见主体、机位和转场。首帧从素材稿给定的状态起拍，镜内动作连续完成，保持原分镜指定的切点。资产参考决定外观，逐镜动作决定登场、走位与持物归属。
定稿台词和旁白按说话人逐字留在原镜，按当下处境安排停连。遵循素材稿的声音模式与声源，画外音保持画外，跨场声画剪接留给后期。无词镜按已定的动作或环境变化执行。
保持作品画幅和世界设定，画风用于材质、布光与色彩。正文只写本段实际需要的内容。
`)
	if len(available) > 0 {
		b.WriteString("有图的素材在段内首次出现时写“名称（参考图N）”，角色重新入画、换造型、切近景或多人易混时也标明对应的“参考图N”，只用可发送编号。仅有文字设定的素材按文字写。\n")
	}
	if in.continuesToNextSegment() {
		b.WriteString("末镜须保留素材稿指定的收势时长与结束状态。收势计入镜内，若台词还在说，口型与声音持续到句末。\n")
	}
	if skill != nil && (!in.GenerateAudio || in.SoundMode == SoundSilent) {
		b.WriteString("作品的静音设置优先，忽略写作技能里的语音生成、配音情绪和音色要求。\n")
	}
	if ending := strings.TrimSpace(previousEnding); ending != "" {
		fmt.Fprintf(&b, "从上镜结束时的视线、动作和持物状态接戏，使用本段首镜定稿的机位。上镜台词仅供衔接。\n\n【上一段末镜的文字记录】\n%s\n", ending)
	}
	b.WriteString("\n【本段素材稿】\n" + draft + "\n")
	return b.String()
}

// SegmentCondenseSystemPrompt 让文本模型把超长的段视频提示词精简到视频模型的上限内，不改变内容结构。
func SegmentCondenseSystemPrompt() string {
	return "你是 AI 短剧的视频提示词编辑。你只做精简：在不改变镜头结构、台词与表演的前提下删去重复和冗余描述，" +
		"让提示词符合视频模型的字数上限。只输出精简后的提示词正文，不要任何解释、标题前缀或代码块。"
}

// SegmentCondensePrompt 要求把 text 精简到 maxChars 个字符以内。用于撰写结果超出视频模型提示词上限时的自动精简，
// 不做截断：截断会丢掉末尾镜头和台词。
func SegmentCondensePrompt(text string, maxChars int) string {
	actual := len([]rune(text))
	target := max(maxChars*9/10, 1)
	var b strings.Builder
	fmt.Fprintf(&b, "下面这段视频提示词共 %d 个字符，正文上限为 %d 个字符（含标点、空格与换行）。请精简到 %d 个字符左右，最多 %d 个字符。\n\n", actual, maxChars, target, maxChars)
	b.WriteString(`【必须保留】
1. 沿用原稿结构，原样保留段标题、参数行和各镜头块标题（含起止时间码），保持镜头数量与顺序。
2. 每句对白和旁白连同说话人逐字留在原镜头，保留原稿的声音模式、表演节拍和作品世界锚卡。
3. 保留段首背景说明里的起幅与承接，以及末镜已指定的收势时长和结束状态。
4. 保留资产名称、原稿使用的图片编号及其绑定对象。各镜沿用已定的出镜资产、机位、动作结果和切点。

【优先删减】
1. 重复的画风、环境与质感修饰只留一处。
2. 合并段首背景说明与镜头块重复的站位、服装、外貌和光线描述，保留镜头内的变化。
3. 相同的音色与语气只交代一次。镜内同一动作的细分时码可并为连续表演，保留同步所需的具体时刻。

不要新增内容，不要改写剧情。

<prompt>
`)
	b.WriteString(strings.TrimSpace(text))
	b.WriteString("\n</prompt>\n")
	return b.String()
}

var referenceTokenPattern = regexp.MustCompile(`(?:@?参考图|@图片)\s*([0-9]+)`)

var shotTimeHeader = regexp.MustCompile(`(?m)^[ \t]*【[0-9]+(?:\.[0-9]+)?\s*[—–-]\s*([0-9]+(?:\.[0-9]+)?)\s*秒\s*[｜|]`)

func ConfirmedSegmentEditPoint(prompt string, plannedMs int64) int64 {
	if plannedMs <= 0 {
		return 0
	}
	headings := shotTimeHeader.FindAllStringSubmatch(prompt, -1)
	if len(headings) == 0 {
		return 0
	}
	end, err := strconv.ParseFloat(headings[len(headings)-1][1], 64)
	if err != nil || fmt.Sprintf("%05.2f", end) != segmentClock(plannedMs) {
		return 0
	}
	return plannedMs
}

// NormalizeReferenceTokens 把参考图引用统一写成“参考图N”：与系统追加的参考图说明逐字一致，视频模型才能把名称与图片对上。
func NormalizeReferenceTokens(text string) string {
	return referenceTokenPattern.ReplaceAllString(text, "参考图$1")
}

// RewriteReferenceTokens 一次替换引用，避免重排时先把 1 换成 2、再把新 2 错换为 1。
func RewriteReferenceTokens(text string, replacements map[string]string) string {
	return referenceTokenPattern.ReplaceAllStringFunc(text, func(token string) string {
		match := referenceTokenPattern.FindStringSubmatch(token)
		number, err := strconv.Atoi(match[1])
		if err != nil {
			return token
		}
		label := fmt.Sprintf("参考图%d", number)
		if replacement, exists := replacements[label]; exists {
			return replacement
		}
		return label
	})
}

// UnknownReferenceTokens 返回编号超出本段参考图数量（1..count）的引用，按出现顺序去重。
func UnknownReferenceTokens(text string, count int) []string {
	unknown := []string{}
	seen := map[string]bool{}
	for _, match := range referenceTokenPattern.FindAllStringSubmatch(text, -1) {
		number, err := strconv.Atoi(match[1])
		label := "参考图" + match[1]
		if (err == nil && number >= 1 && number <= count) || seen[label] {
			continue
		}
		seen[label] = true
		unknown = append(unknown, label)
	}
	return unknown
}

// CleanWrittenPrompt 去掉模型偶尔包裹的代码块与前后空白，并统一参考图引用写法。
func CleanWrittenPrompt(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "```") {
		if index := strings.Index(text, "\n"); index >= 0 {
			text = text[index+1:]
		}
		text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	}
	// 模型偶尔把格式说明里的“第一行：”一并输出。
	text = strings.TrimPrefix(strings.TrimSpace(text), "第一行：")
	return NormalizeReferenceTokens(strings.TrimSpace(text))
}
