package production

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MinShotMs     int64 = 1500
	DialoguePadMs int64 = 500
)

// ShotDurationMs 按默认分镜规则计算镜头长度；作品内请使用 Settings.Storyboard.ShotMs。
func ShotDurationMs(hintSeconds float64, dialogue string) int64 {
	return StoryboardSettings{}.ShotMs(hintSeconds, dialogue)
}

// DurationOptions 描述视频模型可接受的秒数。
type DurationOptions struct {
	Values []int
	Min    int
	Max    int
	Step   int
}

// Bounds 返回模型单次可生成的最短与最长秒数；声明了档位时按档位取，0 表示未声明。
func (o DurationOptions) Bounds() (int, int) {
	if len(o.Values) == 0 {
		return max(o.Min, 0), max(o.Max, 0)
	}
	low, high := o.Values[0], o.Values[0]
	for _, value := range o.Values[1:] {
		low, high = min(low, value), max(high, value)
	}
	return max(low, 0), max(high, 0)
}

// SnapVideoSeconds 选择不短于镜头时长的最小可用秒数；渲染时再裁到镜头时长。
func SnapVideoSeconds(shotMs int64, options DurationOptions) int {
	need := max(1, int(math.Ceil(float64(shotMs)/1000)))
	if len(options.Values) != 0 {
		ceiling, largest := 0, 0
		for _, value := range options.Values {
			largest = max(largest, value)
			if value >= need && (ceiling == 0 || value < ceiling) {
				ceiling = value
			}
		}
		if ceiling != 0 {
			return ceiling
		}
		return largest
	}
	if options.Max > 0 {
		step, first := max(1, options.Step), options.Min
		if first <= 0 {
			first = step
		}
		if first <= options.Max {
			steps := min((max(need-first, 0)+step-1)/step, (options.Max-first)/step)
			return first + steps*step
		}
	}
	if need <= 5 {
		return 5
	}
	return 10
}

// NormalizeName 用于角色、场景名与别名的归并比较。
func NormalizeName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// CastIndex 按标准名与别名查找全剧设定，防止同一人物因称呼不同被重复建档。
type CastIndex struct {
	byName map[string]string
}

func NewCastIndex() *CastIndex { return &CastIndex{byName: map[string]string{}} }

func (c *CastIndex) Add(id string, names ...string) {
	for _, name := range names {
		if key := NormalizeName(name); key != "" {
			if _, exists := c.byName[key]; !exists {
				c.byName[key] = id
			}
		}
	}
}

func (c *CastIndex) Lookup(name string) (string, bool) {
	if c == nil {
		return "", false
	}
	key := NormalizeName(name)
	if key == "" {
		return "", false
	}
	id, ok := c.byName[key]
	return id, ok
}

// LookupSpeaker 优先精确匹配标准名与别名；若未命中，则在带动作、语气、声部或时期修饰的
// 说话人标签（如“沈砚低声”“薇澜画外音”“前世沈砚现场对白”）中识别对应的已知角色。
func (c *CastIndex) LookupSpeaker(label string) (string, bool) {
	if c == nil {
		return "", false
	}
	key := NormalizeName(label)
	if key == "" {
		return "", false
	}
	if id, ok := c.byName[key]; ok {
		return id, true
	}
	// 1. 角色名在开头（最常见的“角色+动作/语气/声部”写法），取最长命中避免短别名截断长别名。
	bestID, bestLen := "", 0
	for name, id := range c.byName {
		if name != "" && strings.HasPrefix(key, name) && len(name) > bestLen {
			bestID, bestLen = id, len(name)
		}
	}
	if bestID != "" {
		return bestID, true
	}
	// 2. 时期/身份前缀 + 角色名（如“前世薇澜”“前世沈砚轻声”）：仅在 2 字及以上角色名命中且不跨角色冲突时归并。
	matchedID := ""
	for name, id := range c.byName {
		if utf8.RuneCountInString(name) < 2 {
			continue
		}
		if strings.Contains(key, name) {
			if matchedID != "" && matchedID != id {
				return "", false
			}
			matchedID = id
		}
	}
	if matchedID != "" {
		return matchedID, true
	}
	return "", false
}

