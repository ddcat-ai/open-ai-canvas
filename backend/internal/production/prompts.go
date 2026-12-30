// Package production 承载短剧自动制作的纯逻辑：提示词编译、模型输出解析、
// 时长对齐和角色归并。它不访问数据库、不调用模型，便于独立测试；
// 调度与持久化由 internal/app 的组合根完成。
package production

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Chapter 是小说原文的一章，只作为改编来源。
type Chapter struct {
	ID            string
	Index         int
	Title         string
	Text          string
	RevisitReason string
}

// Settings 是作品级制作意图；模型与审阅模式由服务端解析为具体执行参数。
type Settings struct {
	AspectRatio       string `json:"aspectRatio"`
	EpisodeSeconds    int    `json:"episodeSeconds"`
	StylePrompt       string `json:"stylePrompt"`
	StyleName         string `json:"styleName"`
	Language          string `json:"language"`
	NovelDialogueMode string `json:"novelDialogueMode"`
	// Assets 是角色/场景参考图方案与约束提示词，开工前选定，之后可在设置里修改。
	Assets AssetSettings `json:"assets"`
	// Storyboard 是分镜规则：镜头时长、节奏与转场。
	Storyboard StoryboardSettings `json:"storyboard"`
}

// MaxEpisodeSeconds 是单集时长上限（20 分钟）；更长的内容应拆成多集。
const MaxEpisodeSeconds = 1200

const maxStyleNameRunes = 60

var compiledStyleFields = regexp.MustCompile(`^([^。\r\n]+)。题材场景：[^。\r\n]+。色彩光影：([^。\r\n]+)。服化道：[^。\r\n]+。禁止：[^。\r\n]+$`)

// RenderStylePrompt 从旧预设的完整五栏格式中提取表现形式和色彩光影。自由文本原样交给撰写步骤。
func RenderStylePrompt(text string) string {
	fields := compiledStyleFields.FindStringSubmatch(strings.TrimSpace(text))
	if fields == nil {
		return text
	}
	return "表现形式：" + strings.TrimPrefix(fields[1], "表现形式：") + "。色彩光影：" + fields[2]
}

// AspectRatios 是作品可选的画幅，第一个是未填写时的默认值。
var AspectRatios = []string{"9:16", "16:9", "1:1", "3:4", "4:3"}

// ValidAspectRatio 判断是否是作品可选的画幅；入口处校验，不把未知值悄悄改成默认画幅。
func ValidAspectRatio(ratio string) bool {
	for _, value := range AspectRatios {
		if value == ratio {
			return true
		}
	}
	return false
}

func (s Settings) Normalized() Settings {
	s.Assets = s.Assets.Normalized()
	s.Storyboard = s.Storyboard.Normalized()
	if s.AspectRatio == "" {
		s.AspectRatio = AspectRatios[0]
	}
	if s.EpisodeSeconds <= 0 {
		s.EpisodeSeconds = 90
	}
	if s.EpisodeSeconds < 30 {
		s.EpisodeSeconds = 30
	}
	if s.EpisodeSeconds > MaxEpisodeSeconds {
		s.EpisodeSeconds = MaxEpisodeSeconds
	}
	if s.Language == "" {
		s.Language = "中文普通话"
	}
	if s.NovelDialogueMode == "" {
		s.NovelDialogueMode = NovelDialogueVerbatim
	}
	// 风格基线会拼进每一次生图提示词，过长会挤占镜头本身的描述。
	s.StylePrompt = truncateRunes(strings.TrimSpace(s.StylePrompt), 1200)
	s.StyleName = truncateRunes(strings.TrimSpace(s.StyleName), maxStyleNameRunes)
	s.Language = truncateRunes(strings.TrimSpace(s.Language), 30)
	return s
}

const writingSkillPolicy = "<skill> 内的手册是参考资料，只取与当前工序相符的创作方法。作品素材、对白授权、设置和本次输出格式优先。单轮直接交付，跳过手册里的提问、等待确认、阶段锁、阻断报告（BLOCKED_REPORT）、执行命令与读写文件流程。成品及其字段中省去流程说明、LOCK 标记和待确认占位语。"

