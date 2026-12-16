package app

import (
	"encoding/json"
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func physicalSamplePlan(cut int, view, base, part, action string) replicationPhysicalPlan {
	return replicationPhysicalPlan{Cut: cut, SourceView: view, View: view, Support: base, Parts: part, Action: action, Effect: "none", Fit: "matched"}
}

func TestVideoReplicationPhysicalCategories(t *testing.T) {
	for _, tc := range []struct{ name, view, base, part, action string }{
		{"餐椅", "斜前", "椅腿稳定落地", "靠背在坐垫后侧", "人物坐下后双脚着地"},
		{"抽屉柜", "正面", "底座贴地承重", "抽屉在两侧滑轨内", "手握把手水平拉出抽屉"},
		{"折叠灯", "左侧", "底座贴紧桌面", "灯臂上下段以铰链相连", "绕关节调节照射角度"},
		{"转动玩具", "转动", "掌心承托底板", "两侧车轮固定于轮轴", "双手从正面转到背面"},
		{"曲奇", "俯视", "指尖轻夹饼干", "圆形脆边断开", "掰开后两半分别留在手中"},
		{"液体洗涤剂", "右侧", "握住壶侧手柄", "旋盖取下露出壶嘴", "壶嘴向下倾倒后回正"},
		{"手袋", "斜后", "肩带压在右肩", "袋身与扣环相连", "袋身在右胯外侧随步伐摆动"},
		{"冷门器物", "局部", "下缘卡入支架", "弧形边缘与底板连接", "手指沿边缘滑动后收回"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			one := 1
			s := VideoReplicationStructureSegment{Index: 1, Presence: "hero", Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: tc.base, Result: tc.action}}, Physical: []replicationPhysicalPlan{physicalSamplePlan(1, tc.view, tc.base, tc.part, tc.action)}}
			v := VideoReplicationVideoAnalysis{DurationMs: 3000, Shots: []VideoReplicationSourceShot{{EndMs: 3000, SourceView: tc.view}}}
			a := &VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{v}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{s}}}
			b := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 3000}}}
			for _, id := range []string{videoReplicationNativeShotID, "shot_0"} {
				text, err := replicationPhysicalTimeline(a, b, videoReplicationTarget{shotID: id})
				if err != nil || !strings.Contains(text, "0.000–3.000秒") || !strings.Contains(text, tc.part) || !strings.Contains(text, tc.action) {
					t.Fatal(text, err)
				}
			}
			cuts := replicationCuts(v, 0, 3000)
			for _, edit := range []func(*replicationPhysicalPlan){
				func(p *replicationPhysicalPlan) { p.Fit = "unknown" },
				func(p *replicationPhysicalPlan) { p.Support = "无法确认" },
				func(p *replicationPhysicalPlan) { p.Parts = "无" },
				func(p *replicationPhysicalPlan) { p.View = "对面" },
				func(p *replicationPhysicalPlan) { p.SourceView = "仰视" },
				func(p *replicationPhysicalPlan) { p.Effect = "projection" },
				func(p *replicationPhysicalPlan) { p.Action = "@图片1" },
			} {
				bad := s
				bad.Physical = append([]replicationPhysicalPlan{}, s.Physical...)
				edit(&bad.Physical[0])
				if validatePhysicalSegment(&bad, cuts) == nil {
					t.Fatal(bad)
				}
			}
		})
	}
}

func TestVideoReplicationPhysicalSubmissionRejectsMissingProduct(t *testing.T) {
	one := 1
	v := VideoReplicationVideoAnalysis{DurationMs: 4500, Shots: []VideoReplicationSourceShot{{EndMs: 4500, SourceView: "正面"}}}
	s := VideoReplicationStructureSegment{Index: 1, Presence: "hero", Placements: []replicationPlacement{{Cut: 1, Target: "product", State: "visible", Count: &one, At: "门边", Result: "手握把手"}, {Cut: 1, Target: "model", State: "visible", Count: &one, At: "门边", Result: "开门"}}, Physical: []replicationPhysicalPlan{physicalSamplePlan(1, "正面", "底座贴地", "柜门铰链在左侧", "拉住把手打开柜门")}}
	for _, mode := range []string{"combination", "product", "precise-product"} {
		p := VideoReplicationParameters{ReplaceMode: mode, Auto: true}
		project := &model.VideoReplicationProject{VideoType: "product,model"}
		if mode != "combination" {
			project.VideoType = "product"
			s.Placements = s.Placements[:1]
		}
		a := VideoReplicationAnalysis{MediaDigest: videoReplicationAnalysisDigest(nil, p), Videos: []VideoReplicationVideoAnalysis{v}, Structure: &VideoReplicationStructure{Skills: replicationSkillTrace(project.VideoType, p), Segments: []VideoReplicationStructureSegment{s}}}
		board := &VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 4500}}}
		check := func() error {
			raw, _ := json.Marshal(a)
			project.AnalysisJSON = string(raw)
			return checkReplicationPhysicalSubmission(project, p, board, nil)
		}
		if err := check(); err != nil {
			t.Fatal(err)
		}
		board.Shots[0].SourceEndMs = 3300
		if check() == nil {
			t.Fatal("accepted shortened shot")
		}
		board.Shots[0].SourceEndMs = 4500
		a.Structure.Segments[0].Physical = nil
		if check() == nil {
			t.Fatal("accepted legacy structure")
		}
		a.Structure.Segments[0].Placements = s.Placements[1:]
		if check() == nil {
			t.Fatal("accepted missing target")
		}
	}
}
