package canvastransfer

import (
	"encoding/json"
	"strings"

	"yingce/backend/internal/assets"
)

// NormalizeLocators 使用同一媒体对象的持久 storageKey，避免把 CDN 临时地址和签名写进包。
func NormalizeLocators(value any) {
	switch item := value.(type) {
	case map[string]any:
		key, _ := item["storageKey"].(string)
		resourceID := assets.ResourceID(key)
		if resourceID != "" {
			for _, field := range []string{"content", "previewContent", "url", "dataUrl", "coverUrl"} {
				text, _ := item[field].(string)
				if text != "" && (strings.HasPrefix(text, "http:") || strings.HasPrefix(text, "https:") || strings.HasPrefix(text, "blob:") || strings.HasPrefix(text, "data:")) && assets.ResourceID(text) == "" {
					item[field] = "/api/resources/" + resourceID + "/file"
				}
			}
		}
		if data, ok := item["data"].(map[string]any); ok {
			if cover, _ := item["coverUrl"].(string); cover != "" && assets.ResourceID(cover) == "" {
				if dataKey, _ := data["storageKey"].(string); assets.ResourceID(dataKey) != "" {
					item["coverUrl"] = "/api/resources/" + assets.ResourceID(dataKey) + "/file"
					if item["kind"] == "video" {
						item["coverUrl"] = item["coverUrl"].(string) + "?variant=thumbnail"
					}
				}
			}
		}
		for _, child := range item {
			NormalizeLocators(child)
		}
	case []any:
		for _, child := range item {
			NormalizeLocators(child)
		}
	}
}

func NormalizeSnapshotLocators(snapshot *Snapshot) error {
	return transformSnapshotDocuments(snapshot, NormalizeLocators)
}

// ScopeResourceURLs 在身份重写后绑定目标空间，团队副本不能继续访问源空间的媒体 URL。
func ScopeResourceURLs(snapshot *Snapshot, prefix string) error {
	return transformSnapshotDocuments(snapshot, func(value any) { scopeResourceURLs(value, prefix) })
}

func scopeResourceURLs(value any, prefix string) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			if text, ok := child.(string); ok && isMediaField(key) && strings.HasPrefix(text, "/api/resources/") {
				item[key] = prefix + strings.TrimPrefix(text, "/api/resources/")
			} else {
				scopeResourceURLs(child, prefix)
			}
		}
	case []any:
		for _, child := range item {
			scopeResourceURLs(child, prefix)
		}
	}
}

func transformSnapshotDocuments(snapshot *Snapshot, transform func(any)) error {
	for _, project := range snapshot.Projects {
		transform(project)
	}
	for index := range snapshot.Assets {
		asset := &snapshot.Assets[index]
		transform(asset.Payload)
		for versionIndex := range asset.Versions {
			version := &asset.Versions[versionIndex]
			var definition any
			if err := json.Unmarshal(version.Definition, &definition); err != nil {
				return err
			}
			transform(definition)
			raw, err := json.Marshal(definition)
			if err != nil {
				return err
			}
			version.Definition = raw
			for _, representation := range version.Representations {
				transform(representation.Metadata)
			}
		}
	}
	return nil
}
