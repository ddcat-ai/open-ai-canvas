package production

import (
	"fmt"
	"math"
	"strings"
)

// 分镜规则：剧情段时长（一次视频调用的长度）、镜头节奏、对白密度与转场。剧本提示词、镜头时长、
// 剧情段切分、费用预估与成片渲染都读同一份规则，用户在设置里看到的就是实际执行的约束。
const (
	// 镜头节奏五档，从快到慢。
	PacingRapid    = "rapid"
	PacingFast     = "fast"
	PacingStandard = "standard"
	PacingRelaxed  = "relaxed"
	PacingSlow     = "slow"

	// DefaultTransitionMs 是转场时长的默认值，也是可设的下限。
	DefaultTransitionMs = 150

	DialogueDense    = "dense"
	DialogueStandard = "standard"
	DialogueSparse   = "sparse"
	// DialogueCustom 由用户设定语速、每句间隔、单句字数与气口，流水线团队按统一口径控制全剧节奏。
	DialogueCustom = "custom"

	// DefaultCharsPerSecond 是三档预设共用的语速（每秒字数）。自定义对白的可设范围见下面几项。
	DefaultCharsPerSecond = 4.5
	MinCharsPerSecond     = 2.0
	MaxCharsPerSecond     = 8.0
	MinLineSeconds        = 1.5
	MaxLineSeconds        = 20.0
	MinLineRuneLimit      = 4
	MaxLineRuneLimit      = 40
	MinLinePauseMs        = 100
	MaxLinePauseMs        = 2000

	TransitionAuto  = "auto"
	TransitionCut   = "cut"
	TransitionBlack = "fadeblack"
	TransitionWhite = "fadewhite"

	// 表演强度与运镜动感是 1–10 档，只改变剧本与段视频提示词的写法，不改镜头时长；0 表示未设置，按默认档。
	MinDirectionLevel       = 1
	MaxDirectionLevel       = 10
	DefaultPerformanceLevel = 7
	DefaultCameraLevel      = 5

	// SegmentAuto 按剧情节拍（场景切换）切段，单段不超过视频模型单次上限。
	SegmentAuto = "auto"
	// SegmentFixed 每段按指定档位请求，换场从新段开始。
	SegmentFixed = "fixed"
	// SegmentRange 每段在 SegmentMinSeconds–SegmentMaxSeconds 之间，优先在场景切换处断开。
	SegmentRange = "range"

	// MaxStoryboardShotSeconds 是单镜手动可设的上限；实际还受剧情段时长约束。
	MaxStoryboardShotSeconds = 60
	// MinSegmentSeconds / MaxSegmentSeconds 是剧情段可设的时长范围；实际还要受视频模型单次上限收紧。
	MinSegmentSeconds = 4
	MaxSegmentSeconds = 60
)

type StoryboardSettings struct {
	// SegmentMode 决定剧情段（一次视频调用）怎么切：auto / fixed / range。
	SegmentMode       string `json:"segmentMode"`
	SegmentSeconds    int    `json:"segmentSeconds"`
	SegmentMinSeconds int    `json:"segmentMinSeconds"`
	SegmentMaxSeconds int    `json:"segmentMaxSeconds"`
	Pacing            string `json:"pacing"`
	Dialogue          string `json:"dialogue"`
	// 自定义对白参数只在 Dialogue 为 custom 时生效，切回预设档也保留，来回切换不丢值：
	// SpeechRate 语速（每秒字数）、LineSeconds 平均每隔多少秒一句、LineMaxRunes 单句字数上限、LinePauseMs 台词后的气口。
	SpeechRate   float64 `json:"speechRate,omitempty"`
	LineSeconds  float64 `json:"lineSeconds,omitempty"`
	LineMaxRunes int     `json:"lineMaxRunes,omitempty"`
	LinePauseMs  int     `json:"linePauseMs,omitempty"`
	Transition   string  `json:"transition"`
	TransitionMs int     `json:"transitionMs"`
	// Performance 是表演强度 1–10（1 内敛、5 自然、10 夸张外放）。
	Performance int `json:"performance"`
	// CameraMotion 是运镜动感 1–10（1 静态、5 有动机的运镜、10 强烈冲击）。
	CameraMotion int `json:"cameraMotion"`
}

