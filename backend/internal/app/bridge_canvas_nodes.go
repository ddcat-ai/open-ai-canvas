package app

import (
	"maps"
	"unicode/utf8"

	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/kernel"
)

const bridgeTextLimit = 32000

// The web canvas stores text in metadata, and media prompts separately from
// the result URL. Only the bridge's read model needs the flat content field.
func projectBridgeNode(node map[string]any) {
	meta, _ := node["metadata"].(map[string]any)
	if canvasCapabilityRegistry.SupportsGenerationMode(stringValue(node["type"])) {
		if prompt, ok := cloudAgentMediaPrompt(meta); ok {
			node["content"] = prompt
		}
	} else if text, ok := meta["content"].(string); ok {
		node["content"] = text
	}
	if id := canvasResourceID(stringValue(meta["storageKey"])); id != "" {
		node["resourceId"] = id
	}
}

func bridgeNodeTemplate(existing []map[string]any, id, kind, title, after, content string) map[string]any {
	width, height := cloudAgentAddedNodeSize(kind)
	capability, _ := canvasCapabilityRegistry.Resolve(kind)
	occupied := cloudAgentLayoutNodes(map[string]any{"nodes": existing})
	hint := layout.Position{X: 120, Y: 120}
	for _, other := range occupied {
		right := other.X + other.Width + layout.PlacementGap
		if other.ID == after || right > hint.X {
			hint = layout.Position{X: right, Y: other.Y}
		}
		if other.ID == after {
			break
		}
	}
	pos := layout.FreeSlot(width, height, kind, occupied, &hint, layout.PlacementGap)
	return map[string]any{
		"id": id, "type": kind, "title": sanitizeBridgeText(title, 120, "新节点"),
		"width": width, "height": height, "position": map[string]any{"x": pos.X, "y": pos.Y},
		"metadata": capability.Metadata(content),
	}
}

func bridgeContent(kind string, value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", kernel.BadAuthRequest("节点正文必须是字符串")
	}
	limit := bridgeTextLimit
	if d, ok := canvasCapabilityRegistry.Resolve(kind); ok && d.GenerationMode != "" {
		limit = contract.MaxPromptRunes
	}
	if utf8.RuneCountInString(text) > limit {
		return "", kernel.BadAuthRequest("节点正文或提示词超出长度限制")
	}
	return text, nil
}

func newBridgeNode(existing []map[string]any, id string, op map[string]any, kinds map[string]string) (map[string]any, error) {
	resource := stringValue(op["resourceId"])
	kind := firstNonEmpty(stringValue(op["nodeType"]), kinds[resource], "text")
	content := ""
	if value, ok := op["content"]; ok {
		var err error
		content, err = bridgeContent(kind, value)
		if err != nil {
			return nil, err
		}
	}
	node := bridgeNodeTemplate(existing, id, kind, stringValue(op["title"]), stringValue(op["afterNodeId"]), content)
	if extra, ok := op["metadata"].(map[string]any); ok {
		meta := node["metadata"].(map[string]any)
		maps.Copy(meta, extra)
		if _, supplied := op["content"]; supplied {
			if err := updateBridgeNode(node, map[string]any{"content": content}); err != nil {
				return nil, err
			}
		}
	}
	if pos, ok := op["position"]; ok {
		if err := updateBridgeNode(node, map[string]any{"position": pos}); err != nil {
			return nil, err
		}
	}
	if resource != "" {
		node["resourceId"] = resource
	}
	return node, nil
}

func updateBridgeNode(node, patch map[string]any) error {
	kind := stringValue(node["type"])
	d, _ := canvasCapabilityRegistry.Resolve(kind)
	fields := map[string]any{}
	for key, value := range patch {
		switch key {
		case "content":
			text, err := bridgeContent(kind, value)
			if err != nil {
				return err
			}
			meta, _ := node["metadata"].(map[string]any)
			if meta == nil {
				meta = d.Metadata(text)
				node["metadata"] = meta
			}
			if d.GenerationMode != "" {
				if err := d.ApplyPatch(node, map[string]any{"content": text}); err != nil {
					return kernel.BadAuthRequest(err.Error())
				}
				meta["prompt"], meta["composerContent"] = text, text
			} else {
				if kind == "text" && meta["content"] != text {
					// The web editor prefers richText over plain text when both exist.
					delete(meta, "richText")
				}
				meta["content"] = text
			}
			delete(node, "content")
		case "title":
			fields[key] = value
		case "position":
			pos, ok := value.(map[string]any)
			if !ok || len(pos) == 0 {
				return kernel.BadAuthRequest("position 必须提供 x 或 y 坐标")
			}
			for axis, coord := range pos {
				if axis != "x" && axis != "y" {
					return kernel.BadAuthRequest("不支持的坐标字段: " + axis)
				}
				fields[axis] = coord
			}
		default:
			return kernel.BadAuthRequest("不支持的节点更新字段: " + key)
		}
	}
	if len(fields) != 0 {
		// Geometry and title have the same limits even on plugin nodes.
		common, _ := canvasCapabilityRegistry.Resolve("text")
		if err := common.ApplyPatch(node, fields); err != nil {
			return kernel.BadAuthRequest(err.Error())
		}
	}
	return nil
}

// On reconnect, only repair bridge fields that have no web equivalent yet.
func (pending bridgeMediaBindings) prepareEndpoint(node map[string]any) bool {
	meta, _ := node["metadata"].(map[string]any)
	text, hasText := node["content"].(string)
	if node["type"] == "text" && hasText && meta["content"] == nil {
		if meta == nil {
			meta = map[string]any{}
			node["metadata"] = meta
		}
		meta["content"] = text
		delete(node, "content")
		return true
	}
	id, resource := stringValue(node["id"]), stringValue(node["resourceId"])
	if resource == "" || pending[id] != "" || stringValue(meta["storageKey"]) != "" || stringValue(meta["content"]) != "" || !canvasCapabilityRegistry.SupportsGenerationMode(stringValue(node["type"])) {
		return false
	}
	pending[id] = resource
	return true
}
