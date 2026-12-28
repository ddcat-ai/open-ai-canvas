package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type bridgeMediaBindings map[string]string

// Infer the initial geometry and metadata before layout. bindMedia checks
// ownership, readiness and MIME again in the transaction that saves the canvas.
func (s *Service) bridgeResourceKinds(userID string, ops []map[string]any) (map[string]string, error) {
	var ids []string
	for _, op := range ops {
		if op["type"] == "add_node" && stringValue(op["nodeType"]) == "" {
			if id := stringValue(op["resourceId"]); id != "" {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	resources, err := s.repo.ResourcesForUserIDs(userID, ids)
	if err != nil {
		return nil, err
	}
	kinds := make(map[string]string, len(resources))
	for _, resource := range resources {
		kind := normalizeResourceKind("", resource.MimeType)
		if canvasCapabilityRegistry.SupportsGenerationMode(kind) {
			kinds[resource.ID] = kind
		}
	}
	return kinds, nil
}

// Asset and canvas writes share the outer storage lock and transaction. Check
// quotas against that transaction and emit activity only after it commits.
type bridgeCanvasTx struct {
	canvasHost
	assetIDs map[string]string
	repo     *repository.Repository
	policy   RuntimeResourcePolicy
	activity map[string]int
}

func (h *bridgeCanvasTx) WithStorageLock(fn func() error) error { return fn() }

func (h *bridgeCanvasTx) StructuredQuota(userID, kind string, creating bool, delta int64) error {
	usage, err := h.repo.UserStructuredStorageUsage(userID)
	if err != nil {
		return err
	}
	return validateStructuredStorageQuotaWithPolicy(usage, kind, creating, delta, h.policy)
}

func (h *bridgeCanvasTx) RecordActivity(_ string, event string, count int) {
	h.activity[event] += count
}

func (s *Service) saveBridgeCanvas(userID string, payload map[string]any, nodes []map[string]any, pending bridgeMediaBindings) (UserDataSummary, error) {
	save := func(domain *canvas.Service) (UserDataSummary, error) {
		raw, err := json.Marshal(payload)
		if err != nil {
			return UserDataSummary{}, err
		}
		return domain.UpsertUserCanvasProject(userID, raw)
	}
	if len(pending) == 0 {
		return save(s.canvasDomain())
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return UserDataSummary{}, err
	}
	host := canvasHost{svc: s}
	var result UserDataSummary
	activity := map[string]int{}
	err = host.WithStorageLock(func() error {
		return s.repo.Transaction(func(tx *repository.Repository) error {
			h := &bridgeCanvasTx{canvasHost: host, repo: tx, policy: policy.Resource, activity: activity, assetIDs: make(map[string]string)}
			domain := canvas.New(tx, h)
			for _, node := range nodes {
				if id := pending[stringValue(node["id"])]; id != "" {
					if err := h.bindMedia(domain, userID, node, id); err != nil {
						return err
					}
				}
			}
			var saveErr error
			result, saveErr = save(domain)
			return saveErr
		})
	})
	if err != nil {
		return UserDataSummary{}, err
	}
	for event, count := range activity {
		host.RecordActivity(userID, event, count)
	}
	return result, nil
}

func (h *bridgeCanvasTx) bindMedia(domain *canvas.Service, userID string, node map[string]any, id string) error {
	res, err := h.repo.ResourceForUser(userID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return kernel.NotFound("绑定的资源不存在或无权访问: " + id)
	}
	if err != nil {
		return err
	}
	if res.Status != model.ResourceStatusReady {
		return kernel.BadAuthRequest("资源尚未就绪")
	}
	kind := stringValue(node["type"])
	node["mimeType"] = res.MimeType
	if !canvasCapabilityRegistry.SupportsGenerationMode(kind) {
		return nil
	}
	if !strings.HasPrefix(res.MimeType, kind+"/") {
		return kernel.BadAuthRequest("资源格式与节点类型不匹配")
	}
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		node["metadata"] = meta
	}
	key := "resource:" + id
	if stored := stringValue(meta["storageKey"]); stored != "" && stored != key {
		return kernel.BadAuthRequest("节点素材和绑定资源不一致")
	}
	assetID := stringValue(meta["assetId"])
	if assetID == "" {
		assetID = h.assetIDs[key]
	}
	if assetID == "" {
		assetID, err = h.mediaAsset(domain, userID, kind, stringValue(node["title"]), key, res)
		if err != nil {
			return err
		}
		h.assetIDs[key] = assetID
	}
	meta["assetId"], meta["storageKey"], meta["content"] = assetID, key, resourceFileURL(id)
	meta["mimeType"], meta["bytes"] = res.MimeType, res.Size
	if res.Width > 0 && res.Height > 0 {
		meta["naturalWidth"], meta["naturalHeight"] = res.Width, res.Height
	}
	if res.DurationMs > 0 {
		node["durationMs"], meta["durationMs"] = res.DurationMs, res.DurationMs
	}
	delete(node, "resourceId")
	return nil
}

func (h *bridgeCanvasTx) mediaAsset(domain *canvas.Service, userID, kind, title, key string, res *model.Resource) (string, error) {
	candidates, err := h.repo.MediaAssetsByStorageKeyHint(userID, key, []string{kind}, 100)
	if err != nil {
		return "", err
	}
	for _, asset := range candidates {
		var item struct {
			Data struct {
				StorageKey string `json:"storageKey"`
			} `json:"data"`
		}
		if asset.Status != model.AssetVersionStatusArchived && json.Unmarshal([]byte(asset.PayloadJSON), &item) == nil && item.Data.StorageKey == key {
			return asset.ID, nil
		}
	}
	now := time.Now().UTC()
	data := map[string]any{
		"storageKey": key, "mimeType": res.MimeType, "bytes": res.Size,
		"width": res.Width, "height": res.Height, "durationMs": res.DurationMs,
	}
	url := resourceFileURL(res.ID)
	cover := ""
	if kind == "image" {
		data["dataUrl"], cover = url, url
	} else {
		data["url"] = url
	}
	raw, err := json.Marshal(map[string]any{
		"id": newID(), "kind": kind, "title": title, "tags": []string{},
		"coverUrl": cover, "data": data, "createdAt": now, "updatedAt": now,
	})
	if err != nil {
		return "", err
	}
	saved, err := domain.UpsertUserAsset(userID, raw)
	return saved.ID, err
}