// SegmentLimits 是切分一集剧情段时实际执行的约束（毫秒），已按视频模型单次可生成的时长范围收紧。
type SegmentLimits struct {
	Mode string
	// MinMs 不低于视频模型单次最短时长；智能模式下只有这一项下限。
	MinMs int64
	// MaxMs 为 0 只出现在智能模式且模型未声明单次上限时，表示不限时长。
	MaxMs int64
}

// TargetSeconds 是一段的典型时长，供剧本提示词与费用预估使用。
func (l SegmentLimits) TargetSeconds() int {
	switch l.Mode {
	case SegmentRange:
		return int((l.MinMs + l.MaxMs) / 2000)
	}
	return int(l.MaxMs / 1000)
}

func clampInt(value, low, high int) int {
	return max(low, min(high, value))
}

func (s StoryboardSettings) Normalized() StoryboardSettings {
	switch s.SegmentMode {
	case SegmentFixed, SegmentRange, SegmentAuto:
	default:
		s.SegmentMode = SegmentRange
	}
	// 三种模式的数值都保留，切换模式时不丢用户填过的值。
	if s.SegmentSeconds <= 0 {
		s.SegmentSeconds = 10
	}
	if s.SegmentMinSeconds <= 0 {
		s.SegmentMinSeconds = 8
	}
	if s.SegmentMaxSeconds <= 0 {
		s.SegmentMaxSeconds = 15
	}
	s.SegmentSeconds = clampInt(s.SegmentSeconds, MinSegmentSeconds, MaxSegmentSeconds)
	s.SegmentMinSeconds = clampInt(s.SegmentMinSeconds, MinSegmentSeconds, MaxSegmentSeconds)
	s.SegmentMaxSeconds = clampInt(s.SegmentMaxSeconds, MinSegmentSeconds, MaxSegmentSeconds)
	if s.SegmentMinSeconds > s.SegmentMaxSeconds {
		s.SegmentMinSeconds, s.SegmentMaxSeconds = s.SegmentMaxSeconds, s.SegmentMinSeconds
	}
	switch s.Pacing {
	case PacingRapid, PacingFast, PacingStandard, PacingRelaxed, PacingSlow:
	default:
		s.Pacing = PacingRelaxed
	}
	switch s.Dialogue {
	case DialogueDense, DialogueStandard, DialogueSparse, DialogueCustom:
	default:
		s.Dialogue = DialogueStandard
	}
	// 自定义参数填了就夹到可设范围；自定义档缺项时按标准档补齐，预设档下未填的保持未填。
	custom, base := s.Dialogue == DialogueCustom, dialogueRules[DialogueStandard]
	s.SpeechRate = normalizedDialogueFloat(s.SpeechRate, base.charsPerSecond, MinCharsPerSecond, MaxCharsPerSecond, custom)
	s.LineSeconds = normalizedDialogueFloat(s.LineSeconds, base.lineSeconds, MinLineSeconds, MaxLineSeconds, custom)
	s.LineMaxRunes = normalizedDialogueInt(s.LineMaxRunes, base.maxRunes, MinLineRuneLimit, MaxLineRuneLimit, custom)
	s.LinePauseMs = normalizedDialogueInt(s.LinePauseMs, int(base.pauseMs), MinLinePauseMs, MaxLinePauseMs, custom)
	switch s.Transition {
	case TransitionCut, TransitionBlack, TransitionWhite:
	default:
		s.Transition = TransitionAuto
	}
	if s.TransitionMs <= 0 {
		s.TransitionMs = DefaultTransitionMs
	}
	s.TransitionMs = clampInt(s.TransitionMs, DefaultTransitionMs, 1500)
	s.Performance = normalizedDirectionLevel(s.Performance, DefaultPerformanceLevel)
	s.CameraMotion = normalizedDirectionLevel(s.CameraMotion, DefaultCameraLevel)
	return s
}

