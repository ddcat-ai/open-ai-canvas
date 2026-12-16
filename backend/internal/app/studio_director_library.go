package app

import (
	"fmt"
	"strings"
	"yingce/backend/internal/viraldirector"
)

// Public references are editorial provenance only. Never fetch or execute
// external files during a customer request.
const (
	dramaSource   = "https://github.com/ADC1920/AI-Short-Drama-Studio/blob/main/SKILL.md"
	storySource   = "https://github.com/SumOneHK/short-drama-scriptwriter/blob/main/SKILL.md"
	localSource   = "https://github.com/wangsalin/salin-skills/blob/main/salin-shortvideo-marketing/references/script-writing.md"
	adSource      = "https://github.com/Ethanxwang/tvc-director/blob/main/SKILL.md"
	ugcSource     = "https://github.com/Advibly/skills/blob/main/ugc-ads/SKILL.md"
	visualSource  = "https://github.com/forest-USTC/ecommerce-visual-planning-skill/blob/main/SKILL.md"
	hookSource    = "https://ads.tiktok.com/business/library/Creative_Codes_ENG.pdf"
	fashionSource = "https://github.com/kingqiu/outfit-stylist-skill/blob/main/outfit-stylist/SKILL.md"
)

type directorMethod struct{ source, opening, proof, finish, avoid string }

var directorMethods = map[string]directorMethod{
	"剧情广告":   {dramaSource, "人物已在做事却被具体障碍打断。先拍手上的窘境，反打对方误解", "同一物件前后两次出现，第二次近景交代刚才看漏的用法，让质疑者先看再跟着做", "让原本拒绝的人主动把商品留在手边，用首句的另一个意思落包袱", "删掉与购买动机无关的追逐、苦情身世和临时救星"},
	"抖音爆款":   {storySource, "先给反常动作或不寻常的选择，把原因藏在商品使用细节里", "顺着人物的视线推近，补全开场缺失的因果，再切回同一机位看变化", "观众能用刚看到的细节猜到最后一个动作，实际选择再偏半步", "不捏造销量、平台排名或围观口碑"},
	"跨境电商":   {ugcSource, "用目标市场常见场景和具体使用疑问入题", "保持原包装和单位，正面展示部件与手的相对位置，动作完成再讲对应的本地说法", "用当地自然短句提示核对规格或适配对象", "不臆造认证、汇率、包税、插头兼容或配送承诺"},
	"达人口播":   {localSource, "一边动手一边说出观众最担心的一件事，视线先落物再看镜头", "口播一句配一个能看清的证据，关键接触瞬间停口。替潜在买家追问一次", "用适合谁和需要核对什么收尾，手中保留结果", "不编亲测天数、用户证言和体验数据"},
	"开箱体验":   {ugcSource, "用第一眼最值得检查的细节引出拆封理由", "外箱、开启处、取出、首次使用按实物次序拍，手离开后留出看清轮廓的时间", "把首次使用结果放回原先的问题中", "无包装素材从商品本体拍起，不虚构随箱清单、配件或赠品"},
	"品牌TVC":  {adSource, "选一条可认出的轮廓或一个声音动机，让它在人的动作里出现", "用相同运动方向或形状匹配连接环境、材质和使用者；高光只扫过真实表面", "回到首镜构图，实物自然留在使用位置，声音动机落回原调", "不编品牌年代或把空镜当成产品价值"},
	"AI炫酷视觉": {adSource, "从商品真实轮廓取一条线，沿线进入想象空间", "用遮挡或同形匹配进行一次视觉变化，参照物恢复正常比例后，展示一个真实动作", "相同轮廓接回实拍，奇观的原因落在可见设计上", "效果限于环境或比喻，不改变实体结构、包装和运行机理"},
	"质感大片":   {visualSource, "掠射光露出一处边缘，焦点从环境移至主体", "固定色温和比例，局部纹理接手部触碰，再退到可辨全貌，给出尺寸参照", "同角度复现最有辨识度的细节，收在真实使用姿态", "反光不遮标识，不能从纹理猜材质等级"},
	"穿搭试用":   {fashionSource, "从一个具体场合的搭配难题切入，先见整体比例", "机位和焦距不变，走两步或抬臂，特写实际褶皱、闭合或垂坠，再看侧面轮廓", "回到全身，完成符合使用场合的选择", "不修身形作对比，不臆测尺码、成分或保暖等级"},
	"生活种草":   {localSource, "让观众看见日常动线被什么打断", "以使用者视角跟完取用、接触、归位，保留环境声和轻微反应，前后用同一空间参照", "人物顺手继续开头没完成的事，留下一处真实便利", "不用凭空出现的好评或刻意全家欢呼"},
	"社媒创意":   {hookSource, "邀请观众在两个可见选项间做一次判断", "固定构图只改变一个变量，提前埋下答案的局部线索，动作落点接节拍", "重复第一帧并补足被遮住的答案，留一个具体选择题", "不假造热门评论或诱导性奖励"},
	"口播种草":   {ugcSource, "先点明人群与使用场合，一句话只提一项疑虑", "说到疑问立刻切对应部位，边示范边解释，不用笼统感叹替代体验", "给一个有边界的选用建议，提醒查看相关细节", "不虚构购买经历或贬低未验证的竞品"},
	"效果实证":   {visualSource, "把待验证的问题和初始状态放在同一画面", "保留机位、条件、物件和操作次序，关键接触点不断切。若没有实测材料，改拍结构与普通使用", "定在可观察结果，标明只对这次观察负责", "不模拟极限测试、伪造读数、时间或前后效果"},
	"科普带货":   {visualSource, "以一个看得见的细节提出选择疑问", "圈出可见部位，放大连接或接触位置，按同款演示解释动作。用日常使用检验解释是否听得懂", "回到原问题，用顾客能复述的一句话指出选择依据", "不臆造内部结构、分子动画、检测结论或绝对功效"},
	"到店":     {localSource, "从客户进店前最想确认的一个问题开始", "入口、服务接触点、实际交付物按一条真实动线展开，在做决定的节点停一下", "给出可核实的预约或核销条件，没有资料就提示现场确认", "不编门店地址、人流、价格和核销限制"},
	"武侠":     {dramaSource, "锣鼓骤停，两个角色争的偏是生活小事。如买菜比试，掌柜两手提满，徒弟又递来一把葱", "急推到手和实物，严肃报招名，反打只做一次普通操作。如确认车有前篮，在停车时把轻便物放入篮中，空手接葱", "对手认真学招，却把下一样东西也递过来。掌柜收手问他是否还要把摊搬来，定格落锣", "禁止追杀、摔倒、飙车和超能力。商品不符时舍弃买菜、车篮等示例，保留一本正经解决小事的反差"},
}

