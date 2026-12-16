package app

import (
	"context"
	"strings"
	"testing"
)

func TestViralProductControls(t *testing.T) {
	opt := &ViralPlanOptions{Supplement: "右脚按一下是播放儿歌 按两下是自动播放 左脚两下是录音功能", StudioFlow: true}
	controls := viralConfirmedControls(opt, ViralInsight{})
	if len(controls) != 3 || controls[viralTrigger{"右脚", "按两下"}] != "自动播放" || controls[viralTrigger{"左脚", "按两下"}] != "录音" {
		t.Fatalf("%v", controls)
	}
	for _, s := range []string{"外婆试着双击大象左脚掌，昨晚那段带着哽咽的「宝宝，妈妈爱你」缓缓流出。", "王秀兰试探性地双击大象左脚掌两次。大象耳朵保持垂下状态（录音回放不触发摆耳），播放出昨晚录制的声音。", "依据用户确认的操作逻辑：连续快速按击大象左脚掌两次 -> 启动录音功能/回放", "左脚按两下播放妈妈录下的声音", "右脚按一下开启自动播放", "右脚按两下开始录音"} {
		if q, d := controls.conflict(s); d == "" || !strings.Contains(s, q) {
			t.Errorf("miss %s %s", s, q)
		}
	}
	for _, s := range []string{"按在大象左脚掌两次。大象无儿歌响起，仅有极轻微的电子提示音。", "左脚两下录下妈妈唱的儿歌", "左脚按两下启动录音，妈妈对它说话。", "右脚一次播放儿歌，再按两下进入自动播放", "双击右脚掌，儿歌自动循环播放", "左脚按两下录音，不要回放", "左脚按一下，手指松开。", "不要双击左脚回放", "右手轻按左脚掌两次开始录音", "右脚按一下播放儿歌，左脚按两下录音"} {
		if _, d := controls.conflict(s); d != "" {
			t.Errorf("%s %s", s, d)
		}
	}
	binding := viralUsageBinding(VideoReplicationParameters{Viral: opt}, VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: ViralInsight{UsageSteps: []string{"【可见】左脚按两下回放", "【用户】左脚按两下录音"}}}})
	if strings.Contains(binding, "回放") || !strings.Contains(binding, "右脚按两下→自动播放") {
		t.Fatal(binding)
	}
	verdict, err := (&Service{}).reviewStudio(context.Background(), ecommerceProviderConfig{}, "", "", viralStudioStory{Plot: "双击左脚回放录音"}, newViralProductRules(opt, ViralInsight{}))
	if err != nil || len(verdict.Blockers) == 0 {
		t.Fatal(verdict, err)
	}
	s := ViralScript{Shots: []ViralScriptShot{{Visual: "妈妈拿出玩具"}, {Visual: "双击左脚回放"}}}
	if err := (&Service{}).reviewViralScript(context.Background(), ecommerceProviderConfig{}, "", opt, ViralInsight{}, nil, s); err == nil || !strings.Contains(err.Error(), "镜头2") {
		t.Fatal(err)
	}
	opt = &ViralPlanOptions{}
	rules := viralConfirmedControls(opt, ViralInsight{UsageSteps: []string{"【用户】长按电源键开机", "【推测】单击左键切歌"}})
	if len(rules) != 1 {
		t.Fatal(rules)
	}
	if _, d := rules.conflict("长按电源按钮关机"); d == "" {
		t.Fatal(rules)
	}
}
func TestViralProductEvidencePriority(t *testing.T) {
	steps := viralUsageSteps([]string{"【推测】能回放", "【用户】左脚按两下录音"}, []string{"【可见】手触脚掌"}, false)
	if len(steps) != 2 || !strings.Contains(steps[0], "录音") || !strings.Contains(steps[1], "手触") {
		t.Fatal(steps)
	}
	s := ViralScript{ProductClarity: &ViralProductClarity{Identity: "毛绒玩具", Usage: "左脚两下回放", Proof: "第5镜回放"}, Shots: []ViralScriptShot{{Start: 0, End: 3, Visual: "左脚两下录音"}}}
	p := viralFittedScriptPrompt(s, nil, 0, 3)
	if strings.Contains(p, "回放") || !strings.Contains(p, "录音") {
		t.Fatal(p)
	}
}
func TestStudioProductSelection(t *testing.T) {
	c := studioContest{Ideas: make([]studioIdea, 5)}
	for i := range c.Ideas {
		c.Ideas[i].Seconds = 45
	}
	grades := []studioGrade{
		{[]int{20, 20, 15, 15, 3, 10, 5, 5}, true, "只有剧情"},
		{[]int{20, 20, 15, 15, 10, 6, 5, 5}, true, "功能错配"},
		{[]int{10, 20, 15, 15, 10, 10, 5, 5}, true, "开场空镜"},
		{[]int{20, 20, 15, 15, 8, 9, 5, 5}, true, "一般"},
		{[]int{18, 16, 12, 12, 10, 10, 4, 4}, true, "具体优势推动反转"},
	}
	if c.winner(grades, 45) != 4 {
		t.Fatal("product priority")
	}
	grades[3].Verified = false
	grades[4].Verified = false
	if c.winner(grades, 45) != -1 {
		t.Fatal("passing total cannot override product or hook")
	}
}
