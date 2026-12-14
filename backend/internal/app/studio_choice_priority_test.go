package app

import (
	"strings"
	"testing"
)

func TestStudioAcrossProductsKeepsChoice(t *testing.T) {
	svc := &Service{}
	auto := true
	v := &ViralPlanOptions{Mode: "studio", StudioFlow: true, AutoMatch: &auto, Supplement: "私有想法", ContentType: "测评", FilmingMethod: "桌拍", VideoStyle: "微距", ProductEntryPace: "early", StudioChoices: viralStudioChoices{Creative: "palace-product", Hook: "contrast", Style: "natural-7", Skill: "science-commerce"}}
	p := VideoReplicationParameters{Workspace: "script", Viral: v, TargetSeconds: 30}
	for _, name := range []string{"积木玩具", "服装", "洗发水", "头戴耳机", "陶瓷香插"} {
		p.ProductName = name
		ctx, err := svc.viralStudioChoiceContext(p)
		if err != nil {
			t.Fatal(err)
		}
		hint := svc.viralStudioSearchStyleHint(p)
		q, cross := studioGeneralQueries(v, "抖音", hint)
		for _, label := range []string{"宫斗商品短剧", "第一帧反差", "晨间窗边", "科普带货"} {
			for _, field := range []string{ctx, q, cross} {
				if !strings.Contains(field, label) || strings.Contains(field, "私有想法") {
					t.Fatalf("%s missing %s or leaked user data", name, label)
				}
			}
		}
		for _, s := range []string{"桌拍", "测评", "微距", "产品出场=early"} {
			if !strings.Contains(ctx, s) {
				t.Fatal(s)
			}
		}
		if !strings.Contains(studioSelectedRhythm(p), "无口播") {
			t.Fatal(name)
		}
	}
	v.StudioChoices = viralStudioChoices{Style: "science-commerce"}
	q, cross := studioGeneralQueries(v, "抖音", svc.viralStudioSearchStyleHint(p))
	if strings.Contains(q+cross, "反转") || strings.Contains(q+cross, "短剧") {
		t.Fatal(q, cross)
	}
	v.StudioChoices.Skill = "removed-choice"
	if _, e := svc.viralStudioChoiceContext(p); e == nil {
		t.Fatal("invalid skill silently ignored")
	}
}
func TestStudioDirectionCache(t *testing.T) {
	svc, _, _, _ := creationTestService(t)
	p := VideoReplicationParameters{Workspace: "script", Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true}}
	sig := func() string { return svc.viralProductAnalysisSignature(p, nil, "vision") }
	initial := sig()
	p.Viral.FilmingMethod = "桌拍"
	shot := sig()
	p.Viral.ContentType = "开箱"
	if initial == shot || shot == sig() {
		t.Fatal("different user selections shared a cache key")
	}
}
