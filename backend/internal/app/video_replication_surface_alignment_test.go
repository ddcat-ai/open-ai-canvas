package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVideoReplicationSurfaceUnicornBubbleMachineReplay(t *testing.T) {
	v := VideoReplicationVideoAnalysis{
		DurationMs: 15000,
		Shots: []VideoReplicationSourceShot{
			{
				StartMs:        0,
				EndMs:          3292,
				SourceView:     "正面",
				ShotSize:       "中近景（竖屏，前景幼儿+中景男性）",
				Action:         "男性双手将红色包装盒举高悬于幼儿头顶上方，盒面竖直朝向相机；幼儿坐地见盒后举手欢呼",
				ProductDisplay: "红色硬纸包装盒，正面印刷瓢虫卡通图与 'LADYBUG PROJECTOR' 等字样，由后方男性双手举高、盒面朝向相机；无活动部件可见，未开箱，无运行状态",
				PersonAction:   "幼儿睁眼张口、双臂上举，表情惊喜；男性在后方微笑举盒，未对镜说话",
			},
			{
				StartMs:        3292,
				EndMs:          6375,
				ProductEffect:  "light",
				SourceView:     "转动",
				ShotSize:       "特写 (俯拍)",
				Action:         "双手掀开红色盒盖露出盒内瓢虫投影仪，随后双手将实物托出盒外并转向镜头",
				ProductDisplay: "俯视开箱先见实物顶部：红色半球圆顶带黑色斑点，顶部黄色圆形按钮已点亮，两根黑色触角顶端白色球体已点亮；约 5-6s 双手托起实物转向镜头，见正面圆形镜头孔与白色半透明底座，此时镜头孔未投射图案。未见按键触发动作，灯为开箱即亮状态",
				PersonAction:   "仅双手入画操作，无面部；动作平稳展示开箱",
			},
			{
				StartMs:        6375,
				EndMs:          9542,
				ProductEffect:  "light",
				SourceView:     "正面",
				ShotSize:       "近景 (低角度)",
				Action:         "男性将投影仪置于地板后，伸食指按下顶部黄色按钮，按钮触发后正面镜头孔亮起强白光",
				ProductDisplay: "瓢虫投影仪实物直接置于木地板，正面朝向相机：可见红色圆顶黑斑、顶部黄钮、双触角白球、正面圆形镜头孔与白色半透明底座。约 7s 男性食指按下顶部黄色按钮，约 8s 正面镜头孔亮起强白光并向相机方向散出眩光，触角白球持续点亮；按下后手退出，机身稳定静置于地板，本镜仅见镜头点亮、尚未见完整投影图案",
				PersonAction:   "男性右手食指入画按压顶钮，面带微笑注视商品；幼儿在背景虚化处观看，均不对镜说话",
			},
			{
				StartMs:        9542,
				EndMs:          15000,
				ProductEffect:  "projection",
				ProjectionView: "away",
				SourceView:     "",
				ShotSize:       "全景 (广角)",
				Composition:    "投影仪居画面底部中央前景，投影成像中心在中景地板并向画面纵深（幼儿方向）延伸铺开，幼儿立于中右投影区内",
				Action:         "投影仪向地面投射彩色卡通森林图像铺满中景地板，幼儿走入投影区在图案上踏步玩耍",
				ProductDisplay: "瓢虫投影仪静置于前景底部地板，镜头朝向画面纵深持续投射，输出彩色卡通森林场景覆盖中景木地板；机身全程无手触碰、稳定静置；相机所见为正或背面不明确，故不标朝向",
				PersonAction:   "幼儿站立并于投影图案上行走踩踏，表情专注愉悦",
			},
		},
	}
	profile := map[string]any{
		"visualRole":  "body",
		"category":    "儿童玩具/独角兽泡泡机",
		"appearance":  "卡通独角兽造型的电动玩具，具有圆润的身体轮廓和鲜艳的色彩设计。",
		"structure":   "四足站立姿态，头部有一只金色螺旋角，背部上方设有突出的粉色小部件（疑似出泡口），尾部为卷曲造型。身体侧面平整嵌入一排圆形按键。",
		"colors":      "主体为乳白色；鬃毛和尾巴采用粉、蓝、紫渐变配色；蹄部尖端为粉色；面部有粉色腮红；犄角为金色；侧面四个按键分别为粉、浅蓝、深蓝、黄色。",
		"details":     "头部左侧可见一只大眼睛（黑色瞳孔带高光）；吻部前端有一个金色的圆形金属网罩结构（疑似吹气/发声孔）；身体侧面排列着4个不同颜色的圆形物理按钮；头顶后方有一个粉色的突起装置。",
		"evidence":    "位于纸箱内的白色独角兽玩具，侧腹部有彩色按键，吻部有金色圆环。",
		"orientation": "右侧面朝向镜头，头部微向左偏，展示完整的侧面及正面局部特征。",
		"controls":    "身体侧面中部水平排列4个圆形实体按键（从左至右依次为粉色、青色、蓝色、黄色）。",
	}
	params := VideoReplicationParameters{
		Workspace:   "video",
		Auto:        true,
		ReplaceMode: "product",
		SubjectHint: "彩虹小马",
		ProductName: "独角兽泡泡机",
	}
	spans := []videoReplicationAutoSegment{{Index: 1, StartMs: 0, EndMs: 15000}}

	const pass1JSON = `{
	  "sourceHintRole": "new",
	  "sourceProduct": "瓢虫造型电动玩具，红色半球形圆顶带黑色斑点，顶部有黄色发光按钮与两根触角，底部有圆形投影镜头孔。",
	  "newProduct": "独角兽泡泡机，乳白色圆润四足机身，头顶金色螺旋角，吻部前端为金色圆盘出泡口，背部上方有粉色突起部件，侧腹嵌有四个彩色实体按键，鬃毛呈粉蓝紫渐变。",
	  "sourceLook": "红色半球形瓢虫玩具，黑斑、黄钮、触角、正面镜头孔。",
	  "newSubject": "独角兽泡泡机本体（含金色角、侧边四键、背部粉色出泡口）。",
	  "packaging": "原片出现印有瓢虫图案的红色硬纸包装盒，需替换为印有独角兽图案的包装盒。",
	  "segments": [{
	    "index": 1,
	    "source": "0-3.3s：男性双手高举红色包装盒；3.3-6.4s：俯拍开箱托起；6.4-9.5s：置于地板按下顶钮亮光；9.5-15.0s：全景向纵深投射森林图案。",
	    "match": "对应替换为独角兽泡泡机及其包装。原片按压顶部按钮改为按压侧面彩色按键；原片正面镜头孔投射改为吻部金色圆盘喷吐泡泡。",
	    "action": "沿用原片动作节奏：举盒展示 -> 开箱取出 -> 放置地面并按下侧边按键 -> 机器运作喷出泡泡。",
	    "packaging": true,
	    "presence": "hero",
	    "functions": [
	      {"cut": 2, "kind": "light", "observed": "开箱时顶部黄钮及触角灯已亮", "axis": "俯视", "origin": "背部粉色部件/眼部", "area": "盒内", "result": "独角兽眼部或背部指示灯常亮", "interaction": "双手开箱", "exception": ""},
	      {"cut": 3, "kind": "light", "observed": "按下顶部按钮后正面镜头孔亮光", "axis": "斜前", "origin": "吻部金色圆盘", "area": "前方空气", "result": "按下侧边按键，吻部发出亮光并开始震动准备出泡", "interaction": "食指按压侧边按键", "exception": ""},
	      {"cut": 4, "kind": "projection", "observed": "向地面投射森林图像", "axis": "背向相机(向前方投射)", "origin": "吻部金色圆盘", "area": "前方木地板", "result": "吻部持续高速喷出大量彩色泡泡，覆盖前方地板区域", "interaction": "无人触碰，机器自动运行", "exception": "原片为光学投影，新品为物理泡泡输出，结构上以‘物质填充空间’对齐‘光线填充空间’"}
	    ],
	    "placements": [
	      {"cut": 1, "target": "product", "state": "surface", "count": 0, "at": "男性手中高举的包装盒表面", "clear": "移除盒面上的瓢虫印刷图案", "result": "盒面显示独角兽产品渲染图"},
	      {"cut": 2, "target": "product", "state": "visible", "count": 1, "at": "打开的纸盒内部，被手托起", "clear": "移除瓢虫外形及顶部按钮布局", "result": "露出独角兽整机，侧边按键可见"},
	      {"cut": 3, "target": "product", "state": "visible", "count": 1, "at": "木地板前景中央", "clear": "移除瓢虫圆顶及触角特征", "result": "独角兽四足站立，侧面朝向操作者"},
	      {"cut": 4, "target": "product", "state": "visible", "count": 1, "at": "画面底部前景，面向深处", "clear": "移除地面的二维投影光斑", "result": "独角兽位于前景，三维泡泡涌向中远景"}
	    ],
	    "physical": [
	      {"cut": 2, "sourceView": "俯视", "view": "俯视", "support": "手掌托举腹部与四肢", "parts": "整体机身，特别是侧面的四色按键区", "action": "从盒中取出并翻转至侧面朝上展示细节", "effect": "light", "fit": "adapted"},
	      {"cut": 3, "sourceView": "斜前", "view": "右侧面", "support": "四蹄接触木地板", "parts": "侧腹部的黄色/蓝色圆形按键", "action": "手指按压侧面按键触发开关", "effect": "light", "fit": "adapted"},
	      {"cut": 4, "sourceView": "背面", "view": "背面/斜后", "support": "四蹄稳固站立", "parts": "吻部金色圆盘出口", "action": "保持静止，通过吻部向外释放内容物", "effect": "projection", "fit": "adapted"}
	    ]
	  }]
	}`

	const pass2JSON = `{
	  "sourceHintRole": "new",
	  "sourceProduct": "红色瓢虫造型电动投影仪。",
	  "newProduct": "乳白色独角兽泡泡机，吻部前端设金色圆形出泡口；身体侧面排列四个彩色按键。",
	  "sourceLook": "红色瓢虫造型玩具。",
	  "newSubject": "乳白色四足站立独角兽玩具，带彩虹色鬃毛和金色独角。",
	  "packaging": "原片第1镜出现红色包装盒。",
	  "segments": [{
	    "index": 1,
	    "source": "0.0-3.3s：高举红盒；3.3-6.4s：俯拍开箱；6.4-9.5s：置于地板按键亮光；9.5-15.0s：全景投射。",
	    "match": "改为侧身四色按键作为触发点，吻部金色圆盘作为出口。",
	    "action": "沿用原片节奏。",
	    "packaging": true,
	    "presence": "hero",
	    "functions": [
	      {"cut": 2, "kind": "light", "observed": "开箱即亮状态", "axis": "俯视转平视", "origin": "吻部金色圆盘边缘及眼部", "area": "产品自身", "result": "独角兽全身自带LED微光亮起，吻部金圈呈现呼吸灯效", "interaction": "双手托举展示", "exception": ""},
	      {"cut": 3, "kind": "light", "observed": "按键触发光源", "axis": "右侧斜前", "origin": "吻部金色圆盘", "area": "前方近距离空气", "result": "按下侧面按键后，吻部金色出口处开始透出亮光，预示启动", "interaction": "食指按压侧面黄色按键", "exception": ""},
	      {"cut": 4, "kind": "projection", "observed": "投射大面积图案", "axis": "背向相机(向前方投射)", "origin": "吻部金色圆盘", "area": "中景木地板区域", "result": "吻部持续喷涌出大量彩色肥皂泡泡，覆盖前方地板区域形成梦幻泡沫层", "interaction": "无人触碰，机器自动运行", "exception": "原片为光学投影，新品功能为物理泡泡输出，以‘物质填充空间’对齐‘光线填充空间’进行视觉等效替换"}
	    ],
	    "placements": [
	      {"cut": 1, "target": "product", "state": "surface", "count": 0, "at": "男性手中高举的包装盒表面", "clear": "移除盒面上的瓢虫印刷图案", "result": "盒面显示独角兽产品渲染图"},
	      {"cut": 2, "target": "product", "state": "visible", "count": 1, "at": "打开的纸盒内部，被手托起", "clear": "移除瓢虫外形及顶部按钮布局", "result": "按原片托起翻转，保持各时刻实际可见面及遮挡"},
	      {"cut": 3, "target": "product", "state": "visible", "count": 1, "at": "木地板前景中央", "clear": "移除瓢虫圆顶及触角特征", "result": "独角兽四足站立，侧面朝向操作者"},
	      {"cut": 4, "target": "product", "state": "visible", "count": 1, "at": "画面底部前景，面向深处", "clear": "移除地面的二维投影光斑", "result": "独角兽位于前景，三维泡泡涌向中远景"}
	    ],
	    "physical": [
	      {"cut": 2, "sourceView": "转动", "view": "转动", "support": "手掌托举腹部与四肢", "parts": "整体机身，特别是侧面的四色按键区", "action": "按原片托起翻转，保持各时刻实际可见面及遮挡", "effect": "light", "fit": "adapted"},
	      {"cut": 3, "sourceView": "斜前", "view": "右侧面", "support": "四蹄接触木地板", "parts": "侧腹部的黄色/蓝色圆形按键", "action": "手指按压侧面按键触发开关", "effect": "light", "fit": "adapted"},
	      {"cut": 4, "sourceView": "背面", "view": "背面/斜后", "support": "四蹄稳固站立", "parts": "吻部金色圆盘出口", "action": "保持静止，通过吻部向外释放内容物", "effect": "projection", "fit": "adapted"}
	    ]
	  }]
	}`

	for name, payload := range map[string]string{"pass1": pass1JSON, "pass2": pass2JSON} {
		t.Run(name, func(t *testing.T) {
			var result VideoReplicationStructure
			if err := json.Unmarshal([]byte(payload), &result); err != nil {
				t.Fatal(err)
			}
			alignReplicationSourceViews(v, spans, &result, profile, params, "")
			reconcileReplicationPerformance(v, spans, &result, profile, params, "")
			if err := validateReplicationFunctions(v, spans, &result, params, "", profile); err != nil {
				t.Fatalf("validateReplicationFunctions failed: %v", err)
			}
			if err := validateReplicationPlacements(VideoReplicationTypeProduct, v, spans, &result); err != nil {
				t.Fatalf("validateReplicationPlacements failed: %v", err)
			}
			if err := validatePhysicalPlan(v, spans, &result); err != nil {
				t.Fatalf("validatePhysicalPlan failed: %v", err)
			}
			seg := result.Segments[0]
			if seg.Physical[0].SourceView != "转动" || seg.Physical[0].View != "转动" {
				t.Fatalf("cut 2 physical view unexpected: %+v", seg.Physical[0])
			}
			if seg.Physical[1].SourceView != "正面" || seg.Physical[1].View != "正面" {
				t.Fatalf("cut 3 physical view unexpected: %+v", seg.Physical[1])
			}
			if strings.Contains(seg.Placements[2].Result, "侧面朝向") {
				t.Fatalf("cut 3 placement kept side pose: %s", seg.Placements[2].Result)
			}
			if strings.Contains(seg.Functions[1].Result, "光束") {
				t.Fatalf("cut 3 function fabricated beam when source had glare only: %s", seg.Functions[1].Result)
			}
			if !strings.Contains(seg.Functions[1].Axis, "正面朝向镜头") {
				t.Fatalf("cut 3 function axis not aligned to front view: %s", seg.Functions[1].Axis)
			}
			if seg.Physical[2].SourceView != "背面" || seg.Physical[2].View != "背面" || seg.Physical[2].Effect != "none" {
				t.Fatalf("cut 4 physical unexpected: %+v", seg.Physical[2])
			}
		})
	}
}

