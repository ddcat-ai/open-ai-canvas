package ecommercecatalog

import "testing"

func TestPetToyLeafMethodsKeepSpeciesAndFidelity(t *testing.T) {
	for _, tc := range []struct{ id, scene, boundary string }{
		{"ap-2-2-5", "猫咪", "猫薄荷"},
		{"ap-2-3-7", "犬只", "抗撕咬"},
	} {
		node, ok := Lookup(tc.id)
		if !ok {
			t.Fatal("missing taxonomy leaf", tc.id)
		}
		method := Method(node)
		if method.Playbook.ID != tc.id || !contains(method.Playbook.Scene, tc.scene) || !contains(method.Playbook.Focus, tc.boundary) {
			t.Fatalf("wrong pet toy method: %+v", method)
		}
	}
}

func TestCompleteHierarchyHasBilingualPathsAndAnApplicableMethod(t *testing.T) {
	meta := Metadata()
	all := All()
	if meta.Nodes != 64292 || len(all) != meta.Nodes || meta.Roots != 26 || meta.Leaves != 50427 {
		t.Fatalf("incomplete catalog: %+v", meta)
	}
	roots, leaves := 0, 0
	for _, node := range all {
		if node.Name == "" || node.NameEn == "" || node.Path == "" || node.PathEn == "" {
			t.Fatal("translation/path missing", node.ID)
		}
		if node.ParentID == "" {
			roots++
		} else if p, ok := Lookup(node.ParentID); !ok || p.Depth+1 != node.Depth || p.RootID != node.RootID {
			t.Fatal("broken ancestry", node.ID)
		}
		if node.Children == 0 {
			leaves++
		}
		m := Method(node)
		if m.Playbook.ID == "" || m.Playbook.Scene == "" || m.Playbook.Focus == "" || m.Playbook.Typography == "" || m.Playbook.Story == "" || m.Playbook.HeroStyle == "" {
			t.Fatal("unrouted category", node.ID)
		}
		if fit := m.Playbook.BuyerShareFit(); fit != "recommended" && fit != "optional" && fit != "avoid" {
			t.Fatalf("invalid buyer share fit %q for %s", fit, node.ID)
		}
	}
	for _, tc := range []struct{ query, wantFit string }{
		{"头戴式耳机", "recommended"},
		{"母婴用品", "recommended"},
		{"儿童玩具", "recommended"},
		{"精华液", "recommended"},
		{"连衣裙", "recommended"},
		{"工业设备", "avoid"},
		{"五金工具", "avoid"},
	} {
		m := Resolve(tc.query)
		if got := m.Playbook.BuyerShareFit(); got != tc.wantFit {
			t.Fatalf("%s buyer share fit = %q, want %q (playbook=%s)", tc.query, got, tc.wantFit, m.Playbook.ID)
		}
	}
	if roots != 26 || leaves != 50427 || len(LevelTwo()) != 220 {
		t.Fatal("hierarchy counts drifted", roots, leaves)
	}
}

func TestProductMatchingDistinguishesIndustriesAndSubcategories(t *testing.T) {
	for _, tc := range []struct{ name, root, group string }{
		{"白色智能马桶", "ha", "bathroom"}, {"玻璃精华液", "hb", "beauty"}, {"清透洗面奶", "hb", "beauty"},
		{"智能家电", "hg", "appliance"}, {"智能扫地机器人", "hg", "appliance"},
		{"便携榨汁机", "hg", "appliance"}, {"实验室搅拌机", "bi", "industrial"}, {"混凝土搅拌机", "bi", "industrial"}, {"面包", "fb", "food"}, {"宠物牙刷", "ap", "pet"}, {"牙刷", "hb", "health"}, {"轮胎", "vp", "automotive"}, {"软件", "so", "software"}, {"汽车维修服务", "se", "service"}, {"办公文具", "os", "office"}, {"连衣裙", "aa", "apparel"},
	} {
		m := Resolve(tc.name)
		if m.Node.RootID != tc.root || m.Group != tc.group {
			t.Errorf("%s routed to %s/%s (%s)", tc.name, m.Node.RootID, m.Group, m.Node.Path)
		}
	}
	for alias, id := range aliases {
		if _, ok := Lookup(id); !ok {
			t.Errorf("alias %s points at missing %s", alias, id)
		}
	}
	unknown := Resolve("unmatched-xyz-000")
	if unknown.Confidence != "unclassified" {
		t.Fatal("unknown product forced into a category", unknown)
	}
}

func TestScriptContextUsesResolvedPlaybookAndSafeBoundaries(t *testing.T) {
	match := Resolve("便携榨汁机")
	context := ScriptContext(match)
	for _, want := range []string{"全品类电商剧本执行路由", "厨房", "镜头重点", "不是商品事实", "最短时长"} {
		if !contains(context, want) {
			t.Fatalf("script context missing %q: %s", want, context)
		}
	}
}

func contains(value, want string) bool {
	for i := 0; i+len(want) <= len(value); i++ {
		if value[i:i+len(want)] == want {
			return true
		}
	}
	return false
}
