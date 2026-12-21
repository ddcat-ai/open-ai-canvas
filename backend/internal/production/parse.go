package production

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type BibleCharacter struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases"`
	Role        string   `json:"role"`
	Gender      string   `json:"gender"`
	Age         string   `json:"age"`
	Description string   `json:"description"`
	Appearance  string   `json:"appearance"`
	Voice       string   `json:"voice"`
	// Looks 是角色在不同时期、身份或场合明显不同的其他造型（Appearance 是第一次登场时的造型）。
	Looks BibleLooks `json:"looks"`
}

// BibleLook 是角色的一套造型：FromChapter / ToChapter 是默认适用的原著章节序号（从 1 起，0 表示不限）。
type BibleLook struct {
	Name        string  `json:"name"`
	Appearance  string  `json:"appearance"`
	FromChapter FlexInt `json:"fromChapter"`
	ToChapter   FlexInt `json:"toChapter"`
}

// MaxCharacterLooks 是每个角色最多的造型数（不含角色本身的基础造型）。
const MaxCharacterLooks = 6

// BibleLooks 容忍模型把造型写成非数组或夹杂错误条目：读不懂的部分直接忽略，不让整份作品圣经解析失败。
type BibleLooks []BibleLook

func (l *BibleLooks) UnmarshalJSON(data []byte) error {
	var items []json.RawMessage
	if json.Unmarshal(data, &items) != nil {
		*l = nil
		return nil
	}
	looks := make(BibleLooks, 0, len(items))
	for _, item := range items {
		var look BibleLook
		if json.Unmarshal(item, &look) == nil {
			looks = append(looks, look)
		}
	}
	*l = looks
	return nil
}

// FlexInt 接受数字或数字字符串（模型常把章节序号写成 "21"），其他写法按 0 处理。
type FlexInt int

func (n *FlexInt) UnmarshalJSON(data []byte) error {
	var number float64
	if json.Unmarshal(data, &number) == nil {
		*n = FlexInt(number)
		return nil
	}
	var text string
	if json.Unmarshal(data, &text) == nil {
		if value, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
			*n = FlexInt(value)
			return nil
		}
	}
	*n = 0
	return nil
}

// LookChoices 是镜头里出镜角色选用的造型：键为角色名（或别名），值为造型名。
// 模型也可能写成 [{"name":"角色","look":"造型"}]，两种写法都接受；读不懂时为空，按本集默认造型。
type LookChoices map[string]string

func (l *LookChoices) UnmarshalJSON(data []byte) error {
	choices := LookChoices{}
	var object map[string]any
	if json.Unmarshal(data, &object) == nil {
		for key, value := range object {
			if text, ok := value.(string); ok && strings.TrimSpace(key) != "" && strings.TrimSpace(text) != "" {
				choices[strings.TrimSpace(key)] = strings.TrimSpace(text)
			}
		}
		*l = choices
		return nil
	}
	var items []struct {
		Name      string `json:"name"`
		Character string `json:"character"`
		Look      string `json:"look"`
	}
	if json.Unmarshal(data, &items) == nil {
		for _, item := range items {
			name := strings.TrimSpace(firstNonEmpty(item.Character, item.Name))
			if name != "" && strings.TrimSpace(item.Look) != "" {
				choices[name] = strings.TrimSpace(item.Look)
			}
		}
	}
	*l = choices
	return nil
}

// IsBaseLookName 判断造型名是否指角色本身的基础造型（模型常写“基础造型”“默认”）。
func IsBaseLookName(name string) bool {
	switch NormalizeName(name) {
	case "", "基础", "基础造型", "默认", "默认造型", "初始造型", "初始", "原始造型", "基础形象", "默认形象", "本体", "无":
		return true
	}
	return false
}

// BibleProp 是反复出现、需要保持外观一致的关键道具（法器、信物、兵器等）。
type BibleProp struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Appearance  string `json:"appearance"`
}
type BibleScene struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Appearance  string `json:"appearance"`
}

