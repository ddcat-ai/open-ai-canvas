package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The upload path must accept the exact package we hand to operators, so the
// shipped ZIP is part of the test fixtures instead of a hand-built map.
func TestStoryboardSkillPackageArchive(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "storyboard-assistant-5.1.zip"))
	if err != nil {
		t.Fatal(err)
	}
	archive, err := archiveFromZip(data, "")
	if err != nil {
		t.Fatalf("upload parser rejected the package: %v", err)
	}
	if archive.Metadata.Name != "分镜助手 5.1 · 短剧" {
		t.Fatalf("name = %q", archive.Metadata.Name)
	}
	if !strings.Contains(archive.Metadata.Description, "See Dance 2.0") {
		t.Fatalf("description = %q", archive.Metadata.Description)
	}
	if archive.Metadata.Version != "" && archive.Metadata.Version != "5.1.0" {
		t.Fatalf("version = %q", archive.Metadata.Version)
	}
	want := []string{
		"SKILL.md",
		"cards/连续性检查表.md",
		"cards/镜头与节奏.md",
		"cards/禁忌与改写.md",
		"cards/示例-同场拆两段.md",
	}
	for _, path := range want {
		if _, ok := archive.Files[path]; !ok {
			t.Errorf("archive is missing %s", path)
		}
	}
	if archive.ContentHash == "" || archive.TotalBytes <= 0 {
		t.Fatal("archive must expose a content hash and total size")
	}
}
