package app

import (
	"fmt"
	"regexp"
	"strings"

	"yingce/backend/internal/model"
)

var (
	guideStationaryCamera = regexp.MustCompile(`固定机位|固定镜头|静止镜头|固定拍摄|静态机位|机位固定|镜头固定|无运镜|^固定$|^静止$`)
	guideCameraMotion     = regexp.MustCompile(`推近|推进|拉远|摇移|移动|平移|跟拍|手持|晃动|变焦|运镜切换|转动|缩放|不固定`)
	guideProjector        = regexp.MustCompile(`投影仪|投影机|投影灯|投射仪|投影玩具`)
	guideStationaryBody   = regexp.MustCompile(`静置|静止|固定不动|保持不动|原地不动|位置不变|始终位于|固定在|稳放`)
	guideNearEdge         = regexp.MustCompile(`底部|下缘|下沿|底边|画面下方|近景下方`)
	guideUnstable         = regexp.MustCompile(`(?:机身|投影仪|投影机|投影灯|设备|玩具|商品)[^，；。]{0,12}(?:被挡|被遮|移动|滑动|拿起|转动|移出|转向|晃动)|(?:遮住|挡住|遮挡|操作|手持|拿起|移动|触摸|按下|推开)[^，；。]{0,8}(?:机身|投影仪|投影机|投影灯|设备|玩具|商品)|(?:多|两|二|三|[2-9])(?:个|台|件|只)(?:投影|设备|玩具)|无法确认|不确定`)
)

func replicationProjectorGuide(project *model.VideoReplicationProject, p VideoReplicationParameters, startMs, sourceMs int64) string {
	if project == nil || project.VideoType != VideoReplicationTypeProduct || p.ReplaceMode != "product" || p.Viral != nil || p.ViralSource != "" || p.Dance || strings.TrimSpace(project.Prompt) != "" || len(p.Regions) != 0 || p.TargetTrackingID != "" || p.RegionTarget != "" || startMs < 0 || sourceMs <= 0 {
		return ""
	}
	a, b := videoReplicationSavedAnalysis(project), videoReplicationStoryboard(project)
	if a == nil || len(a.Videos) != 1 || a.Structure == nil || b == nil || len(b.Shots) != len(a.Structure.Segments) || len(b.Shots) == 0 {
		return ""
	}
	v := a.Videos[0]
	if startMs >= v.DurationMs || sourceMs > v.DurationMs-startMs || v.Width < 128 || v.Height < 128 {
		return ""
	}
	var end int64
	for _, sh := range v.Shots {
		if sh.StartMs < end || sh.EndMs <= sh.StartMs || sh.EndMs > v.DurationMs {
			return ""
		}
		end = sh.EndMs
	}
	var filters []string
	end = 0
	for i, shot := range b.Shots {
		seg := a.Structure.Segments[i]
		if seg.Index != i+1 || shot.SourceStartMs != end || shot.SourceEndMs <= end {
			return ""
		}
		end = shot.SourceEndMs
		cuts := replicationCuts(v, shot.SourceStartMs, end)
		for _, c := range cuts {
			left, right := max(startMs, c.Start), min(startMs+sourceMs, c.End)
			if left >= right || c.RequiredKind != "projection" || c.View != "away" || (c.SourceView != "背面" && c.SourceView != "斜后") {
				continue
			}
			if !projectorGuidePlan(seg, c) {
				continue
			}
			for _, sh := range v.Shots {
				if sh.StartMs > c.Start || sh.EndMs < c.End || !projectorGuideEvidence(sh) {
					continue
				}
				if len(filters) == 2 {
					return ""
				}
				filters = append(filters, projectorGuideFilter(sh.ProjectorBox, left-startMs, right-startMs, len(filters)))
			}
		}
	}
	if end != v.DurationMs {
		return ""
	}
	return strings.Join(filters, ",")
}

