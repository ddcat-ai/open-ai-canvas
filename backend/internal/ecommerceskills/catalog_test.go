package ecommerceskills

import (
	"path"
	"strings"
	"testing"
)

func hasManaged(calls []ManagedInvocation, id string) bool {
	for _, call := range calls {
		if call.ID == id {
			return true
		}
	}
	return false
}

func TestManagedCatalogHasDistinctOfflineMethods(t *testing.T) {
	seen := map[string]bool{}
	packages, err := managedFiles.ReadDir("packages")
	if err != nil || len(packages) != 7 || len(ManagedCatalog()) != len(packages) {
		t.Fatalf("catalog and snapshots differ: %d, %d, %v", len(ManagedCatalog()), len(packages), err)
	}
	for _, skill := range ManagedCatalog() {
		source := skill.SourceURL + "/tree/" + skill.SourceRef + "/" + skill.SourceSubdir
		if seen[source] || skill.SourceRef != "main" || path.Dir(skill.SourcePath) != skill.SourceSubdir || len(skill.SourceCommit) != 40 || len(skill.SourceSHA256) != 64 || skill.License != "MIT" {
			t.Fatalf("invalid or repeated source: %s", source)
		}
		seen[source] = true
		if len([]rune(skill.Description)) < 38 || !strings.Contains(skill.Instructions, skill.Output) || !strings.Contains(skill.Instructions, skill.sections[0]) || strings.Contains(skill.Instructions, "--save") || strings.Contains(skill.Instructions, "Generate · three routes") || strings.Contains(skill.Instructions, "## 生成效果示例") {
			t.Fatalf("unusable method: %s", skill.ID)
		}
	}
}

func TestManagedSkillsRouteByImageTypeAndAdministratorPolicy(t *testing.T) {
	input := ManagedInput{Category: "apparel", ImageType: "detail", Platform: "taobao", PeopleAllowed: true}
	calls, block := SelectManaged(input, nil)
	if !hasManaged(calls, "ecom-taobao-detail-long-image") || !hasManaged(calls, "ecom-model-try-on") || !strings.Contains(block, "逐屏") {
		t.Fatalf("detail route: %+v", calls)
	}
	input.PeopleAllowed = false
	calls, _ = SelectManaged(input, map[string]bool{"ecom-taobao-detail-long-image": false})
	if hasManaged(calls, "ecom-taobao-detail-long-image") || hasManaged(calls, "ecom-model-try-on") {
		t.Fatalf("disabled or people method selected: %+v", calls)
	}
	calls, _ = SelectManaged(ManagedInput{ImageType: "white", Platform: "amazon", NoText: true}, nil)
	if len(calls) != 1 || calls[0].ID != "ecom-amazon-white-background" {
		t.Fatalf("white-image route: %+v", calls)
	}
	calls, block = SelectManaged(ManagedInput{ImageType: "poster"}, nil)
	if !hasManaged(calls, "ecom-product-shots-ad-creative") || !strings.Contains(block, "广告静帧") {
		t.Fatalf("missing still-image storyboard: %+v", calls)
	}
}
