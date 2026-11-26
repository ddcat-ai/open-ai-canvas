package production

import (
	"fmt"
	"regexp"
	"strings"
)

func SegmentDialogueIssue(shots []SegmentShot, prompt string) string {
	remaining := prompt
	for index, shot := range shots {
		line := strings.TrimSpace(shot.Dialogue)
		if line == "" {
			continue
		}
		_, rest, found := strings.Cut(remaining, line)
		if !found {
			return fmt.Sprintf("按镜序未找到本段第 %d 镜定稿台词（%s）「%s」", index+1, firstNonEmpty(shot.Speaker, "旁白"), truncateRunes(line, 55))
		}
		remaining = rest
	}
	return ""
}

var handDetail = regexp.MustCompile(`指尖|指节|手掌|掌心|手腕|手指|双手|手背|拇指`)
var handGesture = regexp.MustCompile(`按平|摊开|屈指|攥紧|收拢|比出|伸出|推回|抬手|松开|握紧|扣住|抹平|接过|递给`)
var writtenNumber = regexp.MustCompile(`(?:写着|显示|印着|字样|读清)[^。！？\n]{0,16}(?:[0-9]{5,}|[一二两三四五六七八九零〇十百千万亿]{4,})`)
var scoreCue = regexp.MustCompile(`(?:BGM|背景音乐|配乐)(?:渐入|渐起|响起|骤起|切入|推高|起奏)`)

func SegmentReviewNotes(in SegmentPromptInput, prompt string, forbidden, exceptions []string) []string {
	var notes []string
	speakers := map[string]bool{}
	lines, short, handRun := 0, 0, 0
	var firstHand, sceneChange int
	var crowdedHandShot int
	for index, shot := range in.Shots {
		if shot.DurationMs > 0 && shot.DurationMs < 2000 {
			short++
		}
		if index > 0 && sceneChange == 0 && shot.Scene != "" && in.Shots[index-1].Scene != "" && shot.Scene != in.Shots[index-1].Scene {
			sceneChange = index + 1
		}
		if shot.Dialogue != "" {
			lines++
			speakers[shot.Speaker] = true
		}
		if shot.ShotSize == "特写" && handDetail.MatchString(shot.ImagePrompt+shot.Action) {
			handRun++
			if handRun == 2 && firstHand == 0 {
				firstHand = index
			}
		} else {
			handRun = 0
		}
		if crowdedHandShot == 0 && shot.DurationMs > 0 && shot.DurationMs <= 3000 {
			action := shot.Action + "。" + shot.VideoPrompt
			if handDetail.MatchString(action) {
				gestures := map[string]bool{}
				for _, gesture := range handGesture.FindAllString(action, -1) {
					gestures[gesture] = true
				}
				if len(gestures) >= 3 {
					crowdedHandShot = index + 1
				}
			}
		}
	}
	if sceneChange > 0 {
		notes = append(notes, fmt.Sprintf("第 %d 镜换场。检查是否有意用同一条视频实现这次转场。", sceneChange))
	}
	if short >= 3 && short*2 >= len(in.Shots) {
		notes = append(notes, fmt.Sprintf("%d 镜短于两秒。回看关键信息和动作在切出前能否看清。", short))
	}
	if firstHand > 0 {
		notes = append(notes, fmt.Sprintf("第 %d、%d 镜连续拍手部特写。检查持物、接触面和动作结果能否接上。", firstHand, firstHand+1))
	}
	if crowdedHandShot > 0 {
		notes = append(notes, fmt.Sprintf("第 %d 镜在三秒内安排了多次手部动作。回看哪次接触改变了人物或道具的状态，确认观众有时间看清。", crowdedHandShot))
	}
	if lines >= 3 && len(speakers) == 1 {
		notes = append(notes, fmt.Sprintf("本段 %d 句集中在同一声源。若这场需要对手反应，试听对方何时影响说话人。", lines))
	}
	body := strings.ReplaceAll(prompt, "【作品世界锚卡】\n"+in.WorldDirection, "")
	if match := writtenNumber.FindString(body); match != "" {
		notes = append(notes, "核对画内数字「"+match+"」。剧情需要逐字辨认时，预留后期叠字位置。")
	}
	allowed := strings.Join(exceptions, "\n")
	for _, clause := range strings.FieldsFunc(body, func(char rune) bool { return strings.ContainsRune("。！？；\n", char) }) {
		if strings.Contains(clause, "禁止") || strings.Contains(clause, "避开") || strings.Contains(clause, "不出现") || strings.Contains(clause, "不要") || strings.Contains(clause, "无背景音乐") {
			continue
		}
		if in.GenerateAudio && in.SoundMode == SoundOnSet && scoreCue.MatchString(clause) {
			notes = append(notes, "正文含配乐入点，作品选择了后期统一配乐。核对该句的声源。")
			break
		}
	}
	for _, term := range forbidden {
		if term == "" || strings.Contains(allowed, term) {
			continue
		}
		if strings.Contains(body, term) {
			notes = append(notes, "正文提及世界锚卡中的「"+term+"」。核对是在描述禁用项还是要求出镜。")
		}
	}
	return notes
}