type WorldAnchor struct {
	EraAnchor         string   `json:"eraAnchor,omitempty"`
	ForbiddenElements []string `json:"forbiddenElements,omitempty"`
	AllowedExceptions []string `json:"allowedExceptions,omitempty"`
}

func (anchor WorldAnchor) Direction() string {
	var lines []string
	if era := strings.TrimSpace(anchor.EraAnchor); era != "" {
		lines = append(lines, "年代、地域与器物："+era)
	}
	if len(anchor.ForbiddenElements) > 0 {
		lines = append(lines, "避开与设定冲突的元素："+strings.Join(anchor.ForbiddenElements, "、"))
	}
	if len(anchor.AllowedExceptions) > 0 {
		lines = append(lines, "原作明确允许的例外（仅在相应情节出现）："+strings.Join(anchor.AllowedExceptions, "、"))
	}
	return strings.Join(lines, "\n")
}

type Bible struct {
	WorldAnchor
	Logline     string           `json:"logline"`
	Tone        string           `json:"tone"`
	VisualRules string           `json:"visualRules"`
	Characters  []BibleCharacter `json:"characters"`
	Props       []BibleProp      `json:"props"`
	Scenes      []BibleScene     `json:"scenes"`
}

type PlannedEpisode struct {
	Warnings      []string             `json:"-"`
	SourceWindows map[int]SourceWindow `json:"sourceWindows,omitempty"`
	Title         string               `json:"title"`
	Chapters      []int                `json:"chapters"`
	Synopsis      string               `json:"synopsis"`
	Hook          string               `json:"hook"`
	Cliffhanger   string               `json:"cliffhanger"`
}

type ScriptShot struct {
	SourceNumber    string   `json:"sourceNumber,omitempty"`
	SourceSegment   string   `json:"segment,omitempty"`
	Scene           string   `json:"scene"`
	SceneCastID     string   `json:"-"`
	Characters      []string `json:"characters"`
	Props           []string `json:"props"`
	Speaker         string   `json:"speaker"`
	speakerInferred bool
	Dialogue        string  `json:"dialogue"`
	Action          string  `json:"action"`
	ShotSize        string  `json:"shotSize"`
	Camera          string  `json:"camera"`
	DurationSeconds float64 `json:"durationSeconds"`
	ImagePrompt     string  `json:"imagePrompt"`
	VideoPrompt     string  `json:"videoPrompt"`
	SourceQuote     string  `json:"sourceQuote"`
	Transition      string  `json:"transition"`
	// Looks 是本镜出镜角色选用的造型（角色名 → 造型名）；没写的角色用本集默认造型。
	Looks LookChoices `json:"looks"`
}

// MaxScriptShots 是单集镜头数上限；长集（如 10 分钟）按 3 秒一镜也在范围内。
const MaxScriptShots = 240

var ErrNoJSON = errors.New("模型没有返回可解析的 JSON")

// ExtractJSONObject 容忍模型在 JSON 前后附带代码块或说明文字。
func ExtractJSONObject(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return "", ErrNoJSON
	}
	candidate := text[start : end+1]
	if !json.Valid([]byte(candidate)) {
		return "", ErrNoJSON
	}
	return candidate, nil
}

func ParseBible(raw string) (Bible, error) {
	bible, err := parseBibleDocument(raw)
	if err != nil {
		return bible, err
	}
	if len(bible.Characters)+len(bible.Scenes) == 0 {
		return bible, errors.New("作品圣经没有识别到角色或场景")
	}
	return bible, nil
}

// ParseAssetBible 解析与作品圣经相同结构的角色、道具与场景；允许只有道具或场景，供后续集补全新设定。
func ParseAssetBible(raw string) (Bible, error) {
	return parseBibleDocument(raw)
}

