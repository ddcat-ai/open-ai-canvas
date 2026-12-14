package app

import (
	"strings"
	"time"

	"yingce/backend/internal/model"
)

func (s *Service) QuoteStudioMedia(userID string, req CreateTaskRequest, kind string) (CreationQuote, error) {
	if err := validateStudioMediaRequest(req, kind); err != nil {
		return CreationQuote{}, err
	}
	preparation := &creationTaskPreparation{}
	req.ClientSubmissionID = ""
	req.creationPrepare = preparation
	task, err := s.CreateTask(userID, req)
	if err != nil {
		return CreationQuote{}, err
	}
	return creationQuoteFor(task, preparation.Order, "", time.Now().Add(5*time.Minute)), nil
}

func (s *Service) SubmitStudioMedia(userID string, req CreateTaskRequest, kind string) (*model.Task, error) {
	if err := validateStudioMediaRequest(req, kind); err != nil {
		return nil, err
	}
	if req.MaxChargeMicrocredits == nil || *req.MaxChargeMicrocredits < 0 {
		return nil, BadAuthRequest("请先核对报价再确认生成")
	}
	req.studioAssetApproval = true
	return s.CreateTask(userID, req)
}

func validateStudioMediaRequest(req CreateTaskRequest, kind string) error {
	metadata, _ := req.Input["metadata"].(map[string]any)
	config, _ := req.Input["config"].(map[string]any)
	switch kind {
	case "image", "audio":
		if req.Operation != kind || stringValue(metadata["studioResourceId"]) == "" ||
			(kind == "audio" && stringValue(config["audioMode"]) != "tts") {
			return BadAuthRequest("请选择剧情参考图或角色配音")
		}
	default:
		return BadAuthRequest("不支持该剧情素材类型")
	}
	if req.Type != "canvas_"+kind || stringValue(req.Input["mode"]) != kind || req.ProjectID != "" ||
		strings.TrimSpace(req.Prompt) == "" || strings.TrimSpace(stringValue(req.Input["prompt"])) != strings.TrimSpace(req.Prompt) ||
		stringValue(metadata["source"]) != "studio-asset" || stringValue(metadata["conversationId"]) == "" ||
		stringValue(metadata["messageId"]) == "" || !strings.HasPrefix(req.ClientSubmissionID, "studio-") ||
		req.Input["agentRequests"] != nil || taskInputUsesWorkflowProvider(req.Input) || taskInputUsesCustomChannel(req.Input) ||
		(req.LogicalModelID == "" && strings.TrimSpace(stringValue(config["channelId"])) == "") {
		return BadAuthRequest("请使用剧情素材中的系统模型确认生成")
	}
	return nil
}