func (m directorMethod) manual(label, task string) string {
	return fmt.Sprintf("【%s · 导演执行】\n%s\n\n开场｜%s。\n取证与动作｜%s。\n反应与收尾｜%s。\n退回重写｜%s。\n\n素材检查｜列出一项可证优势、同款实拍中的起点与结束态、缺失信息。用户视频优先，方向、次数、固定点、力度、顺序不能换。无演示只拍可见外观或普通使用，不把创意当事实。\n时长｜服从本次成片秒数，先留出结果和收尾，再排核心操作，余量才给铺垫。前三秒只提出一个观看理由。超时删副线，禁止加速念词。\n节拍换算｜下列为自动节奏参考，用户指定亮相点优先。15秒保留一次动作和一个结果。30秒开场3秒，接3秒建立选择，12秒展开操作，9秒验证并推动决定，3秒回扣。45秒增加一次不同场景验证。60秒再补充一个相关选购疑问和真实边界。其他时长以本次时间轴为准。\n分镜交接｜逐拍核对手、物、视线与声源。上一镜的结束姿势是下一镜起点，跨片段不重演。无口播改用动作；静音不依赖音效。\n验收｜遮住台词还能看懂选择理由吗？换成任意产品故事仍成立就改写关键动作。确保最后一拍已经兑现，产品保持原样。\n\n方法参考（2026-12-15，本站独立编写适配，无热度背书）\n%s", label, task, m.opening, m.proof, m.finish, m.avoid, m.source)
}

