package production

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ParseStoryboardSource 直接解析用户写好的分镜，不经过文本模型，台词与镜头一字不改。
// 支持两种格式：与剧本输出同结构的 JSON（{"shots":[...]} 或镜头数组），
// 以及带表头的 Markdown 表格 / 从表格软件复制的制表符分隔文本。仅未识别格式返回 nil, nil，交给模型转录。
func ParseStoryboardSource(text string) ([]ScriptShot, error) {
	text = strings.TrimSpace(text)
	if shots, err := parseStoryboardJSON(text); shots != nil || err != nil {
		return shots, err
	}
	return parseStoryboardTable(text)
}

func parseStoryboardJSON(text string) ([]ScriptShot, error) {
	if strings.HasPrefix(text, "[") {
		text = `{"shots":` + text + `}`
	}
	candidate, err := ExtractJSONObject(text)
	if err != nil {
		return nil, nil
	}
	var payload struct {
		Shots json.RawMessage `json:"shots"`
	}
	if err := json.Unmarshal([]byte(candidate), &payload); err != nil || payload.Shots == nil {
		return nil, nil
	}
	var shots []ScriptShot
	if err := json.Unmarshal(payload.Shots, &shots); err != nil {
		return nil, fmt.Errorf("分镜 JSON 的 shots 无法读取：%w", err)
	}
	return normalizeScriptShots(shots)
}

type storyboardColumn int

const (
	columnIgnore storyboardColumn = iota
	columnScene
	columnCharacters
	columnProps
	columnSpeaker
	columnDialogue
	columnNarration
	columnAction
	columnImage
	columnShotSize
	columnCamera
	columnDuration
	columnTransition
	columnNumber
	columnSegment
	columnVideo
)

// storyboardHeader 按表头关键字识别列；先判断台词类，避免“角色台词”被当成出场角色。
func storyboardHeader(cell string) storyboardColumn {
	value := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(cell), " ", ""))
	has := func(keys ...string) bool {
		for _, key := range keys {
			if strings.Contains(value, key) {
				return true
			}
		}
		return false
	}
	switch {
	case value == "":
		return columnIgnore
	case value == "镜次" || value == "序号" || value == "shot" || has("镜号", "镜头编号", "分镜编号", "镜头号", "shotnumber", "sourcenumber", "shotno"):
		return columnNumber
	case has("段号", "分段", "剧情段", "segment"):
		return columnSegment
	case has("视频提示词", "段提示词", "videoprompt"):
		return columnVideo
	case has("台词", "对白", "对话", "dialogue", "line"):
		return columnDialogue
	case has("旁白", "画外音", "narration"):
		return columnNarration
	case has("说话人", "讲话人", "speaker"):
		return columnSpeaker
	case has("景别", "shotsize"):
		return columnShotSize
	case has("运镜", "镜头运动", "机位", "camera"):
		return columnCamera
	case has("时长", "秒", "duration", "time"):
		return columnDuration
	case has("转场", "transition"):
		return columnTransition
	case has("场景", "地点", "scene", "location"):
		return columnScene
	case has("道具", "prop"):
		return columnProps
	case has("角色", "人物", "出场", "character"):
		return columnCharacters
	case has("画面", "构图", "image", "visual"):
		return columnImage
	case has("动作", "内容", "描述", "剧情", "action", "description"):
		return columnAction
	}
	return columnIgnore
}