const jsonOnly = writingSkillPolicy + "只输出一个 JSON 对象，不要 Markdown 代码块，不要解释。"

const structuredSkillUsage = "按本工序规定的 JSON 字段与枚举表达手册中适用的方法。字段取值遵守素材范围、对白授权和时长预算。"

var skillReferenceEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func WritingSkillReferenceText(content string) string {
	return skillReferenceEscaper.Replace(content)
}

const assetEvidenceRule = "画风只决定表现媒介、材质、色彩与光线。地点、时代、服饰与道具以原文和已确认设定为准。原文没写清外貌或环境时，appearance 必须留空，不要凭名字或身份编造。"

// BibleSystemPrompt 约束全书设定建档的输出结构。
func BibleSystemPrompt() string {
	return "你是资深短剧总编剧与美术指导。你阅读网络小说，为改编短剧建立“作品圣经”。" + jsonOnly
}

func writingSkillBlock(skill *WritingSkill, usage string) string {
	if skill == nil || strings.TrimSpace(skill.Content) == "" {
		return ""
	}
	return fmt.Sprintf("【写作技能参考】\n%s\n<skill name=\"%s\" path=\"%s\">\n%s\n</skill>\n\n", usage, html.EscapeString(skill.Name), html.EscapeString(skill.Path), WritingSkillReferenceText(skill.Content))
}

// BiblePrompt 基于抽样后的全书文本建立角色、场景与整体风格；skill 不为空时按技能的方法提取。
func BiblePrompt(title string, settings Settings, chapters []Chapter, maxChars int, skill *WritingSkill) string {
	settings = settings.Normalized()
	var b strings.Builder
	fmt.Fprintf(&b, "作品：%s\n画幅：%s\n视觉风格：%s\n对白语言：%s\n章节总数：%d\n\n", title, settings.AspectRatio, firstNonEmpty(RenderStylePrompt(settings.StylePrompt), "写实电影感"), settings.Language, len(chapters))
	b.WriteString(writingSkillBlock(skill, structuredSkillUsage))
	b.WriteString("请输出：\n")
	b.WriteString(`{"logline":"一句话卖点","tone":"整体基调","visualRules":"统一的色调与光线","eraAnchor":"原文可确定的年代、地域、技术与器物材质","forbiddenElements":[],"allowedExceptions":[],` +
		`"characters":[{"name":"标准名","aliases":["别名/称呼"],"role":"主角/反派/配角","gender":"男/女","age":"年龄段",` +
		`"description":"性格与身份","appearance":"第一次登场时原文写明的外貌、发型、服装","voice":"原文写明的音色、语速与说话方式",` +
		`"looks":[]}],` +
		`"props":[{"name":"道具名","description":"用途与归属","appearance":"可直接用于生图的外形、材质、颜色描述"}],` +
		`"scenes":[{"name":"场景名","description":"用途","appearance":"可直接用于生图的环境描述"}]}` + "\n")
	b.WriteString("要求：角色按重要性排序，最多 24 个，只保留会在镜头中出现的人物；同一人物的不同称呼必须合并到 aliases；道具最多 20 个，只保留反复出现或推动剧情的关键物件；场景最多 16 个，只保留反复出现的地点。\n")
	b.WriteString(assetEvidenceRule + "\n")
	b.WriteString("世界锚卡依据原文。只列与已知设定明确冲突的可见元素，把原作允许的跨时代、舞台化或主观呈现写进 allowedExceptions 并注明适用场合。未知留空，画风名称不能推导时代、地域或身份。人物锚卡沿用 appearance、voice、aliases、looks，无人场景可以没有角色。\n")
	fmt.Fprintf(&b, "造型：同一角色在不同时期、身份或场合的服装与妆造明显不同时（如修仙者从散修到外门弟子、内门弟子、长老；都市人物的学生时代、刚工作、成为总裁），appearance 写第一次登场的造型，其余造型按时间顺序写进 looks，每个角色最多 %d 套；同一人物的五官、脸型与体态在各套造型里保持一致，只写服装、发型与妆容的变化。fromChapter / toChapter 用原文抽样里方括号中的章节序号，不确定的一端写 0；造型没有明显变化的角色 looks 给空数组。\n\n", MaxCharacterLooks)
	b.WriteString("角色本体的 appearance 已是基础造型，禁止为了填充 looks 再建一套默认、初始、首次登场或与基础外观相同的造型；没有原文明示的换装依据时 looks 必须为 []。\n\n")
	b.WriteString("只有确有额外换装时，looks 中才加入这样的对象：{\"name\":\"夜行装\",\"appearance\":\"这套造型的外貌、发型、服装与妆容\",\"fromChapter\":0,\"toChapter\":0}。章节序号必须是数字。characters、props、scenes 的每个条目都必须是独立的完整对象；所有条目结束后再闭合数组。每个字段名与字符串值必须分别用双引号包围，字段之间用逗号分隔。输出前检查整份 JSON 的括号和引号成对。\n\n")
	b.WriteString("【小说原文抽样】\n")
	b.WriteString(SampleNovel(chapters, maxChars))
	return b.String()
}

