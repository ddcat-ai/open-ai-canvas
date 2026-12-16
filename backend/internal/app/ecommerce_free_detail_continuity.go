package app

import (
	"fmt"
	"image"
	"io"
	"slices"
	"strings"

	"yingce/backend/internal/model"
)

const freeDetailWholePageMethod = `【整张长页，而非海报合集】所有品类都先设计一张连续纵向画布，images只是这张画布的交付切片，切片边界不是内容章节边界。visualStrategy说明整页背景流向、章节节奏及连续的视觉元素。按信息安排场景和图文模块，不要每段重复标题区、商品中心和底部收尾。照片可以作为完整圆角窗口嵌入连续底板，人物、商品、文字不在切线处被截断。每一屏的上下边缘约10%–14%必须做好无缝衔接处理：若是满幅实拍生活场景照（如人物通勤/居家大图），接近下边或上边时必须用柔和自然的光雾渐变无缝消融进整页共用底色（bottomJoin色值），或装入精致微圆角画框露出统一连续底色，严禁让人体、衣物、商品轮廓或实拍照片背景直愣愣顶到画面边缘被一刀切！跨章节的波浪、弧面、渐变或留白在段内自然展开，不强制每段同一装饰。bottomJoin描述上一段底边与下一段顶边共用的实际背景；段内可以换场景与色调，切线处不能重置背景。首段才开篇，末段才收束；不得把边缘安全区画成横向空白条。`

// Only include immediate neighbors (previous, current, next) so a 10–20 screen
// detail page does not drown the image model in unrelated screens' descriptions.
func freeDetailWholePagePrompt(plan model.EcommercePlan, page model.EcommercePlanTask) string {
	var out strings.Builder
	out.WriteString("【连续长页衔接】切片边界不是内容章节边界；只绘制当前段内容，不把相邻段主体重复画入本段。")
	current := -1
	for i, p := range plan.Images {
		if p.ID == page.ID {
			current = i
			break
		}
	}
	if current < 0 {
		return out.String()
	}
	fmt.Fprintf(&out, "当前交付第%d/%d段。", current+1, len(plan.Images))
	if current > 0 {
		prev := plan.Images[current-1]
		fmt.Fprintf(&out, "\n上一段（第%d段，仅用于上下衔接，不重复绘制）：%s", current, ecommerceTruncate(prev.MainVisual, 80))
	}
	fmt.Fprintf(&out, "\n当前段（第%d段）：%s", current+1, ecommerceTruncate(page.MainVisual, 100))
	if current+1 < len(plan.Images) {
		next := plan.Images[current+1]
		fmt.Fprintf(&out, "\n下一段（第%d段，仅预留自然过渡，不提前绘制）：%s", current+2, ecommerceTruncate(next.MainVisual, 80))
	}
	return out.String()
}

// Reconstruct the window from durable receipts on every tick. Out-of-order
// completions free a slot without changing the display order or replaying tasks.
func (s *Service) freeDetailPipelineEdge(userID string, plan model.EcommercePlan, index int) (string, bool, error) {
	ids := make([]string, index)
	for i := range ids {
		ids[i] = plan.Images[i].TaskID
		if ids[i] == "" {
			return "", false, nil
		}
	}
	states, err := s.repo.EcommerceImageStates(userID, ids)
	if err != nil {
		return "", false, err
	}
	active := 0
	for i, id := range ids {
		switch states[id] {
		case model.TaskStatusFailed, model.TaskStatusCancelled:
			return "", false, BadAuthRequest(fmt.Sprintf("第 %d 段未成功，已暂停提交新图片，请重试失败图片后继续", i+1))
		case model.TaskStatusSucceeded:
		default:
			active++
		}
	}
	if active >= 2 {
		return "", false, nil
	}
	if states[ids[index-1]] == model.TaskStatusSucceeded {
		return s.freeDetailPreviousEdge(userID, plan, index)
	}
	// Both prompts already contain the same bottomJoin on opposite edges.
	return "", strings.TrimSpace(plan.Images[index-1].BottomJoin) != "", nil
}

// Instead of feeding an extreme 15:4 bottom-20% image strip (which can sever
// products and distort spatial priors in multi-reference image models), extract
// the actual bottom-edge pixel palette as an explicit text continuity directive.
func (s *Service) freeDetailPreviousEdge(userID string, plan model.EcommercePlan, index int) (string, bool, error) {
	previous := plan.Images[index-1]
	if previous.TaskID == "" {
		return "", false, nil
	}
	task, err := s.repo.TaskForUser(userID, previous.TaskID)
	if err != nil {
		return "", false, err
	}
	switch task.Status {
	case model.TaskStatusFailed, model.TaskStatusCancelled:
		return "", false, BadAuthRequest(fmt.Sprintf("第 %d 段未成功，已停止后续衔接生成，请重试失败图片后继续", index))
	case model.TaskStatusSucceeded:
	default:
		return "", false, nil
	}
	representations, err := s.repo.AssetRepresentationsForTask(task.ID)
	if err != nil {
		return "", false, err
	}
	source := ""
	for _, representation := range representations {
		if representation.Role == "output" && representation.ResourceID != "" {
			source = representation.ResourceID
			break
		}
	}
	if source == "" {
		source, _ = taskOutputResource(task.ResultJSON, task.Type)
	}
	if source == "" {
		return "", false, BadAuthRequest(fmt.Sprintf("第 %d 段缺少可读取的生成图片，未提交后续生成", index))
	}
	resource, err := s.repo.ResourceForUser(userID, source)
	if err != nil {
		return "", false, err
	}
	if resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return "", false, BadAuthRequest("上一段衔接图片尚未就绪")
	}
	_, body, err := s.OpenResource(userID, source)
	if err != nil {
		return "", false, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, (32<<20)+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > 32<<20 {
		return "", false, BadAuthRequest("上一段衔接图片超过处理上限")
	}
	src, _, err := decodeImageWithEXIF(data)
	if err != nil {
		return "", false, err
	}
	return sampleBottomEdgeContinuity(src), true, nil
}

