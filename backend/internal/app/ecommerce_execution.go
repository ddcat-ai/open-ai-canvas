package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/workbench"
)

type EcommerceExecutionRequest struct {
	ID              string                              `json:"id"`
	ProjectID       string                              `json:"projectId,omitempty"`
	Revision        int64                               `json:"revision,omitempty"`
	AutoGenerate    *bool                               `json:"autoGenerate,omitempty"`
	Progressive     bool                                `json:"progressive,omitempty"`
	Draft           EcommerceDraft                      `json:"draft"`
	Prompt          string                              `json:"prompt"`
	InputSignature  string                              `json:"inputSignature"`
	ReferenceImages []model.EcommerceExecutionReference `json:"referenceImages"`
	Image           WorkbenchTaskInput                  `json:"image"`
}

// StartEcommerceExecution stores the creation request in the existing project
// repository; model work is scheduled by StartWorker, never a browser tab.
func (s *Service) StartEcommerceExecution(userID string, req EcommerceExecutionRequest) (*model.EcommerceProject, error) {
	if err := s.RequireFeature(FeatureEcommerce); err != nil {
		return nil, err
	}
	if len(req.ID) < 8 || len(req.ID) > 64 || len(req.Prompt) == 0 || len(req.Prompt) > 128000 {
		return nil, BadAuthRequest("创作请求标识或策划内容无效")
	}
	req.Draft.Execution = nil
	if req.Draft.AutoPackage != nil {
		markEcommerceReferenceDraft(&req.Draft)
	}
	if err := validateEcommerceImagePurpose(req.Draft); err != nil {
		return nil, err
	}
	if err := validateEcommerceCreativeOptions(req.Draft.CreativeOptions); err != nil {
		return nil, err
	}
	if req.Draft.DetailScreenCount != nil && req.Draft.AutoPackage == nil {
		return nil, BadAuthRequest("详情图出图设置无效，请刷新后重试")
	}
	encoded, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	requestHash := hex.EncodeToString(digest[:])
	projectHash := sha256.Sum256([]byte(userID + ":" + req.ID))
	projectID := "ec-" + hex.EncodeToString(projectHash[:16])
	if req.ProjectID != "" {
		projectID = req.ProjectID
	}
	if existing, err := s.repo.EcommerceProject(userID, projectID); err == nil {
		var saved EcommerceDraft
		if json.Unmarshal([]byte(existing.DraftJSON), &saved) == nil && saved.Execution != nil && saved.Execution.RequestHash == requestHash {
			return existing, nil
		}
		if req.ProjectID == "" || (saved.Execution != nil && saved.Execution.ID == req.ID) {
			return nil, creationConflict("相同请求标识的内容已变化，请新建一次创作")
		}
		if existing.Revision != req.Revision || saved.Execution.Active() {
			return nil, creationConflict("项目已更新或仍在执行，请刷新后重试")
		}
		if err := preserveEcommerceEditor(existing, saved, &req.Draft); err != nil {
			return nil, err
		}
		if req.Draft.AutoPackage != nil || saved.AutoPackage != nil {
			if req.Draft.AutoPackage == nil || saved.AutoPackage == nil || req.Draft.ImageModel != saved.ImageModel {
				return nil, creationConflict("自动套餐配置已更新，请重新提交")
			}
			// The worker reads this same saved snapshot at execution time.
			req.Draft = saved
			req.Draft.Execution = nil
			markEcommerceReferenceDraft(&req.Draft)
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	} else if req.ProjectID != "" {
		return nil, NotFound("电商项目不存在")
	}
	if req.InputSignature == "" || len(req.InputSignature) > 128000 {
		return nil, BadAuthRequest("策划参数签名无效")
	}
	if req.Image.Kind != WorkbenchKindImage || req.Image.Model == "" || (req.Image.LogicalModelID == "" && req.Image.ChannelID == "") {
		return nil, BadAuthRequest("请选择已开放的图片模型")
	}
	if req.Draft.AutoPackage != nil {
		nativeReference := ecommerceReferenceDetail(req.Draft)
		if nativeReference {
			refs, err := s.bindReferenceAnalysis(userID, &req.Draft)
			if err != nil {
				return nil, err
			}
			req.ReferenceImages = refs
		}
		draft := req.Draft
		if err := validateEcommercePackageSettings(draft); err != nil {
			return nil, err
		}
		if draft.Resolution == "" || draft.ImageModel == "" {
			return nil, BadAuthRequest("请选择图片模型与分辨率")
		}
		if draft.ImageType == "detail" && ((!ecommerceFreeDetail(draft) && len(draft.LayoutReferences) == 0) || draft.Count == 0) {
			return nil, BadAuthRequest("请添加至少一张版式参考图并选择详情图张数")
		}
		refs, err := s.ecommercePackageReferences(userID, draft)
		if err != nil {
			return nil, err
		}
		if draft.DetailScreenCount != nil {
			// 原生分屏的阅读窗由服务端从已验证的识别任务取回。旧入口的附加图片仍需限制。
			if !nativeReference && len(req.ReferenceImages) > ecommercePackageReferenceLimit {
				return nil, BadAuthRequest("长图分析的图片数量超过限制")
			}
			if len(req.ReferenceImages) < len(refs) {
				return nil, BadAuthRequest("长图分析缺少原始参考图")
			}
			for index, reference := range refs {
				if req.ReferenceImages[index].ID != reference.ID {
					return nil, BadAuthRequest("长图分析的原图顺序已变化，请重新提交")
				}
			}
			for _, view := range req.ReferenceImages[len(refs):] {
				if _, err := s.ecommerceReadablePhoto(userID, view.ID); err != nil {
					return nil, err
				}
				refs = append(refs, view)
			}
		}
		req.ReferenceImages = refs
		req.Image.References = ecommerceExecutionReferencesForSlot(draft, nil, 0)
	}
	if (req.Draft.AutoPackage == nil && len(req.ReferenceImages) > 24) || len(req.Image.References) > 20 {
		return nil, BadAuthRequest("参考图数量超过限制")
	}
	for index := range req.ReferenceImages {
		ref := &req.ReferenceImages[index]
		id := strings.TrimPrefix(strings.TrimSpace(ref.ID), "resource:")
		if id == "" {
			id = strings.TrimPrefix(strings.TrimSpace(ref.StorageKey), "resource:")
		}
		resource, err := s.repo.ResourceForUser(userID, id)
		if id == "" || err != nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
			return nil, BadAuthRequest("商品参考图片不存在或尚未就绪")
		}
		ref.ID, ref.StorageKey = id, "resource:"+id
	}
	for _, ref := range req.Image.References {
		resource, err := s.repo.ResourceForUser(userID, ref.ResourceID)
		if err != nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
			return nil, BadAuthRequest("图片模型参考图不存在或尚未就绪")
		}
	}
	// Resolve both stage and image routes now, while an error can still be shown
	// synchronously; no task or credit is created by these prepared requests.
	setting, err := s.EcommerceAgentSetting()
	if err != nil {
		return nil, err
	}
	if setting.planningRef().LogicalModelID == "" && setting.planningRef().ChannelModelID == "" {
		return nil, BadAuthRequest("请在现有电商 Agent 配置中设置整套策划模型")
	}
	imagePreflight := req.Image
	imagePreflight.Prompt = "图片模型预检"
	imagePreflight.Parameters = normalizedCommerceImageParameters(req.Draft, req.Image.Parameters)
	imagePreflight.References = ecommerceExecutionReferencesForSlot(req.Draft, nil, 0)
	continuous := ecommerceFreeDetail(req.Draft) && req.Draft.Count > 1
	if req.Draft.DetailScreenCount != nil {
		imagePreflight.References = append(imagePreflight.References, workbench.TaskReference{ResourceID: req.Draft.LayoutReferences[0].ResourceID, Kind: "image", Role: "reference"})
	}
	if req.Draft.AutoPackage == nil {
		if _, err := s.createWorkbenchTask(userID, imagePreflight, "", "", &creationTaskPreparation{Ecommerce: true}); err != nil {
			return nil, err
		}
	} else {
		if resolution := stringValue(imagePreflight.Parameters["imageResolution"]); resolution != "" && resolution != "auto" {
			imagePreflight.Parameters["imageResolution"] = req.Draft.Resolution
		}
		seen := make(map[string]bool)
		for _, slot := range req.Draft.AutoPackage.Slots {
			if seen[slot.Ratio] {
				continue
			}
			seen[slot.Ratio] = true
			imagePreflight.Parameters["size"] = slot.Ratio
			if _, err := s.createWorkbenchTask(userID, imagePreflight, "", "", &creationTaskPreparation{Ecommerce: true}); err != nil {
				return nil, err
			}
		}
		imagePreflight.Parameters["size"] = req.Draft.AutoPackage.Slots[0].Ratio
	}
	ref := setting.planningRef()
	run := &model.EcommerceExecution{ID: req.ID, RequestHash: requestHash, Status: "queued", Stage: "planning", StartedAt: time.Now().UTC().Format(time.RFC3339Nano), Prompt: req.Prompt, InputSignature: req.InputSignature, ReferenceImages: req.ReferenceImages, Model: req.Image.Model, LogicalModelID: req.Image.LogicalModelID, ChannelID: req.Image.ChannelID, Parameters: imagePreflight.Parameters, PlanningModel: ref.ModelKey, PlanningChannelID: ref.ChannelID, PlanningLogicalModelID: ref.LogicalModelID}
	run.AutoGenerate = req.AutoGenerate == nil || *req.AutoGenerate
	run.FreeDetailContinuous = continuous
	run.Progressive = req.Progressive && run.AutoGenerate
	if req.Draft.AutoPackage != nil {
		run.AutoGenerate, run.Progressive = true, true
	}
	if req.ProjectID != "" {
		project, err := s.repo.EcommerceProject(userID, req.ProjectID)
		if err != nil {
			return nil, err
		}
		if project.Revision != req.Revision {
			return nil, creationConflict("项目已更新，请刷新后重试")
		}
		var stored EcommerceDraft
		if json.Unmarshal([]byte(project.DraftJSON), &stored) != nil {
			return nil, BadAuthRequest("商品草稿无效")
		}
		if stored.Execution.Active() {
			return nil, creationConflict("本轮仍在后台执行")
		}
		if req.Draft.TypeOptions["detailCreationMode"] == "reference" {
			markEcommerceReferenceDraft(&stored)
		}
		stored.Execution = run
		if run.Progressive {
			var existing model.EcommercePlan
			if json.Unmarshal([]byte(project.PlanJSON), &existing) != nil || len(existing.Images) != 0 || len(existing.PreviousImages) != 0 {
				return nil, creationConflict("项目已有图片方案，请从新项目开始逐张生成")
			}
			return s.saveEcommerceExecution(project, stored, &model.EcommercePlan{}, nil, nil)
		}
		return s.saveEcommerceExecution(project, stored, nil, nil, nil)
	}
	return s.createEcommerceExecutionProject(userID, req.Draft, run)
}