// IsNarrator 判断说话人是否为旁白。
func IsNarrator(speaker string) bool {
	key := NormalizeName(speaker)
	return key == "旁白" || key == "narrator" || key == "画外音"
}

// Segment 是一集中连续的一段剧情，一段一次调用视频模型。
type Segment struct {
	Start int
	End   int // 不含
	Title string
}

type ShotScene struct {
	Name       string
	CastID     string
	Transition string
}

func (shot ScriptShot) shotScene() ShotScene {
	return ShotScene{Name: shot.Scene, CastID: shot.SceneCastID, Transition: shot.Transition}
}

func (scene ShotScene) HasLocation() bool {
	return scene.CastID != "" || NormalizeName(scene.Name) != ""
}

func (current ShotScene) CutsAfter(previous ShotScene) bool {
	if NormalizeTransition(current.Transition) != TransitionCut {
		return true
	}
	if previous.CastID != "" && current.CastID != "" {
		if previous.CastID != current.CastID {
			return true
		}
		if current.Name == previous.Name {
			return false
		}
		before, after := sceneSlate(previous.Name), sceneSlate(current.Name)
		lightingChange := before.light != "" && after.light != "" && before.light != after.light
		spaceChange := before.space != "" && after.space != "" && before.space != after.space
		timeJump := after.jump != "" && after.jump != before.jump
		return lightingChange || spaceChange || timeJump
	}
	before, after := NormalizeName(previous.Name), NormalizeName(current.Name)
	return before != "" && after != "" && before != after
}

var sceneTimeJump = regexp.MustCompile(`^(次日|翌日|隔日|当天稍后|[零〇一二三四五六七八九十百千万两数几多半0-9]+(年|个月|月|周|天|日|小时|分钟)[前后])$`)

func sceneSlate(name string) (slate struct{ light, space, jump string }) {
	fields := strings.FieldsFunc(name, func(char rune) bool {
		return unicode.IsSpace(char) || strings.ContainsRune("（）()【】[]·/｜|，,、—-.：:", char)
	})
	for _, field := range fields {
		switch strings.ToLower(field) {
		case "日", "日景", "白天", "day":
			slate.light = "day"
		case "夜", "夜景", "夜晚", "night":
			slate.light = "night"
		case "清晨", "黎明", "黄昏", "傍晚", "凌晨", "深夜":
			slate.light = field
		case "内", "内景", "int":
			slate.space = "interior"
		case "外", "外景", "ext":
			slate.space = "exterior"
		default:
			if sceneTimeJump.MatchString(field) {
				slate.jump = field
			}
		}
	}
	return slate
}

// SegmentShotsForVideo 按已有镜头的实际时长和场景分段，保留原有镜序。
func SegmentShotsForVideo(scenes []string, durations []int64, limits SegmentLimits) []Segment {
	anchors := make([]ShotScene, len(scenes))
	for index, name := range scenes {
		anchors[index] = ShotScene{Name: name}
	}
	segments, _ := partitionShots(anchors, durations, limits, nil, 0)
	return segments
}

type segmentCost struct {
	requestMs int64
	outsideMs int64
	shortMs   int64
	segments  int
}

func (cost segmentCost) better(other segmentCost) bool {
	score, otherScore := cost.requestMs+cost.outsideMs, other.requestMs+other.outsideMs
	switch {
	case score != otherScore:
		return score < otherScore
	case cost.requestMs != other.requestMs:
		return cost.requestMs < other.requestMs
	case cost.shortMs != other.shortMs:
		return cost.shortMs < other.shortMs
	default:
		return cost.segments <= other.segments
	}
}

func (limits SegmentLimits) RequestSeconds(span int64, model DurationOptions) (int, error) {
	needed := max(span, limits.MinMs)
	seconds := SnapVideoSeconds(needed, model)
	requested := int64(seconds) * 1000
	if requested < needed || (limits.MaxMs > 0 && requested > limits.MaxMs) {
		return 0, fmt.Errorf("%.2f 秒分镜在当前分段范围 %.1f–%.1f 秒内没有足够长的模型档位，请调整分段设置或视频模型", float64(span)/1000, float64(limits.MinMs)/1000, float64(limits.MaxMs)/1000)
	}
	return seconds, nil
}

