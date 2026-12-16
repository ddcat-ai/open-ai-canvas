package app

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/model"
)

func replicationFunctionFixture(start int) []replicationFunction {
	return []replicationFunction{
		{Cut: start, Kind: "light", Observed: "手按后点亮，尚无地面图案投影", Axis: "机身朝前", Origin: "口鼻前端", Area: "前方木地板", Result: "亮起光柱并出现倒影", Interaction: "手指按下再松开"},
		{Cut: start + 1, Kind: "projection", Observed: "原片瓢虫灯在地面投出森林图案", Axis: "整件背向镜头朝向人物", Origin: "正前方口鼻处", Area: "木地板扇形区域", Result: "小马沿彩虹桥奔跑", Interaction: "人物走进光区，脚部受光并遮住图案"},
	}
}

func TestVideoReplicationFunctionPlanning(t *testing.T) {
	v := VideoReplicationVideoAnalysis{Shots: []VideoReplicationSourceShot{
		{StartMs: 6375, EndMs: 9542, ProductDisplay: "尚无地面图案投影，仅设备本体发光", ProductEffect: "light"},
		{StartMs: 9542, EndMs: 15000, ProductDisplay: "投射光束在木地板上形成的扇形卡通动画影像"},
	}}
	seg := []videoReplicationAutoSegment{{EndMs: 15000}}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{v}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Index: 1}}}}
	s := &a.Structure.Segments[0]
	board := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 15000}}}
	p := VideoReplicationParameters{ProductName: "彩虹小马", ReplaceMode: "product"}
	check := func() error { return validateReplicationFunctions(v, seg, a.Structure, p, "") }
	if _, err := replicationFunctionTimeline(a, board, videoReplicationTarget{}); err == nil {
		t.Fatal("stale deletion plan must not be re-submitted")
	}
	s.Functions = replicationFunctionFixture(1)[:1]
	if err := check(); err == nil {
		t.Fatal("light alone cannot replace projected image")
	}
	s.Functions = replicationFunctionFixture(1)
	s.Functions[1].Exception = "静态图未见发光"
	if err := check(); err == nil {
		t.Fatal("unlit still image is not evidence for deletion")
	}
	s.Functions[1].Exception = ""
	s.Placements = []replicationPlacement{{Cut: 2, Target: "product", Result: "独角兽静置地板无投影，幼儿旁走动观看"}}
	if err := check(); err == nil {
		t.Fatal("contradictory placement")
	}
	s.Placements = nil
	if err := check(); err != nil {
		t.Fatal(err)
	}
	board.Shots[0].Prompt = "玩偶安静站立，地面只映树灯暖光"
	if err := replicationFunctionPlanConflict(a, board); err == nil {
		t.Fatal("director removed the demo")
	}
	board.Shots[0].Prompt = "点击发光，地面彩虹桥上小马奔跑"
	for _, mode := range []string{"product", "precise-product", "combination"} {
		p.ReplaceMode = mode
		if err := check(); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{videoReplicationNativeShotID, "segment"} {
			prompt, err := replicationFunctionTimeline(a, board, videoReplicationTarget{shotID: id})
			if err != nil {
				t.Fatal(err)
			}
			for _, term := range []string{"6.375–9.542秒 点亮", "9.542–15.000秒 投影成像", "背向镜头", "面部正前方", "木地板扇形区域", "小马沿彩虹桥奔跑", "脚部受光"} {
				if !strings.Contains(prompt, term) {
					t.Fatalf("%s: missing %s in %s", mode, term, prompt)
				}
			}
			if strings.Contains(prompt, "瓢虫") || strings.Contains(prompt, "森林") {
				t.Fatal("old visual content leaked")
			}
		}
	}
	for _, detail := range []string{"尚无地面图案投影，仅设备本体发光", "投影仪放在桌上", "无投影画面", "没有投影图案"} {
		if replicationSourceEffect(VideoReplicationSourceShot{ProductDisplay: detail}) != "" {
			t.Fatal(detail)
		}
	}
	if replicationProjectionTheme(VideoReplicationParameters{}, "彩虹雨伞") != "" {
		t.Fatal("unrelated product got pony treatment")
	}
}