func (s *Service) createEcommerceExecutionProject(userID string, draft EcommerceDraft, run *model.EcommerceExecution) (*model.EcommerceProject, error) {
	hash := sha256.Sum256([]byte(userID + ":" + run.ID))
	projectID := "ec-" + hex.EncodeToString(hash[:16])
	if existing, err := s.repo.EcommerceProject(userID, projectID); err == nil {
		var saved EcommerceDraft
		_ = json.Unmarshal([]byte(existing.DraftJSON), &saved)
		if saved.Execution != nil && saved.Execution.ID == run.ID && saved.Execution.RequestHash == run.RequestHash {
			return existing, nil
		}
		return nil, creationConflict("同一创作请求已被使用")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	err := s.repo.Transaction(func(repo *repository.Repository) error {
		project := &model.EcommerceProject{ID: projectID, UserID: userID, Name: draft.ProductName, Status: "draft", DraftJSON: "{}", PlanJSON: "{}", ActiveRoundID: newID(), Revision: 1}
		if err := repo.CreateEcommerceProject(project); err != nil {
			return err
		}
		writer := &Service{repo: repo, dataDir: s.dataDir}
		draft.PlanningTaskID, draft.DirectionsTaskID, draft.Execution = "", "", nil
		saved, err := writer.SaveEcommerceProject(userID, projectID, SaveEcommerceProjectRequest{Revision: project.Revision, Name: draft.ProductName, Draft: draft})
		if err != nil {
			return err
		}
		draft.Execution = run
		_, err = writer.saveEcommerceExecution(saved, draft, nil, nil, nil)
		return err
	})
	if err != nil {
		if existing, readErr := s.repo.EcommerceProject(userID, projectID); readErr == nil {
			var saved EcommerceDraft
			_ = json.Unmarshal([]byte(existing.DraftJSON), &saved)
			if saved.Execution != nil && saved.Execution.ID == run.ID && saved.Execution.RequestHash == run.RequestHash {
				return existing, nil
			}
		}
		return nil, err
	}
	return s.EcommerceProject(userID, projectID)
}

func (s *Service) saveEcommerceExecution(project *model.EcommerceProject, draft EcommerceDraft, plan *model.EcommercePlan, task *model.Task, prepared *creationTaskPreparation) (*model.EcommerceProject, error) {
	raw, err := json.Marshal(draft)
	if err != nil {
		return nil, err
	}
	next := *project
	next.DraftJSON = string(raw)
	if plan != nil {
		raw, err = json.Marshal(plan)
		if err != nil {
			return nil, err
		}
		next.PlanJSON = string(raw)
	}
	next.Status = draft.Execution.Status
	if draft.Execution.Status == "running" && draft.Execution.Stage == "planning" {
		next.Status = "planning"
	} else if draft.Execution.Status == "running" && (draft.Execution.Stage == "submitting" || draft.Execution.Stage == "submitted") {
		next.Status = "running"
	}
	var admit func(*repository.Repository) error
	if task != nil {
		var input map[string]any
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			return nil, err
		}
		if err := s.protectTaskSecrets(input); err != nil {
			return nil, err
		}
		raw, err = json.Marshal(input)
		if err != nil {
			return nil, err
		}
		task.InputJSON = string(raw)
		policy, err := s.RuntimePolicy()
		if err != nil {
			return nil, err
		}
		var order *model.BillingOrder
		if prepared != nil && prepared.Order != nil {
			order = prepared.Order
			task.BillingOrderID = order.ID
		}
		limits := s.taskAdmissionLimitsFor(task.UserID, policy, order)
		admit = func(repo *repository.Repository) error {
			return createTaskWithStorageQuotaRepository(repo, task, order, policy, limits)
		}
	}
	if err := s.repo.SaveEcommerceExecution(&next, project.Revision, admit); err != nil {
		return nil, err
	}
	if task != nil {
		s.wakeTaskDispatcher()
	}
	return &next, nil
}