func normalizedDirectionLevel(level, fallback int) int {
	if level <= 0 {
		return fallback
	}
	return clampInt(level, MinDirectionLevel, MaxDirectionLevel)
}

// normalizedDialogueFloat 夹到范围并保留一位小数；未填时自定义档用 fallback，否则保持 0。
func normalizedDialogueFloat(value, fallback, low, high float64, fill bool) float64 {
	if !(value > 0) {
		if !fill {
			return 0
		}
		value = fallback
	}
	return math.Round(max(low, min(high, value))*10) / 10
}

func normalizedDialogueInt(value, fallback, low, high int, fill bool) int {
	if value <= 0 {
		if !fill {
			return 0
		}
		value = fallback
	}
	return clampInt(value, low, high)
}

// SegmentLimits 把剧情段规则与视频模型单次可生成的时长合成实际约束：任何模式都不超过模型上限，
// 下限取设置下限与模型下限中较大的一个（智能模式没有设置下限，只用模型下限）。
// 设置的上限低于模型下限时把上限抬到模型下限：更短的段生成时也会补到模型下限。
func (s StoryboardSettings) SegmentLimits(model DurationOptions) SegmentLimits {
	s = s.Normalized()
	modelMin, modelMax := model.Bounds()
	capped := func(seconds int) int64 {
		if modelMax > 0 && seconds > modelMax {
			seconds = modelMax
		}
		return int64(max(seconds, modelMin)) * 1000
	}
	switch s.SegmentMode {
	case SegmentFixed:
		n := capped(s.SegmentSeconds)
		return SegmentLimits{Mode: SegmentFixed, MinMs: n, MaxMs: n}
	case SegmentRange:
		high := capped(s.SegmentMaxSeconds)
		return SegmentLimits{Mode: SegmentRange, MinMs: min(capped(s.SegmentMinSeconds), high), MaxMs: high}
	}
	limits := SegmentLimits{Mode: SegmentAuto, MinMs: int64(modelMin) * 1000, MaxMs: int64(modelMax) * 1000}
	if limits.MaxMs > 0 {
		limits.MinMs = min(limits.MinMs, limits.MaxMs)
	}
	return limits
}

// pacingRule 是一档镜头节奏的单镜时长上下限、估算用平均镜头长度与写进剧本提示词的说明。
type pacingRule struct {
	minMs, maxMs int64
	average      float64
	label        string
}

var pacingRules = map[string]pacingRule{
	PacingRapid:    {MinShotMs, 3000, 2.0, "极快节奏：1.5–3 秒短镜连切，冲突与反转处密集切换，几乎不用长镜头"},
	PacingFast:     {MinShotMs, 4000, 2.5, "快节奏：多用 2–4 秒短镜，冲突处密集切换"},
	PacingStandard: {2000, 6000, 3.5, "标准节奏：2–5 秒为主，关键台词可放到 6 秒"},
	PacingRelaxed:  {2500, 8000, 4.5, "舒缓节奏：3–6 秒为主，给关键决定和对手的反应留在同镜的时间，必要时可到 8 秒"},
	PacingSlow:     {3000, 10000, 5.5, "慢节奏：4–8 秒为主，可用长镜头与空镜营造情绪"},
}

// BoundsMs 返回镜头时长的下限与上限（毫秒）。
func (s StoryboardSettings) BoundsMs() (int64, int64) {
	rule := pacingRules[s.Normalized().Pacing]
	return rule.minMs, rule.maxMs
}

// AverageShotSeconds 是估算镜头数量和费用用的平均镜头长度。
func (s StoryboardSettings) AverageShotSeconds() float64 {
	return pacingRules[s.Normalized().Pacing].average
}

