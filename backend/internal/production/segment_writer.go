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
		"按已定镜头写具体可见的表演、站位和运镜。只输出可发送给视频模型的提示词正文。"
}

// WritingSkill 是用户选定的视频提示词写作技能：技能文件全文作为写作方法交给文本模型。
type WritingSkill struct {
	Name    string
	Path    string
	Content string
}

// MaxWritingSkillRunes 是写进撰写提示词的技能正文上限，超出部分截断。
const MaxWritingSkillRunes = 16000

// SegmentWriterPrompt 给出写作格式与本段素材，时间码与台词以镜头表生成的素材稿为准。
// skill 不为空时按技能的方法与结构撰写，硬性规则仍然适用。
func SegmentWriterPrompt(in SegmentPromptInput, previousEnding string, skill *WritingSkill) string {
	var b strings.Builder
	fmt.Fprintf(&b, "请根据本段素材稿撰写第 %d 段的视频提示词（全集共 %d 段）。\n\n", in.Index+1, in.Count)
	if in.MaxChars > 0 {
		fmt.Fprintf(&b, "【篇幅】正文控制在 %d 个字符以内（含标点、空格与换行）。优先保留镜头、台词和参考图绑定。\n\n", in.MaxChars)
	}
	if skill != nil {
		fmt.Fprintf(&b, "【写作技能：%s】\n下面是你必须遵循的视频提示词写作方法（来自技能文件 %s）。技能规定了结构、栏目或写法时，按技能输出，下方【输出格式】只作补充；【篇幅】与【硬性规则】始终适用。\n<skill>\n%s\n</skill>\n\n", skill.Name, skill.Path, truncateRunes(strings.TrimSpace(skill.Content), MaxWritingSkillRunes))
	}
	fmt.Fprintf(&b, "【表演与运镜】\n%s\n%s\n\n", PerformanceRule(in.Performance), CameraMotionRule(in.CameraMotion))
	available := make([]string, 0, len(in.References))
	for _, reference := range in.References {
		if reference.Label != "" {
			available = append(available, reference.Label)
		}
	}
	if len(available) == 0 {
		b.WriteString("【可发送参考图】本段不会附带参考图。所有角色、道具和场景只能依据下方文字设定，不得写任何“参考图N”。\n\n")
	} else {
		fmt.Fprintf(&b, "【可发送参考图】本段只会附带%s。只有这些编号可以写成“参考图N”；没有编号的素材只能按文字设定使用，禁止补造编号。\n\n", strings.Join(available, "、"))
	}
	b.WriteString(`【输出格式】
沿用素材稿的段标题和镜头块。段首简述起幅、光线与画风，再交代本段必要的轴线、人物站位和道具归属。首帧来源以素材稿为准，撰稿时只依据给出的文字描述。
每镜用【起—止秒｜镜头名】开头。3 秒及以内只写一个主要动作或情绪，有台词直接入戏，听者反应可留给已有反打镜头。较长镜头有余量时再写起势、变化与反应。同场相邻镜头可用动作顺接或视线引导，保留原有转场和时间跳跃。

【硬性规则】
段标题下一行逐字复制素材稿参数行。画风只决定表现媒介、材质、布光与色彩。建筑、陈设、人物身份、服装和道具按本段分镜与设定写，优先于画风举例和写作技能。
逐镜保留素材稿的时间码（精确到 0.01 秒）、说话人、对白和旁白原句。只在有台词的镜头写台词，写明该镜标注的语速和气口时长。镜内细分也要留足标明的连续发声、口型或旁白计时时长。动作可与台词同时进行，句末气口只计一次，剩余时间才排独立反应。
首帧交代第一镜动作开始前的状态。人物走位和道具转移须在对应镜头发生，后续镜头从移动后的位置接起。空镜写可见的环境变化，有人在场时写具体动作。
有图的素材在段内首次出现时写“名称（参考图N）”，只用可发送编号。角色重新入画、换造型或多人易混时可在对应镜头重标一次。仅有文字设定的素材按文字写。
保留作品的画幅、画风和指定转场，按素材稿的声音模式处理对白与旁白。正文只写成片所需内容，不抄格式说明或堆列禁止项。
`)
	if in.continuesToNextSegment() {
		b.WriteString("末镜须保留素材稿指定的收势时长和结束状态，收势计入本镜，可与句末台词或气口同时进行。\n")
	}
	if skill != nil && !in.GenerateAudio {
		b.WriteString("作品的静音设置优先，忽略写作技能里的语音生成、配音情绪和音色要求。\n")
	}
	if ending := strings.TrimSpace(previousEnding); ending != "" {
		fmt.Fprintf(&b, "同一时空的开场须承接上段记录里已有的站位、朝向、动作、道具状态和情绪。换场或跳时按本段起幅。\n\n【上一段末镜的文字记录】\n%s\n", ending)
	}
	b.WriteString("\n【本段素材稿】\n" + SegmentVideoPrompt(in) + "\n")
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
2. 每句对白和旁白连同说话人逐字留在原镜头，保留原稿的声音模式、台词用时、语速和气口时长。
3. 保留段首背景说明里的起幅与承接，以及末镜已指定的收势时长和结束状态。
4. 保留每个“参考图N”编号及其绑定对象。人物表演与运镜可以缩写，保留动作和反应。

【优先删减】
1. 重复的画风、环境与质感修饰只留一处。
2. 合并段首背景说明与镜头块重复的站位、服装、外貌和光线描述，保留镜头内的变化。
3. 删去同一镜头内堆叠的形容词与同义反复。

不要新增内容，不要改写剧情。

<prompt>
`)
	b.WriteString(strings.TrimSpace(text))
	b.WriteString("\n</prompt>\n")
	return b.String()
}

// referenceTokenPattern 匹配提示词里的参考图引用；“@参考图1”“参考图 1”都归一成“参考图1”。
var referenceTokenPattern = regexp.MustCompile(`@?参考图\s*([0-9]+)`)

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
