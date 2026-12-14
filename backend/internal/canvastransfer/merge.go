package canvastransfer

import (
	"encoding/json"
	"math"
)

// MergeProjects 只追加导入节点；每张源画布放入独立框，保留原有父子结构和相对位置。
func MergeProjects(target Document, projects []Document, x, y float64) (Document, []string, []string) {
	raw, _ := json.Marshal(target)
	var result Document
	_ = json.Unmarshal(raw, &result)
	nodes, _ := result["nodes"].([]any)
	edges, _ := result["connections"].([]any)
	nodeIDs := []string{}
	edgeIDs := []string{}
	for _, project := range projects {
		sourceNodes, _ := project["nodes"].([]any)
		left, top, right, bottom := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, value := range sourceNodes {
			node, ok := value.(map[string]any)
			if !ok || node["parentId"] != nil && node["parentId"] != "" {
				continue
			}
			position, _ := node["position"].(map[string]any)
			px, py := number(position["x"]), number(position["y"])
			left = math.Min(left, px)
			top = math.Min(top, py)
			right = math.Max(right, px+number(node["width"]))
			bottom = math.Max(bottom, py+number(node["height"]))
		}
		if math.IsInf(left, 0) {
			left, top, right, bottom = 0, 0, 320, 180
		}
		width, height := math.Max(360, right-left+80), math.Max(240, bottom-top+100)
		groupID, _ := project["id"].(string)
		frame := Document{"id": groupID, "type": "frame", "title": project["title"], "position": Document{"x": x, "y": y}, "width": width, "height": height, "metadata": Document{"frame": Document{"collapsed": false, "expandedWidth": width, "expandedHeight": height, "color": "slate"}}}
		membership := Document{"nodeIds": objectIDs(sourceNodes), "sceneIds": objectIDs(collection(project["previsScenes"])), "clipIds": []any{}, "trackIds": []any{}}
		if timeline, ok := project["timeline"].(map[string]any); ok {
			membership["clipIds"] = objectIDs(collection(timeline["clips"]))
			membership["trackIds"] = objectIDs(collection(timeline["tracks"]))
		}
		if project["timeline"] != nil && result["timeline"] == nil {
			membership["createdTimeline"] = true
		}
		frame["metadata"].(Document)["transferGroup"] = membership
		nodes = append(nodes, frame)
		nodeIDs = append(nodeIDs, groupID)
		for _, value := range sourceNodes {
			node, ok := value.(map[string]any)
			if !ok {
				continue
			}
			// 画布父子关系只控制分组，所有 position 仍使用世界坐标。
			position, _ := node["position"].(map[string]any)
			node["position"] = Document{"x": number(position["x"]) - left + x + 40, "y": number(position["y"]) - top + y + 60}
			if node["parentId"] == nil || node["parentId"] == "" {
				node["parentId"] = groupID
			}
			nodes = append(nodes, node)
			if id, ok := node["id"].(string); ok {
				nodeIDs = append(nodeIDs, id)
			}
		}
		if sourceEdges, ok := project["connections"].([]any); ok {
			for _, value := range sourceEdges {
				edges = append(edges, value)
				if edge, ok := value.(map[string]any); ok {
					if id, ok := edge["id"].(string); ok {
						edgeIDs = append(edgeIDs, id)
					}
				}
			}
		}
		if scenes, ok := project["previsScenes"].([]any); ok {
			current, _ := result["previsScenes"].([]any)
			result["previsScenes"] = append(current, scenes...)
		}
		if timeline, ok := project["timeline"].(map[string]any); ok {
			if result["timeline"] == nil {
				result["timeline"] = timeline
			} else if current, ok := result["timeline"].(map[string]any); ok {
				for _, field := range []string{"clips", "tracks"} {
					before, _ := current[field].([]any)
					added, _ := timeline[field].([]any)
					current[field] = append(before, added...)
				}
				current["durationMs"] = math.Max(number(current["durationMs"]), number(timeline["durationMs"]))
			}
		}
		x += width + 120
	}
	result["nodes"] = nodes
	result["connections"] = edges
	return result, nodeIDs, edgeIDs
}

func number(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case json.Number:
		n, _ := v.Float64()
		return n
	}
	return 0
}

func collection(value any) []any { items, _ := value.([]any); return items }
func objectIDs(values []any) []any {
	ids := []any{}
	for _, value := range values {
		if item, ok := value.(map[string]any); ok {
			if id, ok := item["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}