// dialogueRule 是一档对白密度：语速、平均每句间隔、单句字数上限与台词后的气口。
// 一个镜头只放一句台词，镜头时长至少要能说完它，所以预设档让最长的一句恰好在间隔内说完：
// 密集 12 字按每秒 4.5 字约 2.7 秒，加 0.3 秒气口正好 3 秒。对白密集时气口缩短，让下一句尽快接上。
type dialogueRule struct {
	charsPerSecond float64
	lineSeconds    float64
	maxRunes       int
	pauseMs        int64
}

var dialogueRules = map[string]dialogueRule{
	DialogueDense:    {DefaultCharsPerSecond, 3, 12, 300},
	DialogueStandard: {DefaultCharsPerSecond, 4.5, 16, DialoguePadMs},
	DialogueSparse:   {DefaultCharsPerSecond, 7, 20, DialoguePadMs},
}

// dialogue 返回生效的对白参数：预设档取固定值，自定义档取用户设定。
func (s StoryboardSettings) dialogue() dialogueRule {
	s = s.Normalized()
	if s.Dialogue != DialogueCustom {
		return dialogueRules[s.Dialogue]
	}
	return dialogueRule{s.SpeechRate, s.LineSeconds, s.LineMaxRunes, int64(s.LinePauseMs)}
}

// CharsPerSecond 是计算台词时长的语速（每秒字数）。
func (s StoryboardSettings) CharsPerSecond() float64 { return s.dialogue().charsPerSecond }

// LineEverySeconds 是对白密度：平均每隔多少秒至少一句台词或旁白。
func (s StoryboardSettings) LineEverySeconds() float64 { return s.dialogue().lineSeconds }

// MaxLineRunes 是一句台词的字数上限，更长的台词在原文标点处拆到连续镜头。
func (s StoryboardSettings) MaxLineRunes() int { return s.dialogue().maxRunes }

// DialoguePauseMs 是台词说完后保留的气口，计入镜头时长。
func (s StoryboardSettings) DialoguePauseMs() int64 { return s.dialogue().pauseMs }

// ShotTarget 按单集时长与平均镜头长度估算镜头数，供剧本提示词与预估使用。
func (s StoryboardSettings) ShotTarget(episodeSeconds int) int {
	return clampInt(int(math.Round(float64(episodeSeconds)/s.AverageShotSeconds())), 4, MaxScriptShots)
}

// LineTarget 是一集至少应有的台词与旁白条数。
func (s StoryboardSettings) LineTarget(episodeSeconds int) int {
	return max(1, int(math.Round(float64(episodeSeconds)/s.LineEverySeconds())))
}

// ShotMs 计算模型写的镜头时长：剧本建议按节奏夹到上下限内，台词只会把镜头拉长、不会截断。
func (s StoryboardSettings) ShotMs(hintSeconds float64, dialogue string) int64 {
	low, high := s.BoundsMs()
	target := int64(math.Round(hintSeconds * 1000))
	if target <= 0 {
		target = int64(s.AverageShotSeconds() * 1000)
	}
	return s.fitDialogue(max(low, min(high, target)), dialogue)
}

// SpokenMs 是说完一句台词所需的时长（含气口）；没有台词为 0。
func (s StoryboardSettings) SpokenMs(dialogue string) int64 {
	if dialogue = strings.TrimSpace(dialogue); dialogue == "" {
		return 0
	}
	rule := s.dialogue()
	return dialogueSpeechMs(dialogue, rule.charsPerSecond) + rule.pauseMs
}

func dialogueSpeechMs(dialogue string, charsPerSecond float64) int64 {
	if charsPerSecond <= 0 {
		charsPerSecond = DefaultCharsPerSecond
	}
	return int64(float64(len([]rune(dialogue))) / charsPerSecond * 1000)
}

