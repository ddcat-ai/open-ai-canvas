package rag

import (
	"context"
	"strings"
	"testing"

	"yingce/bridge/internal/adapters"
)

func TestLocalFolderIngestAndChineseSearch(t *testing.T) {
	dir := t.TempDir()
	cfg := adapters.RAGConfig{Enabled: true, Provider: "local_folder", LocalDirs: []string{dir}}
	if _, err := Ingest(cfg, IngestArgs{
		Title:   "女主人设卡",
		Content: "林晚星，26岁，金牌短剧编剧，性格冷静果断，随身携带黑色钢笔。",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := Search(context.Background(), cfg, SearchArgs{Query: "林晚星 钢笔", TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hits) == 0 || !strings.Contains(res.Hits[0].Snippet, "黑色钢笔") {
		t.Fatalf("expected hit containing 黑色钢笔, got %#v", res)
	}
	if strings.Contains(res.Hits[0].Source, dir) {
		t.Fatalf("source leaked absolute local path: %s", res.Hits[0].Source)
	}
}
