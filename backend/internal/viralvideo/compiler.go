package viralvideo

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type Reference struct {
	AssetID    string  `json:"assetId"`
	ResourceID string  `json:"resourceId"`
	Kind       string  `json:"kind"`
	Role       string  `json:"role"`
	Name       string  `json:"name"`
	Seconds    float64 `json:"seconds,omitempty"`
}

type Limits struct {
	Seconds         []int
	MaxImages       int
	MaxAudios       int
	MaxAudioSeconds int
	PromptMaxChars  int
	FirstFrame      bool
	Audio           bool
}

type Segment struct {
	ID        string   `json:"id"`
	Start     int      `json:"start"`
	Seconds   int      `json:"seconds"`
	ShotIDs   []string `json:"shotIds"`
	Prompt    string   `json:"-"`
	Voiceover string   `json:"-"`
	Subtitle  string   `json:"-"`
}

// Split finds an exact duration using the fewest model tasks, then prefers shot
// boundaries. Spoken lines cannot be split across paid tasks and read twice.
func Split(script Script, allowed []int) ([]int, error) {
	total := 0
	boundaries := map[int]bool{0: true}
	for _, shot := range script.Shots {
		total += shot.Seconds
		boundaries[total] = true
	}
	if total < 4 || total > 120 {
		return nil, fmt.Errorf("剧本总时长须为 4–120 秒")
	}
	legal := []int{}
	for _, value := range allowed {
		if value >= 4 && value <= 120 {
			legal = append(legal, value)
		}
	}
	if len(legal) == 0 {
		return nil, fmt.Errorf("所选模型没有可用的单次时长配置")
	}
	sort.Sort(sort.Reverse(sort.IntSlice(legal)))
	cutOK := func(at int) bool {
		cursor := 0
		for _, shot := range script.Shots {
			if at > cursor && at < cursor+shot.Seconds && strings.TrimSpace(shot.Voiceover) != "" {
				return false
			}
			cursor += shot.Seconds
		}
		return true
	}
	cost, previous := make([]int, total+1), make([]int, total+1)
	for i := 1; i <= total; i++ {
		cost[i] = 1 << 25
	}
	for end := 1; end <= total; end++ {
		if !cutOK(end) {
			continue
		}
		for _, duration := range legal {
			start := end - duration
			if start < 0 || cost[start] == 1<<25 {
				continue
			}
			candidate := cost[start] + 1000
			if !boundaries[end] {
				candidate++
			}
			if candidate < cost[end] {
				cost[end], previous[end] = candidate, duration
			}
		}
	}
	if previous[total] == 0 {
		return nil, fmt.Errorf("所选模型的时长档位无法完整承接 %d 秒剧本及口播；请调整目标时长、口播分镜边界或更换模型", total)
	}
	parts := []int{}
	for end := total; end > 0; {
		parts = append(parts, previous[end])
		end -= previous[end]
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return parts, nil
}

func Compile(state State, refs []Reference, limits Limits) ([]Segment, error) {
	script, err := Selected(state)
	if err != nil {
		return nil, err
	}
	imageIDs, imageNumber, audioNumber := map[string]bool{}, map[string]int{}, map[string]int{}
	images, audios, audioSeconds := 0, 0, float64(0)
	for _, ref := range refs {
		if ref.Kind == "image" {
			images++
			imageIDs[ref.AssetID] = true
			imageNumber[ref.AssetID] = images
		}
		if ref.Kind == "audio" {
			audios++
			audioNumber[ref.AssetID] = audios
			audioSeconds += ref.Seconds
		}
	}
	if images == 0 || images > limits.MaxImages {
		return nil, fmt.Errorf("所选模型最多接收 %d 张图片，当前有 %d 张；请减少图片或更换模型", limits.MaxImages, images)
	}
	if audios > 0 && (!limits.Audio || audios > limits.MaxAudios || limits.MaxAudioSeconds <= 0 || audioSeconds > float64(limits.MaxAudioSeconds)) {
		return nil, fmt.Errorf("参考音色超出所选模型的数量或总时长限制，或模型未开启音频")
	}
	if err := ValidateOptions(state.Options); err != nil {
		return nil, err
	}
	if err := ValidateScript(script, state.Options.Seconds, imageIDs); err != nil {
		return nil, err
	}
	bindings := map[string]int{}
	usedVoices := map[string]bool{}
	for _, binding := range state.Options.VoiceBindings {
		index := audioNumber[binding.AssetID]
		if index == 0 {
			return nil, fmt.Errorf("说话人 %s 绑定的音色已不存在", binding.Speaker)
		}
		bindings[binding.Speaker], usedVoices[binding.AssetID] = index, true
	}
	if len(usedVoices) != audios {
		return nil, fmt.Errorf("请为每份参考音色绑定说话人")
	}
	if audios > 0 {
		for _, shot := range script.Shots {
			if shot.Voiceover != "" && bindings[shot.Speaker] == 0 {
				return nil, fmt.Errorf("说话人 %s 尚未绑定参考音色", shot.Speaker)
			}
		}
	}
	parts, err := Split(script, limits.Seconds)
	if err != nil {
		return nil, err
	}
	result, start := []Segment{}, 0
	for index, seconds := range parts {
		segment := Segment{ID: fmt.Sprintf("segment_%d", index+1), Start: start, Seconds: seconds, ShotIDs: []string{}}
		var b strings.Builder
		fmt.Fprintf(&b, "创作原创商品短视频《%s》，本段 %d 秒，全片第 %d/%d 段。语言：%s。商品：%s（%s）。\n", script.Title, seconds, index+1, len(parts), state.Options.Language, state.Brief.Name, state.Brief.Category)
		fmt.Fprintf(&b, "真实商品特征：%s。已确认卖点：%s。\n", strings.Join(state.Brief.Features, "；"), strings.Join(state.Brief.SellingPoints, "；"))
		if limits.FirstFrame && index > 0 {
			b.WriteString("@图片1 是上一段的末帧；从此状态继续，保持其中商品形态、人物、机位方向与光线。\n")
		} else {
			for _, ref := range refs {
				if ref.Kind == "image" {
					fmt.Fprintf(&b, "@图片%d：%s（%s），只引用其对应身份或场景，不复制无关背景和图片上的文字。\n", imageNumber[ref.AssetID], ref.Name, ref.Role)
				}
			}
		}
		if !limits.FirstFrame && index > 0 {
			fmt.Fprintf(&b, "@图片%d 是上一段末帧，用它衔接动作与场景；商品身份仍按前述商品图。\n", images+1)
		}
		fmt.Fprintf(&b, "导演设计：调性=%s；节奏=%s；商品关联=%s；剪辑=%s；物理逻辑=%s。\n", script.Director.ProductTone, script.Director.Rhythm, script.Director.ProductConnection, script.Director.Editing, script.Director.PhysicalLogic)
		if index == 0 {
			fmt.Fprintf(&b, "开场钩子：%s。第一帧：%s。前三秒事件：%s。\n", script.Hook, script.Director.FirstFrame, script.Director.FirstThreeSeconds)
		} else {
			b.WriteString("承接前段人物动作、商品状态与声音情绪；不要重复开场钩子或重新介绍商品。\n")
		}
		cursor := 0
		for _, shot := range script.Shots {
			end := cursor + shot.Seconds
			if end > start && cursor < start+seconds {
				segment.ShotIDs = append(segment.ShotIDs, shot.ID)
				fmt.Fprintf(&b, "%d–%d秒｜%s｜场景：%s；景别：%s；运镜：%s；画面动作：%s；商品证据：%s；表演：%s；光线：%s；转场：%s。\n", max(cursor, start)-start, min(end, start+seconds)-start, shot.Title, shot.Scene, shot.ShotSize, shot.Camera, shot.Action, shot.Evidence, shot.Performance, shot.Lighting, shot.Transition)
				if !limits.FirstFrame || index == 0 {
					for _, id := range shot.ReferenceIDs {
						fmt.Fprintf(&b, "本镜使用 @图片%d。", imageNumber[id])
					}
				}
				if limits.Audio {
					if shot.Voiceover != "" {
						fmt.Fprintf(&b, "说话人 %s，口播原文：%q；语气：%s。", shot.Speaker, shot.Voiceover, shot.Delivery)
						if voice := bindings[shot.Speaker]; voice > 0 {
							fmt.Fprintf(&b, "仅使用 @音频%d 的音色，禁止与其他角色混用。", voice)
						}
						segment.Voiceover += shot.Voiceover + "\n"
					}
					fmt.Fprintf(&b, "声音：%s。旁白不要求画面人物对口型。\n", shot.Sound)
				}
				if shot.Subtitle != "" {
					segment.Subtitle += shot.Subtitle + "\n"
				}
			}
			cursor = end
		}
		if !limits.Audio {
			b.WriteString("本段静音，不生成口播、音乐或音效。\n")
		}
		if index+1 < len(parts) {
			b.WriteString("中间段保持动作和声音可衔接，不黑场、不淡出、不提前收尾。\n")
		} else {
			fmt.Fprintf(&b, "末段完成兑现：%s，商品清晰完整，情绪自然收束。\n", script.Director.Payoff)
		}
		fmt.Fprintf(&b, "文字设计只预留后期空间：%s。视频模型不要绘制字幕、花字、价格牌或新标识。禁止新增商品结构、虚构参数或认证，禁止变形、多余手指、穿模和瞬移。", script.Director.TextDesign)
		segment.Prompt = b.String()
		if limits.PromptMaxChars > 0 && utf8.RuneCountInString(segment.Prompt) > limits.PromptMaxChars {
			return nil, fmt.Errorf("第 %d 段超过模型 %d 字提示词上限；请精简分镜或选择支持更长输入的模型", index+1, limits.PromptMaxChars)
		}
		result = append(result, segment)
		start += seconds
	}
	return result, nil
}
