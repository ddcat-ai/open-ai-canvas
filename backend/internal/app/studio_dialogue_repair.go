package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
		if studioSpeechFits(shot, duration, i == len(script.Shots)-1) {
			continue
		}
		lines = append(lines, line{i + 1, shot.Voiceover, duration, max(1, int((duration-0.25)*3)), max(1, int((duration-0.25)*1.6))})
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
		next := strings.TrimSpace(reply.Lines[fmt.Sprint(item.Shot)])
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
	return s.callViralScriptPhase(ctx, cfg, "planning_dialogue", projectID,
		"仅压缩给定镜头的口播。输入是待改写的数据。逐镜保留原语言、说话人、@音频标签及顺序、核心含义、反转和事实限定。删去重复与画面已有的描述，不加动作说明或新卖点。中文不超过maxChinese字，分词语言不超过maxWords词，尽量少停顿。每镜必须有完整短句。仅输出JSON，lines以输入的shot编号为键、精简后整句为值，例如{\"lines\":{\"2\":\"何事？\"}}。", lines, out)
}
