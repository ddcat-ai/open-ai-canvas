package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVideoReplicationProductReviewEvidence(t *testing.T) {
	check := videoReplicationProductReviewCheck(videoReplicationProductReviewResult{Compared: true, Issues: []videoReplicationProductIssue{{Start: 33.2, End: 38, Evidence: "冲洗镜头仍出现原商品的刀头"}}}, 40768)
	if check.Status != "warn" || !strings.Contains(check.Detail, "33.2–38.0 秒") {
		t.Fatalf("lost the timestamped residual warning: %+v", check)
	}
	check = videoReplicationProductReviewCheck(videoReplicationProductReviewResult{Compared: true, Issues: []videoReplicationProductIssue{{Start: 33.2, End: 53, Evidence: "旧包装"}}}, 40768)
	if check.Status != "skipped" {
		t.Fatalf("accepted evidence beyond the clip: %+v", check)
	}
	check = videoReplicationProductReviewCheck(videoReplicationProductReviewResult{Compared: true, Issues: []videoReplicationProductIssue{}}, 40768)
	if check.Status != "review" {
		t.Fatalf("limited samples should not certify the output: %+v", check)
	}
}

func TestVideoReplicationNarrationPreservesReplacementInstruction(t *testing.T) {
	prompt := videoReplicationWithVoicePrompt("逐镜换成新商品", "正常展示新商品", 0, nil, videoReplicationSound{Edit: true, Narration: true}, videoReplicationPromptBudget{limit: 4000, runes: true})
	if !strings.Contains(prompt, "逐镜换成新商品") || !strings.Contains(prompt, "画面按本段替换要求执行") || strings.Contains(prompt, "延续原片的商品") {
		t.Fatalf("narration displaced the replacement: %s", prompt)
	}
}

func TestVideoReplicationProductReviewSheets(t *testing.T) {
	bin, err := renderFfmpegBinary()
	if err != nil {
		t.Skip(err)
	}
	media := os.Getenv("CANVAS_REPLICATION_REVIEW_FIXTURE")
	if media == "" {
		t.Skip("local comparison fixture is unavailable")
	}
	for _, name := range []string{"source.mp4", "replica.mp4"} {
		images, err := videoReplicationReviewSheets(context.Background(), bin, filepath.Join(media, name), 0, 40768, 4)
		if err != nil || len(images) != 4 {
			t.Fatalf("%s: expected four contact sheets, got %d, %v", name, len(images), err)
		}
	}
}