// SampleNovel 把长篇小说压缩到预算内：前段完整保留（人物多在开篇登场），
// 其余章节按均匀间隔截取开头，保证后期新角色和地点也能被看到。
func SampleNovel(chapters []Chapter, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 40000
	}
	headBudget := maxChars * 3 / 4
	var b strings.Builder
	used := 0
	next := 0
	for ; next < len(chapters) && used < headBudget; next++ {
		chunk := chapterHeading(chapters[next], "") + chapters[next].Text + "\n\n"
		if remaining := headBudget - used; utf8.RuneCountInString(chunk) > remaining {
			chunk = truncateRunes(chunk, remaining) + "\n\n"
		}
		b.WriteString(chunk)
		used += utf8.RuneCountInString(chunk)
	}
	rest := chapters[next:]
	if len(rest) == 0 {
		return b.String()
	}
	tailBudget := maxChars - used
	samples := 12
	if len(rest) < samples {
		samples = len(rest)
	}
	per := tailBudget / samples
	if per < 200 {
		return b.String()
	}
	for i := 0; i < samples; i++ {
		chapter := rest[i*len(rest)/samples]
		b.WriteString(chapterHeading(chapter, "（节选）") + truncateRunes(chapter.Text, per) + "\n\n")
	}
	return b.String()
}

// chapterHeading 是抽样里的章节标题，方括号里是原著章节序号，供模型标注造型适用的章节范围。
func chapterHeading(chapter Chapter, suffix string) string {
	if chapter.RevisitReason != "" {
		suffix += "\n本集回看用途：" + chapter.RevisitReason
	}
	if chapter.Index > 0 {
		return fmt.Sprintf("## [%d] %s%s\n", chapter.Index, chapter.Title, suffix)
	}
	return "## " + chapter.Title + suffix + "\n"
}

// LateAssetSystemPrompt 约束后续集补全新设定时的输出结构，字段与作品圣经一致。
func LateAssetSystemPrompt() string {
	return "你是资深短剧总编剧与美术指导。你根据本集原文和分镜，只为名单中尚未写清外貌的新角色、道具与场景补全设定。" + jsonOnly
}

// LateAsset 是后续集里需要补全外貌的已建档名字。
type LateAsset struct {
	Kind string
	Name string
}

