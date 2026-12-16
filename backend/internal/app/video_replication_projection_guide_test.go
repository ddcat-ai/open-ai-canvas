package app

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestVideoReplicationProjectorGuide(t *testing.T) {
	one := 1
	sh := VideoReplicationSourceShot{StartMs: 1000, EndMs: 2000, ProductEffect: "projection", ProjectionView: "away", SourceView: "背面", Camera: "固定机位", ProductDisplay: "投影仪静置于画面底部，向远处地板投射动画", Composition: "前景机身，投影画面填充中景", ProjectorBox: []int{375, 650, 625, 900}}
	seg := VideoReplicationStructureSegment{Index: 1, Placements: []replicationPlacement{{2, "product", "visible", &one, "前景地板", "旧外观", "原位替换为新商品"}}, Functions: []replicationFunction{{Cut: 2, Kind: "projection", Axis: "背向镜头", Origin: "前置镜头", Area: "中景地板", Result: "投射新图案"}}, Physical: []replicationPhysicalPlan{{2, "背面", "背面", "底座落地", "前置光源", "向前方投出画面", "projection", "matched"}}}
	p := VideoReplicationParameters{ReplaceMode: "product", TrimStartMs: 5000}
	get := func(sh VideoReplicationSourceShot, seg VideoReplicationStructureSegment, p VideoReplicationParameters, brief string) string {
		a := VideoReplicationAnalysis{Videos: []VideoReplicationVideoAnalysis{{Width: 320, Height: 240, DurationMs: 3000, Shots: []VideoReplicationSourceShot{{EndMs: 1000}, sh, {StartMs: 2000, EndMs: 3000}}}}, Structure: &VideoReplicationStructure{Segments: []VideoReplicationStructureSegment{seg}}}
		b := VideoReplicationStoryboard{Shots: []VideoReplicationShot{{SourceEndMs: 3000}}}
		aa, _ := json.Marshal(a)
		bb, _ := json.Marshal(b)
		return replicationProjectorGuide(&model.VideoReplicationProject{VideoType: "product", Prompt: brief, AnalysisJSON: string(aa), StoryboardJSON: string(bb)}, p, 500, 2000)
	}
	if f := get(sh, seg, p, ""); !strings.Contains(f, "gte(t,0.500)*lt(t,1.500)") || strings.HasSuffix(f, ",") {
		t.Fatal(f)
	}
	for _, change := range []func(*VideoReplicationSourceShot){
		func(s *VideoReplicationSourceShot) { s.Camera = "手持跟拍" },
		func(s *VideoReplicationSourceShot) { s.ProjectorBox = []int{0, 0, 1000, 1000} },
		func(s *VideoReplicationSourceShot) { s.ProjectorBox = nil },
		func(s *VideoReplicationSourceShot) { s.ProductDisplay += "，手遮住投影仪" },
		func(s *VideoReplicationSourceShot) { s.ProjectionView = "toward" },
	} {
		shot := sh
		change(&shot)
		if f := get(shot, seg, p, ""); f != "" {
			t.Fatal(shot, f)
		}
	}
	if get(sh, seg, p, "保留原商品") != "" || get(sh, seg, VideoReplicationParameters{ReplaceMode: "precise-product"}, "") != "" {
		t.Fatal("scope ignored")
	}
	seg.Functions[0].Exception = "取消演示"
	if get(sh, seg, p, "") != "" {
		t.Fatal("exception ignored")
	}
}

func TestVideoReplicationProjectorGuideFFmpeg(t *testing.T) {
	bin, err := renderFfmpegBinary()
	if err != nil {
		t.Skip(err)
	}
	box := []int{375, 650, 625, 900}
	guide := projectorGuideFilter(box, 250, 500, 0) + "," + projectorGuideFilter(box, 750, 1000, 1)
	run := func(filter string) []byte {
		buf, err := exec.Command(bin, "-hide_banner", "-loglevel", "error", "-nostdin", "-filter_threads", "1", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=4:d=1", "-vf", filter+",scale=320:240,setpts=PTS-STARTPTS", "-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1").CombinedOutput()
		if err != nil {
			t.Fatal(err, string(buf))
		}
		return buf
	}
	a, b := run("null"), run(guide)
	const frame = 320 * 240 * 3 / 2
	if len(a) != 4*frame || len(a) != len(b) {
		t.Fatal(len(a), len(b))
	}
	var changed [4]int
	for i, v := range a {
		if b[i] == v {
			continue
		}
		idx := i % frame
		x, y := idx%320, idx/320
		if idx >= 320*240 {
			idx = (idx - 320*240) % (160 * 120)
			x, y = 2*(idx%160), 2*(idx/160)
		}
		if x < 120 || x >= 200 || y < 156 || y >= 216 {
			t.Fatalf("outside box %d,%d", x, y)
		}
		changed[i/frame]++
	}
	if changed[0] != 0 || changed[2] != 0 || changed[1] < 300 || changed[3] < 300 {
		t.Fatal(changed)
	}
}