func TestVideoReplicationFunctionReview(t *testing.T) {
	w := replicationReviewWindow{End: 10000, Count: 1}
	a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Shots: []VideoReplicationSourceShot{{EndMs: 5000}, {StartMs: 5000, EndMs: 10000}}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Functions: replicationFunctionFixture(1)}}}}
	b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 10000}}}
	exp := replicationFunctionSamples(a, b, w, 10000, 10000)
	if len(exp) != 2 || exp[1].Cells[0] != 6 || !strings.Contains(replicationFunctionReviewPrompt(exp), "彩虹桥") {
		t.Fatal(exp)
	}
	for _, test := range []struct {
		status, want string
		cell         int
	}{{"ok", "pass", 7}, {"缺失", "fail", 7}, {"方向错误", "fail", 7}, {"主题不符", "fail", 7}, {"不确定", "skipped", 7}, {"ok", "skipped", 1}} {
		findings := []replicationFunctionFinding{{Cell: 1, Status: "ok", Evidence: "前端亮起"}, {Cell: test.cell, Status: test.status, Evidence: "成片对照扇形投影区", Axis: replicationAxisSampleEvidence(exp[1].AxisCells)}}
		r := replicationTargetReport{Target: "product", Compared: true, Sheets: []string{"111111111"}, Issues: []videoReplicationProductIssue{}}
		checkReplicationFunctionFindings(&r, w, exp, findings)
		w.Reports = []replicationTargetReport{r}
		if got := replacementChecks([]string{"product"}, []replicationReviewWindow{w}, 10000)[0].Status; got != test.want {
			t.Fatal(test, got)
		}
	}
	for _, cell := range []string{"1/1O", "1/1F", "1/1T"} {
		if code, _ := replicationPairVerdict(cell); code != 'X' {
			t.Fatal(cell)
		}
	}
}

func TestVideoReplicationFunctionFinalRequest(t *testing.T) {
	for _, limit := range []int{8000, 400} {
		p := VideoReplicationParameters{ReplaceMode: "product", ChannelID: "system", Model: "video", ReferenceMode: "reference", MaxReferenceImages: 10, ShotSeconds: []int{10}, AudioMode: "mute", PromptMaxChars: limit}
		svc, proj, db := videoReplicationAcceptanceProject(t, p, 1)
		b := videoReplicationStoryboard(proj)
		b.Shots[0].SourceEndMs = 10000
		b.Shots[0].Prompt = "按键亮起，动画投射到地板。"
		b.SourceLook, b.NewSubject = "红色瓢虫灯", "彩虹小马"
		a := VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Shots: []VideoReplicationSourceShot{{EndMs: 5000, ProductEffect: "light"}, {StartMs: 5000, EndMs: 10000, ProductEffect: "projection"}}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{{Functions: replicationFunctionFixture(1)}}}}
		raw, _ := json.Marshal(a)
		board, _ := json.Marshal(b)
		if err := svc.repo.UpdateVideoReplicationProject(proj.UserID, proj.ID, map[string]any{"analysis_json": string(raw), "storyboard_json": string(board)}); err != nil {
			t.Fatal(err)
		}
		refreshVideoReplicationPhysicalFixture(t, svc, proj)
		if _, err := svc.ConfirmVideoReplicationPlan(proj.UserID, proj.ID, VideoReplicationPlanInput{Strategy: VideoReplicationStrategySegmented, AudioMode: videoReplicationAudioMute, LipSyncAcknowledged: true}); err != nil {
			t.Fatal(err)
		}
		_, err := svc.GenerateVideoReplication(proj.UserID, proj.ID, VideoReplicationGenerateInput{IdempotencyKey: "function"}, "")
		runs := videoReplicationRunsByShot(t, svc, proj)["shot_0"]
		if limit == 400 {
			var count int64
			if err := db.Model(&model.Task{}).Count(&count).Error; err != nil || count != 0 || len(runs) != 0 {
				t.Fatal(err, count, runs)
			}
			continue
		}
		if len(runs) != 1 {
			t.Fatal("missing attempted request", err)
		}
		prompt := runs[0].Prompt
		size := utf8.RuneCountInString(prompt)
		t.Logf("final prompt %d/%d", size, limit)
		if size > limit || !strings.Contains(prompt, "小马沿彩虹桥奔跑") || !strings.Contains(prompt, "背向镜头") || strings.Contains(prompt, "旧物独有的光束") {
			t.Fatal(prompt)
		}
	}
}
