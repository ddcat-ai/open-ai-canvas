package app

import (
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestVideoReplicationBodyBindingEachCut(t *testing.T) {
	a := &VideoReplicationAnalysis{Materials: []VideoReplicationMaterialProfile{
		{AssetID: "pack", Profile: map[string]any{"visualRole": "packaging"}}, {AssetID: "item", Profile: map[string]any{"visualRole": "body"}},
	}}
	refs := []map[string]string{{"category": model.VideoReplicationAssetPackagingImage, "assetId": "box"}, {"category": model.VideoReplicationAssetProductImage, "sheetAssetIds": "[\"pack\",\"item\"]"}}
	r := replicationPlacement{Target: "product", State: "visible"}
	for _, tc := range []struct {
		cut  replicationCut
		want string
	}{
		{replicationCut{display: "打开包装盒取出实物"}, "首次露出"},
		{replicationCut{SourceView: "正面", Beam: true}, "不为展示操作点侧转"},
		{replicationCut{RequiredKind: "projection"}, "边缘小机身"},
		{replicationCut{display: "家具遮挡后露出"}, "每次可见"},
	} {
		line := replicationBodyBinding(a, refs, tc.cut, r)
		if !strings.Contains(line, tc.want) || !strings.Contains(line, "@图片2编号2") || strings.Contains(line, "编号1") {
			t.Fatal(line)
		}
	}
	r.State = "surface"
	if replicationBodyBinding(a, refs, replicationCut{}, r) != "" {
		t.Fatal("printed art became a body")
	}
}

func TestVideoReplicationBodyReferenceClock(t *testing.T) {
	p := VideoReplicationParameters{Auto: true, ReplaceMode: "product", AudioMode: "keep", MaxReferenceVideos: 1, MaxReferenceAudios: 1, ReferenceMode: "reference", MaxReferenceVideoSeconds: 15}
	board := &VideoReplicationStoryboard{VoiceAdapted: true, Shots: []VideoReplicationShot{{DurationSec: 15, SourceEndMs: 15000}}}
	if canExtractReplicationVoice(p, board) || videoReplicationClipSeconds(p, 15, 0) != 15 {
		t.Fatal("the same speech must not shorten the reference")
	}
	p.AudioMode = "replace"
	if !canExtractReplicationVoice(p, board) || videoReplicationClipSeconds(p, 15, 1) != 10 {
		t.Fatal("changed uploaded voice timing")
	}
	p.AudioMode = "keep"
	board.Shots[0].DurationSec = 10
	board.Shots[0].SourceEndMs = 10000
	if !canExtractReplicationVoice(p, board) {
		t.Fatal("no need to change reference")
	}
}
