package app

import "strings"

const studioRenderPrefix = "【创作方向】"

type studioStyleBinding struct {
	Visual, Character, Scene, Voice, Sound, Hook string
}

func (s *Service) studioStyle(p VideoReplicationParameters) studioStyleBinding {
	if !viralStudioFlow(p) || p.Viral.StudioChoices == (viralStudioChoices{}) {
		return studioStyleBinding{}
	}
	catalog, err := s.StudioCatalog()
	if err != nil {
		return studioStyleBinding{}
	}
	return catalog.binding(p)
}

// The gallery supplies each event. Category cues describe how to film it.
var studioGenreCues = map[string][2]string{
	"剧情广告":   {"用动作和反应反打交代因果", "按冲突轻重留停顿"},
	"抖音爆款":   {"用近景变化推进并回扣开头", "关键变化落节拍"},
	"跨境电商":   {"按目标市场实景展示操作", "按目标地区自然断句"},
	"达人口播":   {"视线对镜，手部实操接特写", "如当面分享，短句停连"},
	"开箱体验":   {"按实际顺序跟拍取出与试用", "保留开合触碰原声"},
	"品牌TVC":  {"以轮廓光和标志构图收束", "主题音型随亮相回归"},
	"AI炫酷视觉": {"特效跟随实物轨迹，回到实拍", "转场音效跟随运动"},
	"质感大片":   {"掠射光慢移呈现表面细节", "低动态环境底声"},
	"穿搭试用":   {"全身步态接面料细节", "步点和衣料摩擦同步"},
	"生活种草":   {"跟随日常动线捕捉使用前后", "生活环境声自然衔接"},
	"社媒创意":   {"用构图呼应串联视觉变化", "按动作切点换节奏"},
	"口播种草":   {"实操特写对应具体体验", "如朋友交谈，重读体验词"},
	"效果实证":   {"同条件同机位记录操作和结果", "保留操作原声，语气克制"},
}
var studioArtSound = map[string]string{"自然生活": "轻声自然，保留空间底声", "东方美学": "留白停顿，疏落器乐", "高级质感": "克制收声，突出材质拟音", "年轻潮流": "明快咬字，切分节拍", "科技未来": "精准断句，简洁电子音色", "科普带货": "分步讲清，扫描提示音轻短"}

// Convert planning-only skills to a visible result without requesting a report in frame.
var studioSkillRender = map[string]string{
	"localize": "按目标地区生活场景调整细节", "batch": "只拍入选变体，保持同一卖点", "trends": "只借鉴已选热点的表现手法", "growth": "聚焦一个购买顾虑和对应证据", "hook-lab": "沿用入选开场及其后续兑现", "schedule-plan": "对应已选发布时段的使用场景",
	"edit-plan": "按修订点衔接前后动作", "remix-plan": "保留参考节奏，换成实物演示", "storyboard": "按分镜顺序接续动作", "product-card": "突出实物轮廓与比例", "layout-pack": "沿用主次关系与留白", "shot-list": "补足关键操作细节", "sales-script": "用实操回应购买疑问", "local-voice": "保留规格，用当地自然表达", "listing": "用商品近景对应已知规格", "ugc-brief": "以创作者视角还原真实体验", "ab": "只表现入选变量，其他条件一致", "retarget": "围绕已选顾虑补充证据", "campaign": "聚焦本阶段的核心信息", "comment": "仅回应有依据的使用疑问", "competitors": "仅按已核实的同条件差别呈现",
}

func studioPick(entries []StudioEntry, id string) StudioEntry {
	for _, e := range entries {
		if id != "" && e.ID == id && !e.Disabled {
			return e
		}
	}
	return StudioEntry{}
}