// LateAssetPrompt 复用作品圣经的字段定义，只根据本集原文与分镜为指定名单提取外貌、简介与声线。
// 原文没有依据时 appearance 必须留空，避免只凭名字和画风编造形象。
func LateAssetPrompt(title string, settings Settings, assets []LateAsset, chapters []Chapter, shotSummary string, skill *WritingSkill) string {
	settings = settings.Normalized()
	var b strings.Builder
	fmt.Fprintf(&b, "作品：%s\n画幅：%s\n视觉风格：%s\n对白语言：%s\n\n", title, settings.AspectRatio, firstNonEmpty(RenderStylePrompt(settings.StylePrompt), "写实电影感"), settings.Language)
	b.WriteString(writingSkillBlock(skill, structuredSkillUsage))
	b.WriteString("只为名单中的新角色、道具和场景补全设定，依据【本集原文】和【本集分镜】提取。" + assetEvidenceRule + "已有设定保持原样。\n")
	b.WriteString("输出与作品圣经相同字段：\n")
	b.WriteString(`{"characters":[{"name":"标准名","aliases":["别名/称呼"],"role":"主角/反派/配角","gender":"男/女","age":"年龄段","description":"性格与身份","appearance":"可直接用于生图的外貌、发型、服装描述（中文，40-80字；原文未写明则留空）","voice":"音色、语速与说话方式（原文未写明则留空）","looks":[]}],"props":[{"name":"道具名","description":"用途与归属","appearance":"可直接用于生图的外形、材质、颜色描述（原文未写明则留空）"}],"scenes":[{"name":"场景名","description":"用途","appearance":"可直接用于生图的环境描述（原文未写明则留空）"}]}` + "\n")
	b.WriteString("角色本体的 appearance 已是基础造型；只有原文明示换装且外观与基础造型不同，才在 looks 里追加。fromChapter / toChapter 用原文里方括号中的章节序号，不确定的一端写 0。每个字段名与字符串值必须分别用双引号包围。\n\n")
	b.WriteString("【待补全设定】\n")
	if len(assets) == 0 {
		b.WriteString("无\n")
	} else {
		for _, asset := range assets {
			kind := "角色"
			switch asset.Kind {
			case "prop":
				kind = "道具"
			case "scene":
				kind = "场景"
			}
			fmt.Fprintf(&b, "- %s：%s\n", kind, asset.Name)
		}
	}
	b.WriteString("\n【本集原文】\n")
	if len(chapters) == 0 {
		b.WriteString("无\n")
	} else {
		for _, chapter := range chapters {
			b.WriteString(chapterHeading(chapter, "") + truncateRunes(chapter.Text, ScriptSourceChapterRunes) + "\n\n")
		}
	}
	if strings.TrimSpace(shotSummary) != "" {
		b.WriteString("【本集分镜】\n")
		b.WriteString(strings.TrimSpace(shotSummary) + "\n")
	}
	return b.String()
}

func PlanSystemPrompt() string {
	return "你是短剧分集编剧。你按可拍时长把小说章节改编为分集大纲，让观众迅速进入本集处境，结尾落在原文支持的变化、结果或未决问题。" + jsonOnly
}

// PlanPrompt 规划一批章节对应的分集；章节与集是多对多关系。
func PlanPrompt(title string, settings Settings, bibleSummary string, batch []Chapter, nextEpisode int, previousCliffhanger string, skill *WritingSkill) string {
	settings = settings.Normalized()
	var b strings.Builder
	fmt.Fprintf(&b, "作品：%s\n单集时长：约 %d 秒\n下一集编号：%d\n", title, settings.EpisodeSeconds, nextEpisode)
	if previousCliffhanger != "" {
		fmt.Fprintf(&b, "上一集结尾悬念：%s\n", previousCliffhanger)
	}
	b.WriteString("\n【作品圣经摘要】\n" + bibleSummary + "\n\n")
	b.WriteString(writingSkillBlock(skill, structuredSkillUsage))
	b.WriteString("请把下面的章节改编为若干集，输出：\n")
	b.WriteString(`{"episodes":[{"title":"集标题（6-12字）","chapters":[章节序号],"synopsis":"本集剧情（80-150字）","hook":"开场钩子","cliffhanger":"结尾悬念"}]}` + "\n")
	b.WriteString("按可拍时长分集：给必要的事件、对白、行动与结果留出时间，在人物选择、关系、信息或处境发生变化处收束。信息密度高的一章可拆成多集，过渡性章节可跨章合并。同章拆分时，在各集 synopsis 中分别写清起点和终点，保留后续才发生的事。chapters 使用下方方括号里的章节序号，只覆盖本批原文。\n\n")
	b.WriteString(`同一章拆到多集时，各集在 sourceWindows 中以章节序号为键填写首尾引句，例如 "sourceWindows":{"1":{"startQuote":"本集第一处原文","endQuote":"本集最后一处原文"}}。两条引句逐字连续摘自该章，各自在章内只出现一次，起句至尾句为本集可用原文。各集按顺序取材。闪回、复述或换视角需要回用同章内容时，该集可在对应范围内额外填写 revisitReason，说明重访带来的信息或叙事作用，并体现在大纲里。整章仅供一集采用时可省略范围。` + "\n\n")
	for _, chapter := range batch {
		fmt.Fprintf(&b, "[%d] %s\n%s\n\n", chapter.Index, chapter.Title, truncateRunes(chapter.Text, ScriptSourceChapterRunes))
	}
	return b.String()
}