func (s StoryboardSettings) fitDialogue(target int64, dialogue string) int64 {
	if spoken := s.SpokenMs(dialogue); spoken > target {
		target = min(spoken, int64(MaxStoryboardShotSeconds)*1000)
	}
	return target
}

// EffectiveTransition 返回进入该镜头的转场：作品统一指定时以作品为准，否则用剧本给出的转场。
func (s StoryboardSettings) EffectiveTransition(shotTransition string, first bool) string {
	if first {
		return TransitionCut
	}
	s = s.Normalized()
	if s.Transition != TransitionAuto {
		return s.Transition
	}
	return NormalizeTransition(shotTransition)
}

func NormalizeTransition(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case TransitionBlack, "black", "黑场", "黑场过渡", "fade", "淡入淡出":
		return TransitionBlack
	case TransitionWhite, "white", "flash", "闪白":
		return TransitionWhite
	}
	return TransitionCut
}

var dialogueLabels = map[string]string{DialogueDense: "对白密集", DialogueStandard: "对白标准", DialogueSparse: "对白克制", DialogueCustom: "自定义"}

// formatDecimal 把秒数、语速写成去掉末尾 0 的文本，秒数保留到毫秒。
func formatDecimal(value float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", value), "0"), ".")
}

// directionBand 把 1–10 档归到五个描述段：1–2、3–4、5–6、7–8、9–10。
func directionBand(level int) int {
	return (normalizedDirectionLevel(level, 5) - 1) / 2
}

// 表演强度五段描述，与前端滑杆刻度同一口径。
var performanceBands = [5]string{
	"极度内敛：情绪落在一次眼神停留、呼吸变化或指尖收紧上。",
	"克制：表情变化小而准确，用视线和短暂停顿表达犹豫或抵触。",
	"自然真实：眼神有焦点，表情与身体重心随人物听到或看到的事变化。",
	"情绪饱满：在冲突或转折处用明显的肢体变化递进情绪，例如先攥紧手，再抬眼逼视。",
	"夸张外放：关键时刻用一眼可读的表情和动作表现爆发，例如拍桌起身或仰头大笑。",
}

// 运镜动感五段描述，与前端滑杆刻度同一口径。
var cameraBands = [5]string{
	"静态克制：以固定机位为主，只做极缓慢的推近，靠构图、景别和演员表演推动情绪，不用甩镜与手持。",
	"稳定：以固定构图留住表演或动作结果。人物换位、遮挡后显出线索时可短横移，到位即停。",
	"标准：按信息选择机位。平静问答可固定，人物走位可跟拍或横移，发现线索时可缓推。",
	"动感：快速位移可跟拍，动作突然转向可甩摇。对峙中人物取得主动时，可用低机位缓推表现力量变化。",
	"强烈冲击：可用快速推拉或手持跟拍抓住动作转折。要揭示高差可升降，要绕过遮挡显露另一侧可环绕。交代视点起落和观众因此看见的变化。",
}

// PerformanceRule 是写进提示词的表演要求：给出档位与刻度两端，让模型按档位把握幅度。
func PerformanceRule(level int) string {
	level = normalizedDirectionLevel(level, DefaultPerformanceLevel)
	return fmt.Sprintf("表演强度 %d/10（1 内敛到几乎不动声色，5 自然真实，10 夸张外放）。%s", level, performanceBands[directionBand(level)])
}

// CameraMotionRule 是写进提示词的运镜要求。
func CameraMotionRule(level int) string {
	level = normalizedDirectionLevel(level, DefaultCameraLevel)
	return fmt.Sprintf("运镜动感 %d/10（1 几乎静止，5 有动机的运镜，10 强烈冲击）。%s原稿明写的机位与运镜优先。", level, cameraBands[directionBand(level)])
}

