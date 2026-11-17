package viralvideo

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const RuleVersion = "commerce-video-1.0.0"

type Brief struct {
	Name           string   `json:"name"`
	Category       string   `json:"category"`
	Features       []string `json:"features"`
	SellingPoints  []string `json:"sellingPoints"`
	Audience       string   `json:"audience"`
	Scenarios      []string `json:"scenarios"`
	UncertainFacts []string `json:"uncertainFacts"`
}

type VoiceBinding struct {
	Speaker string `json:"speaker"`
	AssetID string `json:"assetId"`
}

type Options struct {
	Platform      string         `json:"platform"`
	Language      string         `json:"language"`
	Scene         string         `json:"scene"`
	ContentType   string         `json:"contentType"`
	ShootingStyle string         `json:"shootingStyle"`
	VideoStyle    string         `json:"videoStyle"`
	Instruction   string         `json:"instruction"`
	Seconds       int            `json:"seconds"`
	Count         int            `json:"count"`
	SkillIDs      []string       `json:"skillIds"`
	VoiceBindings []VoiceBinding `json:"voiceBindings"`
}

type Director struct {
	ProductTone       string `json:"productTone"`
	Rhythm            string `json:"rhythm"`
	FirstFrame        string `json:"firstFrame"`
	FirstThreeSeconds string `json:"firstThreeSeconds"`
	ProductConnection string `json:"productConnection"`
	Payoff            string `json:"payoff"`
	Editing           string `json:"editing"`
	PhysicalLogic     string `json:"physicalLogic"`
	TextDesign        string `json:"textDesign"`
}

type Shot struct {
	ID           string   `json:"id"`
	Seconds      int      `json:"seconds"`
	Title        string   `json:"title"`
	Scene        string   `json:"scene"`
	ShotSize     string   `json:"shotSize"`
	Camera       string   `json:"camera"`
	Action       string   `json:"action"`
	Evidence     string   `json:"evidence"`
	Performance  string   `json:"performance"`
	Lighting     string   `json:"lighting"`
	Voiceover    string   `json:"voiceover"`
	Speaker      string   `json:"speaker"`
	Delivery     string   `json:"delivery"`
	Sound        string   `json:"sound"`
	Transition   string   `json:"transition"`
	Subtitle     string   `json:"subtitle"`
	ReferenceIDs []string `json:"referenceIds"`
}

type Script struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Source   string   `json:"source,omitempty"`
	Angle    string   `json:"angle"`
	Hook     string   `json:"hook"`
	Director Director `json:"director"`
	Shots    []Shot   `json:"shots"`
}

type SkillVersion struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	VersionID   string `json:"versionId"`
	ContentHash string `json:"contentHash"`
}

type State struct {
	Brief            Brief          `json:"brief"`
	Confirmed        bool           `json:"confirmed"`
	BriefSource      string         `json:"briefSource,omitempty"`
	Options          Options        `json:"options"`
	Scripts          []Script       `json:"scripts"`
	SelectedScriptID string         `json:"selectedScriptId"`
	RuleVersion      string         `json:"ruleVersion"`
	Skills           []SkillVersion `json:"skills"`
	AssetDigest      string         `json:"assetDigest"`
	RequestKey       string         `json:"requestKey,omitempty"`
	Stage            string         `json:"stage"`
	ReferenceContext string         `json:"referenceContext,omitempty"`
	CapabilityDigest string         `json:"capabilityDigest,omitempty"`
}

func DefaultState() State {
	return State{Options: Options{Platform: "douyin", Language: "中文", Seconds: 15, Count: 2, ContentType: "卖点演示", ShootingStyle: "实景产品摄影", VideoStyle: "自然真实"}, Scripts: []Script{}, Skills: []SkillVersion{}, RuleVersion: RuleVersion, Stage: "materials"}
}

func bounded(text string, max int) bool {
	return utf8.RuneCountInString(text) <= max && !strings.ContainsRune(text, '\x00')
}