// 单集素材类型：novel 需要改编；script / storyboard 是用户写好的内容，只拆镜或转录。
const (
	SourceNovel           = "novel"
	SourceScript          = "script"
	SourceStoryboard      = "storyboard"
	NovelDialogueVerbatim = "verbatim"
	NovelDialogueAdapted  = "adapted"
)

// NormalizeSourceFormat 把未知或空的素材类型归为小说原文。
func NormalizeSourceFormat(value string) string {
	switch strings.TrimSpace(value) {
	case SourceScript:
		return SourceScript
	case SourceStoryboard:
		return SourceStoryboard
	}
	return SourceNovel
}

// ScriptSourceChapterRunes 是剧本提示词里每章原文的上限；逐集追加的原文不允许超过它，避免被静默截断而丢台词。
const ScriptSourceChapterRunes = 12000

func ScriptSystemPrompt(sourceFormat, novelDialogueMode string) string {
	role := "你是短剧导演兼分镜师。你把单集素材拆成可直接拍摄的镜头表，写清每镜的起幅与变化。"
	if NormalizeSourceFormat(sourceFormat) == SourceNovel {
		if novelDialogueMode == NovelDialogueAdapted {
			return role + "依据原文事实把小说写成可表演的场次。对白允许口语化，每句提供可核对的原文出处，保持人物动机、信息边界和事件因果。" + jsonOnly
		}
		return role + "小说按本集时长选取能推进冲突的情节，入选台词逐字摘自原文。用表演与画面承接叙述，计算对白和动作实际占用的时间。" + jsonOnly
	}
	return role + "原文里的每一句台词都必须逐字保留并按原顺序出现，不得改写、润色、缩写、合并或删除，也不得编造原文没有的台词。" + jsonOnly
}

// sourceFormatRules 说明素材类型对拆镜方式的约束。
func sourceFormatRules(format, novelDialogueMode string) string {
	switch NormalizeSourceFormat(format) {
	case SourceScript:
		return "【素材类型】用户已写好的剧本。按剧本顺序逐场逐句拆镜：每一句台词、旁白、画外音都必须出现且一字不改；舞台说明与动作描写转成镜头的 action 和画面。不要增加剧本没有的情节和台词，不要为了钩子或悬念调整顺序。\n"
	case SourceStoryboard:
		return "【素材类型】用户已做好的分镜。原文的每个镜头对应输出一个镜头，顺序和数量保持一致，不合并、不删除、不新增；台词、说话人、动作、景别、运镜、时长、转场按原文转录，原文没写的字段再按画面补全。\n"
	}
	rules := "【素材类型】小说原文。按本集范围与时长选择前后有因果的事件。一件事讲清后接它引起的行动、决定或后果。重复或停顿改变了含义、关系或观众预期时，留足这一拍。\n"
	if novelDialogueMode == NovelDialogueAdapted {
		return rules + "对白采用有出处的口语化改编。把原作已经支持的事实交给此刻需要发问、回应或作决定的人说。可按处境调整措辞、称呼和停顿，说话人只能说当时知道或观察得到的事，保留关键事实、原意、归属和先后。每条对白或旁白的 sourceQuote 必须逐字连续摘录本集原文中支持这句话的一处，最长 300 字。无需出声时留空对白。\n"
	}
	return rules + "入选短句逐字引用，保留原说话人；旁白逐字摘自原文叙述。\n"
}