type segmentRenderTiming struct {
	model          DurationOptions
	shotCeilings   []int64
	roundingRoomMs int64
}

func partitionShots(scenes []ShotScene, durations []int64, limits SegmentLimits, render *segmentRenderTiming, budgetMs int64) ([]Segment, int64) {
	if len(scenes) == 0 || len(durations) != len(scenes) {
		return nil, 0
	}
	breaks := make([]bool, len(scenes))
	var previous ShotScene
	for index, scene := range scenes {
		breaks[index] = scene.CutsAfter(previous)
		if scene.HasLocation() {
			previous = scene
		}
	}
	var preferredMin, preferredMax int64
	if limits.Mode == SegmentAuto {
		preferredMax = max(autoSegmentMaxSeconds*1000, limits.MinMs)
		if render != nil {
			seconds, err := limits.TargetRequestSeconds(render.model)
			if err != nil {
				return nil, 0
			}
			preferredMax = int64(seconds) * 1000
		} else if limits.MaxMs > 0 {
			preferredMax = min(preferredMax, limits.MaxMs)
		}
		preferredMin = max(autoSegmentMinSeconds*1000, limits.MinMs)
		if preferredMax < preferredMin || preferredMax > autoSegmentMaxSeconds*1000 {
			preferredMax = 0
		}
	}
	next, cost := bestShotPartition(durations, breaks, limits, render, preferredMin, preferredMax)
	if preferredMax > 0 && budgetMs > 0 && cost.requestMs > budgetMs {
		next, cost = bestShotPartition(durations, breaks, limits, render, 0, 0)
	}
	if next[0] == 0 {
		return nil, 0
	}
	segments := make([]Segment, 0, cost.segments)
	for start := 0; start < len(scenes); start = next[start] {
		segments = append(segments, Segment{Start: start, End: next[start], Title: segmentTitle(scenes[start:next[start]])})
	}
	return segments, cost.requestMs
}

func bestShotPartition(durations []int64, breaks []bool, limits SegmentLimits, render *segmentRenderTiming, preferredMin, preferredMax int64) ([]int, segmentCost) {
	best := make([]segmentCost, len(durations)+1)
	next := make([]int, len(durations)+1)
	for start := len(durations) - 1; start >= 0; start-- {
		var span, capacity int64
		for end := start + 1; end <= len(durations); end++ {
			if end > start+1 && breaks[end-1] {
				break
			}
			span += durations[end-1]
			if limits.MaxMs > 0 && span > limits.MaxMs {
				break
			}
			if render != nil && render.shotCeilings != nil && limits.Mode != SegmentAuto {
				capacity += render.shotCeilings[end-1]
			}
			if end != len(durations) && next[end] == 0 {
				continue
			}
			requested := span
			if render != nil {
				seconds, err := limits.RequestSeconds(span, render.model)
				if err != nil {
					break
				}
				requested = int64(seconds) * 1000
				if render.shotCeilings != nil && limits.Mode != SegmentAuto && requested > capacity+render.roundingRoomMs {
					continue
				}
			}
			cost := best[end]
			cost.requestMs += requested
			if preferredMax > 0 {
				cost.outsideMs += max(preferredMin-span, span-preferredMax, 0)
			}
			cost.shortMs += max(limits.MinMs-span, 0)
			cost.segments++
			if next[start] == 0 || cost.better(best[start]) {
				best[start], next[start] = cost, end
			}
		}
	}
	return next, best[0]
}

// segmentTitle 用段内依次出现的场景命名，最多 3 个。
func segmentTitle(scenes []ShotScene) string {
	var names []string
	seen := map[string]bool{}
	for _, scene := range scenes {
		name, key := strings.TrimSpace(scene.Name), scene.CastID
		if key == "" {
			key = NormalizeName(name)
		}
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		if len(names) < 3 {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "剧情段"
	}
	return strings.Join(names, " / ")
}