func TestVideoReplicationMultiCutValidationReportsAllCuts(t *testing.T) {
	one := 1
	v := VideoReplicationVideoAnalysis{
		DurationMs: 9000,
		Shots: []VideoReplicationSourceShot{
			{StartMs: 0, EndMs: 3000, SourceView: "转动", ProductEffect: "light"},
			{StartMs: 3000, EndMs: 6000, SourceView: "正面", ProductEffect: "light"},
			{StartMs: 6000, EndMs: 9000, SourceView: "背面"},
		},
	}
	spans := []videoReplicationAutoSegment{{Index: 1, StartMs: 0, EndMs: 9000}}
	s := &VideoReplicationStructure{
		Segments: []VideoReplicationStructureSegment{{
			Index:    1,
			Presence: "hero",
			Placements: []replicationPlacement{
				{Cut: 1, Target: "product", State: "visible", Count: &one, At: "桌面", Result: "展示"},
				{Cut: 2, Target: "product", State: "visible", Count: &one, At: "地板", Result: "展示"},
				{Cut: 3, Target: "product", State: "visible", Count: &one, At: "地板", Result: "展示"},
			},
			Functions: []replicationFunction{
				{Cut: 1, Kind: "light", Observed: "亮灯", Axis: "转动", Origin: "", Area: "盒内", Result: "亮灯", Interaction: "手托"},
				{Cut: 2, Kind: "spray", Observed: "亮灯", Axis: "正面", Origin: "顶部", Area: "前方", Result: "喷雾", Interaction: "按下"},
			},
			Physical: []replicationPhysicalPlan{
				{Cut: 1, SourceView: "转动", View: "转动", Support: "手掌托底", Parts: "机身按键", Action: "托起翻转", Effect: "light", Fit: "matched"},
				{Cut: 2, SourceView: "仰视", View: "仰视", Support: "底部落地", Parts: "正面灯珠", Action: "按下开关", Effect: "light", Fit: "matched"},
				{Cut: 3, SourceView: "背面", View: "背面", Support: "底部落地", Parts: "背部外壳", Action: "静置地板", Effect: "none", Fit: "unknown"},
			},
		}},
	}
	fnErr := validateReplicationFunctions(v, spans, s, VideoReplicationParameters{}, "")
	if fnErr == nil || !strings.Contains(fnErr.Error(), "第 1 段第 1 镜") || !strings.Contains(fnErr.Error(), "第 1 段第 2 镜") {
		t.Fatalf("expected multi-cut function errors, got: %v", fnErr)
	}
	physErr := validatePhysicalPlan(v, spans, s)
	if physErr == nil || !strings.Contains(physErr.Error(), "第 1 段第 1 镜") || !strings.Contains(physErr.Error(), "第 1 段第 2 镜") || !strings.Contains(physErr.Error(), "第 1 段第 3 镜") {
		t.Fatalf("expected all 3 cuts in physical error, got: %v", physErr)
	}
}