func (s *Service) startEcommerceExecutionWorker() {
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		cursor := ""
		for {
			projects, err := s.repo.ActiveEcommerceExecutions(cursor, 100)
			if len(projects) < 100 {
				cursor = ""
			} else {
				cursor = projects[len(projects)-1].ID
			}
			if err != nil {
				slog.Warn("ecommerce execution scan failed", "error", err)
			}
			for _, project := range projects {
				if ctx.Err() != nil || s.IsDraining() {
					return
				}
				if s.coordinator != nil {
					release, acquired, leaseErr := s.coordinator.Acquire(ctx, "ecommerce-execution:"+project.ID, 1, 2*time.Minute)
					if leaseErr != nil || !acquired {
						continue
					}
					if err := s.advanceEcommerceExecution(ctx, &project); err != nil && !errors.Is(err, repository.ErrEcommerceRoundConflict) {
						slog.Warn("ecommerce execution advance failed", "projectId", project.ID, "error", err)
					}
					release()
				} else if err := s.advanceEcommerceExecution(ctx, &project); err != nil && !errors.Is(err, repository.ErrEcommerceRoundConflict) {
					slog.Warn("ecommerce execution advance failed", "projectId", project.ID, "error", err)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func (s *Service) requireEcommerceExecutionAccess(userID string, run *model.EcommerceExecution) error {
	switch run.Kind {
	case "tryon":
		return s.RequireEcommerceTryOn(userID, tryOnFunctionFromBatchID(run.ID))
	case "shop-edit", "":
		return s.RequireFeature(FeatureEcommerce)
	default:
		return BadAuthRequest("创作任务类型无效")
	}
}

func (s *Service) advanceEcommerceExecution(ctx context.Context, project *model.EcommerceProject) error {
	var draft EcommerceDraft
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return err
	}
	if !draft.Execution.Active() {
		return nil
	}
	// Keep the durable run pending while its entry point is disabled.
	if accessErr := s.requireEcommerceExecutionAccess(project.UserID, draft.Execution); accessErr != nil {
		var appErr *AppError
		if errors.As(accessErr, &appErr) && appErr.Status == 403 {
			return nil
		}
		return accessErr
	}
	var plan model.EcommercePlan
	_ = json.Unmarshal([]byte(project.PlanJSON), &plan)
	err := s.stepEcommerceExecution(ctx, project, &draft, &plan)
	if err == nil || errors.Is(err, repository.ErrEcommerceRoundConflict) {
		return err
	}
	var appErr *AppError
	if errors.Is(err, repository.ErrActiveTaskLimit) || (errors.As(err, &appErr) && (appErr.Status == 429 || appErr.Status == 503)) || ctx.Err() != nil {
		return err
	}
	latest, readErr := s.repo.EcommerceProject(project.UserID, project.ID)
	if readErr != nil {
		return readErr
	}
	if latest.Revision != project.Revision {
		return repository.ErrEcommerceRoundConflict
	}
	draft = EcommerceDraft{}
	if err := json.Unmarshal([]byte(latest.DraftJSON), &draft); err != nil {
		return err
	}
	message := clipText(err.Error(), 1000)
	if draft.Execution.Stage == "planning" {
		slog.Warn("ecommerce analysis failed", "projectId", project.ID, "error", err)
		message = "分析模型暂时无法完成商品分析，请重试。"
		if errors.As(err, &appErr) && appErr.Status == 400 {
			message = appErr.Message
		}
	}
	draft.Execution.Status, draft.Execution.Error = "failed", message
	_, saveErr := s.saveEcommerceExecution(latest, draft, nil, nil, nil)
	return saveErr
}

func (s *Service) stepEcommerceExecution(ctx context.Context, project *model.EcommerceProject, draft *EcommerceDraft, plan *model.EcommercePlan) error {
	run := draft.Execution
	if run.Kind == "shop-edit" || run.Kind == "tryon" {
		return s.stepEcommerceBatchExecution(ctx, project, draft)
	}
	switch run.Status {
	case "queued":
		ref := EcommerceAgentModelRef{ModelKey: run.PlanningModel, ChannelID: run.PlanningChannelID, LogicalModelID: run.PlanningLogicalModelID}
		refs := make([]any, 0, len(run.ReferenceImages))
		for _, image := range run.ReferenceImages {
			refs = append(refs, map[string]any{"id": image.ID, "name": image.Name, "type": "image/*", "dataUrl": "", "storageKey": image.StorageKey})
		}
		snapshot := *draft
		snapshot.Execution = nil
		prepared := &creationTaskPreparation{}
		metadata := map[string]any{"source": "ecommerce-agent", "stage": "planning", "ecommerceProjectId": project.ID, "ecommerceDraft": snapshot, "ecommerceManaged": true, "ecommerceProgressive": run.Progressive}
		if offset := ecommerceSubmittedPrefix(*draft, *plan); offset > 0 {
			if offset == draft.Count {
				run.Status, run.Stage = "running", "submitting"
				_, err := s.saveEcommerceExecution(project, *draft, plan, nil, nil)
				return err
			}
			metadata["ecommerceResumeAfter"] = offset
		}
		task, err := s.CreateTask(project.UserID, CreateTaskRequest{ProjectID: project.ID, Type: "canvas_text", Model: ref.ModelKey, LogicalModelID: ref.LogicalModelID, Prompt: run.Prompt, creationPrepare: prepared, Input: map[string]any{"mode": "text", "prompt": run.Prompt, "config": map[string]any{"channelId": ref.ChannelID, "model": ref.ModelKey}, "referenceImages": refs, "metadata": metadata}})
		if err != nil {
			return err
		}
		draft.Execution.Status, draft.Execution.Stage, draft.Execution.PlanningTaskID = "running", "planning", task.ID
		draft.PlanningTaskID = task.ID
		_, err = s.saveEcommerceExecution(project, *draft, plan, task, prepared)
		return err
	case "running":
		switch run.Stage {
		case "planning":
			task, err := s.repo.TaskForUser(project.UserID, run.PlanningTaskID)
			if err != nil {
				return err
			}
			switch task.Status {
			case model.TaskStatusFailed, model.TaskStatusCancelled:
				if ecommerceSubmittedPrefix(*draft, *plan) == draft.Count && draft.Count > 0 {
					run.Stage, draft.PlanningTaskID = "submitting", ""
					_, err := s.saveEcommerceExecution(project, *draft, plan, nil, nil)
					return err
				}
				return errors.New(defaultString(task.Error, "分析任务失败"))
			case model.TaskStatusSucceeded:
			default:
				if run.Progressive && task.Status == model.TaskStatusRunning && draft.DetailScreenCount == nil {
					return s.advanceStreamedEcommerceImages(project, *draft, plan, task)
				}
				return nil
			}
			var result struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil {
				return err
			}
			previous := plan.Images
			*plan = model.EcommercePlan{}
			if err := ecommerceParseJSON(result.Text, plan); err != nil {
				return err
			}
			offset := ecommercePlanningResumeAfter(task.InputJSON)
			if offset > 0 {
				if offset != len(previous) || len(plan.Images) != draft.Count-offset {
					return BadAuthRequest("续做的策划张数与待补页数不一致，请重试")
				}
				suffix := plan.Images
				var stored model.EcommercePlan
				if err := json.Unmarshal([]byte(project.PlanJSON), &stored); err != nil {
					return err
				}
				stored.Images = append(previous[:offset:offset], suffix...)
				stored.UncertainFacts = append(stored.UncertainFacts, plan.UncertainFacts...)
				*plan = stored
			}
			if draft.ReferenceMode == "detail" {
				if draft.DetailScreenCount != nil {
					if err := s.validateEcommerceReferencePlan(project.UserID, *draft, plan); err != nil {
						return err
					}
					alignEcommerceDetailBoundaries(plan)
				}
				draft.Count = len(plan.Images)
				if draft.DetailScreenCount != nil && *draft.DetailScreenCount == 0 {
					slots := make([]ecommercePackageSlot, draft.Count)
					for i := range slots {
						slots[i] = ecommercePackageSlot{Kind: "detail", Ratio: draft.Ratio}
					}
					draft.AutoPackage = &EcommerceAutoPackage{Slots: slots}
				}
			}
			plan.InputSignature = run.InputSignature
			for index := range plan.Images {
				page := &plan.Images[index]
				if run.Progressive && index < len(previous) && previous[index].TaskID != "" {
					*page = previous[index]
					continue
				}
				// Model output cannot invent task receipts or override the user's model.
				page.TaskID, page.ManualPrompt = "", false
				page.Platform, page.Language, page.ImageModel = draft.Platform, draft.Language, draft.ImageModel
				if draft.AutoPackage != nil {
					applyEcommercePackageSlot(*draft, page, index)
				} else if draft.Ratio != "auto" || page.Ratio == "" || page.Ratio == "auto" {
					page.Ratio = defaultString(stringValue(run.Parameters["size"]), draft.Ratio)
				}
				page.Resolution = draft.Resolution
				if !ecommercePlanImageAllowsText(*draft, page.ImageType) {
					page.Copy = ""
				}
				if page.ID == "" {
					page.ID = fmt.Sprintf("screen-%d", index+1)
				}
				if page.ReferenceScreen != nil {
					page.ReferenceScreen.ResourceID = ""
				}
				groundEcommercePageClaims(*draft, *plan, page, index)
			}
			if err := s.validateEcommercePlan(project.UserID, *draft, plan); err != nil {
				return err
			}
			if err := s.validateEcommerceReferencePlan(project.UserID, *draft, plan); err != nil {
				return err
			}
			if len(plan.Images) != draft.Count {
				return BadAuthRequest("策划张数与本轮请求不一致")
			}
			if offset > 0 && draft.ImageType == "detail" {
				if err := validateEcommerceDetailRhythm(*draft, *plan); err != nil {
					return err
				}
				addEcommerceDetailReview(plan)
			}
			if run.Progressive && len(previous) > len(plan.Images) {
				return BadAuthRequest("模型最终返回的策划缺少已生成的屏，请重试")
			}
			if run.Progressive {
				excludeEcommerceExecutionFacts(plan)
				run.Stage = "submitting"
			} else if !run.AutoGenerate {
				run.Status, run.Stage = "awaiting_confirmation", "plan"
			} else if len(plan.UncertainFacts) > 0 {
				draft.Execution.Status, draft.Execution.Stage = "awaiting_confirmation", "facts"
			} else {
				draft.Execution.Stage = "submitting"
			}
			draft.PlanningTaskID = ""
			_, err = s.saveEcommerceExecution(project, *draft, plan, nil, nil)
			return err
		case "submitting":
			for index := range plan.Images {
				if plan.Images[index].TaskID != "" {
					continue
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				_, err := s.submitEcommerceExecutionImage(project, *draft, plan, index)
				return err
			}
			draft.Execution.Stage = "submitted"
			// All model tasks are durable; the next phase only observes their results.
			_, err := s.saveEcommerceExecution(project, *draft, plan, nil, nil)
			return err
		case "submitted":
			done, failed := 0, 0
			for _, page := range plan.Images {
				task, err := s.repo.TaskForUser(project.UserID, page.TaskID)
				if err != nil {
					return err
				}
				switch task.Status {
				case model.TaskStatusSucceeded:
					done++
				case model.TaskStatusFailed, model.TaskStatusCancelled:
					failed++
				default:
					return nil
				}
			}
			run.Status = "completed"
			if failed > 0 {
				run.Status = "partial_success"
				run.Error = fmt.Sprintf("%d 张生成失败，已保留成功图片和失败记录", failed)
			}
			if done == 0 {
				run.Status = "failed"
			}
			_, err := s.saveEcommerceExecution(project, *draft, plan, nil, nil)
			return err
		}
	case "awaiting_confirmation":
		return nil
	}
	return nil
}

func (s *Service) submitEcommerceExecutionImage(project *model.EcommerceProject, draft EcommerceDraft, plan *model.EcommercePlan, index int) (*model.EcommerceProject, error) {
	run, page := draft.Execution, &plan.Images[index]
	var edgeSpec string
	if run.FreeDetailContinuous && index > 0 && page.TaskID == "" {
		measured, ready, err := s.freeDetailPipelineEdge(project.UserID, *plan, index)
		if err != nil || !ready {
			return project, err
		}
		edgeSpec = measured
	} else if run.FreeDetailContinuous && index > 0 {
		// Explicit retry uses the shared plan if its neighbor is still unavailable.
		if measured, ready, err := s.freeDetailPreviousEdge(project.UserID, *plan, index); err == nil && ready {
			edgeSpec = measured
		}
	}
	imageDraft := draft
	if ecommerceFreeDetail(draft) && plan.DesignDirection != "" {
		planningDraft, err := s.freeDetailPlanningDraft(project.UserID, draft)
		if err != nil {
			return nil, err
		}
		// The image prompt must not reintroduce recognized suggestions that
		// the validated plan deliberately replaced. Keep the stored brief intact.
		imageDraft = planningDraft
	}
	if err := validateEcommerceFreeDetailPage(draft, *page, index); err != nil {
		return nil, err
	}
	if draft.ReferenceMode == "detail" && page.ReferenceScreen == nil {
		return nil, BadAuthRequest("本屏缺少参考范围，未提交生成，请重新策划")
	}
	if page.ReferenceScreen != nil && page.ReferenceScreen.ResourceID == "" {
		id, err := s.ecommerceExecutionCrop(project.UserID, run.ID, page.ReferenceScreen)
		if err != nil {
			return nil, err
		}
		page.ReferenceScreen.ResourceID = id
	}
	parameters := map[string]any{"size": page.Ratio, "count": 1}
	for _, key := range []string{"quality", "imageResolution"} {
		if value := run.Parameters[key]; value != nil {
			parameters[key] = value
		}
	}
	prepared := &creationTaskPreparation{}
	if ecommerceReferenceDetail(draft) {
		contract, err := s.prepareReferenceTextTemplate(context.Background(), project.UserID, run.ID, draft, page)
		if err != nil {
			return nil, err
		}
		prepared.ReferenceTextLayer = contract
	}
	refs := ecommerceExecutionReferencesForSlot(draft, page, index)
	prompt := ecommerceExecutionImagePromptForRefs(imageDraft, *plan, *page, refs)
	if imageDraft.AutoPackage != nil && index < len(imageDraft.AutoPackage.Slots) {
		prompt = ecommercePackageImagePrompt(imageDraft, index) + "\n\n" + prompt
	}
	if edgeSpec != "" {
		prompt += "\n【实际接续参考】" + edgeSpec
	}
	task, err := s.createWorkbenchTask(project.UserID, WorkbenchTaskInput{EcommerceProjectID: project.ID, Kind: "image", Model: run.Model, LogicalModelID: run.LogicalModelID, ChannelID: run.ChannelID, Prompt: prompt, Parameters: parameters, References: refs}, "", "", prepared)
	if err != nil {
		return nil, err
	}
	page.TaskID = task.ID
	return s.saveEcommerceExecution(project, draft, plan, task, prepared)
}

type EcommerceRegenerateImageRequest struct {
	ImageID            string `json:"imageId"`
	TaskID             string `json:"taskId,omitempty"`
	ClientSubmissionID string `json:"clientSubmissionId,omitempty"`
	Prompt             string `json:"prompt"`
	Copy               string `json:"copy"`
	ImageModel         string `json:"imageModel,omitempty"`
	Model              string `json:"model,omitempty"`
	LogicalModelID     string `json:"logicalModelId,omitempty"`
	ChannelID          string `json:"channelId,omitempty"`
	Ratio              string `json:"ratio,omitempty"`
	Resolution         string `json:"resolution,omitempty"`
}

// RegenerateEcommerceExecutionImage regenerates one detail screen through the
// server execution pipeline so reference text-layer contracts and free-detail
// product-identity isolation are preserved on single-screen retries.
func (s *Service) RegenerateEcommerceExecutionImage(userID, projectID string, req EcommerceRegenerateImageRequest) (*model.EcommerceProject, *model.Task, error) {
	if err := s.RequireFeature(FeatureEcommerce); err != nil {
		return nil, nil, err
	}
	promptInput := strings.TrimSpace(req.Prompt)
	if promptInput == "" || len(promptInput) > 32000 {
		return nil, nil, BadAuthRequest("提示词不能为空或过长")
	}
	project, err := s.repo.EcommerceProject(userID, projectID)
	if err != nil {
		return nil, nil, err
	}
	var draft EcommerceDraft
	var plan model.EcommercePlan
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return nil, nil, BadAuthRequest("商品草稿数据损坏")
	}
	if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil || len(plan.Images) == 0 {
		return nil, nil, BadAuthRequest("项目缺少可重新生成的策划方案")
	}
	if draft.Execution != nil && draft.Execution.Active() {
		return nil, nil, creationConflict("当前批次仍在生成中，请稍后再单独重新生成")
	}
	index := -1
	for i, item := range plan.Images {
		if (req.ImageID != "" && item.ID == req.ImageID) || (req.ImageID == "" && req.TaskID != "" && item.TaskID == req.TaskID) {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, nil, NotFound("未找到对应的详情屏，请刷新后重试")
	}
	page := &plan.Images[index]
	if req.TaskID != "" && page.TaskID != "" && page.TaskID != req.TaskID {
		return nil, nil, creationConflict("这张图的方案已更新，请刷新后重试")
	}
	promptChanged := promptInput != strings.TrimSpace(page.Prompt)
	copyChanged := req.Copy != page.Copy
	page.Prompt = promptInput
	page.Copy = req.Copy
	if promptChanged {
		page.ManualPrompt = true
	}
	if ratio := strings.TrimSpace(req.Ratio); ratio != "" {
		page.Ratio = ratio
	}
	if resolution := strings.TrimSpace(req.Resolution); resolution != "" {
		page.Resolution = resolution
	}
	if imageModel := strings.TrimSpace(req.ImageModel); imageModel != "" {
		page.ImageModel = imageModel
	}
	if ecommerceReferenceDetail(draft) && page.ReferenceScreen != nil && page.ReferenceScreen.TextLayerVersion == 1 {
		if copyChanged {
			syncReferenceCopyLines(page, req.Copy)
		}
		if err := validateReferenceCopy(draft, *page, index); err != nil {
			return nil, nil, err
		}
	}
	if draft.Execution == nil {
		draft.Execution = &model.EcommerceExecution{ID: "regen-" + newID(), Status: "completed", Stage: "submitted"}
	}
	run := draft.Execution
	modelName := firstNonEmpty(strings.TrimSpace(req.Model), run.Model)
	logicalModelID := firstNonEmpty(strings.TrimSpace(req.LogicalModelID), run.LogicalModelID)
	channelID := firstNonEmpty(strings.TrimSpace(req.ChannelID), run.ChannelID)
	if req.LogicalModelID != "" {
		channelID = ""
	} else if req.ChannelID != "" {
		logicalModelID = ""
	}
	if modelName == "" || (logicalModelID == "" && channelID == "") {
		return nil, nil, BadAuthRequest("请选择已开放的图片模型")
	}
	parameters := map[string]any{"size": defaultString(page.Ratio, draft.Ratio), "count": 1}
	if page.Resolution != "" {
		parameters["imageResolution"] = page.Resolution
	} else if value := run.Parameters["imageResolution"]; value != nil {
		parameters["imageResolution"] = value
	}
	if value := run.Parameters["quality"]; value != nil {
		parameters["quality"] = value
	}
	if page.ReferenceScreen != nil && page.ReferenceScreen.ResourceID == "" {
		id, err := s.ecommerceExecutionCrop(userID, firstNonEmpty(run.ID, project.ID), page.ReferenceScreen)
		if err != nil {
			return nil, nil, err
		}
		page.ReferenceScreen.ResourceID = id
	}
	prepared := &creationTaskPreparation{}
	if ecommerceReferenceDetail(draft) && page.ReferenceScreen != nil && page.ReferenceScreen.TextLayerVersion == 1 {
		contract, err := s.prepareReferenceTextTemplate(context.Background(), userID, firstNonEmpty(run.ID, project.ID), draft, page)
		if err != nil {
			return nil, nil, err
		}
		prepared.ReferenceTextLayer = contract
	}
	var edgeSpec string
	if ecommerceFreeDetail(draft) && index > 0 {
		if measured, ready, err := s.freeDetailPreviousEdge(userID, plan, index); err == nil && ready {
			edgeSpec = measured
		}
	}
	imageDraft := draft
	if ecommerceFreeDetail(draft) && plan.DesignDirection != "" {
		if planningDraft, err := s.freeDetailPlanningDraft(userID, draft); err == nil {
			imageDraft = planningDraft
		}
	}
	refs := ecommerceExecutionReferencesForSlot(draft, page, index)
	prompt := ecommerceExecutionImagePromptForRefs(imageDraft, plan, *page, refs)
	if imageDraft.AutoPackage != nil && index < len(imageDraft.AutoPackage.Slots) {
		prompt = ecommercePackageImagePrompt(imageDraft, index) + "\n\n" + prompt
	}
	if edgeSpec != "" {
		prompt += "\n【实际接续参考】" + edgeSpec
	}
	if promptChanged && ecommerceReferenceDetail(draft) && page.ReferenceScreen != nil && page.ReferenceScreen.TextLayerVersion == 1 {
		prompt += "\n【用户本轮调整要求】" + promptInput
	} else if !promptChanged {
		prompt += "\n【重新生成·保真换一版】在严格保持商品真实外形、高宽比、部件结构、颜色与原包装印字完全不变的前提下重新绘制本屏，改善边缘清晰度、材质质感与细节表现，消除上一版变形或瑕疵。"
	}
	task, err := s.createWorkbenchTask(userID, WorkbenchTaskInput{
		EcommerceProjectID: project.ID,
		ClientSubmissionID: strings.TrimSpace(req.ClientSubmissionID),
		Kind:               WorkbenchKindImage,
		Model:              modelName,
		LogicalModelID:     logicalModelID,
		ChannelID:          channelID,
		Prompt:             prompt,
		Parameters:         parameters,
		References:         refs,
	}, "", "", prepared)
	if err != nil {
		return nil, nil, err
	}
	page.TaskID = task.ID
	saved, err := s.saveEcommerceExecution(project, draft, &plan, task, prepared)
	if err != nil {
		return nil, nil, err
	}
	return saved, task, nil
}

func syncReferenceCopyLines(page *model.EcommercePlanTask, editedCopy string) {
	if page == nil || len(page.ReferenceCopy) == 0 {
		return
	}
	rawLines := strings.Split(strings.ReplaceAll(editedCopy, "\r\n", "\n"), "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	cursor := 0
	for i := range page.ReferenceCopy {
		if page.ReferenceCopy[i].Role == "product-mark" {
			page.ReferenceCopy[i].Text = ""
			continue
		}
		if cursor < len(lines) {
			page.ReferenceCopy[i].Text = lines[cursor]
			cursor++
		} else {
			page.ReferenceCopy[i].Text = ""
		}
	}
}

func (s *Service) RetryEcommerceExecution(userID, projectID, taskID string) (*model.EcommerceProject, error) {
	project, err := s.repo.EcommerceProject(userID, projectID)
	if err != nil {
		return nil, err
	}
	var draft EcommerceDraft
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return nil, err
	}
	run := draft.Execution
	// 已有任务号的批次图片在任务中心重试。项目重试保留 jobs，由原执行器跳过已派发项。
	if run == nil || (run.Kind != "" && taskID != "") {
		return nil, BadAuthRequest("当前创作任务不能重试")
	}
	if err := s.requireEcommerceExecutionAccess(userID, run); err != nil {
		return nil, err
	}
	if taskID != "" {
		var plan model.EcommercePlan
		if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil {
			return nil, err
		}
		for index, page := range plan.Images {
			if page.TaskID != taskID {
				continue
			}
			task, err := s.repo.TaskForUser(userID, taskID)
			if err != nil {
				return nil, err
			}
			if task.Status != model.TaskStatusFailed && task.Status != model.TaskStatusCancelled {
				return nil, BadAuthRequest("只有失败或取消的图片可以重试")
			}
			if task.MediaRecoveryJSON != "" {
				if _, err := s.RecoverTaskMedia(userID, task.ID); err != nil {
					return nil, err
				}
				run.Status, run.Error = "running", ""
				return s.saveEcommerceExecution(project, draft, &plan, nil, nil)
			}
			if !run.Active() && (run.Stage == "submitted" || run.FreeDetailContinuous && run.Stage == "submitting") {
				run.Status, run.Error = "running", ""
			}
			return s.submitEcommerceExecutionImage(project, draft, &plan, index)
		}
		return nil, NotFound("本轮图片任务已更新，请刷新后查看")
	}
	if run.Status != "failed" {
		return nil, BadAuthRequest("当前创作任务不能重试")
	}
	switch run.Stage {
	case "planning", "queued":
		run.Status, run.Stage, run.PlanningTaskID = "queued", "planning", ""
		draft.PlanningTaskID = ""
	case "submitting":
		run.Status = "running"
	default:
		return nil, BadAuthRequest("请在失败图片上点击重试")
	}
	run.Error = ""
	return s.saveEcommerceExecution(project, draft, nil, nil, nil)
}

func (s *Service) ConfirmEcommerceExecution(userID, projectID, decision string) (*model.EcommerceProject, error) {
	if err := s.RequireFeature(FeatureEcommerce); err != nil {
		return nil, err
	}
	project, err := s.repo.EcommerceProject(userID, projectID)
	if err != nil {
		return nil, err
	}
	var draft EcommerceDraft
	var plan model.EcommercePlan
	if err := json.Unmarshal([]byte(project.DraftJSON), &draft); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(project.PlanJSON), &plan); err != nil {
		return nil, err
	}
	if draft.Execution == nil || draft.Execution.Status != "awaiting_confirmation" || (draft.Execution.Stage != "facts" && draft.Execution.Stage != "plan") {
		return nil, BadAuthRequest("当前策划不需要事实确认")
	}
	if decision == "exclude" {
		excludeEcommerceExecutionFacts(&plan)
		draft.Execution.Status, draft.Execution.Stage = "running", "submitting"
	} else if decision == "approve" {
		plan.ConfirmedFacts = append(plan.ConfirmedFacts, plan.UncertainFacts...)
		plan.UncertainFacts = []string{}
		draft.Execution.Status, draft.Execution.Stage = "running", "submitting"
	} else {
		return nil, BadAuthRequest("确认操作无效")
	}
	_, err = s.saveEcommerceExecution(project, draft, &plan, nil, nil)
	if err != nil {
		return nil, err
	}
	return s.EcommerceProject(userID, projectID)
}

func excludeEcommerceExecutionFacts(plan *model.EcommercePlan) {
	if len(plan.UncertainFacts) == 0 {
		return
	}
	facts, _ := json.Marshal(plan.UncertainFacts)
	exclusion := "以下商品主张未经核实，不得用于本图的文案、标注或视觉功能表达：" + string(facts)
	for _, fact := range plan.UncertainFacts {
		if fact = strings.TrimSpace(fact); fact == "" {
			continue
		}
		if summary := strings.TrimSpace(strings.ReplaceAll(plan.ProductSummary, fact, "")); summary != "" {
			plan.ProductSummary = summary
		} else {
			plan.ProductSummary = "依据参考图保留商品可见外观。"
		}
		if visual := strings.TrimSpace(strings.ReplaceAll(plan.VisualStrategy, fact, "")); visual != "" {
			plan.VisualStrategy = visual
		} else {
			plan.VisualStrategy = "采用各屏策划的构图、光线与版式。"
		}
		for i := range plan.Images {
			page := &plan.Images[i]
			if page.TaskID != "" {
				continue
			}
			for _, field := range []*string{&page.Copy, &page.Prompt, &page.VerifiedClaims, &page.MainVisual, &page.Composition, &page.DisplayAssignment} {
				*field = strings.ReplaceAll(*field, fact, "")
			}
		}
	}
	for i := range plan.Images {
		page := &plan.Images[i]
		if page.TaskID == "" {
			page.NegativePrompt += "\n" + exclusion
		}
	}
	plan.QualityChecks = append(plan.QualityChecks, exclusion)
	plan.UncertainFacts = []string{}
}

func ecommerceExecutionReferences(draft EcommerceDraft, page *model.EcommercePlanTask) []workbench.TaskReference {
	return ecommerceExecutionReferencesForSlot(draft, page, -1)
}

func ecommerceExecutionReferencesForSlot(draft EcommerceDraft, page *model.EcommercePlanTask, index int) []workbench.TaskReference {
	if ecommerceFreeDetail(draft) && page != nil && page.ProductView == "none" {
		return nil
	}
	all := append([]EcommerceReference{}, draft.References...)
	// Free-creation inspiration images guide the planning vision model only;
	// never pass competitor photos into the image generator as edit sources.
	if draft.ReferenceMode != "detail" && !ecommerceFreeDetail(draft) {
		sources := ecommerceLayoutSources(draft)
		if len(sources) > 0 {
			if number := ecommercePackageLayoutNumber(draft, index); number > 0 && number <= len(sources) {
				all = append(all, sources[number-1])
			} else if index >= 0 {
				all = append(all, sources[index%len(sources)])
			} else {
				// Without a slot index (preflight/legacy), cap to at most 1 layout reference
				// so multiple competitor images cannot drown out product identity.
				all = append(all, sources[0])
			}
		}
	}
	if page != nil && page.ReferenceScreen != nil {
		// An identity photo is an especially strong visual cue. Information-only
		// sections receive their layout crop, without any product packshot.
		if draft.ReferenceMode == "detail" && page.ReferenceScreen.ProductView == "none" {
			all = nil
			for _, ref := range draft.References {
				if ref.Role == "model" {
					all = append(all, ref)
				}
			}
		}
		all = append(all, EcommerceReference{ResourceID: page.ReferenceScreen.ResourceID})
	}
	refs := []workbench.TaskReference{}
	seen := map[string]bool{}
	for _, ref := range all {
		if ref.ResourceID == "" || seen[ref.ResourceID] || (ref.Role == "model" && !draft.ModelEnabled) {
			continue
		}
		if page != nil && ref.Role == "sku" {
			matches := false
			for _, sku := range draft.Skus {
				if sku.ID == page.SkuID && sku.ResourceID == ref.ResourceID {
					matches = true
				}
			}
			if !matches {
				continue
			}
		}
		seen[ref.ResourceID] = true
		refs = append(refs, workbench.TaskReference{ResourceID: ref.ResourceID, Kind: "image", Role: "reference"})
	}
	return refs
}

// ecommerceExecutionInputOrder labels the exact images actually sent to the
// image generation model so image numbers in the prompt never drift from refs.
func ecommerceExecutionInputOrder(draft EcommerceDraft, page *model.EcommercePlanTask, refs []workbench.TaskReference) string {
	if len(refs) == 0 {
		return ""
	}
	productIndex := map[string]int{}
	productRole := map[string]string{}
	for i, ref := range draft.References {
		if ref.ResourceID != "" {
			productIndex[ref.ResourceID] = i + 1
			productRole[ref.ResourceID] = ref.Role
		}
	}
	layoutIndex := map[string]int{}
	for i, ref := range ecommerceLayoutSources(draft) {
		if ref.ResourceID != "" {
			layoutIndex[ref.ResourceID] = i + 1
		}
	}
	screenResID := ""
	screenScaffold := false
	if page != nil && page.ReferenceScreen != nil {
		screenResID = page.ReferenceScreen.ResourceID
		screenScaffold = page.ReferenceScreen.TextLayerVersion == 1
	}
	parts := make([]string, 0, len(refs))
	hasProduct := false
	for i, ref := range refs {
		pos := i + 1
		switch {
		case screenResID != "" && ref.ResourceID == screenResID:
			if screenScaffold {
				parts = append(parts, fmt.Sprintf("输入图 %d = 当前屏空白版式底板（仅定义文字留白与卡片边界，不含商品结构）", pos))
			} else {
				parts = append(parts, fmt.Sprintf("输入图 %d = 当前屏参考裁片（仅用于构图、配色、光影与图文版式，禁止复制其中他牌商品造型或标识）", pos))
			}
		case productIndex[ref.ResourceID] > 0:
			if productRole[ref.ResourceID] == "model" {
				parts = append(parts, fmt.Sprintf("输入图 %d = 模特参考图（仅用于人物形象一致）", pos))
			} else {
				hasProduct = true
				parts = append(parts, fmt.Sprintf("输入图 %d = @商品图%d（唯一商品身份依据，严格保持真实外形、自然高宽比、部件数量、原色与包装原文）", pos, productIndex[ref.ResourceID]))
			}
		case layoutIndex[ref.ResourceID] > 0:
			parts = append(parts, fmt.Sprintf("输入图 %d = @参考图%d（仅用于借鉴排版、光影与配色氛围，严禁将参考商品轮廓混入当前商品）", pos, layoutIndex[ref.ResourceID]))
		default:
			parts = append(parts, fmt.Sprintf("输入图 %d = 参考素材", pos))
		}
	}
	summary := strings.Join(parts, "；") + "。"
	if hasProduct {
		summary += "严禁拉伸、压扁、增删零件或拼接不同颜色款；仅展示商品图已可见的结构与角度，无拆解图时不画拆解/透明内胆/悬浮分层。"
	}
	return summary
}

func ecommerceProductGeometryLockLine(draft EcommerceDraft) string {
	parts := []string{}
	if v := strings.TrimSpace(draft.GeometryLock); v != "" {
		parts = append(parts, "外观几何锁："+v)
	}
	if v := strings.TrimSpace(draft.PrintedTexts); v != "" {
		parts = append(parts, "商品本体真实印字（须清晰保留、不乱码不删改）："+v)
	}
	if v := strings.TrimSpace(draft.LockedDetails); v != "" {
		parts = append(parts, "必须保留细节："+v)
	}
	return strings.Join(parts, "\n")
}

func normalizedCommerceImageParameters(draft EcommerceDraft, parameters map[string]any) map[string]any {
	result := map[string]any{"size": defaultString(stringValue(parameters["size"]), draft.Ratio), "count": 1}
	for _, key := range []string{"quality", "imageResolution"} {
		if value := parameters[key]; value != nil {
			result[key] = value
		}
	}
	return result
}

func referenceDetailPhotoGrid(page model.EcommercePlanTask) bool {
	return strings.Contains(page.MainVisual, "局部裁图") || strings.Contains(page.MainVisual, "完整外观局部")
}

func ecommerceExecutionImagePrompt(draft EcommerceDraft, plan model.EcommercePlan, page model.EcommercePlanTask) string {
	return ecommerceExecutionImagePromptForRefs(draft, plan, page, ecommerceExecutionReferences(draft, &page))
}

func ecommerceExecutionImagePromptForRefs(draft EcommerceDraft, plan model.EcommercePlan, page model.EcommercePlanTask, refs []workbench.TaskReference) string {
	if ecommerceFreeDetail(draft) && page.FreeDetailShot != nil {
		return freeDetailExecutionPromptForRefs(draft, plan, page, refs)
	}
	inputOrder := ecommerceExecutionInputOrder(draft, &page, refs)
	geometryLock := ecommerceProductGeometryLockLine(draft)
	if ecommerceReferenceDetail(draft) && page.ReferenceScreen != nil && page.ReferenceScreen.TextLayerVersion == 1 {
		composition, visual, scene := page.Composition, page.MainVisual, page.SceneAdaptation
		if referenceDetailPhotoGrid(page) {
			// The original reference's exploded-view wording is descriptive data,
			// not an instruction to manufacture detachable parts of this product.
			composition = "按底板保留标题区域；下方为独立细节照片拼贴，每个取景都有完整的矩形照片边界和自己的背景。"
			visual = strings.Split(visual, "，替换参考")[0]
			scene = "每个取景使用相同配色的中性摄影背景，独立取景并排入有边框的矩形照片；各照片只展示完整相连的商品外观，放在标题下方，不放在标题背后。"
		}
		productInfoParts := []string{}
		for _, item := range []string{draft.ProductName, draft.Brand, draft.Colors, draft.Materials, draft.Specifications, draft.Claims, plan.ProductSummary, geometryLock} {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				productInfoParts = append(productInfoParts, trimmed)
			}
		}
		anchor := ""
		if page.ReferenceScreen.ProductView != "none" {
			anchor = ecommerceProductAnchor + "\n"
		}
		return anchor + "【输入图分工】" + defaultString(inputOrder, "最后一张附图为当前屏空白版式底板，前面的商品图为唯一商品身份依据。") + "\n最后一张附图是从参考图提取的版式底板，只包含原屏文字位置与卡片形状，照片区域已经清空。在底板的空白照片区域填入本商品照片，严格保留各个卡片的边界、宽高、错位、留白；文字区域必须保持干净，不能让产品或道具侵入。商品真实自然高宽比与结构保真优先于塞满参考卡片：严禁为了填满原卡片高宽比而拉长、压扁、扭曲或重塑商品，宁可自然增加商品周围留白或微调取景距离，也要确保外形、部件数量、颜色与原商品图完全一致。本次只生成照片与设计底图，所有版面标题、正文、编号、英文小标均留空；后续固定文字层会排入文字，不能在底图重复绘字。只保留真实商品自身印字。不能把错位卡片整理成等高网格，照片内环境、道具和互动按下述场景改编。\n固定版式：" + composition + "\n商品替换内容：" + visual + "\n场景改编：" + scene + "\n当前商品资料：" + strings.Join(productInfoParts, "\n") + "\n优先按上传的本商品拆解图还原部件与连接关系。没有拆解图时，原来的悬浮部件位置改为有清晰矩形边界的独立局部照片，每个照片内部都显示真实相连的外观；不能把一个商品沿颜色分界切成几段、悬浮拆开、捏造隐藏零件或照搬模板商品的颜色和结构。"
	}
	copyRule := "不添加任何新文字，保留商品真实 Logo 与包装原文。"
	if page.ImageType == "white" || draft.ImageType == "white" {
		copyRule += "背景为纯白 RGB 255,255,255，完整呈现商品，保留自然接触阴影。"
	}
	if ecommercePlanImageAllowsText(draft, page.ImageType) && page.Copy != "" {
		copyRule = "只允许以下文案和商品自身文字，逐字保留，不增写标签、参数或装饰字；语言：" + draft.Language + "\n" + page.Copy
		if ecommerceFreeDetail(draft) {
			copyRule = "必须在成图中清晰排版呈现以下全部文案，逐字保留，不得省略或擅自改成无字场景图；只允许这些文案与商品自身文字，不增写标签、参数或装饰字；语言：" + draft.Language + "\n" + page.Copy + "\n【本屏信息组件】" + page.InformationComponent + "\n文案置于本屏指定留白区，保证对比度和阅读顺序，不遮住商品关键部件或宠物互动。"
		}
	}
	reference := ""
	if ecommerceFreeDetail(draft) {
		reference = ecommerceFreeDetailImagePrompt(plan, page)
	}
	if screen := page.ReferenceScreen; screen != nil {
		reference = fmt.Sprintf("【本屏参考·视觉执行】只重绘第 %d 屏；内容：%s；布局：%s；视觉：%s。最后一张附图是当前屏的真实参考裁片，其余商品素材用于身份保真。", screen.ScreenIndex, screen.Content, screen.Layout, screen.Visual)
		if inputOrder != "" {
			reference += "\n【输入图分工】" + inputOrder
		}
		reference += "\n保持裁片对应的主体、人物与环境占比、图文位置、背景、配色、光线、字体和信息组件；商品使用本商品真实外观、自然高宽比和原色，严禁为了贴合参考商品轮廓而拉长、压扁或变形，也不能据此把整套背景改成商品颜色。参考版式优先于通用商品居中、换机位、换场景建议。人物场景按本商品用途改编，原图的品牌、参数、功效和百分比不得移植，文字只用本张白名单。"
		if ecommerceReferenceDetail(draft) {
			reference += "参考裁片本身优先于文字概括，原有圆角、边距、留白与每个卡片的宽高和错位均保留；不把卡片改成等高网格，不删原有边缘留白。"
		} else {
			reference += "套内版心与尺度一致，边缘延展到画幅，不加外框和补白。"
		}
		if index := screen.ScreenIndex - 2; index >= 0 && index < len(plan.Images) && plan.Images[index].ReferenceScreen != nil && plan.Images[index].ReferenceScreen.BottomJoin != "" {
			reference += "\n【上边缘衔接】" + plan.Images[index].ReferenceScreen.BottomJoin
		}
		if screen.BottomJoin != "" {
			reference += "\n【下边缘衔接】" + screen.BottomJoin
		}
		switch screen.ProductView {
		case "none":
			reference += "\n本屏商品不出镜，按裁片表现原料、场景、图解或纯信息，不添加整件、包装、缩略商品或替代品牌。"
		case "detail":
			reference += "\n画面只取本屏指定局部，细节就是主视觉，不补全整件或另摆包装。"
		case "supporting":
			reference += "\n商品仅作配角，按裁片原有占比留给环境、人物或信息，不放大到中央。"
		default:
			reference += "\n只在原屏确有商品处展示商品，原屏没有整件时不能补入整件。"
		}
	}
	if draft.AutoPackage != nil && draft.AutoPackage.ReferenceTaskID != "" {
		plan.ProductSummary = strings.Join([]string{draft.ProductName, draft.Brand, draft.Colors, draft.Materials, draft.Specifications, draft.Claims}, "\n")
		if page.ReferenceScreen == nil || page.ReferenceScreen.ProductView != "none" {
			if !strings.Contains(page.Prompt, ecommerceProductAnchor) {
				page.Prompt = ecommerceProductAnchor + ", " + page.Prompt
			}
		}
		reference += "\n商品身份只来自前面的商品图，最后的参考裁片不提供商品结构证据。只展示商品图已经可见的部位和状态：不能因参考画面打开未展示的盖子、露出未知内胆、增加零件或改变开合方式。商品自然比例优先于强行塞满参考轮廓，允许微调周围留白。未知结构位置改用已见外观的局部裁图；背景与卡片不改。"
		return strings.Join([]string{reference, "【临摹要求】参考裁片是唯一版式依据，保留其背景、字体、信息层级和相对位置；不能改成另一张商品海报。商品图只决定商品身份，不决定背景色或强调色。", "【本屏替换内容】" + page.Prompt + "\n" + page.Composition + "\n" + page.MainVisual, "【批准文案，全部呈现且每段只排一次】" + copyRule, "【商品资料】" + plan.ProductSummary + "\n" + geometryLock, "参考中的容量、材质、内部结构、功能承诺、品牌与参数不得复制。不能把用户商品改造成参考里的杯盖、提手或可拆零件，不能把实物按颜色切成悬浮分层；缺少结构证据时只用完整外观局部裁图替代原图示。文字布局按参考裁片；有图标或标签但没有批准文案时留空，不补写卖点。"}, "\n")
	}
	human := ecommerceagent.HumanPhotographyKnowledge
	if ecommerceFreeDetail(draft) {
		human = "人物仅按本屏实际用途出现，动作自然，手部、接触关系、光向与尺度正确；宠物画面以动物与独立商品的真实关系为主，不添加无关人物。"
	}
	blocks := []string{}
	if reference != "" {
		blocks = append(blocks, reference)
	}
	if inputOrder != "" && page.ReferenceScreen == nil {
		blocks = append(blocks, "【输入图分工】"+inputOrder)
	}
	if geometryLock != "" && page.ProductView != "none" {
		blocks = append(blocks, "【商品几何保真锁】\n"+geometryLock)
	}
	if shotBlock := freeDetailShotPrompt(page); shotBlock != "" {
		blocks = append(blocks, shotBlock)
	}
	blocks = append(blocks,
		page.Prompt,
		"【整套视觉系统】"+plan.VisualStrategy,
		"【本屏拍摄】"+page.DisplayAssignment+"\n"+page.Composition+"\n"+page.MainVisual+"\n"+page.Lighting,
		"【商品事实】"+plan.ProductSummary+"\n"+draft.LockedDetails,
		"【画面文字白名单】"+copyRule,
		ecommerceagent.PlatformKnowledgePrompt(draft.Platform, draft.Region, page.ImageType, draft.TypeOptions["purpose"]),
		ecommerceagent.LayoutSafetyRule,
		human,
		"【避免】"+page.NegativePrompt,
	)
	return strings.Join(blocks, "\n\n")
}

func (s *Service) ecommerceExecutionCrop(userID, runID string, screen *model.EcommerceReferenceScreen) (string, error) {
	var pixels [][2]int
	if screen.TopPixel != nil || screen.BottomPixel != nil {
		if screen.TopPixel == nil || screen.BottomPixel == nil {
			return "", BadAuthRequest("参考分屏像素边界不完整")
		}
		pixels = append(pixels, [2]int{*screen.TopPixel, *screen.BottomPixel})
	}
	return s.ecommerceExecutionCropBox(userID, screen.SourceResourceID, fmt.Sprintf("ecommerce-%s-screen-%d", runID, screen.ScreenIndex), 0, screen.Top, 1, screen.Bottom, pixels...)
}

func (s *Service) ecommerceExecutionCropBox(userID, sourceID, key string, left, top, right, bottom float64, exactPixels ...[2]int) (string, error) {
	if !(left >= 0 && top >= 0 && right <= 1 && bottom <= 1 && right > left && bottom > top) {
		return "", BadAuthRequest("参考裁片范围无效")
	}
	_, body, err := s.OpenResource(userID, sourceID)
	if err != nil {
		return "", err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, (32<<20)+1))
	if err != nil {
		return "", err
	}
	if len(data) > 32<<20 {
		return "", BadAuthRequest("参考长图超过处理上限")
	}
	config, _, err := decodeImageConfigWithEXIF(data)
	if err != nil {
		return "", err
	}
	if int64(config.Width)*int64(config.Height) > 80_000_000 {
		return "", BadAuthRequest("参考长图像素过大")
	}
	src, _, err := decodeImageWithEXIF(data)
	if err != nil {
		return "", err
	}
	bounds := src.Bounds()
	rect := image.Rect(bounds.Min.X+int(float64(bounds.Dx())*left), bounds.Min.Y+int(float64(bounds.Dy())*top), bounds.Min.X+int(float64(bounds.Dx())*right), bounds.Min.Y+int(float64(bounds.Dy())*bottom)).Intersect(bounds)
	if len(exactPixels) > 0 {
		y := exactPixels[0]
		if y[0] < 0 || y[1] > bounds.Dy() || y[0] >= y[1] {
			return "", BadAuthRequest("参考分屏像素边界超出原图")
		}
		rect.Min.Y, rect.Max.Y = bounds.Min.Y+y[0], bounds.Min.Y+y[1]
	}
	if rect.Empty() {
		return "", BadAuthRequest("参考裁片范围无效")
	}
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(dst, dst.Bounds(), src, rect.Min, draw.Src)
	var output bytes.Buffer
	if err := png.Encode(&output, dst); err != nil {
		return "", err
	}
	resource, err := s.UploadResourceFile(userID, "参考裁片.png", int64(output.Len()), "image", rect.Dx(), rect.Dy(), 0, bytes.NewReader(output.Bytes()), key)
	if err != nil {
		return "", err
	}
	return resource.ID, nil
}
