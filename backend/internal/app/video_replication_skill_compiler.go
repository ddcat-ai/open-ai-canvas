package app

import (
	"strings"
	"yingce/backend/internal/model"
)

// The source edit, subject binding and per-cut actions are mandatory. Do not
// concatenate the generic director template a second time after that timeline.
func replicationSkillEdit(videoType string, p VideoReplicationParameters, shot VideoReplicationShot, b VideoReplicationStoryboard, brief string, refs []map[string]string) string {
	var parts []string
	add := func(v string) {
		if v = strings.TrimSpace(v); v != "" {
			parts = append(parts, v)
		}
	}
	add(videoReplicationUserDirective(brief, b.Changes, "@视频1"))
	add(videoReplicationReplacementCore(videoType, p, refs, true))
	add(videoReplicationBannedRule(b.Banned, "@视频1"))
	add(strings.Join(videoReplicationElementClauses(b.Elements, shot, b, refs, "@图片%d", "@视频1"), "。"))
	add(strings.Join(videoReplicationSceneEditClauses(shot.SceneEdits, "@视频1"), "。"))
	if videoReplicationHasTarget(videoType, VideoReplicationTypeProduct) {
		add(videoReplicationReferenceOnlyRule(videoReplicationEditImageTokens(refs, model.VideoReplicationAssetProductImage), b))
		if b.NewSubject == "" && b.ProductStructure != "" {
			add("商品结构：" + b.ProductStructure)
		}
	}
	if videoReplicationHasTarget(videoType, VideoReplicationTypeApparel) {
		add(videoReplicationApparelRules(videoReplicationEditImageTokens(refs, model.VideoReplicationAssetApparelImage), b, shot.Adaptation == ""))
	}
	if a := replicationTargetAction(shot.Adaptation); a != "" {
		add("按新结构完成动作：" + a)
	}
	if p.Talking {
		add("原说话时点对齐最终台词和口型。")
	}
	return strings.Join(parts, "\n")
}