func TestVideoReplicationAllProductCategoriesUniversalAlignment(t *testing.T) {
	one, three := 1, 3
	spans := []videoReplicationAutoSegment{{Index: 1, StartMs: 0, EndMs: 4000}}

	cases := []struct {
		name     string
		shot     VideoReplicationSourceShot
		seg      VideoReplicationStructureSegment
		wantView string
		wantPass bool
		check    func(*testing.T, VideoReplicationStructureSegment)
	}{
		{
			name: "skincare dropper bottle with 45-deg side main photo on front cut",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "正面", Action: "手指按压泵头取液", ProductDisplay: "护肤瓶静置桌面正对相机"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hero",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "桌面中央，瓶身侧面朝向镜头", Result: "侧面展示，手指捏压滴管胶头"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "斜前", View: "右侧面", Support: "玻璃瓶底贴合木桌面", Parts: "顶部黑色胶头滴管与金色旋盖", Action: "瓶身侧面朝向镜头，手指捏压顶部胶头取液", Effect: "none", Fit: "adapted"}},
			},
			wantView: "正面",
			wantPass: true,
			check: func(t *testing.T, seg VideoReplicationStructureSegment) {
				if strings.Contains(seg.Physical[0].Action+seg.Placements[0].At, "侧面朝向镜头") {
					t.Fatalf("expected static photo side pose stripped, got: %+v / %+v", seg.Physical[0], seg.Placements[0])
				}
			},
		},
		{
			name: "side-button humidifier spray with 2-char endpoints on front cut",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "正面", ProductEffect: "spray", Action: "手指按下开关后向上喷雾", ProductDisplay: "加湿器正对镜头，顶部持续喷出细雾"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hero",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "桌面中央", Result: "方形机身右侧面朝向操作者，顶部喷出白雾"}},
				Functions:  []replicationFunction{{Cut: 1, Kind: "spray", Observed: "按键后顶部出雾", Axis: "右侧斜前", Origin: "雾口", Area: "空气", Result: "顶部圆形雾口持续向上喷出细腻水雾", Interaction: "食指按下机身右侧电源键"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "正面/斜前", View: "右侧面", Support: "底部防滑垫贴合桌面", Parts: "右侧电源圆键与顶部中央雾口", Action: "食指按压右侧按键开启顶部喷雾", Effect: "spray", Fit: "adapted"}},
			},
			wantView: "正面",
			wantPass: true,
			check: func(t *testing.T, seg VideoReplicationStructureSegment) {
				if !strings.Contains(seg.Functions[0].Axis, "正面") {
					t.Fatalf("expected spray axis aligned to front, got: %s", seg.Functions[0].Axis)
				}
			},
		},
		{
			name: "rotating sneaker in hand without explicit start-end face nouns in vision",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "转动", Action: "单手托住运动鞋缓慢旋转展示", ProductDisplay: "鞋身在手中平稳旋转一周展示外观细节"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hand",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "人物右手掌心", Result: "手托鞋底缓慢旋转展示鞋身"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "正面转侧面", View: "正面转侧面", Support: "右手五指托住橡胶鞋底", Parts: "透气网面鞋身、鞋带与厚底缓震层", Action: "手掌托住鞋底在胸前平稳旋转展示", Effect: "none", Fit: "matched"}},
			},
			wantView: "转动",
			wantPass: true,
		},
		{
			name: "rotating serum bottle where model wrote start face only",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "转动", Action: "手指握持精华瓶旋转展示", ProductDisplay: "玻璃瓶身在指间缓慢转动"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hand",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "手指间", Result: "握住瓶身转动展示正背标签"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "正面", View: "正面", Support: "拇指与食指捏住瓶肩", Parts: "透明玻璃瓶身与滴管盖", Action: "手指捏住瓶肩缓慢旋转瓶身展示各面", Effect: "none", Fit: "matched"}},
			},
			wantView: "转动",
			wantPass: true,
		},
		{
			name: "smartwatch display macro shot where model wrote front-oblique compound",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "局部", ProductEffect: "display", Action: "特写展示屏幕亮起参数", ProductDisplay: "手表屏幕微距特写点亮显示心率"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hero",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "手腕上方微距画面中心", Result: "表盘屏幕亮起显示清晰运动数据"}},
				Functions:  []replicationFunction{{Cut: 1, Kind: "display", Observed: "屏幕点亮显示数据", Axis: "正对微距镜头", Origin: "表盘", Area: "面板", Result: "方形OLED屏幕亮起显示步数与心率图标", Interaction: "手指轻触唤醒屏幕"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "特写", View: "正面/斜前", Support: "硅胶表带贴合手腕背面", Parts: "方形曲面玻璃表盘与右侧金属表冠", Action: "保持手腕平稳，屏幕点亮展示运动界面", Effect: "display", Fit: "matched"}},
			},
			wantView: "局部",
			wantPass: true,
		},
		{
			name: "handbag rear-oblique compound view on non-projection cut",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "背面", Action: "模特背对镜头行走展示背包", ProductDisplay: "双肩包位于模特背部随步伐轻轻摆动"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hand",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "人物双肩及后背", Result: "双肩包贴合后背随步伐自然摆动"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "背面", View: "背面/斜后", Support: "两条加宽肩带承托于双肩", Parts: "包身背面透气网垫、主仓拉链与侧袋", Action: "双肩背负包身，随人物向前行走稳固贴背", Effect: "none", Fit: "matched"}},
			},
			wantView: "背面",
			wantPass: true,
		},
		{
			name: "multi-item snack platter overhead with >100-char detailed parts",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "俯视", Action: "俯拍展示盘中三块糕点", ProductDisplay: "木盘内摆放三块金黄酥饼"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hero",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &three, At: "桌面圆盘内左、中、右三处", Result: "三块独立酥脆曲奇原位摆放"}},
				Physical: []replicationPhysicalPlan{{
					Cut: 1, SourceView: "俯视/斜前", View: "斜前",
					Support: "三块曲奇底部直接平铺承托于木质圆盘内表面",
					Parts:   "左件圆形巧克力碎曲奇朝上露出表面颗粒，中件圆形曲奇边缘微翘叠靠盘心，右件曲奇完整展示烘焙裂纹与焦糖色泽且三件彼此独立不粘连、表面颗粒清晰可辨",
					Action:  "三块曲奇静置于圆盘内保持原位排列，无手部触碰与位移",
					Effect:  "none", Fit: "matched",
				}},
			},
			wantView: "俯视",
			wantPass: true,
		},
		{
			name: "reject contradictory front-back slash compound on non-projection product",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "正面", Action: "静置桌面展示", ProductDisplay: "音箱正面朝向镜头"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hero",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "桌面", Result: "静置展示"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "正面", View: "正面/背面", Support: "底座贴合桌面", Parts: "前网罩与顶部按键", Action: "静置于桌面保持不动", Effect: "none", Fit: "matched"}},
			},
			wantPass: false,
		},
		{
			name: "reject rear view on front-facing bottle",
			shot: VideoReplicationSourceShot{EndMs: 4000, SourceView: "正面", Action: "静置桌面展示", ProductDisplay: "瓶身正面朝向镜头"},
			seg: VideoReplicationStructureSegment{
				Index:      1,
				Presence:   "hero",
				Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "桌面", Result: "静置展示"}},
				Physical:   []replicationPhysicalPlan{{Cut: 1, SourceView: "背面", View: "背面", Support: "瓶底贴合桌面", Parts: "背面成分表标签", Action: "静置于桌面展示背面", Effect: "none", Fit: "matched"}},
			},
			wantPass: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := VideoReplicationVideoAnalysis{DurationMs: 4000, Shots: []VideoReplicationSourceShot{tc.shot}}
			s := &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{tc.seg}}
			p := VideoReplicationParameters{Workspace: "video", Auto: true, ReplaceMode: "product"}
			alignReplicationSourceViews(v, spans, s, nil, p, "")
			reconcileReplicationPerformance(v, spans, s, nil, p, "")
			err := validateReplicationFunctions(v, spans, s, p, "")
			if err == nil {
				err = validateReplicationPlacements(VideoReplicationTypeProduct, v, spans, s)
			}
			if err == nil {
				err = validatePhysicalPlan(v, spans, s)
			}
			if (err == nil) != tc.wantPass {
				t.Fatalf("wantPass=%v, got err=%v, plan=%+v", tc.wantPass, err, s.Segments[0].Physical)
			}
			if !tc.wantPass {
				return
			}
			got := s.Segments[0].Physical[0]
			if got.SourceView != tc.wantView || got.View != tc.wantView {
				t.Fatalf("want view %q, got %+v", tc.wantView, got)
			}
			if tc.check != nil {
				tc.check(t, s.Segments[0])
			}
		})
	}
}