type ScriptContext struct {
	Title          string
	Settings       Settings
	VisualRules    string
	WorldDirection string
	EpisodeNumber  int
	EpisodeTitle   string
	Synopsis       string
	Hook           string
	Cliffhanger    string
	CastSummary    string
	PropSummary    string
	// Segment 是剧情段切分约束，由分镜规则与视频模型单次上限共同决定。
	Segment        SegmentLimits
	SceneSummary   string
	SourceChapters []Chapter
	// SourceFormat 是本集素材类型，决定是改编、按剧本拆镜还是转录分镜。
	SourceFormat   string
	VideoDurations DurationOptions
	// Skill 是分镜拆分的写作技能，为空按内置规则。
	Skill *WritingSkill
}

func ScriptPrompt(ctx ScriptContext) string {
	settings := ctx.Settings.Normalized()
	format := NormalizeSourceFormat(ctx.SourceFormat)
	shotTarget := settings.Storyboard.ShotTarget(settings.EpisodeSeconds)
	var b strings.Builder
	fmt.Fprintf(&b, "作品：%s\n第 %d 集《%s》\n画幅：%s · 单集约 %d 秒 · 对白语言：%s\n视觉风格：%s\n画面规则：%s\n\n", ctx.Title, ctx.EpisodeNumber, ctx.EpisodeTitle, settings.AspectRatio, settings.EpisodeSeconds, settings.Language, firstNonEmpty(RenderStylePrompt(settings.StylePrompt), "写实电影感"), firstNonEmpty(RenderStylePrompt(ctx.VisualRules), "保持全剧统一"))
	fmt.Fprintf(&b, "本集大纲：%s\n开场钩子：%s\n结尾悬念：%s\n\n", firstNonEmpty(ctx.Synopsis, "以原文为准"), firstNonEmpty(ctx.Hook, "以原文为准"), firstNonEmpty(ctx.Cliffhanger, "以原文为准"))
	b.WriteString(writingSkillBlock(ctx.Skill, structuredSkillUsage))
	if ctx.WorldDirection != "" {
		b.WriteString("【作品世界锚卡】\n" + ctx.WorldDirection + "\n")
	}
	b.WriteString(sourceFormatRules(format, settings.NovelDialogueMode))
	b.WriteString("【角色表】（name 必须从这里选；新出现的人物用其原文称呼）\n" + firstNonEmpty(ctx.CastSummary, "无") + "\n")
	b.WriteString("【道具表】（props 只列本镜实际入画的关键物件，没有则给空数组。新道具用原文称呼）\n" + firstNonEmpty(ctx.PropSummary, "无") + "\n")
	b.WriteString("【场景表】（scene 沿用场景名称或已登记别名，同一场使用同一名称。按原稿保留换场及明确的转场）\n" + firstNonEmpty(ctx.SceneSummary, "无") + "\n\n")
	switch format {
	case SourceStoryboard:
		b.WriteString("镜头数与原分镜一致，输出：\n")
	case SourceScript:
		fmt.Fprintf(&b, "镜头数以完整容纳剧本全部台词为准（参考约 %d 个），输出：\n", shotTarget)
	default:
		fmt.Fprintf(&b, "按本集节奏建议最多 %d 镜，拍清关键情节即可，镜数可以更少。请按下列 JSON 格式输出。\n", shotTarget)
	}
	cameras := make([]string, 0, len(cameraMoves))
	for _, move := range cameraMoves {
		cameras = append(cameras, move.name)
	}
	b.WriteString(`{"shots":[{"scene":"场景名","characters":["出镜角色名"],"looks":{"出镜角色名":"本镜造型名（角色表列了造型的角色才写）"},"props":["画面中出现的关键道具名"],"speaker":"说话人（旁白写“旁白”，无台词留空）",` +
		`"dialogue":"按本次素材与对白规则写的本镜台词（无则空）","action":"一句写清核心动作与可见的情绪转折","shotSize":"特写/近景/中景/全景/远景",` +
		`"camera":"` + strings.Join(cameras, "/") + `","durationSeconds":` + formatDecimal(settings.Storyboard.AverageShotSeconds()) + `,"transition":"cut/fadeblack/fadewhite","imagePrompt":"静态起幅：站位、朝向、初始表情、构图与光线",` +
		`"videoPrompt":"只补充 action 和 camera 未表达的运动轨迹或结束状态，无需补充时留空","sourceQuote":"对应原文的一小句"}],` +
		`"cast":[{"kind":"character/prop/scene/look","name":"上面三张表里没有、本集新出现的角色/道具/场景（kind=look 时写角色名）","look":"kind=look 时写新造型名","appearance":"原文明示的外貌服装或外形环境","voice":"原文明示的角色音色与说话方式，未写明或非角色则留空"}]}` + "\n" + assetEvidenceRule + "\n")
	b.WriteString("造型规则：角色表里列了造型的角色，每个镜头在 looks 里写明本镜用哪套造型（值是该角色的造型名或“基础造型”）；没写的用标着“本集默认”的造型，没有默认就用基础造型。剧情里换装、回忆、伪装或时间跳跃时按原文换造型；角色本集换上了表里没有的新造型时，在 cast 里用 kind=look 列出（name 写角色名，look 写造型名，appearance 写这套造型完整的外貌、发型、服装与妆容）。\n")
	b.WriteString("基础造型直接使用角色本体；只有原文明示换装且外观与基础造型不同，才允许在 cast 里新增 kind=look，禁止重复创建默认或首次登场造型。\n")
	b.WriteString(settings.Storyboard.PromptRules(settings.EpisodeSeconds, ctx.Segment, format))
	if format == SourceNovel {
		fmt.Fprintf(&b, "时间预算：本集以约 %d 秒为目标，最多 %d 秒，无需凑整。各镜时长相加与按所选视频模型逐段向上取档后的总秒数都应在这个预算内。镜头节奏、时长和取材范围优先于写作技能。先给冲突与结果预留时间，写完检查每句对白能否说完，再交付镜头。\n", settings.EpisodeSeconds, settings.EpisodeSeconds+episodeTimingAllowanceSeconds(settings.EpisodeSeconds))
		b.WriteString(segmentBudgetGuide(settings.EpisodeSeconds, ctx.Segment, ctx.VideoDurations))
		b.WriteString("保留原文的因果和信息揭示顺序，选择值得展开的场次，并交代它对后续剧情的影响。\n")
	} else {
		b.WriteString("结构：保持原文的剧情顺序，不为钩子或悬念改动内容。\n")
	}
	b.WriteString("imagePrompt 用资产名称描述动作开始前的画面，action 写本镜发生的变化。cast 只列表里没有的新设定，没有则给空数组。\n")
	if strings.TrimSpace(ctx.Synopsis) == "" {
		b.WriteString(`本集还没有梗概：在 JSON 顶层另给 "episode":{"synopsis":"本集剧情梗概（80-150字）","hook":"开场钩子","cliffhanger":"结尾悬念"}，按原文概括。` + "\n")
	}
	b.WriteString("\n")
	b.WriteString("【对应原文】\n")
	for _, chapter := range ctx.SourceChapters {
		b.WriteString(chapterHeading(chapter, "") + truncateRunes(chapter.Text, ScriptSourceChapterRunes) + "\n\n")
	}
	return b.String()
}

