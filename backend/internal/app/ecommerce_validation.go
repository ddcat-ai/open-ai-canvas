package app

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
)

const (
	ecommerceMinImageCount       = 1
	ecommerceMaxImageCount       = 30
	ecommerceMaxReferences       = 24
	ecommerceMaxSkus             = 30
	ecommerceMaxSkills           = 8
	ecommerceMaxTypeOptions      = 16
	ecommerceMaxTypeOptionKey    = 80
	ecommerceMaxTypeOptionValue  = 4000
	ecommerceMaxProductName      = 160
	ecommerceMaxInstruction      = 8000
	ecommerceMaxProjectName      = 160
	ecommerceMaxPlanImages       = 500
	ecommerceMaxSourceDraftBytes = 128 << 10
	ecommerceMaxSkuCount         = 30
	ecommerceHistoryModeRounds   = "rounds"
	ecommercePlanningTaskType    = "canvas_text"
	ecommercePlanningTaskStage   = "creative-directions"
)

// validateSaveEcommerceProject 在落库前按领域分段校验草稿、参考图、任务与策划方案，失败即返回明确原因。
func (s *Service) validateSaveEcommerceProject(userID, id string, req *SaveEcommerceProjectRequest) error {
	if err := validateEcommerceDraftCounts(&req.Draft); err != nil {
		return err
	}
	if err := s.validateEcommerceReferenceDraft(userID, &req.Draft, req.Plan != nil); err != nil {
		return err
	}
	if err := validateEcommerceDraftTextFields(&req.Draft); err != nil {
		return err
	}
	if err := s.validateEcommerceDraftContent(userID, &req.Draft); err != nil {
		return err
	}
	if err := s.validateEcommerceDraftTasks(userID, id, &req.Draft); err != nil {
		return err
	}
	roundMode, err := parseEcommerceHistoryMode(req.HistoryMode)
	if err != nil {
		return err
	}
	if req.Plan == nil {
		return nil
	}
	if err := s.validateEcommercePlanShape(userID, &req.Draft, req.Plan, roundMode); err != nil {
		return err
	}
	return s.validateEcommercePlanDetails(userID, &req.Draft, req.Plan)
}

func validateEcommerceDraftCounts(draft *EcommerceDraft) error {
	if draft.Count < ecommerceMinImageCount || draft.Count > ecommerceMaxImageCount {
		return BadAuthRequest("生成数量须为1到30张")
	}
	if len(draft.References)+len(draft.LayoutReferences) > ecommerceMaxReferences || len(draft.Skus) > ecommerceMaxSkus {
		return BadAuthRequest("参考图片或SKU数量超出限制")
	}
	if len(draft.SkillIDs) > ecommerceMaxSkills {
		return BadAuthRequest("每轮最多选择 8 个 Skills")
	}
	return validateEcommerceCreativeOptions(draft.CreativeOptions)
}

func validateEcommerceDraftTextFields(draft *EcommerceDraft) error {
	if len(draft.TypeOptions) > ecommerceMaxTypeOptions {
		return BadAuthRequest("创作类型参数超出限制")
	}
	for key, value := range draft.TypeOptions {
		if len(key) > ecommerceMaxTypeOptionKey || len(value) > ecommerceMaxTypeOptionValue {
			return BadAuthRequest("创作类型参数过长")
		}
	}
	if len(strings.TrimSpace(draft.ProductName)) > ecommerceMaxProductName || len(draft.Instruction) > ecommerceMaxInstruction {
		return BadAuthRequest("商品名称或策划要求过长")
	}
	return nil
}

func (s *Service) validateEcommerceDraftContent(userID string, draft *EcommerceDraft) error {
	if draft.CreativeRecommendationID != "" || draft.CreativeDirectionID != "" {
		selection, err := s.repo.EcommerceRecommendation(userID, draft.CreativeRecommendationID)
		if err != nil || selection.SelectedDirectionID == "" || selection.SelectedDirectionID != draft.CreativeDirectionID {
			return BadAuthRequest("所选创意方向不存在或不属于当前用户")
		}
	}
	if draft.Platform == "" || draft.ImageType == "" {
		return BadAuthRequest("请选择平台和图片类型")
	}
	for _, ref := range append(append([]EcommerceReference{}, draft.References...), draft.LayoutReferences...) {
		if !validEcommerceReferenceRole(ref.Role) {
			return BadAuthRequest("参考图片用途无效")
		}
		if err := s.requireReadyImageResource(userID, ref.ResourceID, "参考图片不存在或不可用"); err != nil {
			return err
		}
	}
	if draft.ModelEnabled && draft.PrimaryModelResourceID != "" && !ecommerceDraftHasReference(draft.References, "model", draft.PrimaryModelResourceID) {
		return BadAuthRequest("主模特必须属于已添加的模特参考图")
	}
	return s.validateEcommerceDraftSkus(userID, draft)
}

func (s *Service) validateEcommerceDraftSkus(userID string, draft *EcommerceDraft) error {
	for _, sku := range draft.Skus {
		if sku.Count < 0 || sku.Count > ecommerceMaxSkuCount {
			return BadAuthRequest("SKU生成数量无效")
		}
		if sku.ResourceID == "" {
			continue
		}
		if err := s.requireReadyImageResource(userID, sku.ResourceID, "SKU参考图不存在或不可用"); err != nil {
			return err
		}
		if !ecommerceDraftHasReference(draft.References, "sku", sku.ResourceID) {
			return BadAuthRequest("SKU参考图须加入商品参考图列表")
		}
	}
	return nil
}