func ValidateBrief(b Brief) error {
	if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.Category) == "" || !bounded(b.Name, 120) || !bounded(b.Category, 100) || !bounded(b.Audience, 400) {
		return fmt.Errorf("请填写商品名称、具体品类，并保持商品信息简洁")
	}
	for _, items := range [][]string{b.Features, b.SellingPoints, b.Scenarios, b.UncertainFacts} {
		if len(items) > 20 {
			return fmt.Errorf("商品信息每组最多 20 项")
		}
		for _, item := range items {
			if !bounded(item, 500) {
				return fmt.Errorf("单项商品信息最多 500 字")
			}
		}
	}
	return nil
}

func ValidateOptions(o Options) error {
	if o.Seconds < 4 || o.Seconds > 120 || o.Count < 1 || o.Count > 3 {
		return fmt.Errorf("视频时长须为 4–120 秒，候选剧本须为 1–3 条")
	}
	for _, value := range []string{o.Platform, o.Language, o.Scene, o.ContentType, o.ShootingStyle, o.VideoStyle} {
		if !bounded(value, 200) {
			return fmt.Errorf("创作选项最多 200 字")
		}
	}
	if !bounded(o.Instruction, 4000) || len(o.SkillIDs) > 8 || len(o.VoiceBindings) > 3 {
		return fmt.Errorf("补充要求、技能或音色绑定超出限制")
	}
	seen := map[string]bool{}
	for _, b := range o.VoiceBindings {
		if strings.TrimSpace(b.Speaker) == "" || !bounded(b.Speaker, 40) || b.AssetID == "" || seen[b.Speaker] {
			return fmt.Errorf("每个说话人须绑定一份有效音色，名称不可重复")
		}
		seen[b.Speaker] = true
	}
	return nil
}

func ValidateScript(s Script, seconds int, imageIDs map[string]bool) error {
	if strings.TrimSpace(s.Title) == "" || strings.TrimSpace(s.Hook) == "" || len(s.Shots) == 0 || len(s.Shots) > 40 {
		return fmt.Errorf("剧本须包含标题、开场钩子和 1–40 个分镜")
	}
	for _, v := range []string{s.ID, s.Title, s.Hook, s.Angle} {
		if !bounded(v, 600) {
			return fmt.Errorf("剧本摘要过长")
		}
	}
	for _, v := range []string{s.Director.ProductTone, s.Director.Rhythm, s.Director.FirstFrame, s.Director.FirstThreeSeconds, s.Director.ProductConnection, s.Director.Payoff, s.Director.Editing, s.Director.PhysicalLogic, s.Director.TextDesign} {
		if !bounded(v, 600) {
			return fmt.Errorf("导演设计单项最多 600 字")
		}
	}
	total := 0
	seen := map[string]bool{}
	for i, shot := range s.Shots {
		if shot.ID == "" || len(shot.ID) > 64 || seen[shot.ID] {
			return fmt.Errorf("分镜 %d 的标识为空或重复", i+1)
		}
		seen[shot.ID] = true
		if shot.Seconds < 1 || shot.Seconds > 60 || strings.TrimSpace(shot.Action) == "" {
			return fmt.Errorf("分镜 %d 须填写画面动作与 1–60 秒时长", i+1)
		}
		for _, v := range []string{shot.Title, shot.Scene, shot.ShotSize, shot.Camera, shot.Action, shot.Evidence, shot.Performance, shot.Lighting, shot.Voiceover, shot.Speaker, shot.Delivery, shot.Sound, shot.Transition, shot.Subtitle} {
			if !bounded(v, 1000) {
				return fmt.Errorf("分镜 %d 的单项描述最多 1000 字", i+1)
			}
		}
		if len(shot.ReferenceIDs) > 18 {
			return fmt.Errorf("分镜 %d 引用图片过多", i+1)
		}
		for _, id := range shot.ReferenceIDs {
			if !imageIDs[id] {
				return fmt.Errorf("分镜 %d 引用了不存在的图片", i+1)
			}
		}
		total += shot.Seconds
	}
	if total != seconds {
		return fmt.Errorf("分镜合计 %d 秒，与设定的 %d 秒不一致；请调整分镜时长", total, seconds)
	}
	return nil
}

func Selected(s State) (Script, error) {
	for _, script := range s.Scripts {
		if script.ID == s.SelectedScriptID {
			return script, nil
		}
	}
	return Script{}, fmt.Errorf("请先选择并保存一条剧本")
}