var (
	markdownRule   = regexp.MustCompile(`^:?-{2,}:?$`)
	durationNumber = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(?:秒(?:钟)?|s)?$`)
	speakerPrefix  = regexp.MustCompile(`^\s*([^：:“”"「」（）()\s，。！？,.!?]{1,10})\s*(?:（[^）]*）|\([^)]*\))?\s*[：:]\s*(.+)$`)
	htmlBreak      = regexp.MustCompile(`(?i)<br\s*/?>`)
	leadingCue     = regexp.MustCompile(`^\s*(?:（[^）]*）|\([^)]*\))`)
)

func splitStoryboardCells(line string, pipe bool) []string {
	if pipe {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "|")
		line = strings.TrimSuffix(line, "|")
		cells := strings.Split(line, "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		return cells
	}
	cells := strings.Split(line, "\t")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func parseStoryboardTable(text string) ([]ScriptShot, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	pipe := strings.Count(text, "|") >= 4
	if !pipe && !strings.Contains(text, "\t") {
		return nil, nil
	}
	var columns []storyboardColumn
	shots := []ScriptShot{}
	for lineIndex, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if pipe && !strings.Contains(line, "|") {
			continue
		}
		if !pipe && !strings.Contains(line, "\t") {
			continue
		}
		cells := splitStoryboardCells(line, pipe)
		if columns == nil {
			mapped := make([]storyboardColumn, len(cells))
			found := map[storyboardColumn]bool{}
			for i, cell := range cells {
				mapped[i] = storyboardHeader(cell)
				found[mapped[i]] = true
			}
			if found[columnDialogue] || found[columnNarration] || found[columnAction] || found[columnImage] {
				if !found[columnAction] {
					// 只有“画面”一列时它就是镜头内容。
					for i := range mapped {
						if mapped[i] == columnImage {
							mapped[i] = columnAction
							break
						}
					}
				}
				columns = mapped
			}
			continue
		}
		if isMarkdownRule(cells) {
			continue
		}
		row, err := storyboardRow(columns, cells)
		if err != nil {
			return nil, fmt.Errorf("分镜表第 %d 行：%w", lineIndex+1, err)
		}
		shots = append(shots, row)
	}
	if columns == nil {
		return nil, nil
	}
	return normalizeScriptShots(shots)
}

func isMarkdownRule(cells []string) bool {
	for _, cell := range cells {
		if cell != "" && !markdownRule.MatchString(cell) {
			return false
		}
	}
	return true
}

func storyboardRow(columns []storyboardColumn, cells []string) (ScriptShot, error) {
	var shot ScriptShot
	dialogue, narration := "", ""
	for i, cell := range cells {
		if i >= len(columns) || cell == "" {
			continue
		}
		switch columns[i] {
		case columnScene:
			shot.Scene = cell
		case columnCharacters:
			shot.Characters = splitNames(cell)
		case columnProps:
			shot.Props = splitNames(cell)
		case columnSpeaker:
			shot.Speaker = cell
		case columnDialogue:
			dialogue = cell
		case columnNarration:
			if cell != "无" && cell != "-" && cell != "—" {
				narration = cell
			}
		case columnAction:
			shot.Action = joinField(shot.Action, htmlBreak.ReplaceAllString(cell, "；"))
		case columnImage:
			shot.ImagePrompt = joinField(shot.ImagePrompt, htmlBreak.ReplaceAllString(cell, "；"))
		case columnShotSize:
			shot.ShotSize = cell
		case columnCamera:
			shot.Camera = cell
		case columnDuration:
			if cell == "-" || cell == "—" {
				continue
			}
			match := durationNumber.FindStringSubmatch(cell)
			if match == nil {
				return ScriptShot{}, errors.New("镜头时长请填写一个明确的秒数，未指定可留空")
			}
			value, err := strconv.ParseFloat(match[1], 64)
			if err != nil || value == 0 {
				return ScriptShot{}, errors.New("镜头时长须为正数，未指定可留空")
			}
			shot.DurationSeconds = value
		case columnTransition:
			shot.Transition = cell
		}
	}
	lines := []string{}
	for _, part := range htmlBreak.Split(dialogue, -1) {
		if part = strings.TrimSpace(part); part != "" && part != "-" && part != "无" && part != "—" {
			lines = append(lines, part)
		}
	}
	if narration != "" {
		if len(lines) > 0 {
			return ScriptShot{}, errors.New("同一镜头同时填写了对白和旁白，请分别放在两行并指定时长")
		}
		shot.Speaker, shot.Dialogue = "旁白", trimQuotes(narration)
	}
	for index, line := range lines {
		if match := speakerPrefix.FindStringSubmatch(line); match != nil && !isStoryboardMetaKey(match[1]) {
			if index > 0 && NormalizeName(match[1]) != NormalizeName(shot.Speaker) {
				return ScriptShot{}, errors.New("同一镜头只能记录一位说话人，请明确每句的说话人，多人对话请分别放在两行并指定镜头时长")
			}
			shot.Speaker, line = match[1], match[2]
			shot.speakerInferred = false
		} else if shot.Speaker == "" && len(shot.Characters) == 1 {
			shot.Speaker = shot.Characters[0]
			shot.speakerInferred = true
		}
		if cue := leadingCue.FindString(line); cue != "" {
			shot.Action = joinField(shot.Action, shot.Speaker+cue)
			line = strings.TrimSpace(line[len(cue):])
		}
		lines[index] = trimQuotes(line)
	}
	if len(lines) > 0 {
		shot.Dialogue = strings.Join(lines, "\n")
	}
	return shot, nil
}

func joinField(current, value string) string {
	if current == "" {
		return value
	}
	return current + "；" + value
}

func splitNames(value string) []string {
	names := []string{}
	for _, name := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune("、,，/／;；", r) }) {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func trimQuotes(value string) string {
	value = strings.TrimSpace(value)
	for _, pair := range [][2]string{{"“", "”"}, {"「", "」"}, {"『", "』"}, {`"`, `"`}} {
		if strings.HasPrefix(value, pair[0]) && strings.HasSuffix(value, pair[1]) && len(value) > len(pair[0])+len(pair[1]) {
			return strings.TrimSpace(value[len(pair[0]) : len(value)-len(pair[1])])
		}
	}
	return value
}