func (s StoryboardSettings) novelDialogueGuide(episodeSeconds int) string {
	rule := s.dialogue()
	minimumMs, maximumMs := s.BoundsMs()
	actionMs := int64(s.AverageShotSeconds() * 1000)
	runesIn := func(slotMs int64) int {
		return min(rule.maxRunes, max(0, int(float64(slotMs-rule.pauseMs)*rule.charsPerSecond/1000)))
	}
	lineMs := actionMs
	if runesIn(lineMs) <= 1 {
		lineMs = maximumMs
	}
	shots := s.ShotTarget(episodeSeconds)
	lines := min(shots-1, s.LineTarget(episodeSeconds))
	actionShots := shots - lines
	actionTotalMs := int64(actionShots) * actionMs
	lines = min(lines, int((int64(episodeSeconds)*1000-actionTotalMs)/lineMs))
	var guide strings.Builder
	fmt.Fprintf(&guide, "对白密度（%s）按每 %s 秒一句作为容量参考。对手戏先选人物之间影响答复或选择的完整问答。旁白只交代场中无法呈现的必要事实，如跨月或异地，保留完整句意。画面看得见的变化不配同义旁白。心理活动落在镜内可见的迟疑、递物或收手上。无声动作场按动作本身推进，speaker 和 dialogue 都留空。\n", dialogueLabels[s.Dialogue], formatDecimal(rule.lineSeconds))
	fmt.Fprintf(&guide, "估算镜长时对白和旁白同样计时，标点也算字。容量基线为每秒 %s 字、每句预留 %s 秒气口，每镜最多一句。按此估算，%s 秒有声镜可说 %d 字。", formatDecimal(rule.charsPerSecond), formatDecimal(float64(rule.pauseMs)/1000), formatDecimal(float64(lineMs)/1000), runesIn(lineMs))
	if lineMs != maximumMs {
		fmt.Fprintf(&guide, "关键句可用 %s 秒镜头说完，最多 %d 字。", formatDecimal(float64(maximumMs)/1000), runesIn(maximumMs))
	}
	guide.WriteString("为完整短句留足说话时间，较长的信息可用动作交代。\n")
	fmt.Fprintf(&guide, "容量示例：%d 个有声镜共 %s 秒（含气口），台词与旁白合计控制在 %d 字以内，另有 %d 个无声镜共 %s 秒。先排实际对白、必要旁白和气口，让听者反应与说话重叠。无声动作留到观众能辨认结果，重复的展示镜并入同一镜。逐镜取 %s 秒节奏下限与实际表演所需时间的较长值，按镜求和安排段长，不用空镜补齐示例。\n", lines, formatDecimal(float64(int64(lines)*lineMs)/1000), lines*runesIn(lineMs), actionShots, formatDecimal(float64(actionTotalMs)/1000), formatDecimal(float64(minimumMs)/1000))
	return guide.String()
}