func (s *Service) validateEcommerceDraftTasks(userID, projectID string, draft *EcommerceDraft) error {
	if draft.PlanningTaskID != "" {
		task, err := s.repo.TaskForUser(userID, draft.PlanningTaskID)
		if err != nil || task.Type != ecommercePlanningTaskType {
			return BadAuthRequest("策划任务不存在或不属于当前用户")
		}
	}
	if draft.DirectionsTaskID != "" {
		if !s.isEcommerceDirectionsTask(userID, projectID, draft.DirectionsTaskID) {
			return BadAuthRequest("商品分析任务不存在或不属于当前项目")
		}
	}
	return nil
}

func (s *Service) isEcommerceDirectionsTask(userID, projectID, taskID string) bool {
	task, err := s.repo.TaskForUser(userID, taskID)
	if err != nil || task.Type != ecommercePlanningTaskType {
		return false
	}
	var input struct {
		Metadata struct {
			ProjectID string `json:"ecommerceProjectId"`
			Stage     string `json:"stage"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) != nil {
		return false
	}
	return input.Metadata.ProjectID == projectID && input.Metadata.Stage == ecommercePlanningTaskStage
}

func parseEcommerceHistoryMode(mode string) (bool, error) {
	switch mode {
	case "":
		return false, nil
	case ecommerceHistoryModeRounds:
		return true, nil
	default:
		return false, BadAuthRequest("不支持的保存历史模式")
	}
}

func (s *Service) validateEcommercePlanShape(userID string, draft *EcommerceDraft, plan *model.EcommercePlan, roundMode bool) error {
	if roundMode {
		if len(plan.PreviousImages) > 0 {
			return BadAuthRequest("历史轮次由服务端单独保存，请刷新页面后重试")
		}
		return validateEcommercePlanImageIDs(plan.Images, "画布图片ID重复或为空")
	}
	if len(plan.Images) == 0 && len(plan.PreviousImages) == 0 {
		return BadAuthRequest("策划图片不能为空")
	}
	if len(plan.PreviousImages)+len(plan.Images) > ecommerceMaxPlanImages {
		return BadAuthRequest("当前画布已达500张历史图片，请新建项目继续")
	}
	all := append(append([]model.EcommercePlanTask{}, plan.PreviousImages...), plan.Images...)
	if err := validateEcommercePlanImageIDs(all, "画布图片ID重复或为空"); err != nil {
		return err
	}
	for _, image := range plan.PreviousImages {
		if len(image.SourceDraft) > ecommerceMaxSourceDraftBytes {
			return BadAuthRequest("历史图片参数快照过长")
		}
		task, err := s.repo.TaskForUser(userID, image.TaskID)
		if image.TaskID == "" || err != nil || task.Type != "canvas_image" {
			return BadAuthRequest("历史生成任务不存在或不属于当前用户")
		}
	}
	return nil
}

func validateEcommercePlanImageIDs(images []model.EcommercePlanTask, message string) error {
	seen := make(map[string]struct{}, len(images))
	for _, image := range images {
		if image.ID == "" {
			return BadAuthRequest(message)
		}
		if _, exists := seen[image.ID]; exists {
			return BadAuthRequest(message)
		}
		seen[image.ID] = struct{}{}
	}
	return nil
}

func (s *Service) validateEcommercePlanDetails(userID string, draft *EcommerceDraft, plan *model.EcommercePlan) error {
	if len(plan.Images) == 0 {
		return nil
	}
	if err := s.validateEcommercePlan(userID, plan); err != nil {
		return err
	}
	if err := s.validateEcommerceReferencePlan(userID, *draft, plan); err != nil {
		return err
	}
	if len(plan.Images) != draft.Count {
		return BadAuthRequest("策划图片数量与当前设置不一致，请重新策划")
	}
	if draft.ImageType == "sku" {
		return validateEcommerceSKUPlanCounts(draft.Skus, plan.Images)
	}
	return nil
}

func validateEcommerceSKUPlanCounts(skus []EcommerceSku, images []model.EcommercePlanTask) error {
	counts := make(map[string]int, len(skus))
	for _, sku := range skus {
		if sku.ID == "" || strings.TrimSpace(sku.Name) == "" {
			return BadAuthRequest("SKU名称或ID不能为空")
		}
		if _, exists := counts[sku.ID]; exists {
			return BadAuthRequest("SKU ID不能重复")
		}
		counts[sku.ID] = 0
	}
	for _, image := range images {
		if _, exists := counts[image.SkuID]; !exists {
			return BadAuthRequest("SKU策划图未关联有效SKU")
		}
		counts[image.SkuID]++
	}
	for _, sku := range skus {
		if counts[sku.ID] != sku.Count {
			return BadAuthRequest("SKU策划张数与商品设置不一致")
		}
	}
	return nil
}

func (s *Service) requireReadyImageResource(userID, resourceID, message string) error {
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
		return BadAuthRequest(message)
	}
	return nil
}

func ecommerceDraftHasReference(references []EcommerceReference, role, resourceID string) bool {
	for _, ref := range references {
		if ref.Role == role && ref.ResourceID == resourceID {
			return true
		}
	}
	return false
}
