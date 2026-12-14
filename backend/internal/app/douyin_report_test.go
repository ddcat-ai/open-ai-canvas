package app

import (
	"encoding/json"
	"testing"
)

const douyinReportFixture = `{
 "insight":"只买一小块，摊主也会专门处理吗？",
 "audience":"可能吸引想买一人份又怕麻烦的人",
 "payoff":"最后展示分装结果","reuse":"把小份量放在第一镜，再展示服务细节","limit":"不能仅凭画面保证完全无刺",
 "comments":"不应显示",
 "moments":[
 {"at":0,"label":"亮出小份量","visual":"水流冲过鱼块","subtitle":"买一小截鱼也能做无骨","speech":"未知","why":"买得少，要求却细。观众会想看摊主究竟怎么处理这一小块鱼。"},
 {"at":65,"label":"展示细节","visual":"手指沿鱼肉移动","why":"能看清处理的范围"},
 {"at":145,"label":"交付","visual":"一袋鱼片递出","why":"让人看到一人份的实际分量"}],
 "setting":"侧光下的鱼摊，蓝托盘在画面右下","continuity":"保持蓝色托盘朝向",
 "shots":[
 {"seconds":3,"camera":"近景平视固定","action":"将一块鱼放上蓝盘","voice":"就这一小块？","audio":"托盘轻响"},
 {"seconds":4,"camera":"俯拍固定","action":"沿鱼肉表面检查","audio":"手套摩擦声"},
 {"seconds":4,"camera":"侧面近景跟拍","action":"鱼片依次码入盒中","audio":"盒底轻响"},
 {"seconds":4,"camera":"中景固定","action":"盖好盒子递给顾客","audio":"盒盖扣合声"}]
}`

func TestDouyinReportValidation(t *testing.T) {
	for name, mutate := range map[string]func(*douyinReport){
		"missing opening": func(r *douyinReport) { r.Moments[0].At = nil },
		"duplicate":       func(r *douyinReport) { *r.Moments[1].At = 0 },
		"past end":        func(r *douyinReport) { *r.Moments[2].At = 147 },
		"no ending":       func(r *douyinReport) { *r.Moments[2].At = 70 },
		"missing visual":  func(r *douyinReport) { r.Moments[0].Visual = "原片中未能确认" },
		"no reason":       func(r *douyinReport) { r.Moments[1].Why = " " },
		"missing camera":  func(r *douyinReport) { r.Shots[1].Camera = "" },
		"short":           func(r *douyinReport) { r.Shots[1].Seconds = 3 },
		"too much dialogue": func(r *douyinReport) {
			r.Shots[0].Voice = "我想知道这么一小块鱼到底能不能帮我处理一下"
		},
		"no boundary": func(r *douyinReport) { r.Limit = "" },
	} {
		t.Run(name, func(t *testing.T) {
			var report douyinReport
			if err := json.Unmarshal([]byte(douyinReportFixture), &report); err != nil || !report.prepare(147000) || report.Moments[0].Speech != "" {
				t.Fatal("invalid fixture", err)
			}
			mutate(&report)
			if report.prepare(147000) {
				t.Fatal("accepted invalid report")
			}
		})
	}
}