func (cat *StudioCatalog) binding(p VideoReplicationParameters) studioStyleBinding {
	c := p.Viral.StudioChoices
	var b studioStyleBinding
	var looks, sounds, voices []string
	var crossing, wuxia bool
	for i, id := range []string{c.Template, c.Creative} {
		if i == 1 && id == c.Template {
			continue
		}
		e := studioPick(cat.Creatives, id)
		if e.ID == "" {
			continue
		}
		action := strings.TrimSuffix(strings.TrimPrefix(e.Guidance, "用「"+e.Label+"」组织广告内容。"), "从用户提供的卖点与素材中取证，保持商品外观、规格和演示结果一致。")
		cue := studioGenreCues[e.Category]
		switch id {
		case "time-crossing":
			crossing = true
			action = "两时代用同一只手、同方向同位置匹配接切，商品形色结构不变。"
			cue = [2]string{"两侧陈设明确区分", "同一动作声桥接两时代"}
		case "retro-wuxia":
			wuxia = true
			action = "商品实操推动江湖冲突。"
			cue = [2]string{"香港复古棚拍，朱红青绿、硬光勾边、胶片颗粒，定格亮相与急推反打", "原创锣鼓随亮相落拍，衣袂拟音同步"}
		case "ancient-absurd-commerce":
			action = "古街小贩叫卖，路人反应传开，权贵荒唐交换，小贩回到真实卖点。"
			cue = [2]string{"古装市井群像，反应递进", "一本正经，骤停留笑点"}
		}
		b.Visual += e.Label + "：" + action + cue[0] + "。"
		looks = append(looks, e.Label+"·"+cue[0])
		sounds = append(sounds, cue[1])
		voices = append(voices, e.Label)
	}
	if e := studioPick(cat.Styles, c.Style); e.ID != "" {
		look := e.Label + "：" + e.Guidance
		b.Visual += look
		looks = append(looks, look)
		sounds = append(sounds, studioArtSound[e.Category])
		voices = append(voices, e.Label)
	}
	if e := studioPick(cat.Skills, c.Skill); e.ID != "" {
		if e.Mode == "video" {
			b.Visual += "技能" + e.Label + "：" + e.Seed
		} else {
			b.Visual += e.Label + "：" + studioSkillRender[e.ID] + "，不展示工作清单。"
		}
	}
	if e := studioPick(cat.Hooks, c.Hook); e.ID != "" {
		b.Hook = "仅开场前三秒·" + e.Label + "：" + e.Guidance
		if !p.GenerateAudio || p.Viral.DisplayOnly {
			b.Hook += "口播改用动作和反应表达。"
		}
		if !p.GenerateAudio {
			b.Hook += "音效改用可见节拍，全程静音。"
		}
	}
	if b.Visual != "" {
		b.Visual += "仅执行本段事件，按真实商品和指定时长、出场点调整示例。"
		if !p.GenerateAudio {
			b.Visual += "全程静音，声音要求改为动作。"
		} else if p.Viral.DisplayOnly {
			b.Visual += "无口播对白。"
		}
	}
	if len(looks) == 0 {
		return b
	}
	theme := strings.Join(looks, "；")
	b.Character = "服化道适配" + theme + "。保留角色身份与面貌。"
	b.Scene = "空间陈设与布光适配" + theme + "。"
	b.Voice = "按" + strings.Join(voices, "、") + "的节奏表演，遵守指定语言，只录清晰干声。"
	if wuxia {
		b.Character += "邵氏武侠片按身份设计束发、交领衣袍、腰带布靴。"
		b.Scene += "邵氏武侠片摄影棚，木构格窗分层。"
		b.Voice = "复古香港武侠片配音，重音有力，短停收腔。" + b.Voice
	}
	if crossing {
		scope := "按当前所属时代独立设计，禁止混搭，古装与古建只用于古代。"
		b.Character += scope
		b.Scene += scope
		b.Visual += scope
		b.Voice += "分时代处理语气，同一人保持声线。"
	}
	if p.GenerateAudio {
		b.Sound = strings.Join(sounds, "，") + "，对白优先。"
	}
	if !p.GenerateAudio || p.Viral.DisplayOnly {
		b.Voice = ""
	}
	return b
}

func (b studioStyleBinding) applyScript(script *ViralScript) {
	if b.Visual != "" {
		script.SceneLighting = append([]string{studioRenderPrefix + b.Visual + b.Sound}, script.SceneLighting...)
	}
	if b.Hook != "" && len(script.Shots) > 0 {
		script.Shots[0].Camera = b.Hook + " " + script.Shots[0].Camera
	}
}
func (b studioStyleBinding) direction() string {
	if b.Visual == " && b.Hook == " {
		return ""
	}
	return "\n【开场与全片视听要求】" + b.Hook + b.Visual + b.Character + b.Scene + b.Voice + b.Sound + "按具体人物和场地分别落实到描述、图像提示和表演指导。声线样本只含干声。"
}
func (b studioStyleBinding) bind(assets []viralStudioStoryAsset) {
	if b.Visual == " && b.Hook == " {
		return
	}
	for i := range assets {
		a := &assets[i]
		look := b.Character
		if a.Kind == "scene" {
			look = b.Scene
		}
		if !a.VoiceOnly {
			a.Description = videoReplicationClipRunes(a.Description, max(1, 499-len([]rune(look)))) + "。" + look
			a.Prompt = look + videoReplicationClipRunes(a.Prompt, 2000-len([]rune(look)))
		}
		if a.Kind == "character" && a.VoiceText != "" && b.Voice != "" {
			a.VoicePrompt = b.Voice + videoReplicationClipRunes(a.VoicePrompt, 400-len([]rune(b.Voice)))
		}
	}
}
