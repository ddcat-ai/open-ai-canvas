package app

import (
	"strings"
	"testing"
)

func TestVideoReplicationIdentity(t *testing.T) {
	p := VideoReplicationParameters{ReplaceMode: "product", SubjectHint: "跳跳松鼠"}
	board := VideoReplicationStoryboard{SourceLook: "黄色鸭子", NewSubject: "红棕松鼠", Shots: []VideoReplicationShot{{ID: "a", ProductSource: "0-18秒叼咬"}}}
	refs := []map[string]string{{"category": "product_image"}, {"category": "product_image"}}
	prompt := videoReplicationEditPrompt("product", p, board.Shots[0], board, "", refs) + videoReplicationProductCoverage("product", p, board, "a", refs)
	for _, v := range []string{"黄色鸭子", "红棕松鼠", "眼睛", "尾巴", "遮挡后重现", "@图片2"} {
		if !strings.Contains(prompt, v) {
			t.Fatal(v, prompt)
		}
	}
	if strings.Contains(prompt, "跳跳松鼠") {
		t.Fatal(prompt)
	}
	p.SubjectHint = "鸭子"
	if resolvedProductTarget(p, board).SubjectHint != "鸭子" {
		t.Fatal("explicit scope lost")
	}
}
