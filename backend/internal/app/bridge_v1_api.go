package app

import (
	"encoding/json"
	"errors"
	"image"
	"io"
	"mime/multipart"
	"path"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	canvasdoc "yingce/backend/internal/canvas/document"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// BridgeCreateCanvasRequest 创建新在线画布的设备 API 请求。
type BridgeCreateCanvasRequest struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// BridgeGetCanvasOptions 控制画布读取粒度：summary（默认省 token）、full（全量内容）或单节点精准读取。
type BridgeGetCanvasOptions struct {
	Mode   string
	NodeID string
}

// BridgeDramaActionRequest 控制短剧项目启停或失败重试。
type BridgeDramaActionRequest struct {
	Action string `json:"action"` // start | pause | retry
	Scope  string `json:"scope,omitempty"`
}

func (s *Service) requireActiveBridgeDevice(device *model.BridgeDevice) error {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return err
	}
	if device == nil || device.Status != "active" {
		return kernel.Unauthorized("设备未授权")
	}
	return nil
}

// BridgeListCanvasesWithQuery 支持搜索与分页列出当前账号在线画布。
func (s *Service) BridgeListCanvasesWithQuery(device *model.BridgeDevice, page, limit int, search string) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	result, err := s.UserCanvasProjectsPage(device.UserID, page, limit, "", strings.TrimSpace(search), "updated")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"canvases": bridgeCanvasSummaries(result.Projects),
		"page":     result.Page,
		"pageSize": result.PageSize,
		"total":    result.Total,
	}, nil
}

// BridgeCreateCanvas 为当前绑定账号新建一块空白画布。
func (s *Service) BridgeCreateCanvas(device *model.BridgeDevice, req BridgeCreateCanvasRequest) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	title := sanitizeBridgeText(req.Title, 120, "未命名画布")
	id := "canvas_" + newID()
	now := time.Now().UTC().Format(time.RFC3339)
	doc := map[string]any{
		"id":          id,
		"name":        title,
		"title":       title,
		"description": sanitizeBridgeText(req.Description, 500, ""),
		"revision":    0,
		"nodes":       []any{},
		"connections": []any{},
		"createdAt":   now,
		"updatedAt":   now,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if _, err := s.UpsertUserCanvasProject(device.UserID, raw); err != nil {
		return nil, err
	}
	row, err := s.repo.CanvasProjectForUser(device.UserID, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":        row.ID,
		"title":     title,
		"revision":  row.Revision,
		"nodeCount": 0,
		"updatedAt": row.UpdatedAt.UTC().Format(time.RFC3339),
	}, nil
}