// PromptRules 把分镜规则写成剧本提示词里的硬约束。segment 是已按视频模型时长范围收紧的剧情段约束。
func (s StoryboardSettings) PromptRules(episodeSeconds int, segment SegmentLimits, sourceFormat string) string {
	format := NormalizeSourceFormat(sourceFormat)
	if format == SourceStoryboard {
		return "所附分镜的镜序、镜数与明写时长优先，逐镜转录。同一人分行说的话仍在原镜内。仅对原稿没有时长的镜头按动作、对白与气口估时。\n"
	}
	s = s.Normalized()
	var b strings.Builder
	fmt.Fprintf(&b, "镜头时长：%s；不要平均分配时长，快慢交替。\n", pacingRules[s.Pacing].label)
	const unit = "一段一次生成视频，段内多个镜头连续切换"
	switch {
	case segment.Mode == SegmentFixed:
		fmt.Fprintf(&b, "剧情段：每 %d 秒一个剧情段（%s），遇到换场从新段开始。每段按固定档位计入生成预算。\n", segment.MaxMs/1000, unit)
	case segment.Mode == SegmentRange:
		fmt.Fprintf(&b, "剧情段：每个剧情段 %d–%d 秒（%s）。同场镜头连排，换场另起一段，短场也须预留一个可用档位。\n", segment.MinMs/1000, segment.MaxMs/1000, unit)
	case segment.MaxMs > 0 && segment.MinMs > 0:
		fmt.Fprintf(&b, "剧情段：按同场节拍切段（%s），单段 %d–%d 秒，视频模型单次最短 %d 秒。换场另起一段。\n", unit, segment.MinMs/1000, segment.MaxMs/1000, segment.MinMs/1000)
	case segment.MaxMs > 0:
		fmt.Fprintf(&b, "剧情段：按剧情节拍切段（%s），在场景切换或冲突转折处断开，单段不超过 %d 秒。\n", unit, segment.MaxMs/1000)
	}
	if typical := segment.TargetSeconds(); typical > 0 {
		fmt.Fprintf(&b, "一段约 %d 秒，按本集镜头节奏参考 %d 镜。每次切镜要揭示新的动作、关系或信息。\n", typical, max(1, int(math.Round(float64(typical)/s.AverageShotSeconds()))))
	}
	if format == SourceNovel {
		b.WriteString(s.novelDialogueGuide(episodeSeconds))
	} else {
		fmt.Fprintf(&b, "对白密度选档为%s。本档的容量示例按每 %s 秒有一句估算（参考全集 %d 句）。台词与旁白逐字取自原文，保留说话人和顺序。剧本中的沉默、停顿与画外音都可承接叙事。\n", dialogueLabels[s.Dialogue], formatDecimal(s.LineEverySeconds()), s.LineTarget(episodeSeconds))
		fmt.Fprintf(&b, "每镜最多一句，单镜台词参考 %d 字。长句可按原文标点拆到同一声源的连续镜头，依次拼回原句。以每秒 %s 个字和 %s 秒余量估算排镜容量。\n", s.MaxLineRunes(), formatDecimal(s.CharsPerSecond()), formatDecimal(float64(s.DialoguePauseMs())/1000))
	}
	if s.Dialogue == DialogueCustom {
		b.WriteString("按作者的容量参数排镜，具体停连、重音和留白跟着说话人与听者的反应走。\n")
	} else {
		b.WriteString("按人物当下的意图安排说话和停顿。普通中文对读可参考每秒 3.3–4 字，急切抢话可到 4.5–5.5 字，其他语言按实际对读。犹豫、被打断或等待回答时，把这段时间写进 durationSeconds，镜头可以先落在听者身上。\n")
	}
	fmt.Fprintf(&b, "表演：%s\n", PerformanceRule(s.Performance))
	fmt.Fprintf(&b, "运镜：%s\n", CameraMotionRule(s.CameraMotion))
	b.WriteString("保留原稿明写的构图和出镜范围。原稿留白处，按本场节拍和作品运镜档位从技能中选手法，用地标、视线或运动方向交代位置。独处、异地通话和旁白空镜按各镜实际可见的主体建位，画外发声者保持在画外。\n")
	if s.CameraMotion <= 6 && s.Pacing != PacingRapid {
		b.WriteString("原稿明确人物同场面对面交谈、走位稳定且机位未定时，可先用全景同框交代站位，让第一句同时开口。这样的日常问答可选同轴一侧的固定近正面正反打或过肩中景。动作、对峙和悬疑揭示按位移、力量变化或线索另选构图。\n")
	} else {
		b.WriteString("动作、对峙或追逐中的对白可随行动展开。按动作转折、力量变化或线索显露选择视点与剪点，运动镜头交代起点和落点。\n")
	}
	switch s.Transition {
	case TransitionAuto:
		b.WriteString("转场：transition 表示进入本镜头的方式，默认 cut（硬切）；只在时间跳跃、场景大幅切换或段落收束时用 fadeblack（黑场过渡），回忆或高光闪现用 fadewhite（闪白）；每集黑场不超过 3 次。\n")
	default:
		b.WriteString("转场：由后期统一处理，transition 一律填 cut。\n")
	}
	return b.String()
}