func parseBibleDocument(raw string) (Bible, error) {
	var bible Bible
	text, err := ExtractJSONObject(raw)
	if err != nil {
		var recovered bool
		text, recovered = repairBibleJSON(raw)
		if !recovered {
			return bible, err
		}
	}
	if err := json.Unmarshal([]byte(text), &bible); err != nil {
		return bible, err
	}
	seen := map[string]bool{}
	characters := bible.Characters[:0]
	for _, character := range bible.Characters {
		character.Name = strings.TrimSpace(character.Name)
		key := NormalizeName(character.Name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		character.Looks = normalizeBibleLooks(character)
		characters = append(characters, character)
		if len(characters) >= 24 {
			break
		}
	}
	bible.Characters = characters
	sceneSeen := map[string]bool{}
	scenes := bible.Scenes[:0]
	for _, scene := range bible.Scenes {
		scene.Name = strings.TrimSpace(scene.Name)
		key := NormalizeName(scene.Name)
		if key == "" || sceneSeen[key] {
			continue
		}
		sceneSeen[key] = true
		scenes = append(scenes, scene)
		if len(scenes) >= 16 {
			break
		}
	}
	bible.Scenes = scenes
	propSeen := map[string]bool{}
	props := bible.Props[:0]
	for _, prop := range bible.Props {
		prop.Name = strings.TrimSpace(prop.Name)
		key := NormalizeName(prop.Name)
		if key == "" || propSeen[key] {
			continue
		}
		propSeen[key] = true
		props = append(props, prop)
		if len(props) >= 20 {
			break
		}
	}
	bible.Props = props
	return bible, nil
}

// normalizeBibleLooks 排除基础造型的重复副本；性别、年龄前缀不算换装差异。
func normalizeBibleLooks(character BibleCharacter) BibleLooks {
	result := BibleLooks{}
	seen := map[string]bool{}
	appearances := map[string]bool{}
	for _, prefix := range []string{"", character.Gender, character.Age, character.Gender + character.Age} {
		if strings.TrimSpace(character.Appearance) != "" {
			appearances[NormalizeName(prefix+character.Appearance)] = true
		}
	}
	for _, look := range character.Looks {
		look.Name, look.Appearance = strings.TrimSpace(look.Name), strings.TrimSpace(look.Appearance)
		key := NormalizeName(look.Name)
		appearanceKey := NormalizeName(look.Appearance)
		if look.Name == "" || look.Appearance == "" || IsBaseLookName(look.Name) || seen[key] || appearances[appearanceKey] {
			continue
		}
		seen[key] = true
		appearances[appearanceKey] = true
		look.FromChapter, look.ToChapter = max(look.FromChapter, 0), max(look.ToChapter, 0)
		if look.FromChapter > 0 && look.ToChapter > 0 && look.FromChapter > look.ToChapter {
			look.FromChapter, look.ToChapter = look.ToChapter, look.FromChapter
		}
		result = append(result, look)
		if len(result) >= MaxCharacterLooks {
			break
		}
	}
	return result
}

// ParsePlan 只接受本批章节内的序号，并补齐模型漏掉的章节，保证原文全部被覆盖。
func ParsePlan(raw string, batch []Chapter) ([]PlannedEpisode, error) {
	text, err := ExtractJSONObject(raw)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Episodes []struct {
			SourceWindows map[int]SourceWindow `json:"sourceWindows"`
			Title         json.RawMessage      `json:"title"`
			Chapters      []any                `json:"chapters"`
			Synopsis      json.RawMessage      `json:"synopsis"`
			Hook          json.RawMessage      `json:"hook"`
			Cliffhanger   json.RawMessage      `json:"cliffhanger"`
		} `json:"episodes"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, err
	}
	allowed := make(map[int]Chapter, len(batch))
	for _, chapter := range batch {
		allowed[chapter.Index] = chapter
	}
	covered := map[int]bool{}
	episodes := make([]PlannedEpisode, 0, len(payload.Episodes))
	for _, item := range payload.Episodes {
		var invalid []string
		episode := PlannedEpisode{
			Title:         modelTextField(item.Title, "title", &invalid),
			Synopsis:      modelTextField(item.Synopsis, "synopsis", &invalid),
			Hook:          modelTextField(item.Hook, "hook", &invalid),
			Cliffhanger:   modelTextField(item.Cliffhanger, "cliffhanger", &invalid),
			SourceWindows: item.SourceWindows,
		}
		if episode.Synopsis == "" && episode.Title == "" && episode.Hook == "" && episode.Cliffhanger == "" && len(episode.SourceWindows) == 0 {
			continue
		}
		if len(invalid) > 0 {
			episode.Warnings = append(episode.Warnings, "分集规划的 "+strings.Join(invalid, "、")+" 格式异常，请核对")
		}
		for _, value := range item.Chapters {
			index, ok := anyInt(value)
			if _, inBatch := allowed[index]; ok && inBatch && !slices.Contains(episode.Chapters, index) {
				episode.Chapters = append(episode.Chapters, index)
				covered[index] = true
			}
		}
		if len(episode.Chapters) == 0 {
			continue
		}
		slices.Sort(episode.Chapters)
		if episode.Title == "" {
			episode.Title = firstNonEmpty(truncateRunes(episode.Synopsis, 10), allowed[episode.Chapters[0]].Title)
		}
		episodes = append(episodes, episode)
	}
	if len(episodes) == 0 {
		return nil, errors.New("分集规划没有可用章节")
	}
	for _, chapter := range batch {
		if covered[chapter.Index] {
			continue
		}
		span := slices.IndexFunc(episodes, func(episode PlannedEpisode) bool {
			return episode.Chapters[0] < chapter.Index && chapter.Index < episode.Chapters[len(episode.Chapters)-1]
		})
		if span >= 0 {
			chapters := episodes[span].Chapters
			position, _ := slices.BinarySearch(chapters, chapter.Index)
			episodes[span].Chapters = slices.Insert(chapters, position, chapter.Index)
			episodes[span].Warnings = append(episodes[span].Warnings, fmt.Sprintf("已按原文顺序补入第 %d 章", chapter.Index))
			continue
		}
		episodes = append(episodes, PlannedEpisode{
			Title: chapter.Title, Chapters: []int{chapter.Index}, Synopsis: truncateRunes(strings.TrimSpace(chapter.Text), 120),
			Warnings: []string{fmt.Sprintf("分集规划漏掉第 %d 章，已按原文补回", chapter.Index)},
		})
	}
	slices.SortStableFunc(episodes, func(left, right PlannedEpisode) int {
		return cmp.Compare(left.Chapters[0], right.Chapters[0])
	})
	if err := validatePlanWindows(episodes, batch); err != nil {
		return nil, err
	}
	return episodes, nil
}

// ScriptParseResult 保留可以安全应用的镜头以及无法应用的元素诊断。
// 解析结果仍由调用方一次事务写入，避免数据库出现半截脚本。
type ScriptParseResult struct {
	Shots    []ScriptShot
	Warnings []string
	Episode  ScriptEpisode
	Cast     []ScriptCast
}

// ParseScriptWithDiagnostics 对模型逐镜结果做容错解析。顶层 JSON 仍必须完整，
// 单个镜头的字段结构异常时保留其他可用镜头并返回诊断。
func ParseScriptWithDiagnostics(raw string) (ScriptParseResult, error) {
	var payload struct {
		Shots   []json.RawMessage `json:"shots"`
		Episode json.RawMessage   `json:"episode"`
		Cast    json.RawMessage   `json:"cast"`
	}
	// 只识别最外层的裸数组，避免把对象内部的 cast 等数组误当作分镜。
	start, objectStart := strings.Index(raw, "["), strings.Index(raw, "{")
	if start >= 0 && (objectStart < 0 || start < objectStart) {
		var shots []json.RawMessage
		decoder := json.NewDecoder(strings.NewReader(raw[start:]))
		if err := decoder.Decode(&shots); err == nil && objectStart < start+int(decoder.InputOffset()) {
			payload.Shots = shots
		}
	}
	if payload.Shots == nil {
		object, err := ExtractJSONObject(raw)
		if err != nil {
			return ScriptParseResult{}, err
		}
		if err := json.Unmarshal([]byte(object), &payload); err != nil {
			return ScriptParseResult{}, err
		}
	}
	result := ScriptParseResult{Shots: make([]ScriptShot, 0, min(len(payload.Shots), MaxScriptShots))}
	for index, rawShot := range payload.Shots {
		shot, invalid := parseScriptShot(rawShot)
		if !normalizeScriptShot(&shot) {
			result.Warnings = append(result.Warnings, fmt.Sprintf("第 %d 镜没有可用内容，已跳过", index+1))
			continue
		}
		if len(result.Shots) == MaxScriptShots {
			result.Warnings = append(result.Warnings, fmt.Sprintf("第 %d 镜起超过单集上限 %d，后续镜头未应用", index+1, MaxScriptShots))
			break
		}
		if len(invalid) > 0 {
			result.Warnings = append(result.Warnings, fmt.Sprintf("第 %d 镜的 %s 格式异常，已保留可用内容", index+1, strings.Join(invalid, "、")))
		}
		result.Shots = append(result.Shots, shot)
	}
	if len(result.Shots) == 0 {
		return result, errors.New("分镜脚本没有可用镜头")
	}
	if payload.Episode != nil {
		var invalid []string
		result.Episode, invalid = parseScriptEpisode(payload.Episode)
		if len(invalid) > 0 {
			result.Warnings = append(result.Warnings, "本集"+strings.Join(invalid, "、")+"格式异常，请核对")
		}
	}
	if payload.Cast != nil {
		var items []json.RawMessage
		if err := json.Unmarshal(payload.Cast, &items); err != nil {
			result.Warnings = append(result.Warnings, "新增设定列表格式异常，未应用")
		} else {
			result.Cast = parseScriptCastItems(items, &result.Warnings)
			if skipped := len(items) - len(result.Cast); skipped > 0 {
				result.Warnings = append(result.Warnings, fmt.Sprintf("%d 条新增设定缺少可用信息，未应用", skipped))
			}
		}
	}
	return result, nil
}

// 可选文案逐项读取，章节号、取材边界等关联字段仍由各自的协议校验。
func modelTextField(value json.RawMessage, key string, invalid *[]string) string {
	var text string
	if value != nil && json.Unmarshal(value, &text) != nil {
		*invalid = append(*invalid, key)
	}
	return strings.TrimSpace(text)
}

func parseScriptEpisode(raw json.RawMessage) (ScriptEpisode, []string) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return ScriptEpisode{}, []string{"梗概、钩子或悬念"}
	}
	var invalid []string
	episode := ScriptEpisode{
		Synopsis:    modelTextField(fields["synopsis"], "synopsis", &invalid),
		Hook:        modelTextField(fields["hook"], "hook", &invalid),
		Cliffhanger: modelTextField(fields["cliffhanger"], "cliffhanger", &invalid),
	}
	return episode, invalid
}

// 模型的字段独立解码，避免一个运镜或时长的类型错误带走已写好的对白。
func parseScriptShot(raw json.RawMessage) (ScriptShot, []string) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return ScriptShot{}, nil
	}
	var invalid []string
	readString := func(key string) string {
		return modelTextField(fields[key], key, &invalid)
	}
	readNames := func(key string) []string {
		var items []json.RawMessage
		if value := fields[key]; value != nil {
			if err := json.Unmarshal(value, &items); err != nil {
				invalid = append(invalid, key)
			}
		}
		names := make([]string, 0, len(items))
		for _, item := range items {
			var name string
			if json.Unmarshal(item, &name) != nil {
				if !slices.Contains(invalid, key) {
					invalid = append(invalid, key)
				}
			} else if strings.TrimSpace(name) != "" {
				names = append(names, strings.TrimSpace(name))
			}
		}
		return names
	}
	shot := ScriptShot{
		SourceNumber: readString("sourceNumber"), SourceSegment: readString("segment"),
		Scene: readString("scene"), Characters: readNames("characters"), Props: readNames("props"),
		Speaker: readString("speaker"), Dialogue: readString("dialogue"), Action: readString("action"),
		ShotSize: readString("shotSize"), Camera: readString("camera"), Transition: readString("transition"),
		ImagePrompt: readString("imagePrompt"), VideoPrompt: readString("videoPrompt"), SourceQuote: readString("sourceQuote"),
	}
	if value := fields["looks"]; value != nil && json.Unmarshal(value, &shot.Looks) != nil {
		invalid = append(invalid, "looks")
	}
	if value := fields["durationSeconds"]; value != nil {
		seconds, err := parseShotDuration(value)
		if err != nil {
			invalid = append(invalid, "durationSeconds")
		} else {
			shot.DurationSeconds = seconds
		}
	}
	return shot, invalid
}

func parseShotDuration(raw json.RawMessage) (float64, error) {
	var seconds float64
	if err := json.Unmarshal(raw, &seconds); err == nil && seconds >= 0 {
		return seconds, nil
	}
	var label string
	if err := json.Unmarshal(raw, &label); err != nil {
		return 0, err
	}
	match := durationNumber.FindStringSubmatch(strings.TrimSpace(label))
	if match == nil {
		return 0, errors.New("无法识别镜头秒数")
	}
	return strconv.ParseFloat(match[1], 64)
}

func parseScriptCastItems(items []json.RawMessage, warnings *[]string) []ScriptCast {
	result := make([]ScriptCast, 0, len(items))
	for index, raw := range items {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			continue
		}
		var invalid []string
		item := ScriptCast{
			Kind:       modelTextField(fields["kind"], "kind", &invalid),
			Name:       modelTextField(fields["name"], "name", &invalid),
			Look:       modelTextField(fields["look"], "look", &invalid),
			Appearance: modelTextField(fields["appearance"], "appearance", &invalid),
			Voice:      modelTextField(fields["voice"], "voice", &invalid),
		}
		if item.Name == "" || (item.Kind != "character" && item.Kind != "prop" && item.Kind != "scene" && item.Kind != "look") {
			continue
		}
		if item.Kind == "look" && (item.Look == "" || IsBaseLookName(item.Look) || item.Appearance == "") {
			continue
		}
		if len(invalid) > 0 {
			*warnings = append(*warnings, fmt.Sprintf("第 %d 条新增设定的 %s 格式异常，已保留可用内容", index+1, strings.Join(invalid, "、")))
		}
		result = append(result, item)
	}
	return result
}

func normalizeScriptShot(shot *ScriptShot) bool {
	shot.ImagePrompt = strings.TrimSpace(shot.ImagePrompt)
	shot.VideoPrompt = strings.TrimSpace(shot.VideoPrompt)
	shot.Action = strings.TrimSpace(shot.Action)
	shot.Dialogue = strings.TrimSpace(shot.Dialogue)
	shot.Speaker = strings.TrimSpace(shot.Speaker)
	if shot.ImagePrompt == "" && shot.Action == "" && shot.Dialogue == "" && shot.VideoPrompt == "" {
		return false
	}
	if shot.ImagePrompt == "" {
		shot.ImagePrompt = shot.Action
	}
	if shot.Dialogue == "" {
		shot.Speaker = ""
	}
	return true
}

func normalizeScriptShots(items []ScriptShot) ([]ScriptShot, error) {
	shots := make([]ScriptShot, 0, len(items))
	for _, shot := range items {
		if !normalizeScriptShot(&shot) {
			continue
		}
		if len(shots) == MaxScriptShots {
			return nil, fmt.Errorf("单集最多 %d 个镜头，请从第 %d 镜起拆到下一集", MaxScriptShots, MaxScriptShots+1)
		}
		shots = append(shots, shot)
	}
	if len(shots) == 0 {
		return nil, errors.New("分镜脚本没有可用镜头")
	}
	return shots, nil
}

// ScriptCast 是剧本里新出现、设定表还没有的角色、道具、场景或造型，用于即时建档时补全外观与声线。
// Kind 为 look 时 Name 是角色名、Look 是新造型名、Appearance 是这套造型的外观。
type ScriptCast struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Look       string `json:"look"`
	Appearance string `json:"appearance"`
	Voice      string `json:"voice"`
}

// ScriptEpisode 是逐集追加的集在剧本阶段补写的梗概、钩子与悬念。
type ScriptEpisode struct {
	Synopsis    string `json:"synopsis"`
	Hook        string `json:"hook"`
	Cliffhanger string `json:"cliffhanger"`
}

func anyInt(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		return int(v), float64(int(v)) == v
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return n, err == nil
	}
	return 0, false
}