type bridgeCanvasDocument struct {
	Name        string           `json:"name"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Nodes       []map[string]any `json:"nodes"`
	Connections []map[string]any `json:"connections"`
}

func (s *Service) readBridgeCanvas(device *model.BridgeDevice, canvasID string) (*model.CanvasProject, *bridgeCanvasDocument, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, nil, err
	}
	row, err := s.repo.CanvasProjectForUser(device.UserID, strings.TrimSpace(canvasID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, kernel.NotFound("画布不存在或无权访问")
	}
	if err != nil {
		return nil, nil, err
	}
	var doc bridgeCanvasDocument
	if err := json.Unmarshal([]byte(row.PayloadJSON), &doc); err != nil {
		return nil, nil, kernel.BadAuthRequest("画布内容无法解析")
	}
	canvasdoc.NormalizeBridgeConnections(doc.Connections)
	for _, node := range doc.Nodes {
		projectBridgeNode(node)
	}
	return row, &doc, nil
}

// BridgeGetCanvasWithOptions 按摘要、全量或单节点模式读取画布内容。
func (s *Service) BridgeGetCanvasWithOptions(device *model.BridgeDevice, canvasID string, opts BridgeGetCanvasOptions) (map[string]any, error) {
	row, doc, err := s.readBridgeCanvas(device, canvasID)
	if err != nil {
		return nil, err
	}
	title := firstNonEmpty(doc.Title, doc.Name, row.ID)

	// 单节点精准拉取（不截断正文与绑定资源，最省上下文）
	if nodeID := strings.TrimSpace(opts.NodeID); nodeID != "" {
		for _, n := range doc.Nodes {
			if stringValue(n["id"]) == nodeID {
				return map[string]any{
					"canvasId": row.ID,
					"title":    title,
					"revision": row.Revision,
					"node":     n,
				}, nil
			}
		}
		return nil, kernel.NotFound("画布中不存在该节点: " + nodeID)
	}

	full := strings.EqualFold(strings.TrimSpace(opts.Mode), "full")
	if full {
		return map[string]any{
			"id":              row.ID,
			"mode":            "full",
			"title":           title,
			"description":     doc.Description,
			"revision":        row.Revision,
			"nodeCount":       len(doc.Nodes),
			"connectionCount": len(doc.Connections),
			"truncatedNodes":  false,
			"nodes":           doc.Nodes,
			"connections":     doc.Connections,
			"updatedAt":       row.UpdatedAt.UTC().Format(time.RFC3339),
		}, nil
	}

	nodes := bridgeNodeSummaries(doc.Nodes, 120)
	return map[string]any{
		"id":              row.ID,
		"mode":            "summary",
		"title":           title,
		"description":     doc.Description,
		"revision":        row.Revision,
		"nodeCount":       len(doc.Nodes),
		"connectionCount": len(doc.Connections),
		"truncatedNodes":  len(doc.Nodes) > 120,
		"nodes":           nodes,
		"connections":     doc.Connections[:min(len(doc.Connections), 200)],
		"updatedAt":       row.UpdatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func bridgeNodeSummaries(all []map[string]any, limit int) []map[string]any {
	nodes := make([]map[string]any, 0, min(len(all), limit))
	for i, n := range all {
		if i >= limit {
			break
		}
		content := ""
		if c, ok := n["content"].(string); ok {
			content = truncateRunes(c, 240)
		}
		item := map[string]any{
			"id":       n["id"],
			"type":     n["type"],
			"title":    n["title"],
			"content":  content,
			"position": n["position"],
		}
		if resID := extractNodeResourceID(n); resID != "" {
			item["resourceId"] = resID
		}
		nodes = append(nodes, item)
	}
	return nodes
}

func extractNodeResourceID(node map[string]any) string {
	for _, key := range []string{"resourceId", "imageResourceId", "videoResourceId", "audioResourceId"} {
		if v := strings.TrimSpace(stringValue(node[key])); v != "" {
			return v
		}
	}
	if data, ok := node["data"].(map[string]any); ok {
		for _, key := range []string{"resourceId", "imageResourceId", "videoResourceId", "audioResourceId"} {
			if v := strings.TrimSpace(stringValue(data[key])); v != "" {
				return v
			}
		}
	}
	return ""
}

// ===== 短剧项目域 =====

func (s *Service) BridgeListDramas(device *model.BridgeDevice, status string, page, limit int) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	return s.ListDramas(device.UserID, DramaListRequest{Status: strings.TrimSpace(status), Page: page, PageSize: limit})
}

func (s *Service) BridgeGetDrama(device *model.BridgeDevice, projectID string) (DramaSummary, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return DramaSummary{}, err
	}
	return s.DramaSummary(device.UserID, strings.TrimSpace(projectID))
}

// BridgeGetDramaEpisode 支持通过 episodeId 或 1-based 集号读取单集剧本、镜头与剧情段详情。
func (s *Service) BridgeGetDramaEpisode(device *model.BridgeDevice, projectID, episodeRef string) (DramaEpisodeDetail, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return DramaEpisodeDetail{}, err
	}
	pid := strings.TrimSpace(projectID)
	ref := strings.TrimSpace(episodeRef)
	if num, err := strconv.Atoi(ref); err == nil && num > 0 {
		summary, sErr := s.DramaSummary(device.UserID, pid)
		if sErr != nil {
			return DramaEpisodeDetail{}, sErr
		}
		for _, ep := range summary.Episodes {
			if ep.Number == num {
				ref = ep.ID
				break
			}
		}
	}
	return s.DramaEpisodeDetail(device.UserID, pid, ref)
}

func (s *Service) BridgeListDramaCasts(device *model.BridgeDevice, projectID, kind string) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	project, _, err := s.dramaForUser(device.UserID, strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	casts, err := s.repo.DramaCasts(project.ID)
	if err != nil {
		return nil, err
	}
	filter := strings.TrimSpace(kind)
	out := make([]map[string]any, 0, len(casts))
	for _, c := range casts {
		if filter != "" && c.Kind != filter {
			continue
		}
		out = append(out, map[string]any{
			"id":                    c.ID,
			"kind":                  c.Kind,
			"parentId":              c.ParentID,
			"name":                  c.Name,
			"lookName":              c.LookName,
			"role":                  c.Role,
			"description":           c.Description,
			"appearance":            c.Appearance,
			"voiceInstructions":     c.VoiceInstructions,
			"imageStatus":           c.ImageStatus,
			"imageResourceId":       c.ImageResourceID,
			"voiceSampleResourceId": c.VoiceSampleResourceID,
			"locked":                c.Locked,
		})
	}
	return map[string]any{"projectId": project.ID, "casts": out}, nil
}

func (s *Service) BridgeCreateDrama(device *model.BridgeDevice, req CreateDramaRequest) (DramaSummary, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return DramaSummary{}, err
	}
	return s.CreateDrama(device.UserID, req)
}

func (s *Service) BridgeDramaAction(device *model.BridgeDevice, projectID string, req BridgeDramaActionRequest) (any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	pid := strings.TrimSpace(projectID)
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "start":
		return s.SetDramaRunning(device.UserID, pid, true)
	case "pause":
		return s.SetDramaRunning(device.UserID, pid, false)
	case "retry":
		scope := strings.TrimSpace(req.Scope)
		if scope == "" {
			scope = "all"
		}
		return s.RetryFailedDrama(device.UserID, pid, scope)
	default:
		return nil, kernel.BadAuthRequest("不支持的短剧操作: " + req.Action + "（支持 start / pause / retry）")
	}
}

// ===== 资源库域 =====

func (s *Service) BridgeListResources(device *model.BridgeDevice, kind string, limit int) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.repo.Resources(device.UserID, limit*2)
	if err != nil {
		return nil, err
	}
	filter := strings.TrimSpace(kind)
	items := make([]map[string]any, 0, min(len(rows), limit))
	for _, r := range rows {
		if filter != "" && r.Kind != filter {
			continue
		}
		items = append(items, bridgeResourceView(r))
		if len(items) >= limit {
			break
		}
	}
	return map[string]any{"resources": items, "total": len(items)}, nil
}

func (s *Service) BridgeGetResource(device *model.BridgeDevice, resourceID string) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	r, err := s.repo.ResourceForUser(device.UserID, strings.TrimSpace(resourceID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("资源不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	return bridgeResourceView(*r), nil
}

func (s *Service) BridgeOpenResource(device *model.BridgeDevice, resourceID string) (*model.Resource, io.ReadCloser, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, nil, err
	}
	return s.OpenResource(device.UserID, strings.TrimSpace(resourceID))
}

func (s *Service) BridgeUploadResource(device *model.BridgeDevice, header *multipart.FileHeader, kind string) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	if header == nil {
		return nil, kernel.BadAuthRequest("缺少上传文件")
	}
	if strings.TrimSpace(kind) == "" {
		kind = inferBridgeResourceKind(header.Filename)
	}
	var width, height int
	if kind == "image" {
		file, err := header.Open()
		if err != nil {
			return nil, err
		}
		// Some supported formats have no registered Go decoder. Keep dimensions
		// unknown for those formats and leave MIME validation to UploadResource.
		config, _, decodeErr := image.DecodeConfig(io.LimitReader(file, 4<<20))
		file.Close()
		if decodeErr == nil {
			width, height = config.Width, config.Height
		}
	}
	res, err := s.UploadResource(device.UserID, header, kind, width, height, 0)
	if err != nil {
		return nil, err
	}
	return bridgeResourceView(*res), nil
}

func inferBridgeResourceKind(filename string) string {
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lower, ".png"), strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"), strings.HasSuffix(lower, ".webp"), strings.HasSuffix(lower, ".gif"):
		return "image"
	case strings.HasSuffix(lower, ".mp4"), strings.HasSuffix(lower, ".mov"), strings.HasSuffix(lower, ".webm"), strings.HasSuffix(lower, ".mkv"):
		return "video"
	case strings.HasSuffix(lower, ".mp3"), strings.HasSuffix(lower, ".wav"), strings.HasSuffix(lower, ".m4a"), strings.HasSuffix(lower, ".flac"), strings.HasSuffix(lower, ".ogg"):
		return "audio"
	default:
		return "file"
	}
}

func bridgeResourceView(r model.Resource) map[string]any {
	filename := strings.TrimSpace(path.Base(strings.TrimSpace(r.ObjectKey)))
	if filename == "" || filename == "." || filename == "/" {
		filename = r.ID
	}
	return map[string]any{
		"id":         r.ID,
		"kind":       r.Kind,
		"filename":   filename,
		"objectKey":  r.ObjectKey,
		"mimeType":   r.MimeType,
		"sizeBytes":  r.Size,
		"width":      r.Width,
		"height":     r.Height,
		"durationMs": r.DurationMs,
		"status":     r.Status,
		"createdAt":  r.CreatedAt.UTC().Format(time.RFC3339),
	}
}

// ===== 模型能力动态探索域（对标 LibTV model search） =====

func (s *Service) BridgeListModels(device *model.BridgeDevice, capability, search string) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	catalog, err := s.DramaModelCatalog(device.UserID)
	if err != nil {
		return nil, err
	}
	capFilter := strings.ToLower(strings.TrimSpace(capability))
	kw := strings.ToLower(strings.TrimSpace(search))
	items := []DramaModelOption{}
	for capName, list := range catalog.Options {
		if capFilter != "" && capName != capFilter {
			continue
		}
		for _, opt := range list {
			if kw != "" {
				hay := strings.ToLower(opt.Label + " " + opt.Choice.ModelKey + " " + opt.Choice.LogicalModelID + " " + capName)
				if !strings.Contains(hay, kw) {
					continue
				}
			}
			items = append(items, opt)
		}
	}
	return map[string]any{"models": items, "total": len(items)}, nil
}

func (s *Service) BridgeGetModelSchema(device *model.BridgeDevice, modelRef string) (map[string]any, error) {
	if err := s.requireActiveBridgeDevice(device); err != nil {
		return nil, err
	}
	catalog, err := s.DramaModelCatalog(device.UserID)
	if err != nil {
		return nil, err
	}
	target := strings.TrimSpace(modelRef)
	for _, list := range catalog.Options {
		for _, opt := range list {
			if opt.Choice.LogicalModelID == target || opt.Choice.ModelKey == target || opt.Label == target {
				return map[string]any{"model": opt}, nil
			}
		}
	}
	return nil, kernel.NotFound("未找到可用模型: " + target)
}
