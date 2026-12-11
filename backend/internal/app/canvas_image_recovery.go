package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	canvasImageRecoverable = "recoverable"
	canvasImageDeleted     = "deleted"
	canvasImageUnavailable = "unavailable"
)

type CanvasImageRecovery struct {
	NodeID     string `json:"nodeId"`
	TaskID     string `json:"taskId"`
	ResourceID string `json:"resourceId"`
	State      string `json:"state"`
}

type CanvasImageRecoveryResult struct {
	State string      `json:"state"`
	Task  *model.Task `json:"task,omitempty"`
}

type canvasImageRecoveryNode struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Metadata struct {
		TaskID                  string `json:"taskId"`
		Status                  string `json:"status"`
		Content                 string `json:"content"`
		StorageKey              string `json:"storageKey"`
		Locked                  bool   `json:"locked"`
		IsBatchRoot             bool   `json:"isBatchRoot"`
		ResourceReloadAvailable bool   `json:"resourceReloadAvailable"`
	} `json:"metadata"`
}

type canvasOriginalImage struct {
	Task       model.Task
	ResourceID string
	AssetID    string
	MIME       string
	Size       int64
	Width      int
	Height     int
}

func canvasOriginalImageFromTask(task model.Task) (canvasOriginalImage, bool) {
	var result struct {
		Images []struct {
			ResourceID string `json:"resourceId"`
			StorageKey string `json:"storageKey"`
			URL        string `json:"url"`
			MIME       string `json:"mimeType"`
			Size       int64  `json:"bytes"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
		} `json:"images"`
	}
	if json.Unmarshal([]byte(task.ResultJSON), &result) != nil || len(result.Images) != 1 {
		return canvasOriginalImage{}, false
	}
	image := result.Images[0]
	id := assets.ValidID(image.ResourceID)
	if id == "" || assets.ResourceID(image.StorageKey) != id || assets.ResourceID(image.URL) != id || !strings.HasPrefix(image.MIME, "image/") || image.Size <= 0 {
		return canvasOriginalImage{}, false
	}
	return canvasOriginalImage{Task: task, ResourceID: id, AssetID: generationMediaAssetID(task.ID, 0), MIME: image.MIME, Size: image.Size, Width: image.Width, Height: image.Height}, true
}

func (s *Service) canvasImageRecoveryNodes(owner, canvasID string) ([]canvasImageRecoveryNode, error) {
	canvas, err := s.repo.CanvasProjectForUser(owner, canvasID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("画布不存在")
	}
	if err != nil {
		return nil, err
	}
	var document struct {
		Nodes []canvasImageRecoveryNode `json:"nodes"`
	}
	err = json.Unmarshal([]byte(canvas.PayloadJSON), &document)
	return document.Nodes, err
}

func (n canvasImageRecoveryNode) canInspect() bool {
	return n.Type == "image" && !n.Metadata.Locked && !n.Metadata.IsBatchRoot && n.Metadata.Status != "loading"
}

func (n canvasImageRecoveryNode) matchesOriginal(image canvasOriginalImage) bool {
	for _, value := range []string{n.Metadata.Content, n.Metadata.StorageKey} {
		if value != "" && assets.ResourceID(value) != image.ResourceID {
			return false
		}
	}
	return true
}

func (s *Service) canvasImageRecoveryState(node canvasImageRecoveryNode, image canvasOriginalImage) (string, error) {
	if !node.matchesOriginal(image) {
		return "", nil
	}
	resource, err := s.repo.Resource(image.ResourceID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	if resource != nil && (resource.UserID != image.Task.UserID || resource.Kind != "image") {
		return "", nil
	}
	ready, err := s.canvasOriginalResourceReady(resource)
	if err != nil {
		return "", err
	}
	if ready && node.Metadata.Content != "" && node.Metadata.StorageKey != "" && !node.Metadata.ResourceReloadAvailable {
		return "", nil
	}
	if err := s.repo.RequireOriginalMediaNotDeleted(image.Task.UserID, image.AssetID, image.ResourceID); err != nil {
		if errors.Is(err, repository.ErrOriginalMediaDeleted) {
			return canvasImageDeleted, nil
		}
		return "", err
	}
	if ready {
		return canvasImageRecoverable, nil
	}
	binding, err := decodeTaskProtocolBinding(image.Task.ProtocolBindingJSON)
	if err != nil {
		return canvasImageUnavailable, nil
	}
	s.hydrateTaskProviderRequestID(&image.Task)
	if strings.TrimSpace(image.Task.ProviderRequestID) != "" {
		if release, err := s.protocolRegistry().BoundRelease(binding.ProviderID, binding.Digest); err == nil {
			if adapter, ok := release.Registry.Get(binding.ProviderID); ok && strings.TrimSpace(adapter.Metadata().Poll) != "" {
				return canvasImageRecoverable, nil
			}
		}
	}
	return canvasImageUnavailable, nil
}

func (s *Service) canvasOriginalResourceReady(resource *model.Resource) (bool, error) {
	if resource == nil || resource.Status != model.ResourceStatusReady {
		return false, nil
	}
	if resource.Provider != "local" {
		return true, nil
	}
	_, err := os.Stat(s.resourceObjectPath(resource.ObjectKey))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) CanvasImageResultRecoveries(owner, canvasID string) ([]CanvasImageRecovery, error) {
	nodes, err := s.canvasImageRecoveryNodes(owner, canvasID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.repo.SuccessfulCanvasImageTasks(owner, canvasID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]model.Task, len(tasks))
	latest := make(map[string]model.Task, len(tasks))
	for _, task := range tasks {
		if client := taskClientContext(task.InputJSON); client != nil && client.NodeID != "" {
			byID[task.ID] = task
			if _, found := latest[client.NodeID]; !found {
				latest[client.NodeID] = task
			}
		}
	}
	results := make([]CanvasImageRecovery, 0)
	for _, node := range nodes {
		if !node.canInspect() {
			continue
		}
		task := latest[node.ID]
		if node.Metadata.TaskID != "" {
			task = byID[node.Metadata.TaskID]
		}
		if task.ID == "" || taskClientContext(task.InputJSON).NodeID != node.ID {
			continue
		}
		original, ok := canvasOriginalImageFromTask(task)
		if !ok {
			continue
		}
		state, err := s.canvasImageRecoveryState(node, original)
		if err != nil {
			return nil, err
		}
		if state != "" {
			results = append(results, CanvasImageRecovery{NodeID: node.ID, TaskID: task.ID, ResourceID: original.ResourceID, State: state})
		}
	}
	return results, nil
}

func (s *Service) RecoverCanvasImageResult(ctx context.Context, owner, canvasID, nodeID, taskID string) (CanvasImageRecoveryResult, error) {
	options, err := s.CanvasImageResultRecoveries(owner, canvasID)
	if err != nil {
		return CanvasImageRecoveryResult{}, err
	}
	for _, option := range options {
		if option.NodeID != nodeID || option.TaskID != taskID {
			continue
		}
		if option.State != canvasImageRecoverable {
			return CanvasImageRecoveryResult{State: option.State}, nil
		}
		task, err := s.repo.TaskForUser(owner, taskID)
		if err != nil {
			return CanvasImageRecoveryResult{}, err
		}
		original, valid := canvasOriginalImageFromTask(*task)
		if !valid {
			break
		}
		if err := s.restoreCanvasOriginalImage(ctx, original); err != nil {
			if errors.Is(err, repository.ErrOriginalMediaDeleted) {
				return CanvasImageRecoveryResult{State: canvasImageDeleted}, nil
			}
			return CanvasImageRecoveryResult{}, err
		}
		return CanvasImageRecoveryResult{State: canvasImageRecoverable, Task: taskForOutput(*task)}, nil
	}
	return CanvasImageRecoveryResult{}, NotFound("节点当前没有可取回的原图片任务")
}

func (s *Service) restoreCanvasOriginalImage(parent context.Context, image canvasOriginalImage) error {
	task := image.Task
	lease := "manual-recovery:" + newID()
	if err := s.repo.ClaimSucceededTaskProviderRecovery(task.ID, task.UserID, lease, providerTaskRecoveryLeaseDuration); err != nil {
		if errors.Is(err, repository.ErrTaskProviderRecoveryConflict) {
			return kernel.NewAppError(409, "原作品正在取回，请稍后再试")
		}
		return err
	}
	defer s.repo.ReleaseTaskProviderRecovery(task.ID, lease)
	if err := s.repo.RequireOriginalMediaNotDeleted(task.UserID, image.AssetID, image.ResourceID); err != nil {
		return err
	}
	resource, err := s.repo.Resource(image.ResourceID)
	if err == nil {
		if resource.UserID != task.UserID || resource.Kind != "image" {
			return NotFound("原图片资源不存在")
		}
		ready, err := s.canvasOriginalResourceReady(resource)
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		if resource.Status != model.ResourceStatusReady {
			if err := s.discardIncompleteImageRecovery(resource); err != nil {
				return err
			}
			resource = nil
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	ctx, cancel := providerTaskRecoveryContext(parent)
	defer cancel()
	payload, _, err := s.fetchOriginalTaskResult(ctx, task)
	if err != nil {
		return kernel.WrapAppError(502, "原作品暂时取回失败，请稍后再试", err)
	}
	if payload == nil {
		return kernel.NewAppError(409, "原任务结果暂不可用，请稍后再试")
	}
	images, _ := payload["images"].([]any)
	if len(images) != 1 {
		return kernel.NewAppError(502, "原渠道返回的图片数量与任务记录不一致")
	}
	output, _ := images[0].(map[string]any)
	mime, data, err := s.decodeDataURL(inlineMediaValue(output))
	if err != nil || mime != image.MIME || int64(len(data)) != image.Size {
		return kernel.NewAppError(502, "原渠道返回的图片与任务记录不一致")
	}
	if resource != nil {
		return s.repairMissingLocalImage(resource, image.AssetID, data)
	}
	quotaDay, err := s.reserveGeneratedResourceQuota(task.UserID, image.Size)
	if err != nil {
		return err
	}
	_, _, err = s.storeResourceWithID(image.ResourceID, image.AssetID, task.UserID, "image", "generated."+extensionFromMimeType(mime), mime, image.Size, image.Width, image.Height, 0, bytes.NewReader(data), nil, false, s.storeResourceObject)
	if err != nil {
		s.releaseUserUploadQuota(task.UserID, quotaDay, image.Size)
		return err
	}
	s.commitUserUploadQuota(task.UserID, image.Size)
	return s.repo.RequireOriginalMediaNotDeleted(task.UserID, image.AssetID, image.ResourceID)
}

func (s *Service) repairMissingLocalImage(resource *model.Resource, assetID string, data []byte) error {
	path := s.resourceObjectPath(resource.ObjectKey)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".image-recovery-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, writeErr := temporary.Write(data)
	if err := errors.Join(writeErr, temporary.Close()); err != nil {
		return err
	}
	return s.repo.PublishRecoveredResourceObject(resource, assetID, func() error { return os.Rename(temporary.Name(), path) })
}

func (s *Service) discardIncompleteImageRecovery(resource *model.Resource) error {
	if resource.Status != model.ResourceStatusPending && resource.Status != model.ResourceStatusFailed {
		return kernel.NewAppError(409, "原资源状态已变化，请重新打开画布")
	}
	if err := s.deleteStoredResourceObject(resource.UserID, resource); err != nil {
		return err
	}
	return s.repo.DeleteResource(resource.UserID, resource.ID)
}
