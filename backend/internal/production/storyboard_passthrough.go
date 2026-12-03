package production

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParsePassthroughStoryboard keeps the author's rows, punctuation and explicit groups.
// An unrecognized row must fail before a production (and any paid work) is created.
func ParsePassthroughStoryboard(text string) ([]ScriptShot, error) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "\ufeff")
	var shots []ScriptShot
	if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
		if strings.HasPrefix(text, "[") {
			text = `{"shots":` + text + `}`
		}
		var document struct {
			Shots []ScriptShot `json:"shots"`
		}
		if err := json.Unmarshal([]byte(text), &document); err != nil {
			return nil, fmt.Errorf("分镜 JSON 格式错误：%w", err)
		}
		shots = document.Shots
	} else {
		first, _, _ := strings.Cut(text, "\n")
		delim := ','
		if strings.Contains(first, "\t") {
			delim = '\t'
		} else if strings.HasPrefix(strings.TrimSpace(first), "|") || !strings.Contains(first, ",") && strings.Contains(first, "|") {
			delim = '|'
		}
		reader := csv.NewReader(strings.NewReader(text))
		reader.Comma = delim
		if delim == '|' {
			reader.LazyQuotes = true
		}
		header, err := reader.Read()
		if err != nil {
			return nil, errors.New("请提供带表头的分镜表")
		}
		columns := make([]storyboardColumn, len(header))
		hasDuration := false
		for i, cell := range header {
			columns[i] = storyboardHeader(cell)
			hasDuration = hasDuration || columns[i] == columnDuration
		}
		if !hasDuration {
			return nil, errors.New("直通保真导入需要时长列，例如 镜号、时长、动作、台词")
		}
		for {
			cells, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("分镜表列数或引号不正确：%w", err)
			}
			if delim == '|' && isMarkdownRule(trimStoryboardCells(cells)) {
				continue
			}
			row, _ := reader.FieldPos(0)
			var shot ScriptShot
			var narration string
			for i, cell := range cells {
				if delim == '|' {
					cell = strings.TrimSpace(cell)
				}
				switch columns[i] {
				case columnNumber:
					shot.SourceNumber = cell
				case columnSegment:
					shot.SourceSegment = cell
				case columnScene:
					shot.Scene = cell
				case columnCharacters:
					shot.Characters = splitNames(cell)
				case columnProps:
					shot.Props = splitNames(cell)
				case columnSpeaker:
					shot.Speaker = cell
				case columnDialogue:
					shot.Dialogue = cell
				case columnNarration:
					narration = cell
				case columnAction:
					shot.Action = cell
				case columnImage:
					shot.ImagePrompt = cell
				case columnVideo:
					shot.VideoPrompt = cell
				case columnCamera:
					shot.Camera = cell
				case columnShotSize:
					shot.ShotSize = cell
				case columnTransition:
					shot.Transition = cell
				case columnDuration:
					match := durationNumber.FindStringSubmatch(strings.TrimSpace(cell))
					if match == nil {
						return nil, fmt.Errorf("分镜表第 %d 行需填写明确时长，例如 4.5s", row)
					}
					shot.DurationSeconds, err = strconv.ParseFloat(match[1], 64)
					if err != nil {
						return nil, fmt.Errorf("分镜表第 %d 行时长无效", row)
					}
				}
			}
			if narration != "" {
				if shot.Dialogue == "" {
					shot.Speaker, shot.Dialogue = "旁白", narration
				} else {
					shot.Dialogue += "\n旁白：" + narration
				}
			}
			shots = append(shots, shot)
		}
	}
	if len(shots) == 0 || len(shots) > MaxScriptShots {
		return nil, fmt.Errorf("每集需要 1–%d 个镜头", MaxScriptShots)
	}
	for i, shot := range shots {
		if utf8.RuneCountInString(shot.Scene) > 240 || utf8.RuneCountInString(shot.SourceSegment) > 240 || utf8.RuneCountInString(shot.Speaker) > 120 || utf8.RuneCountInString(shot.ShotSize) > 40 || utf8.RuneCountInString(shot.Camera) > 80 {
			return nil, fmt.Errorf("第 %d 镜字段过长：场景和段名最多 240 字、说话人 120 字、景别 40 字、运镜 80 字", i+1)
		}
		ms := shot.DurationSeconds * 1000
		if ms < 1 || shot.DurationSeconds > MaxStoryboardShotSeconds || math.Abs(ms-math.Round(ms)) > 0.000001 {
			return nil, fmt.Errorf("第 %d 镜时长须为正数，精确到毫秒，最多 %d 秒", i+1, MaxStoryboardShotSeconds)
		}
		if strings.TrimSpace(shot.Action+shot.ImagePrompt+shot.VideoPrompt+shot.Dialogue) == "" {
			return nil, fmt.Errorf("第 %d 镜缺少画面、动作、视频提示词或台词", i+1)
		}
	}
	return shots, nil
}

func trimStoryboardCells(cells []string) []string {
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func PassthroughTiming(shots []ScriptShot) ([]int64, []Segment) {
	durations := make([]int64, len(shots))
	var segments []Segment
	for i, shot := range shots {
		durations[i] = int64(math.Round(shot.DurationSeconds * 1000))
		if i == 0 || shot.SourceSegment == "" || shots[i-1].SourceSegment != shot.SourceSegment {
			segments = append(segments, Segment{Start: i, Title: shot.SourceSegment})
		}
		segments[len(segments)-1].End = i + 1
	}
	return durations, segments
}
