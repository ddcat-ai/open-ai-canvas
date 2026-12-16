package ecommercecatalog

import (
	"strings"
	"testing"
)

func TestDetailTopicCoverage(t *testing.T) {
	for id, topics := range detailTopics {
		if _, ok := Lookup(id); !ok || len(strings.Split(topics, "、")) != 3 {
			t.Errorf("invalid category topics %s %s", id, topics)
		}
	}
	counts := map[int]int{}
	leaves := 0
	for _, node := range All() {
		counts[node.Depth]++
		if node.Children == 0 {
			leaves++
		}
		if node.Depth == 2 && detailTopics[node.ID] == "" {
			t.Errorf("missing topic %s", node.ID)
		}
		m := Method(node)
		got := DetailFor(m)
		if got.Topics == "" {
			t.Fatalf("missing %s", node.Path)
		}
		if node.Depth >= 2 && len(strings.Split(got.Topics, "、")) != 3 {
			t.Errorf("incomplete %s", node.Path)
		}
	}
	t.Logf("nodes %d roots %d second level %d leaves %d", len(All()), counts[1], counts[2], leaves)
}

func TestDetailRoutingWithAmbiguousNameAndIDs(t *testing.T) {
	for _, c := range []struct{ category, name, id string }{
		{"家具", "衣柜", "fr-4-4"}, {"美妆", "香水", "hb-3-2-8-3"}, {"宠物用品", "香水", "ap-2-26-2-4"}, {"gid://shopify/TaxonomyCategory/so-4", "电脑", "so-4"}, {"fr-22", "沙发配件", "fr-22"},
	} {
		if got := ResolveDetail(c.category, c.name); got.Node.ID != c.id {
			t.Errorf("%s %s -> %s (%s), want %s", c.category, c.name, got.Node.ID, got.Node.Path, c.id)
		}
	}
}