// sampleBottomEdgeContinuity measures the background RGB hex colors across the
// left, center and right thirds of the bottom 4% strip of the previous screen,
// filtering out high-gradient foreground pixels so an edge-touching product
// silhouette does not poison the next screen's top background color.
func sampleBottomEdgeContinuity(src image.Image) string {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return ""
	}
	stripH := max(1, min(h, (h*4+99)/100))
	startY := b.Max.Y - stripH
	stepX := max(1, w/180)
	stepY := max(1, stripH/8)
	deltaRGB := func(x1, y1, x2, y2 int) int {
		r1, g1, b1, _ := src.At(x1, y1).RGBA()
		r2, g2, b2, _ := src.At(x2, y2).RGBA()
		dr := int(r1>>8) - int(r2>>8)
		dg := int(g1>>8) - int(g2>>8)
		db := int(b1>>8) - int(b2>>8)
		if dr < 0 {
			dr = -dr
		}
		if dg < 0 {
			dg = -dg
		}
		if db < 0 {
			db = -db
		}
		return max(dr, max(dg, db))
	}
	median := func(rs, gs, bs []uint8) (uint8, uint8, uint8) {
		if len(rs) == 0 {
			return 245, 245, 245
		}
		slices.Sort(rs)
		slices.Sort(gs)
		slices.Sort(bs)
		mid := len(rs) / 2
		return rs[mid], gs[mid], bs[mid]
	}
	sampleThird := func(x0, x1 int) (uint8, uint8, uint8, bool) {
		var smoothR, smoothG, smoothB []uint8
		var allR, allG, allB []uint8
		for y := startY; y < b.Max.Y; y += stepY {
			for x := x0; x < x1; x += stepX {
				r, g, bl, _ := src.At(x, y).RGBA()
				r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(bl>>8)
				allR = append(allR, r8)
				allG = append(allG, g8)
				allB = append(allB, b8)
				nx := min(b.Max.X-1, x+stepX)
				ny := max(b.Min.Y, y-stepY)
				if deltaRGB(x, y, nx, y) <= 14 && deltaRGB(x, y, x, ny) <= 14 {
					smoothR = append(smoothR, r8)
					smoothG = append(smoothG, g8)
					smoothB = append(smoothB, b8)
				}
			}
		}
		if len(smoothR)*4 >= len(allR) && len(smoothR) > 0 {
			r, g, bl := median(smoothR, smoothG, smoothB)
			return r, g, bl, true
		}
		r, g, bl := median(allR, allG, allB)
		return r, g, bl, false
	}
	t1 := b.Min.X + w/3
	t2 := b.Min.X + (w*2)/3
	if t1 <= b.Min.X {
		t1 = b.Max.X
	}
	if t2 <= t1 {
		t2 = b.Max.X
	}
	lr, lg, lb, ls := sampleThird(b.Min.X, t1)
	cr, cg, cb, cs := sampleThird(t1, t2)
	rr, rg, rb, rs := sampleThird(t2, b.Max.X)
	if t1 == b.Max.X {
		cr, cg, cb, cs = lr, lg, lb, ls
		rr, rg, rb, rs = lr, lg, lb, ls
	} else if t2 == b.Max.X {
		rr, rg, rb, rs = cr, cg, cb, cs
	}
	// If the center third looks like a foreground object touching the bottom cut
	// while left & right thirds share a smooth background, use the left/right
	// background average for center continuity instead of cloning foreground dark patches.
	edgeDist := func(r1, g1, b1, r2, g2, b2 uint8) int {
		dr := int(r1) - int(r2)
		dg := int(g1) - int(g2)
		db := int(b1) - int(b2)
		if dr < 0 {
			dr = -dr
		}
		if dg < 0 {
			dg = -dg
		}
		if db < 0 {
			db = -db
		}
		return max(dr, max(dg, db))
	}
	if ls && rs && edgeDist(lr, lg, lb, rr, rg, rb) <= 28 {
		avgR, avgG, avgB := uint8((int(lr)+int(rr))/2), uint8((int(lg)+int(rg))/2), uint8((int(lb)+int(rb))/2)
		if !cs || edgeDist(cr, cg, cb, avgR, avgG, avgB) > 36 {
			cr, cg, cb = avgR, avgG, avgB
		}
	}
	luma := (float64(lr)+float64(cr)+float64(rr))*0.2126/3 +
		(float64(lg)+float64(cg)+float64(rg))*0.7152/3 +
		(float64(lb)+float64(cb)+float64(rb))*0.0722/3
	tone := "中等明度"
	if luma >= 195 {
		tone = "浅色高明度"
	} else if luma <= 75 {
		tone = "深色低明度"
	}
	return fmt.Sprintf("上一段成片最下沿实测干净背景底色：左侧 #%02X%02X%02X、中部 #%02X%02X%02X、右侧 #%02X%02X%02X（%s）。当前图最上沿严格顺接上述干净底色与柔和光影，顶部留出自然舒展的过渡空间（不紧贴上沿硬截断商品或拉伸异物边缘），过渡在段内自然展开，禁止接线处出现硬横线、色条、像素拉丝或突然换底色。",
		lr, lg, lb, cr, cg, cb, rr, rg, rb, tone)
}