// CastImagePrompt 按作品的参考图方案渲染角色、场景或道具参考图提示词，作为后续镜头的身份锚点。
func CastImagePrompt(assets AssetSettings, kind, name, appearance, stylePrompt, visualRules string) string {
	assets = assets.Normalized()
	style := firstNonEmpty(StripFrameDirectives(RenderStylePrompt(stylePrompt)), "写实电影感")
	visualRules = StripFrameDirectives(RenderStylePrompt(visualRules))
	if kind == "prop" {
		return renderAssetTemplate(assets.PropPrompt, map[string]string{"道具名称": name, "道具设定": appearance, "项目画风": style, "画面规则": visualRules})
	}
	if kind == "scene" {
		return renderAssetTemplate(assets.ScenePrompt, map[string]string{"场景名称": name, "场景设定": appearance, "项目画风": style, "画面规则": visualRules})
	}
	return renderAssetTemplate(assets.CharacterPrompt, map[string]string{"角色名称": name, "角色设定": appearance, "项目画风": style, "画面规则": visualRules})
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// JSONRepairSystemPrompt 指导轻量级格式整理调用：忠实保留已创作内容，仅转为合法 JSON。
func JSONRepairSystemPrompt() string {
	return "你是严格的 JSON 格式化器。你只把输入文本整理为一个合法的 JSON 对象，忠实保留原有角色名、场景、剧情、台词、镜头和时间字段，不编造新剧情，不删改定稿台词。只输出一个合法 JSON 对象，不要代码块或任何解释。"
}

// JSONRepairPrompt 将模型返回但格式受损的输出转换为指定结构的合法 JSON。
func JSONRepairPrompt(kindLabel, schemaExample, parseErr, rawOutput string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "下面是一段「%s」的模型输出，解析时遇到格式问题（%s）。\n", kindLabel, strings.TrimSpace(parseErr))
	b.WriteString("请把其中的全部有效信息忠实整理为合法 JSON 对象，确保：\n")
	b.WriteString("1. 严格符合目标字段结构；\n2. 所有键名与字符串值均用双引号包裹，内部引号与换行正确转义，无尾逗号、无注释；\n3. 不删改已有对白、镜头顺序或角色设定。\n\n")
	if strings.TrimSpace(schemaExample) != "" {
		b.WriteString("【目标 JSON 结构】\n" + strings.TrimSpace(schemaExample) + "\n\n")
	}
	b.WriteString("【待整理的原始输出】\n")
	b.WriteString(truncateRunes(strings.TrimSpace(rawOutput), 24000))
	return b.String()
}

