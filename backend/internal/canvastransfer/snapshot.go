package canvastransfer

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"yingce/backend/internal/assets"
)

const MaxMetadataBytes = 32 << 20
const MaxFiles = 10000
const MaxArchiveBytes int64 = 20 << 30

// Source 按依赖层批量读取资产与所需版本，闭包收齐后批量读取文件；回调须校验来源账号的转交权限。
type Source struct {
	Assets   func([]string) (map[string]Asset, error)
	Versions func([]string, []string) (map[string][]Version, error)
	Files    func([]string) (map[string]File, error)
}

// Build 固定画布与资产依赖的闭包；只展开主版本和显式引用版本。
func Build(projects []Document, source Source) (Snapshot, error) {
	snapshot := Snapshot{Projects: projects, Assets: []Asset{}, Files: []File{}}
	assetIDs := map[string]bool{}
	fileIDs := map[string]bool{}
	filePaths := map[string]string{}
	fileNodes := map[string]string{}
	pendingFiles := []string{}
	physicalFiles := map[string]int{}
	seenProjects := map[string]bool{}
	assetIndexes := map[string]int{}
	pendingAssets := []string{}
	requiredVersions := map[string]bool{}
	queriedVersions := map[string]bool{}
	selectedVersions := map[string]bool{}
	queue := make([]any, 0, len(projects))
	nodeLabels := map[string]string{}
	for _, project := range projects {
		id, _ := project["id"].(string)
		if id == "" || seenProjects[id] {
			return snapshot, fmt.Errorf("画布标识缺失或重复")
		}
		seenProjects[id] = true
		if nodes, ok := project["nodes"].([]any); ok {
			for _, value := range nodes {
				if node, ok := value.(map[string]any); ok {
					id, _ := node["id"].(string)
					title, _ := node["title"].(string)
					if id != "" {
						if previous, exists := nodeLabels[id]; exists && previous != title {
							nodeLabels[id] = ""
						} else if !exists {
							nodeLabels[id] = title
						}
					}
				}
			}
		}
		queue = append(queue, project)
	}
	for len(queue) > 0 {
		value := queue[0]
		queue = queue[1:]
		if err := inspect(value, func(field, value string) error {
			if field == "assetVersionId" || field == "primaryVersionId" || field == "versionId" || field == "characterVersionId" || field == "requestedVersionId" {
				requiredVersions[value] = true
			}
			if isAssetField(field) && value != "" && !assetIDs[value] {
				assetIDs[value] = true
				pendingAssets = append(pendingAssets, value)
			}
			return nil
		}); err != nil {
			return snapshot, err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return snapshot, err
		}
		refs, err := assets.CollectDocumentResourceReferences(string(raw))
		if err != nil {
			return snapshot, err
		}
		for _, ref := range refs {
			if fileIDs[ref.ResourceID] {
				continue
			}
			fileIDs[ref.ResourceID] = true
			filePaths[ref.ResourceID] = ref.Path
			fileNodes[ref.ResourceID] = ref.NodeID
			pendingFiles = append(pendingFiles, ref.ResourceID)
		}
		if len(pendingFiles) > MaxFiles || len(assetIDs) > MaxFiles {
			return snapshot, fmt.Errorf("导出依赖数量超出限制")
		}
		if len(queue) == 0 {
			if len(pendingAssets) > 0 {
				loaded, err := source.Assets(pendingAssets)
				if err != nil {
					return snapshot, err
				}
				for _, id := range pendingAssets {
					asset, ok := loaded[id]
					if !ok || asset.ID != id {
						return snapshot, fmt.Errorf("资产依赖 %s 不可转交", id)
					}
					asset.Versions = nil
					assetIndexes[id] = len(snapshot.Assets)
					snapshot.Assets = append(snapshot.Assets, asset)
					queue = append(queue, asset.Payload)
				}
				pendingAssets = nil
				// 未命中的版本可能属于后续才发现的资产，扩展依赖后再核对一次。
				for id := range queriedVersions {
					if !selectedVersions[id] {
						delete(queriedVersions, id)
					}
				}
				continue
			}
			wanted := []string{}
			for id := range requiredVersions {
				if id != "" && !queriedVersions[id] {
					wanted = append(wanted, id)
				}
			}
			if len(wanted) == 0 {
				continue
			}
			if len(wanted)+len(selectedVersions) > MaxFiles {
				return snapshot, fmt.Errorf("资产版本数量超出限制")
			}
			sort.Strings(wanted)
			for _, id := range wanted {
				queriedVersions[id] = true
			}
			owners := make([]string, 0, len(assetIndexes))
			for id := range assetIndexes {
				owners = append(owners, id)
			}
			sort.Strings(owners)
			loaded, err := source.Versions(owners, wanted)
			if err != nil {
				return snapshot, err
			}
			for assetID, versions := range loaded {
				index, ok := assetIndexes[assetID]
				if !ok {
					continue
				}
				asset := &snapshot.Assets[index]
				for _, version := range versions {
					if selectedVersions[version.ID] || !requiredVersions[version.ID] {
						continue
					}
					selectedVersions[version.ID] = true
					if version.VoiceProfileID != "" {
						return snapshot, fmt.Errorf("资产「%v」包含个人音色，需先移除或替换该绑定后再导出", asset.Payload["title"])
					}
					asset.Versions = append(asset.Versions, version)
					var definition any
					if json.Unmarshal(version.Definition, &definition) != nil {
						return snapshot, fmt.Errorf("资产版本定义无效")
					}
					queue = append(queue, definition)
					for _, representation := range version.Representations {
						raw, _ := json.Marshal(representation)
						var value any
						if json.Unmarshal(raw, &value) != nil {
							return snapshot, fmt.Errorf("资产表现无效")
						}
						queue = append(queue, value)
					}
				}
			}
		}
	}
	// 资产和版本闭包可能继续引入文件；全部收齐后再批量鉴权，避免每个引用往返数据库。
	if len(pendingFiles) > 0 {
		files, err := source.Files(pendingFiles)
		if err != nil {
			var dependency *DependencyError
			if errors.As(err, &dependency) {
				copy := *dependency
				copy.Path, copy.NodeID, copy.Label = filePaths[copy.ResourceID], fileNodes[copy.ResourceID], "引用素材"
				if title := nodeLabels[copy.NodeID]; title != "" {
					copy.Label = fmt.Sprintf("节点「%s」的素材", title)
				}
				return snapshot, &copy
			}
			return snapshot, err
		}
		for _, id := range pendingFiles {
			file, ok := files[id]
			if !ok || file.ID != id {
				return snapshot, fmt.Errorf("%s 的媒体不可导出", filePaths[id])
			}
			if file.ObjectIdentity != "" {
				if index, ok := physicalFiles[file.ObjectIdentity]; ok {
					snapshot.Files[index].Aliases = append(snapshot.Files[index].Aliases, id)
					continue
				}
				physicalFiles[file.ObjectIdentity] = len(snapshot.Files)
			}
			snapshot.Files = append(snapshot.Files, file)
		}
	}
	sort.Slice(snapshot.Files, func(i, j int) bool { return snapshot.Files[i].ID < snapshot.Files[j].ID })
	sort.Slice(snapshot.Assets, func(i, j int) bool { return snapshot.Assets[i].ID < snapshot.Assets[j].ID })
	// 版本定义和表现都可能引入下一层资产，闭包稳定后才能判定明确版本缺失。
	return snapshot, ValidateSnapshot(snapshot)
}

