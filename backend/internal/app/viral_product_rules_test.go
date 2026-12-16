package app

import (
	"context"
	"strings"
	"testing"
	"yingce/backend/internal/viraldirector"
)

func TestViralAnyCategoryUsage(t *testing.T) {
	for _, tc := range []struct{ name, correct, wrong string }{
		{"冲饮", "先倒水，再加粉", "先加粉，再倒水"},
		{"精华", "先清洁，再涂抹", "先涂抹再清洁"},
		{"夹克", "先套袖子，再拉拉链", "先拉拉链，再套袖子"},
		{"置物架", "向下推入卡扣", "向上推入卡扣"},
		{"便携杯", "逆时针旋开杯盖", "顺时针旋开杯盖"},
		{"相机", "向右拨动锁扣", "向左拨动锁扣"},
		{"体验服务", "先预约，再签到", "先签到，再预约"},
		{"未收录新品", "先接好甲件，再移除乙件", "先移除乙件，再接好甲件"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := &ViralPlanOptions{StudioFlow: true, Supplement: tc.correct}
			in := ViralInsight{Name: tc.name, UsageSteps: []string{"【推测】" + tc.wrong, "【用户】" + tc.correct}}
			r := newViralProductRules(o, in)
			for _, s := range []string{tc.correct, "不要" + tc.wrong, "错误演示：" + tc.wrong} {
				if _, reason := r.conflict(s); reason != "" {
					t.Fatal(s, reason)
				}
			}
			verdict, err := (&Service{}).reviewStudio(context.Background(), ecommerceProviderConfig{}, "", "", viralStudioStory{Plot: "镜头推进。" + tc.wrong + "。"}, r)
			if err != nil || len(verdict.Blockers) != 1 {
				t.Fatal(err, verdict)
			}
			script := ViralScript{Shots: []ViralScriptShot{{Visual: "开场"}, {Visual: "她" + tc.wrong + "。"}}}
			if issues := r.checkShots(script); len(issues) != 1 || issues[0].Shot != 2 || issues[0].Kind != "content" {
				t.Fatal(issues)
			}
			binding := viralUsageBinding(VideoReplicationParameters{Viral: o}, VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: in}})
			if strings.Contains(binding, tc.wrong) || !strings.Contains(binding, tc.correct) {
				t.Fatal(binding)
			}
		})
	}
}

func TestViralVisualProofWithoutButtons(t *testing.T) {
	for _, feature := range []string{"袖口的双层走线", "耳环侧面镂空", "饼干切面有坚果碎", "座椅靠背弧形"} {
		in := ViralInsight{Features: []string{"【可见】" + feature, "【推测】按下按钮自动发光"}}
		binding := viralUsageBinding(VideoReplicationParameters{Viral: &ViralPlanOptions{StudioFlow: true}}, VideoReplicationAnalysis{Viral: &ViralPlanAnalysis{Insight: in}})
		if strings.Contains(binding, "按下") || strings.Contains(binding, "按法") || strings.Contains(binding, "自动发光") || !strings.Contains(binding, feature) {
			t.Error(binding)
		}
	}
	for id, format := range viraldirector.Formats {
		if format.Scene != "电商带货" {
			continue
		}
		opts := &ViralPlanOptions{Format: id}
		if !viralSelling(opts) || !strings.Contains(viralProductClarityRule(opts), studioProductFirst) || !strings.Contains(viralProductClarityReview(opts), studioProductFirst) {
			t.Errorf("missed format %s", id)
		}
	}
}

func TestViralSameProductEvidencePriority(t *testing.T) {
	in := ViralInsight{UsageSteps: []string{"【可见】先扣上盖子，再插入吸管", "【推测】逆时针旋开底座"}}
	o := &ViralPlanOptions{Supplement: "先插入吸管，再扣上盖子。"}
	r := newViralProductRules(o, in)
	if len(r.steps) != 0 || !strings.Contains(r.instruction(), "先插入吸管，再扣上盖子") {
		t.Fatal(r)
	}
	if _, issue := r.conflict("顺时针旋开底座"); issue != "" {
		t.Fatal(issue)
	}
	if _, issue := r.conflict("先扣上盖子，再插入吸管"); issue == "" {
		t.Fatal("missing contradiction")
	}
}
