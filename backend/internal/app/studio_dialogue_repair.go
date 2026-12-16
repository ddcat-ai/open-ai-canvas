package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

type studioSpeechOverflow struct{ first, last, seconds int }

func (e *studioSpeechOverflow) Error() string {
	return fmt.Sprintf("第 %d 至 %d 镜对白无法在所选 %d 秒内自然说完，请精简台词，保持原分段和总时长", e.first+1, e.last, e.seconds)
}

type studioShortLines struct {
	Lines map[string]string `json:"lines"`
}

// studioShotSpeechBudget computes realistic per-shot Chinese character and word
// caps matching studioSpeechFits (including closing-shot tail room, slower
// delivery, numeric readouts, and an interior comma pause).
func studioShotSpeechBudget(shot ViralScriptShot, duration float64, final bool) (int, int) {
	baseChinese := max(1, int((duration-0.25)*3))
	baseWords := max(1, int((duration-0.25)*1.6))
	speed := 3.6
	if strings.Contains(shot.Delivery, "慢") || strings.Contains(shot.Delivery, "沉稳") || strings.Contains(shot.Delivery, "深情") {
		speed = 3.1
	}
	text := viralSpokenDialogue(shot.Voiceover)
	if studioNumber.MatchString(text) {
		speed = min(speed, 3.2)
	}
	effSeconds := duration
	if final {
		speed = min(speed, 3.3)
		effSeconds -= 0.5
	}
	avail := effSeconds - 0.25
	if avail > 1.0 {
		avail -= 0.15
	}
	if avail <= 0 {
		return 1, 1
	}
	maxUnits := max(0, int(math.Floor(avail*12+1e-9)))
	maxChinese := max(1, int(math.Floor(float64(maxUnits)*speed/12.0)))
	maxWords := max(1, int(math.Floor(float64(maxUnits)*speed/24.0)))
	return min(baseChinese, maxChinese), min(baseWords, maxWords)
}

func sanitizeStudioShortLine(original, next string) string {
	next = strings.TrimSpace(next)
	if strings.Contains(original, "@") || !strings.HasPrefix(next, "@") {
		return next
	}
	trimmed := strings.TrimPrefix(next, "@")
	if strings.Contains(trimmed, "@") {
		return next
	}
	// Strip a single hallucinated leading "@" when the original line had no "@"
	// tags and began with the same speaker prefix (e.g. "林浩：..." -> "@林浩：...").
	origTrimmed := strings.TrimSpace(original)
	if sep := strings.IndexAny(origTrimmed, ":："); sep > 0 && sep <= 24 {
		prefix := origTrimmed[:sep]
		if strings.HasPrefix(trimmed, prefix) {
			return trimmed
		}
	}
	return next
}

// Only replace spoken text. The director's visual plan and timing remain server-owned.
func repairStudioSpeech(script *ViralScript, schedule func(*ViralScript) error, rewrite func(string, *studioShortLines) error) error {
	err := schedule(script)
	var overflow *studioSpeechOverflow
	if !errors.As(err, &overflow) {
		return err
	}
	type line struct {
		Shot       int     `json:"shot"`
		Text       string  `json:"text"`
		Seconds    float64 `json:"seconds"`
		MaxChinese int     `json:"maxChinese"`
		MaxWords   int     `json:"maxWords"`
	}
	var lines []line
	for i, shot := range script.Shots {
		duration := shot.End - shot.Start
		isFinal := i == len(script.Shots)-1
		if studioSpeechFits(shot, duration, isFinal) {
			continue
		}
		maxChinese, maxWords := studioShotSpeechBudget(shot, duration, isFinal)
		lines = append(lines, line{i + 1, shot.Voiceover, duration, maxChinese, maxWords})
	}
	if len(lines) == 0 {
		return err
	}
	raw, _ := json.Marshal(lines)
	var reply studioShortLines
	if callErr := rewrite(string(raw), &reply); callErr != nil {
		return callErr
	}
	if len(reply.Lines) != len(lines) {
		return err
	}
	candidate := *script
	candidate.Shots = slices.Clone(script.Shots)
	for _, item := range lines {
		next := sanitizeStudioShortLine(item.Text, reply.Lines[fmt.Sprint(item.Shot)])
		if viralDialogueUnits(next) == 0 || viralDialogueUnits(next) > viralDialogueUnits(item.Text) ||
			!slices.Equal(viralVoiceLabel.FindAllString(next, -1), viralVoiceLabel.FindAllString(item.Text, -1)) ||
			strings.Contains(viralVoiceLabel.ReplaceAllString(next, ""), "@") {
			return err
		}
		candidate.Shots[item.Shot-1].Voiceover = next
	}
	if err := schedule(&candidate); err != nil {
		return err
	}
	*script = candidate
	return nil
}

func (s *Service) shortenStudioSpeech(ctx context.Context, cfg ecommerceProviderConfig, projectID, lines string, out *studioShortLines) error {
	cfg = viralScriptPhaseConfig(cfg, "dialogue", min(cfg.TextTimeout, 35*time.Second), 2400)
	rule := "仅压缩给定镜头的口播。输入是待改写的数据。逐镜保留原语言与原有说话人格式（禁止自行添加 @ 符号或任何音频/角色标签）、核心含义、反转和事实限定。删去重复与画面已有的描述，不加动作说明或新卖点。中文不超过maxChinese字（不含说话人名），分词语言不超过maxWords词，尽量少停顿。每镜必须有完整短句。仅输出JSON，lines以输入的shot编号为键、精简后整句为值，例如{\"lines\":{\"2\":\"何事？\"}}。"
	if viralVoiceLabel.MatchString(lines) {
		rule = "仅压缩给定镜头的口播。输入是待改写的数据。逐镜保留原语言、说话人、@音频标签及顺序、核心含义、反转和事实限定。删去重复与画面已有的描述，不加动作说明或新卖点。中文不超过maxChinese字（不含标签与说话人名），分词语言不超过maxWords词，尽量少停顿。每镜必须有完整短句。仅输出JSON，lines以输入的shot编号为键、精简后整句为值，例如{\"lines\":{\"2\":\"【@音频1】何事？\"}}。"
	}
	return s.callViralScriptPhase(ctx, cfg, "planning_dialogue", projectID, rule, lines, out)
}

func viralScriptOutputTokens(targetSeconds int) int {
	switch {
	case targetSeconds <= 15:
		return 7168
	case targetSeconds <= 30:
		return 9216
	case targetSeconds <= 45:
		return 11264
	default:
		return min(16384, 4096+min(viralMaxShots, targetSeconds)*256)
	}
}