// Editorial profiles are shared by technique, never by product identity.
var formatMethods = map[string]string{
	"free": "生活种草", "drama-commerce": "剧情广告", "creative-planning": "社媒创意", "talking-sell": "达人口播", "promo": "口播种草", "scene-seed": "生活种草", "pain-solve": "效果实证", "demo": "效果实证", "store-discover": "到店", "store-visit": "到店", "signature": "到店", "group-deal": "到店", "brand-manifesto": "品牌TVC", "brand-story": "品牌TVC", "lifestyle": "生活种草", "twist": "抖音爆款", "emotion": "剧情广告", "sitcom": "剧情广告", "brand-concept": "品牌TVC", "dialogue": "剧情广告", "suspense": "抖音爆款", "placement": "剧情广告",
}
var studioDimensions = []struct{ kind, label, method, task string }{
	{"内容类型", "带货类", "效果实证", "从挑选顾虑倒推演示，让用户看懂购买收益。"},
	{"内容类型", "种草类", "生活种草", "从生活里的使用频次和顺手细节建立需求。"},
	{"内容类型", "同城类", "到店", "沿顾客到达、体验、离开的一条路线，用现场动作给出到店理由。"},
	{"内容类型", "知识类", "科普带货", "从一个容易误解的细节出发，让观众学会判断。"},
	{"内容类型", "娱乐类", "剧情广告", "用角色认知错位制造反差，由实物揭开误会。"},
	{"内容类型", "卖点钩子", "抖音爆款", "先见结果的一个局部，再还原产生结果的操作。"},
	{"拍摄方式", "口播", "达人口播", "镜头当成一个具体提问者，停顿时把证据递近。"},
	{"拍摄方式", "桌拍", "质感大片", "桌面划分待用和完成区，手从固定一侧进入，避免倒置方向。"},
	{"拍摄方式", "情景演绎", "剧情广告", "先交代角色想完成的事，动作接反应，最后选择发生变化。"},
	{"拍摄方式", "Vlog/生活记录", "生活种草", "以一个人的连续动线串起时间变化，保留环境声。"},
	{"拍摄方式", "跟拍/运动镜头", "生活种草", "镜头跟随动作主体，接触细节时停稳，运动方向始终一致。"},
	{"拍摄方式", "一镜到底", "质感大片", "全程同一连续机位运动，靠走位与移焦换景别，不用剪切。有分段时首尾对位续拍。"},
	{"拍摄方式", "品牌TVC", "品牌TVC", "用同一形状或声音作为品牌记忆点。"},
	{"视频风格", "干净明亮", "质感大片", "柔和主光，保留浅色商品边缘和接触阴影。"},
	{"视频风格", "高级感", "品牌TVC", "收窄环境色，控制反光，缓入后停稳看清细节。"},
	{"视频风格", "直播感", "达人口播", "近距离同期展示，拿近再退回，不虚构在线人数。"},
	{"视频风格", "生活化", "生活种草", "保留空间里的使用痕迹，环境声与手部动作同步。"},
	{"视频风格", "电影质感", "品牌TVC", "用场景内光源解释明暗变化，跨角度保持轴线与主光方向。"},
}

func studioProfile(k string, e StudioEntry) string {
	switch k {
	case "模板与创意":
		if e.ID == "retro-wuxia" {
			return "武侠"
		}
		switch e.ID {
		case "ceo-drama", "time-crossing", "ancient-absurd-commerce", "apocalypse-pitch", "ancient-figure", "painting-awakes", "artifact-awakes":
			return "剧情广告"
		}
		return e.Category
	case "技能":
		switch e.ID {
		case "science-commerce":
			return "科普带货"
		case "reversal":
			return "剧情广告"
		case "product-demo", "competitors", "ab", "overseas-shipping":
			return "效果实证"
		case "fashion":
			return "穿搭试用"
		case "unbox-skill":
			return "开箱体验"
		case "launch", "founder":
			return "品牌TVC"
		case "food-skill", "jewelry", "product-card", "layout-pack":
			return "质感大片"
		case "creator-reel", "sales-script", "local-voice", "ugc-brief":
			return "达人口播"
		case "home-detail", "schedule-plan":
			return "生活种草"
		case "localize", "listing":
			return "跨境电商"
		default:
			return "社媒创意"
		}
	case "Hook":
		return "社媒创意"
	case "视觉风格":
		return "质感大片"
	}
	return ""
}
func studioCardID(k, id string) string { return "studio:" + k + ":" + id }

