package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestVideoReplicationSkillSavedLocations(t *testing.T) {
	source := "0.0-3.3s：双手将纸盒举于头顶，盒内产品未露出。3.3-6.4s：掀开盒盖，取出商品。6.4-9.5s：置于地板，斜上方投影束增强；9.5-15.0s：前景地面投射画面，走入投影区。需移除的旧部件：按钮、包装盒与盒面插画。"
	if path := os.Getenv("REPLICATION_SKILLS_CASE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var fixture struct {
			Board struct {
				Shots []struct{ ProductSource string }
			}
		}
		if err = json.Unmarshal(data, &fixture); err != nil {
			t.Fatal(err)
		}
		if len(fixture.Board.Shots) != 1 {
			t.Fatal("expected one legacy segment")
		}
		source = fixture.Board.Shots[0].ProductSource
	}
	got := replicationSourceLocations(source)
	t.Log(got)
	for _, want := range []string{"0.0-3.3s", "头顶", "产品未露出", "3.3-6.4s", "盒盖", "6.4-9.5s", "地板", "斜上方", "投影束", "9.5-15.0s", "前景地面", "投影区", "清除旧品痕迹", "包装盒", "插画"} {
		_, rest, ok := strings.Cut(got, want)
		if !ok {
			t.Fatalf("missing or misordered %q in %s", want, got)
		}
		got = rest
	}
	for _, bad := range []string{"瓢虫", "卡通森林", "按压", "踩踏", "摆身", "黑斑", "点亮；红色"} {
		if strings.Contains(replicationSourceLocations(source), bad) {
			t.Fatalf("replayed old appearance/action %s", bad)
		}
	}
}

func TestVideoReplicationSkillLocationContext(t *testing.T) {
	raw := "0秒至2秒：左侧两瓶，右侧一瓶，部分遮挡。2–4s：后排三件，未框选右侧四瓶喷雾。4-6S：前景地面再次出现，无投影，未发光，未见明显光束。"
	got := replicationSourceLocations(raw)
	for _, want := range []string{"左侧两瓶", "右侧一瓶", "部分遮挡", "后排三件", "前景地面再次出现"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lost %s in %s", want, got)
		}
	}
	for _, bad := range []string{"四瓶", "喷雾", "光束", "投影", "发光", "包装盒", "触角"} {
		if strings.Contains(got, bad) {
			t.Fatalf("created unsupported detail %s in %s", bad, got)
		}
	}
}
