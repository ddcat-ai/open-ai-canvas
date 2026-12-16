package app

import (
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

// A cut number is local to its segment. Match the original placement (the
// count pointer is retained when rows are sorted) before using its function.
func replicationPlacementMouth(a *VideoReplicationAnalysis, r replicationPlacement) bool {
	if a.Structure == nil || r.Count == nil {
		return false
	}
	for _, seg := range a.Structure.Segments {
		for _, p := range seg.Placements {
			if p.Cut != r.Cut || p.Target != r.Target || p.Count != r.Count {
				continue
			}
			for _, f := range seg.Functions {
				if f.Cut == r.Cut && f.Exception == "" && (f.Kind == "projection" || f.Kind == "light") {
					return replicationMouthOutlet(f.Origin)
				}
			}
		}
	}
	return false
}

// Resolve the final ordered image slots after packing. Bind appearances to the
// body at each cut, even when its action is a separate projected picture.
// A package classified by vision never serves as geometry for the real item.
func replicationBodyBinding(a *VideoReplicationAnalysis, refs []map[string]string, c replicationCut, r replicationPlacement) string {
	if r.State != "visible" || r.Target != VideoReplicationTypeProduct || len(refs) == 0 || a == nil {
		return ""
	}
	roles := map[string]string{}
	for _, m := range a.Materials {
		role, _ := m.Profile["visualRole"].(string)
		roles[m.AssetID] = role
	}
	var slots []string
	for i, ref := range refs {
		if ref["category"] != model.VideoReplicationAssetProductImage {
			continue
		}
		ids := videoReplicationReferenceSources(ref, "AssetIds")
		for j, id := range ids {
			if roles[id] == "packaging" || roles[id] == "card" || roles[id] == "detail" {
				continue
			}
			label := fmt.Sprintf("@图片%d", i+1)
			if len(ids) > 1 {
				label += fmt.Sprintf("编号%d", j+1)
			}
			slots = append(slots, label)
		}
	}
	if len(slots) == 0 {
		return ""
	}
	body := strings.Join(slots, "、")
	anchor := "，每次可见均为" + body + "的实物"
	switch {
	case replicationUnboxing.MatchString(c.display+"；"+r.At) && replicationPackageArt.MatchString(c.display+"；"+r.At):
		anchor = "，从开合缝隙首次露出到取出始终是" + body + "的实物，手指遮挡后仍为同款"
	case c.RequiredKind == "projection":
		anchor = "，投影设备本体逐帧换成" + body + "，边缘小机身也完整重建，投影画面另行替换"
	case c.Beam && c.SourceView == "正面":
		anchor = "，" + body + "整件正面朝镜头，保留原片位置与透视，不为展示操作点侧转机身"
	}
	anchor += "，按新品图等比还原长宽高与部件间距，随原机位透视变化，禁止套用旧轮廓压扁或拉长"
	if c.RequiredKind == "projection" || strings.Contains(c.display+r.At, "前景") {
		anchor += "，直至末帧逐个清除前景底边、角落和遮挡后重现的旧外壳，保留新品实物与原接地位置"
	}
	if (c.RequiredKind == "projection" || c.Beam) && replicationPlacementMouth(a, r) {
		anchor += "，唯一束根锁在嘴部正前方中央，随头身整件转动，侧背面按透视遮挡，胸腹和机身只接受反光，不能另起光束"
	}
	return anchor
}