func studioSpecs() []videoScriptKnowledgeSpec {
	cat, err := (&Service{}).StudioCatalog()
	if err != nil {
		panic(err)
	}
	var specs []videoScriptKnowledgeSpec
	add := func(k, id, label, desc, body string) {
		specs = append(specs, videoScriptKnowledgeSpec{id: studioCardID(k, id), name: k + " · " + label, scope: "studio", description: desc, content: body})
	}
	for _, group := range []struct {
		k    string
		rows []StudioEntry
	}{{"模板与创意", cat.Creatives}, {"技能", cat.Skills}, {"Hook", cat.Hooks}, {"视觉风格", cat.Styles}} {
		for _, e := range group.rows {
			k := group.k
			method, ok := directorMethods[studioProfile(k, e)]
			if !ok {
				panic(e.ID)
			}
			task := e.Guidance
			switch k {
			case "模板与创意":
				cue := studioGenreCues[e.Category]
				task += "\n镜头调度｜" + cue[0] + "。声音节拍｜" + cue[1] + "。示例物件、时长与实际输入不同时，只保留表达机制。"
			case "技能":
				task = e.Seed + "\n" + e.Guidance
				if render := studioSkillRender[e.ID]; render != "" {
					task += "\n用于视频时只取一个可拍结果，" + render + "，不把报告拍进画面。"
				}
			case "Hook":
				method = directorMethod{hookSource, "第一个可见变化必须对应「" + e.Label + "」，0–1秒抓眼，1–3秒让观众明白为什么继续看", "从「" + e.Note + "」转到同一疑问的实际证据。用同方向运动或一个声音桥交给主创意", "后续给出答案，不在每个片段重复钩子", "只控制首拍，静音用可见节拍，禁用无关惊吓"}
			case "视觉风格":
				method = directorMethod{adSource, "首帧确立「" + e.Label + "」的光向、色彩和空间层次", "同一光线逻辑贯穿场景与手部特写。用环境体现「" + e.Note + "」，对照原图检查实物颜色和文字", "保持视觉母题并让商品轮廓清晰，声场按" + studioArtSound[e.Category] + "处理", "只改变视听，不改事件、身份、材质和使用结果"}
			}
			add(k, e.ID, e.Label, e.Category+" · "+e.Note, method.manual(e.Label, task))
		}
	}
	for _, d := range studioDimensions {
		add(d.kind, d.label, d.label, d.task, directorMethods[d.method].manual(d.label, d.task+" 仅约束"+d.kind+"，不改变其他已选方向。"))
	}
	return specs
}

const provenance = "方法参考（2026-12-15"

func directorText(content string) string {
	body, source, matched := strings.Cut(content, "\n\n"+provenance)
	if matched {
		_, after, ok := strings.Cut(source, "\n")
		if ok {
			_, extra, _ := strings.Cut(after, "\n")
			body += "\n" + extra
		}
	}
	return strings.TrimSpace(body)
}
func (setting VideoReplicationSetting) studioCards(p VideoReplicationParameters) []*videoScriptActiveKnowledge {
	if !viralStudioFlow(p) {
		return nil
	}
	v := p.Viral
	c := v.StudioChoices
	var out []*videoScriptActiveKnowledge
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		if enabled, body := setting.scriptKnowledge(id); enabled {
			spec, _ := videoScriptKnowledgeSpecByID(id)
			if id == videoScriptKnowledgeDramaPrefix+"ancient-absurd-commerce" {
				body += "\n" + viraldirector.AncientCommerceApplicationOverrides()
			}
			out = append(out, &videoScriptActiveKnowledge{ID: id, Name: spec.name, Scope: spec.scope, Content: directorText(body)})
		}
	}
	for _, id := range []string{c.Template, c.Creative} {
		if id == "" {
			continue
		}
		add(studioCardID("模板与创意", id))
		if style := map[string]string{"ancient-absurd-commerce": "ancient-absurd-commerce", "ceo-drama": "ceo-romance", "time-crossing": "period-fantasy"}[id]; style != "" {
			add(videoScriptKnowledgeDramaPrefix + style)
		}
	}
	for _, x := range [][2]string{{"技能", c.Skill}, {"Hook", c.Hook}, {"视觉风格", c.Style}, {"内容类型", v.ContentType}, {"拍摄方式", v.FilmingMethod}, {"视频风格", v.VideoStyle}} {
		if x[1] != "" {
			add(studioCardID(x[0], x[1]))
		}
	}
	if c.Style == scienceCommerceID {
		add(studioCardID("技能", scienceCommerceID))
	}
	return out
}