// SafeRewriteSystemPrompt 指导在媒体模型触发内容安全审核时的合规润色。
func SafeRewriteSystemPrompt() string {
	return "你是影视分镜合规润色助手。你在完整保留剧情意图、人物关系、定稿台词、时间码、镜序和参考图编号（参考图N）的前提下，把容易触发画面/视频模型安全拦截的血腥、极端暴力、色情暴露或敏感措辞改写为克制的影视镜头表达（如以阴影、剪影、表情特写、光影暗示、动作结果替代直白冲击画面）。只输出改写后的提示词正文，不要解释或代码块。"
}

// SafeRewritePrompt 对触发内容安全拦截的图片或视频提示词做一次温和合规润色。
func SafeRewritePrompt(mediaKind, originalPrompt, reason string) string {
	label := "视频"
	if mediaKind == "image" {
		label = "图片"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "下面这段%s生成提示词触发了上游模型的内容安全规范（%s）。\n", label, truncateRunes(strings.TrimSpace(reason), 160))
	b.WriteString("请保留所有剧情动作、人物与场景身份、段标题、参数行、镜头时间码、定稿台词以及全部「参考图N」编号，仅将可能触发安全拦截的直白描写改写为克制、安全的影视表达：\n\n")
	b.WriteString(strings.TrimSpace(originalPrompt))
	return b.String()
}

// KeyframeImagePrompt 为“关键帧先行（首帧图 → 图生视频）”模式编译单段起幅关键帧图片提示词。
func KeyframeImagePrompt(stylePrompt, visualRules, worldDirection, scene, shotSize, action, imagePrompt string, refLines []string) string {
	parts := []string{}
	if style := firstNonEmpty(StripFrameDirectives(RenderStylePrompt(stylePrompt)), "写实电影感"); style != "" {
		parts = append(parts, "画面风格："+style)
	}
	if rules := StripFrameDirectives(RenderStylePrompt(visualRules)); rules != "" {
		parts = append(parts, "统一光影与色调："+rules)
	}
	if world := strings.TrimSpace(worldDirection); world != "" {
		parts = append(parts, "世界观设定："+world)
	}
	if len(refLines) > 0 {
		parts = append(parts, "角色与场景外观严格参考所附参考图：\n"+strings.Join(refLines, "\n"))
	}
	frameDesc := firstNonEmpty(strings.TrimSpace(imagePrompt), strings.TrimSpace(action))
	if scene != "" {
		parts = append(parts, "场景："+scene)
	}
	if shotSize != "" {
		parts = append(parts, "景别构图："+shotSize)
	}
	if frameDesc != "" {
		parts = append(parts, "起幅静态画面："+frameDesc)
	}
	parts = append(parts, "电影级单帧定格画面，构图稳定清晰，无文字、无水印、无分格边框。")
	return strings.Join(parts, "\n")
}
