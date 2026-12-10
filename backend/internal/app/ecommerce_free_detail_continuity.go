package app

import (
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

const freeDetailWholePageMethod = `【整张长页，而非海报合集】所有品类都先设计一张连续纵向画布，images只是这张画布的交付切片，切片边界不是内容章节边界。visualStrategy说明整页背景流向、章节节奏及连续的视觉元素。按信息安排场景和图文模块，不要每段重复标题区、商品中心和底部收尾。照片可以作为完整窗口嵌入连续底板，人物、商品、文字不在切线处被截断。跨章节的波浪、弧面、渐变或留白在段内自然展开，不强制每段同一装饰。bottomJoin描述上一段底边与下一段顶边共用的实际背景；段内可以换场景与色调，切线处不能重置背景。首段才开篇，末段才收束；不得把边缘安全区画成横向空白条。`

func freeDetailWholePagePrompt(plan model.EcommercePlan, page model.EcommercePlanTask) string {
	var out strings.Builder
	out.WriteString(freeDetailWholePageMethod)
	out.WriteString("\n【整页内容地图，仅用于统筹，不把相邻内容重复画进当前段】")
	for i, p := range plan.Images {
		fmt.Fprintf(&out, "\n%d：%s；%s", i+1, ecommerceTruncate(p.MainVisual, 160), ecommerceTruncate(p.Composition, 160))
		if p.ID == page.ID {
			fmt.Fprintf(&out, "（当前交付第%d/%d段）", i+1, len(plan.Images))
		}
	}
	return out.String()
}

// A durable predecessor receipt gates admission, so polling/restarts do not
// create or charge downstream tasks before their visual reference is ready.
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
	edge, err := s.ecommerceExecutionCropBox(userID, source, "free-detail-edge-"+task.ID, 0, .8, 1, 1)
	return edge, err == nil, err
}