func isAssetField(field string) bool {
	switch field {
	case "assetId", "assetIds", "characterAssetId", "sceneAssetId", "propAssetId", "referenceAssetId", "referenceAssetIds", "linkedAssetId":
		return true
	}
	return false
}

func inspect(value any, visit func(string, string) error) error {
	return inspectField(value, "", visit)
}
func inspectField(value any, field string, visit func(string, string) error) error {
	return inspectContext(value, field, false, false, visit)
}

func inspectContext(value any, field string, plainText bool, drawing bool, visit func(string, string) error) error {
	switch item := value.(type) {
	case map[string]any:
		plainText = plainText || item["type"] == "text" || item["kind"] == "text"
		drawing = drawing || field == "drawingDocument"
		for key, child := range item {
			if key == "content" && plainText {
				continue
			}
			nextField := key
			if drawing && key == "assetId" {
				nextField = "drawingAssetId"
			}
			if err := inspectContext(child, nextField, plainText, drawing, visit); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range item {
			if err := inspectContext(child, field, plainText, drawing, visit); err != nil {
				return err
			}
		}
	case string:
		return visit(field, item)
	}
	return nil
}

func ValidateSnapshot(snapshot Snapshot) error {
	if len(snapshot.Projects) == 0 || len(snapshot.Projects) > 100 {
		return fmt.Errorf("每次导入须包含 1–100 张画布")
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil || len(encoded) > MaxMetadataBytes {
		return fmt.Errorf("画布迁移元数据超过限制")
	}
	files := map[string]bool{}
	paths := map[string]bool{}
	var total int64
	for _, file := range snapshot.Files {
		if file.ID == "" || len(file.ID) > 80 || assets.ValidID(file.ID) == "" || files[file.ID] || !SafePath(file.Path) || paths[file.Path] || file.Bytes <= 0 || file.Bytes > MaxArchiveBytes {
			return fmt.Errorf("媒体清单身份、路径或大小无效")
		}
		files[file.ID] = true
		for _, alias := range file.Aliases {
			if alias == "" || len(alias) > 80 || assets.ValidID(alias) == "" || files[alias] {
				return fmt.Errorf("媒体别名身份无效或重复")
			}
			files[alias] = true
		}
		paths[file.Path] = true
		total += file.Bytes
		if total > MaxArchiveBytes {
			return fmt.Errorf("解压后媒体超过限制")
		}
	}
	if len(files) > MaxFiles {
		return fmt.Errorf("媒体条目超过限制")
	}
	assetIDs := map[string]bool{}
	versionIDs := map[string]bool{}
	for _, asset := range snapshot.Assets {
		if asset.ID == "" || assetIDs[asset.ID] {
			return fmt.Errorf("资产身份缺失或重复")
		}
		if len(asset.Payload) == 0 {
			return fmt.Errorf("资产 %s 的载荷不能为空", asset.ID)
		}
		assetIDs[asset.ID] = true
		for _, version := range asset.Versions {
			if version.ID == "" || versionIDs[version.ID] {
				return fmt.Errorf("资产版本身份缺失或重复")
			}
			versionIDs[version.ID] = true
		}
	}
	for _, project := range snapshot.Projects {
		if _, ok := project["nodes"].([]any); !ok {
			return fmt.Errorf("画布节点列表无效")
		}
	}
	return inspect(snapshotValue(snapshot), func(field, value string) error {
		if (field == "assetVersionId" || field == "primaryVersionId" || field == "characterVersionId" || field == "requestedVersionId") && value != "" && !versionIDs[value] {
			return fmt.Errorf("缺少资产版本 %s", value)
		}
		if isAssetField(field) && value != "" && !assetIDs[value] {
			return fmt.Errorf("缺少资产定义 %s", value)
		}
		if isMediaField(field) {
			if id := assets.ResourceID(value); id != "" && !files[id] {
				return fmt.Errorf("缺少媒体文件 %s", id)
			}
			if strings.HasPrefix(value, "blob:") || strings.HasPrefix(value, "data:") || (field == "storageKey" && value != "" && assets.ResourceID(value) == "") {
				return fmt.Errorf("包含未持久化媒体，请先上传或替换")
			}
			if (strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://")) && assets.ResourceID(value) == "" {
				return fmt.Errorf("外链媒体须先保存为本站素材")
			}
		}
		if (field == "voiceProfileId" || field == "providerVoiceId" || field == "privateModelId") && value != "" {
			return fmt.Errorf("个人音色或私有模型不能转交，请先替换")
		}
		return nil
	})
}

func snapshotValue(snapshot Snapshot) any {
	raw, _ := json.Marshal(snapshot)
	var value any
	_ = json.Unmarshal(raw, &value)
	return value
}

func isMediaField(field string) bool {
	switch field {
	case "storageKey", "content", "previewContent", "url", "dataUrl", "dataURL", "coverUrl", "imageUrl", "videoUrl", "audioUrl", "referenceUrl", "referenceUrls", "drawingPreviewStorageKey", "drawingPreviewUrl", "artifactRef", "providerArtifactRef", "characterCoverUrl", "characterVoiceSampleUrl", "resourceId", "resourceIds", "sourceResourceId", "canvasResourceId", "referenceResourceId", "referenceResourceIds", "sampleResourceId", "src", "coverStorageKey", "voiceSampleStorageKey", "previewStorageKey":
		return true
	}
	return false
}
