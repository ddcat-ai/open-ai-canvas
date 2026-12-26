package app

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// BridgeMCPCanvasSummary exposes compact metadata so local Codex / Claude Code
// never pulls megabyte canvas blobs into context unless explicitly requested.
type BridgeMCPCanvasSummary struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Revision        int64  `json:"revision"`
	NodeCount       int    `json:"nodeCount"`
	ConnectionCount int    `json:"connectionCount"`
	UpdatedAt       string `json:"updatedAt"`
}

type BridgeMCPCanvasOpRequest struct {
	ExpectedRevision int64            `json:"expectedRevision"`
	Ops              []map[string]any `json:"ops"`
}

// BridgeMCPListCanvases serves `yingce-bridge mcp` using the bound device identity.
func (s *Service) BridgeMCPListCanvases(device *model.BridgeDevice, limit int) ([]BridgeMCPCanvasSummary, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if device == nil || device.Status != "active" {
		return nil, kernel.Unauthorized("设备未授权")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	page, err := s.UserCanvasProjectsPage(device.UserID, 1, limit, "", "", "updated")
	if err != nil {
		return nil, err
	}
	out := make([]BridgeMCPCanvasSummary, 0, len(page.Projects))
	for _, item := range page.Projects {
		title := item.Title
		if title == "" {
			title = item.ID
		}
		out = append(out, BridgeMCPCanvasSummary{
			ID:        item.ID,
			Title:     title,
			Revision:  item.Revision,
			NodeCount: item.NodeCount,
			UpdatedAt: item.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		})
	}
	return out, nil
}

func (s *Service) BridgeMCPGetCanvas(device *model.BridgeDevice, canvasID string) (map[string]any, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if device == nil || device.Status != "active" {
		return nil, kernel.Unauthorized("设备未授权")
	}
	row, err := s.repo.CanvasProjectForUser(device.UserID, strings.TrimSpace(canvasID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("画布不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		ID          string           `json:"id"`
		Name        string           `json:"name"`
		Title       string           `json:"title"`
		Nodes       []map[string]any `json:"nodes"`
		Connections []map[string]any `json:"connections"`
	}
	_ = json.Unmarshal([]byte(row.PayloadJSON), &doc)
	nodes := make([]map[string]any, 0, min(len(doc.Nodes), 80))
	for i, n := range doc.Nodes {
		if i >= 80 {
			break
		}
		content := ""
		if c, ok := n["content"].(string); ok {
			content = truncateRunes(c, 240)
		}
		nodes = append(nodes, map[string]any{
			"id":       n["id"],
			"type":     n["type"],
			"title":    n["title"],
			"content":  content,
			"position": n["position"],
		})
	}
	title := doc.Title
	if title == "" {
		title = doc.Name
	}
	return map[string]any{
		"id":              row.ID,
		"title":           title,
		"revision":        row.Revision,
		"nodeCount":       len(doc.Nodes),
		"connectionCount": len(doc.Connections),
		"truncatedNodes":  len(doc.Nodes) > 80,
		"nodes":           nodes,
		"connections":     doc.Connections[:min(len(doc.Connections), 120)],
	}, nil
}

func (s *Service) BridgeMCPApplyCanvasOps(device *model.BridgeDevice, canvasID string, req BridgeMCPCanvasOpRequest) (map[string]any, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if device == nil || device.Status != "active" {
		return nil, kernel.Unauthorized("设备未授权")
	}
	if len(req.Ops) == 0 || len(req.Ops) > 25 {
		return nil, kernel.BadAuthRequest("ops 数量必须在 1 到 25 之间")
	}
	row, err := s.repo.CanvasProjectForUser(device.UserID, strings.TrimSpace(canvasID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("画布不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	if req.ExpectedRevision > 0 && row.Revision != req.ExpectedRevision {
		return nil, kernel.NewAppError(409, "画布版本已更新，请先重新读取画布状态再提交修改")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(row.PayloadJSON), &payload); err != nil {
		return nil, kernel.BadAuthRequest("画布内容无法解析")
	}
	nodes := toSliceMap(payload["nodes"])
	conns := toSliceMap(payload["connections"])
	applied := 0
	for _, op := range req.Ops {
		opType, _ := op["type"].(string)
		switch opType {
		case "add_node":
			nodeID := strings.TrimSpace(stringValue(op["nodeId"]))
			if nodeID == "" {
				nodeID = "node_" + newID()
			}
			nodeType := strings.TrimSpace(stringValue(op["nodeType"]))
			if nodeType == "" {
				nodeType = "text"
			}
			pos := op["position"]
			if pos == nil {
				pos = computeBridgeNewNodePosition(nodes, stringValue(op["afterNodeId"]), applied)
			}
			node := map[string]any{
				"id":       nodeID,
				"type":     nodeType,
				"title":    sanitizeBridgeText(stringValue(op["title"]), 120, "新节点"),
				"content":  truncateRunes(stringValue(op["content"]), 32000),
				"position": pos,
			}
			if resID := strings.TrimSpace(stringValue(op["resourceId"])); resID != "" {
				res, resErr := s.repo.ResourceForUser(device.UserID, resID)
				if resErr != nil {
					return nil, kernel.NotFound("绑定的资源不存在或无权访问: " + resID)
				}
				node["resourceId"] = res.ID
				node["mimeType"] = res.MimeType
				if res.Width > 0 && res.Height > 0 {
					node["width"] = res.Width
					node["height"] = res.Height
				}
				if res.DurationMs > 0 {
					node["durationMs"] = res.DurationMs
				}
			}
			if meta, ok := op["metadata"].(map[string]any); ok && len(meta) > 0 {
				node["metadata"] = meta
			}
			nodes = append(nodes, node)
			if fromID := strings.TrimSpace(stringValue(op["connectFrom"])); fromID != "" {
				conns = append(conns, map[string]any{
					"id":     "conn_" + newID(),
					"from":   fromID,
					"to":     nodeID,
					"source": fromID,
					"target": nodeID,
				})
			}
			applied++
		case "update_node":
			targetID := strings.TrimSpace(stringValue(op["nodeId"]))
			patch, _ := op["patch"].(map[string]any)
			if targetID == "" || patch == nil {
				return nil, kernel.BadAuthRequest("update_node 必须提供 nodeId 和 patch")
			}
			found := false
			for i := range nodes {
				if stringValue(nodes[i]["id"]) == targetID {
					for _, k := range []string{"title", "content", "position"} {
						if v, ok := patch[k]; ok {
							if sVal, ok := v.(string); ok && k == "content" {
								v = truncateRunes(sVal, 8000)
							}
							nodes[i][k] = v
						}
					}
					found = true
					break
				}
			}
			if !found {
				return nil, kernel.NotFound("目标节点不存在: " + targetID)
			}
			applied++
		case "connect_nodes":
			fromID := strings.TrimSpace(stringValue(op["fromNodeId"]))
			toID := strings.TrimSpace(stringValue(op["toNodeId"]))
			if fromID == "" || toID == "" {
				return nil, kernel.BadAuthRequest("connect_nodes 必须提供 fromNodeId 和 toNodeId")
			}
			conns = append(conns, map[string]any{
				"id":     "conn_" + newID(),
				"from":   fromID,
				"to":     toID,
				"source": fromID,
				"target": toID,
			})
			applied++
		case "delete_node":
			targetID := strings.TrimSpace(stringValue(op["nodeId"]))
			filtered := nodes[:0]
			for _, n := range nodes {
				if stringValue(n["id"]) != targetID {
					filtered = append(filtered, n)
				}
			}
			nodes = filtered
			applied++
		default:
			return nil, kernel.BadAuthRequest("不支持的画布操作类型: " + opType)
		}
	}
	payload["id"] = row.ID
	payload["nodes"] = nodes
	payload["connections"] = conns
	payload["revision"] = row.Revision
	payload["expectedRevision"] = row.Revision
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	summary, err := s.UpsertUserCanvasProject(device.UserID, raw)
	if err != nil {
		return nil, err
	}
	updated, _ := s.repo.CanvasProjectForUser(device.UserID, row.ID)
	var newRev int64
	if updated != nil {
		newRev = updated.Revision
	}
	return map[string]any{
		"canvasId": row.ID,
		"applied":  applied,
		"revision": newRev,
		"summary":  summary,
	}, nil
}

func (s *Service) BridgeMCPListAssets(device *model.BridgeDevice, limit int) ([]map[string]any, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if device == nil || device.Status != "active" {
		return nil, kernel.Unauthorized("设备未授权")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	assets, err := s.repo.AssetSummaries(device.UserID)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, min(len(assets), limit))
	for i, a := range assets {
		if i >= limit {
			break
		}
		out = append(out, map[string]any{
			"id":        a.ID,
			"title":     a.Title,
			"kind":      a.Kind,
			"category":  a.Category,
			"status":    a.Status,
			"updatedAt": a.UpdatedAt,
		})
	}
	return out, nil
}

func (s *Service) BridgeMCPGetTask(device *model.BridgeDevice, taskID string) (map[string]any, error) {
	if err := s.requireLocalBridgeEnabled(); err != nil {
		return nil, err
	}
	if device == nil || device.Status != "active" {
		return nil, kernel.Unauthorized("设备未授权")
	}
	task, err := s.repo.TaskForUser(device.UserID, strings.TrimSpace(taskID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("任务不存在或无权访问")
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":       task.ID,
		"type":     task.Type,
		"status":   task.Status,
		"stage":    task.Stage,
		"progress": task.Progress,
		"error":    task.Error,
	}, nil
}

func toSliceMap(v any) []map[string]any {
	raw, ok := v.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// computeBridgeNewNodePosition 为未指定坐标的新节点计算防重叠排布位置（支持相对 afterNodeId 向右延展）。
func computeBridgeNewNodePosition(existing []map[string]any, afterNodeID string, seq int) map[string]any {
	if target := strings.TrimSpace(afterNodeID); target != "" {
		for _, n := range existing {
			if stringValue(n["id"]) == target {
				if pos, ok := n["position"].(map[string]any); ok {
					x, _ := pos["x"].(float64)
					y, _ := pos["y"].(float64)
					return map[string]any{"x": x + 380, "y": y}
				}
			}
		}
	}
	if len(existing) == 0 {
		return map[string]any{"x": 120 + (seq%4)*380, "y": 120 + (seq/4)*280}
	}
	maxX, baseY := 120.0, 120.0
	for _, n := range existing {
		if pos, ok := n["position"].(map[string]any); ok {
			x, _ := pos["x"].(float64)
			y, _ := pos["y"].(float64)
			if x >= maxX {
				maxX = x
				baseY = y
			}
		}
	}
	return map[string]any{"x": maxX + 380, "y": baseY}
}