func projectorGuidePlan(seg VideoReplicationStructureSegment, c replicationCut) bool {
	var visible, functions, physical int
	for _, r := range seg.Placements {
		if r.Cut != c.Cut {
			continue
		}
		if r.Target != VideoReplicationTypeProduct || r.State != "visible" || r.Count == nil || *r.Count != 1 || !physicalEvidence(r.Result) || r.At == "" || r.At == "无" || guideUnstable.MatchString(r.At+"；"+r.Result) {
			return false
		}
		visible++
	}
	for _, f := range seg.Functions {
		if f.Cut != c.Cut {
			continue
		}
		if f.Kind != "projection" || f.Exception != "" || !physicalEvidence(f.Axis) || !replicationEndpointEvidence(f.Origin) || !replicationEndpointEvidence(f.Area) || !physicalEvidence(f.Result) || replicationFunctionConflict(f.Kind, f.Result) || replicationDifferentAxis.MatchString(f.Axis+"；"+f.Origin) {
			return false
		}
		functions++
	}
	for _, p := range seg.Physical {
		if p.Cut != c.Cut {
			continue
		}
		if p.SourceView != c.SourceView || p.View != c.SourceView || p.Effect != "projection" || p.Fit != "matched" && p.Fit != "adapted" || !physicalEvidence(p.Support) || !physicalEvidence(p.Parts) || !physicalEvidence(p.Action) || guideUnstable.MatchString(p.Support+"；"+p.Action) {
			return false
		}
		physical++
	}
	return visible == 1 && functions == 1 && physical == 1
}

func projectorGuideEvidence(sh VideoReplicationSourceShot) bool {
	b := sh.ProjectorBox
	if len(b) != 4 || b[0] < 0 || b[1] < 560 || b[2] > 1000 || b[3] > 1000 || b[3] < 750 {
		return false
	}
	width, height := b[2]-b[0], b[3]-b[1]
	if width < 50 || height < 45 || width > 420 || height > 340 || width*height > 95000 {
		return false
	}
	text := strings.Join([]string{sh.ProductDisplay, sh.Composition, sh.Action, sh.PersonAction}, "；")
	return guideStationaryCamera.MatchString(sh.Camera) && !guideCameraMotion.MatchString(sh.Camera) && guideProjector.MatchString(text) && guideStationaryBody.MatchString(sh.ProductDisplay+"；"+sh.Action) && strings.Contains(text, "前景") && guideNearEdge.MatchString(text) && !guideUnstable.MatchString(text) && !replicationHiddenProduct.MatchString(text)
}

// Use input dimensions after decoder autorotation. Snap inward to chroma
// boundaries, so every modified sample lies within the verified box. Use
// only spatial operations: no temporal freeze or synthetic placeholder.
func projectorGuideFilter(box []int, from, to int64, index int) string {
	x := fmt.Sprintf("2*ceil(iw*%d/2000)", box[0])
	y := fmt.Sprintf("2*ceil(ih*%d/2000)", box[1])
	width := fmt.Sprintf("2*floor(iw*%d/2000)-%s", box[2], x)
	height := fmt.Sprintf("2*floor(ih*%d/2000)-%s", box[3], y)
	main, part := fmt.Sprintf("guidebase%d", index), fmt.Sprintf("guidelocal%d", index)
	return fmt.Sprintf("split=2[%s][%s];[%s]crop=w=%s:h=%s:x=%s:y=%s,boxblur=lr='min(18,min(w,h)/12)':lp=2:cr='min(9,min(cw,ch)/12)':cp=2,hue=s=0.18[%ssoft];[%s][%ssoft]overlay=x=%s:y=%s:enable='gte(t,%.3f)*lt(t,%.3f)'", main, part, part, width, height, x, y, part, main, part, strings.ReplaceAll(x, "iw", "main_w"), strings.ReplaceAll(y, "ih", "main_h"), float64(from)/1000, float64(to)/1000)
}
