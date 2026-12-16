package app

import (
	"strings"
	"testing"
)

func TestVideoReplicationContinuityTurnEnd(t *testing.T) {
	for text, want := range map[string]string{
		"俯拍开箱，转到正面，右侧有一排按钮":  "从俯视顶面随原片转到正面",
		"俯视取出，机身转向镜头，左侧可见圆钮": replicationFollowVisibleTurn,
		"从正面转动至背面，左侧按钮朝外":    "从正面随原片转到背面",
		"从正面转到右侧，再翻转至背面":     "从正面随原片转到背面",
		"左侧按键开灯，转动机身到正面":     "",
		"俯拍开箱，转动时右侧按钮亮起":     "",
	} {
		if got := replicationTurnPath(text); got != want {
			t.Errorf("%s -> %q want %q", text, got, want)
		}
	}
	for _, s := range []string{"手指朝左侧按钮移去", "手从左侧按下圆钮", "右侧有三颗按钮", "按下机身左侧按键", "侧排四色钮"} {
		if got := replicationProductAppearance(s); got != s {
			t.Errorf("%s -> %q", s, got)
		}
	}
}

func TestVideoReplicationContinuityTrigger(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{StartMs: 6375, EndMs: 9542, ProductEffect: "light", ProductDisplay: "机身面向相机，起初未发光，约8.4秒射出光束", PersonAction: "约8s 男子食指按压侧面按钮"}}}
	for _, tc := range []struct {
		start, end, trigger int64
		press, beam         bool
	}{
		{6375, 9542, 8000, true, true},
		{6375, 7900, 0, false, false},
		{7900, 8100, 8000, true, true},
		{8100, 9542, 0, false, true},
	} {
		c := replicationCuts(v, tc.start, tc.end)[0]
		if c.SourceView != "正面" || c.TriggerMs != tc.trigger || c.Press != tc.press || c.Beam != tc.beam {
			t.Fatal(tc, c)
		}
	}
}

func TestVideoReplicationContinuityHiddenFront(t *testing.T) {
	const display = "俯视开箱时玩具壳顶朝上、前脸朝下嵌于白色内衬；约4-5秒可见顶部黄色圆形按钮与两根触角顶端白球已发出白光；取出过程中双手托持使玩具转向镜头，壳顶红底黑斑、双触角与黄钮朝向相机，前脸透镜暂不可见；包装正面印刷文字及若干小字图标清晰可读；玩具底部两侧各一黑色轮，白色弧形底座可见"
	if got := replicationTurnPath(display); got != replicationFollowVisibleTurn {
		t.Fatal(got)
	}
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{StartMs: 3292, EndMs: 6375, ProductEffect: "light", SourceView: "转动", ProductDisplay: display}}}
	one := 1
	seg := VideoReplicationStructureSegment{Index: 1, Presence: "hero",
		Placements: []replicationPlacement{{1, "product", "visible", &one, "内托中", "旧物外观", "转到正面"}},
		Physical:   []replicationPhysicalPlan{{1, "俯视", "俯视", "双手托住玩具", "四蹄与鬃尾", "转到底部", "light", "adapted"}},
		Functions:  []replicationFunction{{Cut: 1, Kind: "light", Axis: "转到正面"}},
	}
	s := &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}
	alignReplicationSourceViews(v, []videoReplicationAutoSegment{{Index: 1, StartMs: 3292, EndMs: 6375}}, s, nil, VideoReplicationParameters{}, "")
	got := s.Segments[0]
	for _, field := range []string{got.Physical[0].Action, got.Functions[0].Axis, got.Placements[0].Result} {
		if field != replicationFollowVisibleTurn {
			t.Fatal(field)
		}
	}
}

func TestVideoReplicationContinuityMouthPlan(t *testing.T) {
	p := VideoReplicationParameters{ProductName: "彩虹小马"}
	profile := map[string]any{"details": "嘴部金环，左侧红色按钮"}
	spans := []videoReplicationAutoSegment{{Index: 1, StartMs: 6375, EndMs: 9542}}
	for _, tc := range []struct {
		view, model, action, fit string
		pass                     bool
	}{
		{"正面", "左侧", "机身侧身对镜头，手指朝左侧按钮移去并按下", "adapted", true},
		{"正面", "斜前", "整件斜前朝镜头，手指朝左侧按钮移去并按下", "matched", true},
		{"正面", "正面", "左侧面朝相机，手指朝左侧按钮移去并按下", "matched", true},
		{"正面", "左侧", "手指按下，保持机身背向镜头", "matched", false},
		{"正面", "左侧", "手指按下，光束由背上的小孔向前打出", "adapted", false},
		{"正面", "左侧", "手指按下，玩具转到背面", "adapted", false},
		{"正面", "左侧", "手指按下侧面按键", "unknown", false},
		{"斜前", "斜前", "原角度手指按下侧面按钮", "adapted", true},
	} {
		v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{{StartMs: 6375, EndMs: 9542, ProductEffect: "light", SourceView: tc.view, ProductDisplay: "地板上，约8秒按下后射出光束"}}}
		at := "地板中央，左侧面朝相机"
		result := "侧面，口部射出光束"
		if tc.view == "斜前" {
			at, result = "地板中央", "口部射出光束"
		}
		one := 1
		seg := VideoReplicationStructureSegment{Index: 1, Presence: "hero",
			Placements: []replicationPlacement{{1, "product", "visible", &one, at, "旧物外观", result}},
			Physical:   []replicationPhysicalPlan{{1, tc.model, tc.model, "四足接触地板", "左侧红色按钮和嘴部金环", tc.action, "light", tc.fit}},
			Functions:  []replicationFunction{{Cut: 1, Kind: "light", Observed: "按下后射出光束", Axis: "机身正对镜头", Origin: replicationMouthOrigin, Area: "镜头前方", Result: "向镜头射出光束", Interaction: "按下侧键"}},
		}
		s := &VideoReplicationStructure{Skills: []string{"replicate-product"}, Segments: []VideoReplicationStructureSegment{seg}}
		reconcileReplicationPerformance(v, spans, s, profile, p, "")
		err := validateReplicationFunctions(v, spans, s, p, "")
		if err == nil {
			err = validatePhysicalPlan(v, spans, s)
		}
		if (err == nil) != tc.pass {
			t.Fatal(tc, err, s)
		}
		if !tc.pass {
			continue
		}
		got := s.Segments[0]
		fn := got.Functions[0]
		if got.Physical[0].View != tc.view || got.Physical[0].SourceView != tc.view || !strings.Contains(got.Physical[0].Parts, "左侧红色按钮") {
			t.Fatal(tc, got)
		}
		if tc.view == "正面" {
			if replicationProfilePose.MatchString(got.Physical[0].Action+got.Placements[0].At) || !strings.Contains(got.Physical[0].Action, "手指朝左侧按钮移去") || !strings.Contains(fn.Axis, "正面朝向镜头") || !strings.Contains(got.Placements[0].Result, "正对镜头") {
				t.Fatal(tc, got)
			}
		} else if !strings.Contains(fn.Axis, "斜前") || strings.Contains(fn.direction(), "向镜头") {
			t.Fatal(tc, fn)
		}
	}
}
