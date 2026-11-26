package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func plazaOwnedMedia(repo *repository.Repository, owner, id, kind string) (*model.Resource, error) {
	item, err := repo.ResourceForUser(owner, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, BadAuthRequest("所选媒体不在你的个人资源中")
	}
	if err != nil {
		return nil, err
	}
	if item.Status != model.ResourceStatusReady || item.Kind != kind || !strings.HasPrefix(item.MimeType, kind+"/") || !assets.InlineMediaType(item.MimeType) {
		return nil, BadAuthRequest("请选择已上传完成且可播放或显示的" + kind + "资源")
	}
	return item, nil
}

func (s *Service) preparePlazaCanvas(tx *repository.Repository, actor *model.User, work *model.PlazaWork, copyNodeIDs []string) error {
	var project *model.CanvasProject
	var err error
	if work.ProjectID != "" {
		project, err = tx.CanvasProjectForUser(actor.ID, work.ProjectID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return NotFound("个人画布不存在")
		}
		if err != nil {
			return err
		}
	}
	work.DurationMs = 0
	if work.MediaResourceID != "" {
		media, err := plazaOwnedMedia(tx, actor.ID, work.MediaResourceID, work.MediaType)
		if err != nil {
			return err
		}
		if media.Kind == "video" && media.DurationMs > 0 {
			work.DurationMs = media.DurationMs
		}
	} else if work.CandidateID == "" || work.MediaURL == "" {
		return BadAuthRequest("请选择要展示的个人成片或图片")
	}
	if work.CoverResourceID == "" && work.MediaType == "image" {
		work.CoverResourceID = work.MediaResourceID
	}
	if work.CoverResourceID != "" {
		if _, err = plazaOwnedMedia(tx, actor.ID, work.CoverResourceID, "image"); err != nil {
			return err
		}
	} else if work.CandidateID == "" || work.CoverURL == "" {
		return BadAuthRequest("请选择或上传作品封面")
	}
	work.SnapshotJSON = ""
	if !work.RemixRequested {
		work.FocusNodeID = ""
		return nil
	}
	if project == nil || work.FocusNodeID == "" {
		return BadAuthRequest("申请同款需要保存个人画布并选定可替换的输入节点")
	}
	graph, err := freezePlazaGraph(project, work.FocusNodeID, copyNodeIDs)
	if err != nil {
		return err
	}
	for _, node := range graph.Nodes {
		id, kind := plazaText(node, "id"), plazaText(node, "type")
		if resourceID := graph.MediaByNode[id]; resourceID != "" {
			if _, err = plazaOwnedMedia(tx, actor.ID, resourceID, kind); err != nil {
				return err
			}
		}
	}
	raw, err := json.Marshal(graph)
	if err == nil {
		work.SnapshotJSON = string(raw)
	}
	return err
}

func plazaText(m map[string]any, k string) string { value, _ := m[k].(string); return value }

// Persist a projection of editable settings. Project history, task payloads, private
// assets and transient provider URLs have no representation in a plaza snapshot.
func plazaScalars(m map[string]any, fields string) map[string]any {
	out := map[string]any{}
	for _, k := range strings.Fields(fields) {
		switch v := m[k].(type) {
		case string, float64, bool:
			out[k] = v
		}
	}
	return out
}

func freezePlazaGraph(project *model.CanvasProject, focusID string, copyNodes []string) (model.PlazaCanvasSnapshot, error) {
	var input struct {
		Nodes       []map[string]any
		Connections []map[string]any
	}
	graph := model.PlazaCanvasSnapshot{SourceRevision: project.Revision, Nodes: []map[string]any{}, Connections: []map[string]any{}, MediaByNode: map[string]string{}}
	if err := json.Unmarshal([]byte(project.PayloadJSON), &input); err != nil {
		return graph, err
	}
	selected := map[string]bool{}
	for _, id := range copyNodes {
		selected[id] = true
	}
	if selected[focusID] {
		return graph, BadAuthRequest("首个待替换的媒体不能同时列为随副本复制的素材")
	}
	hasInput := map[string]bool{}
	for _, edge := range input.Connections {
		hasInput[plazaText(edge, "toNodeId")] = true
	}
	ids := map[string]bool{}
	hasFocus := false
	for _, n := range input.Nodes {
		id, kind := plazaText(n, "id"), plazaText(n, "type")
		if id == "" || ids[id] {
			return graph, BadAuthRequest("画布节点标识无效或重复")
		}
		ids[id] = true
		if kind == "drawing" {
			return graph, BadAuthRequest("绘图文档保存在本机。请先导出为图片并替换绘图节点，或提交仅展示的作品")
		}
		if !slices.Contains([]string{"text", "image", "video", "audio", "media-conversion", "frame", "config", "script", "batch-table", "colorgrade", "panorama", "skill"}, kind) {
			return graph, BadAuthRequest("当前同款复制尚不支持「" + kind + "」节点，可改为仅展示作品")
		}
		isMedia := kind == "image" || kind == "audio" || kind == "video"
		nm, _ := n["metadata"].(map[string]any)
		if id == focusID && !hasInput[id] && plazaText(nm, "workflowKind") != "final" && (isMedia || kind == "text") {
			hasFocus = true
		}
		if kind == "skill" && nm["skillSnapshot"] == nil && plazaText(nm, "skillId") != "" {
			return graph, BadAuthRequest("技能节点缺少可复用的技能快照，请重新关联后提交")
		}
		if plazaText(nm, "workflowKind") == "character" && (plazaText(nm, "characterAssetId") != "" || plazaText(nm, "officialAssetId") != "") {
			return graph, BadAuthRequest("此角色节点引用独立角色档案。请改用可授权的角色图片和描述后提交同款")
		}
		if kind == "panorama" {
			if cfg, ok := nm["panoramaConfig"].(map[string]any); ok && plazaText(cfg, "directImageUrl") != "" {
				return graph, BadAuthRequest("全景直接引用图片无法随节点复制。请把图片连为输入节点后再提交同款")
			}
		}
		entry := plazaScalars(n, "id type title width height parentId")
		position, _ := n["position"].(map[string]any)
		entry["position"] = plazaScalars(position, "x y")
		meta := plazaScalars(nm, "prompt composerContent textFormat fontSize generationMode generationType model size imageSizeSource imageResolution imageParameters quality count textCount seconds vquality transparentBackground generateAudio watermark audioVoice audioMode audioFormat audioSpeed audioLanguage audioDialect audioInstructions audioSinging naturalWidth naturalHeight freeResize workflowKind workflowTitle workflowDescription workflowProvider runningHubWorkflowId runningHubWorkflowKind videoEditOperation videoReferenceMode videoCameraMoveId videoCameraMovePrompt videoStartFrameNodeId videoEndFrameNodeId storyboardShotDuration storyboardShotCount listMode isBatchRoot batchRootId batchUsesReferenceImages primaryImageId imageBatchExpanded batchSourceNodeId batchRowId batchOperation skillVersion")
		if fields, ok := nm["workflowParameters"].(map[string]any); ok {
			params := map[string]any{}
			for key, value := range fields {
				// RunningHub stores user-edited fields, including file/credential fields
				// for some workflows. Only public scalar configuration can travel.
				parts := strings.Split(strings.ToLower(key), ":")
				name := strings.NewReplacer("_", "", "-", "").Replace(parts[len(parts)-1])
				if strings.Contains(name, "apikey") || strings.Contains(name, "password") || strings.Contains(name, "secret") || name == "token" {
					return graph, BadAuthRequest("工作流含私有凭据字段，请移除后再申请同款")
				}
				switch v := value.(type) {
				case string:
					clean := strings.ToLower(strings.TrimSpace(v))
					if assets.ResourceID(v) != "" || strings.HasPrefix(clean, "https://") || strings.HasPrefix(clean, "http://") || strings.HasPrefix(clean, "data:") || strings.HasPrefix(clean, "blob:") {
						return graph, BadAuthRequest("请将工作流中的直接媒体地址改为画布节点输入后再申请同款")
					}
					params[key] = v
				case float64, bool:
					params[key] = v
				default:
					return graph, BadAuthRequest("工作流含无法安全复制的动态参数，请改为节点输入后提交")
				}
			}
			meta["workflowParameters"] = params
		}
		for _, key := range []string{"batchChildIds", "batchInputNodeIds", "referenceAssetNodeIds"} {
			if list, ok := nm[key].([]any); ok {
				meta[key] = plazaStringList(list)
			}
		}
		if !isMedia && (kind == "text" || kind == "script") {
			meta["content"] = plazaText(nm, "content")
		}
		if isMedia && !selected[id] && !hasInput[id] && (id == focusID || plazaText(nm, "content") != "" || plazaText(nm, "storageKey") != "") {
			meta["plazaReplacementInput"] = true
		}
		if selected[id] {
			resourceID := assets.ResourceID(plazaText(nm, "storageKey"))
			if resourceID == "" {
				resourceID = assets.ResourceID(plazaText(nm, "content"))
			}
			if !isMedia || resourceID == "" {
				return graph, BadAuthRequest("仅已上传的图片、视频或音频可以随同款复制")
			}
			graph.MediaByNode[id] = resourceID
			delete(selected, id)
		}
		if raw, ok := nm["generationSpec"]; ok && raw != nil {
			data, err := json.Marshal(raw)
			if err != nil {
				return graph, err
			}
			spec, err := contract.Decode(data)
			if err != nil {
				return graph, BadAuthRequest("节点生成参数无效：" + err.Error())
			}
			bindings := []contract.ReferenceBinding{}
			for _, binding := range spec.ReferenceBindings {
				if binding.NodeID != "" {
					binding.ResourceID = ""
					binding.TransientID = ""
					binding.Resolution = "latest"
					bindings = append(bindings, binding)
				}
			}
			spec.ReferenceBindings = bindings
			meta["generationSpec"] = spec
		}
		for key, fields := range map[string]string{
			"frame": "color collapsed expandedHeight expandedWidth", "folder": "style theme createdAt", "colorGrade": "brightness contrast saturate hueRotate",
			"panoramaConfig": "projection sourceMode smartBase", "portraitTexture": "personSceneFusion lightingFusion skin texture sharpness", "cameraControl": "enabled camera lens focalLength aperture",
		} {
			if value, ok := nm[key].(map[string]any); ok {
				meta[key] = plazaScalars(value, fields)
			}
		}
		if value, ok := nm["skillSnapshot"].(map[string]any); ok {
			cfg := plazaScalars(value, "id name description category template outputMode outputContract version")
			if tags, ok := value["tags"].([]any); ok {
				cfg["tags"] = plazaStringList(tags)
			}
			meta["skillSnapshot"] = cfg
		}
		if value, ok := nm["mediaConversion"].(map[string]any); ok {
			cfg := plazaScalars(value, "schemaVersion operation videoDepthOnly sourceNodeId outputKind")
			cfg["status"] = "idle"
			meta["mediaConversion"] = cfg
		}
		for _, key := range []string{"storyboard", "batchTable"} {
			if value, ok := nm[key].(map[string]any); ok {
				meta[key] = plazaTableConfig(value)
			}
		}
		meta["status"] = "idle"
		entry["metadata"] = meta
		graph.Nodes = append(graph.Nodes, entry)
	}
	if !hasFocus || len(selected) > 0 {
		return graph, BadAuthRequest("请选择当前画布中的替换节点和可复制素材")
	}
	for _, edge := range input.Connections {
		if !ids[plazaText(edge, "fromNodeId")] || !ids[plazaText(edge, "toNodeId")] {
			return graph, BadAuthRequest("画布含有失效连线，请修复后提交")
		}
		graph.Connections = append(graph.Connections, plazaScalars(edge, "id fromNodeId toNodeId fromHandleId toHandleId fromAnchorRatio toAnchorRatio relation storyboardRowId"))
	}
	return graph, nil
}

func plazaTableConfig(source map[string]any) map[string]any {
	out := plazaScalars(source, "operation concurrency contentKind storyboardTitle globalPrompt aiGenerated referenceMode")
	for _, key := range []string{"referenceNodeIds", "visibleColumns", "storyboardSourceNodeIds"} {
		if list, ok := source[key].([]any); ok {
			out[key] = plazaStringList(list)
		}
	}
	for _, key := range []string{"rows", "storyboardRows", "referenceColumns", "textColumns"} {
		if list, ok := source[key].([]any); ok {
			rows := make([]map[string]any, 0, len(list))
			for _, entry := range list {
				row, _ := entry.(map[string]any)
				fields := plazaScalars(row, "id enabled label type prompt outputNodeId shotNumber durationSeconds plotDescription dialogue narrativeIntent viewerPOV performanceBlocking shotSize camera timeBeats audioEffects lightingAndAtmosphere imageGenerationPrompt videoMotionPrompt continuityOut negativePrompt imageNodeId videoNodeId")
				for group, keys := range map[string]string{"characters": "characterName characterDescription characterImageNodeId", "assetBindings": "nodeId role priority"} {
					if inputs, ok := row[group].([]any); ok {
						items := make([]map[string]any, 0, len(inputs))
						for _, entry := range inputs {
							if item, ok := entry.(map[string]any); ok {
								items = append(items, plazaScalars(item, keys))
							}
						}
						fields[group] = items
					}
				}
				for _, key := range []string{"cells", "imagePromptTemplateVariables", "videoPromptTemplateVariables"} {
					if values, ok := row[key].(map[string]any); ok {
						entries := map[string]string{}
						for k, value := range values {
							if v, ok := value.(string); ok {
								entries[k] = v
							}
						}
						fields[key] = entries
					}
				}
				for _, col := range []string{"inputNodeIds", "textNodeIds", "referenceOverrides", "mustHave", "optionalDetails"} {
					if values, ok := row[col].([]any); ok {
						fields[col] = plazaStringList(values)
					}
				}
				rows = append(rows, fields)
			}
			out[key] = rows
		}
	}
	return out
}
func plazaStringList(input []any) []string {
	out := []string{}
	for _, v := range input {
		if text, ok := v.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

type PlazaCanvasCopy struct {
	ProjectID   string `json:"projectId"`
	FocusNodeID string `json:"focusNodeId"`
}

func (s *Service) checkPlazaCopy(actor *model.User, w *model.PlazaWork, preview bool) error {
	if preview {
		if err := s.RequireAdmin(actor); err != nil {
			return err
		}
		if w.Status != "pending" || !w.RemixRequested {
			return BadAuthRequest("只有申请同款且待审核的作品可以试开")
		}
	} else if w.Status != "published" || !w.RemixEnabled {
		return NotFound("作品当前未开放同款")
	}
	if w.SnapshotJSON == "" {
		return BadAuthRequest("作品缺少已提交的画布版本")
	}
	return nil
}

func (s *Service) CopyPlazaCanvas(ctx context.Context, actor *model.User, id string, preview bool) (*PlazaCanvasCopy, error) {
	if actor == nil {
		return nil, Unauthorized("请先登录")
	}
	w, err := s.repo.PlazaWork(id, false)
	if err != nil {
		return nil, plazaNotFound(err)
	}
	if err = s.checkPlazaCopy(actor, w, preview); err != nil {
		return nil, err
	}
	var graph model.PlazaCanvasSnapshot
	if err = json.Unmarshal([]byte(w.SnapshotJSON), &graph); err != nil {
		return nil, err
	}
	copies := map[string]*model.Resource{}
	// Physical copies are prepared outside the work lock; re-check the exact reviewed
	// version under lock before committing the user's canvas or marking it tested.
	cleanup := func(cause error) error {
		for _, item := range copies {
			del := s.deleteStoredResourceObject(actor.ID, item)
			if del == nil {
				del = s.repo.DeleteResource(actor.ID, item.ID)
			}
			cause = errors.Join(cause, del)
		}
		return cause
	}
	for _, node := range graph.Nodes {
		sourceID := graph.MediaByNode[plazaText(node, "id")]
		if sourceID == "" {
			continue
		}
		target := copies[sourceID]
		if target == nil {
			source, e := plazaOwnedMedia(s.repo, w.SubmitterID, sourceID, plazaText(node, "type"))
			if e != nil {
				return nil, cleanup(e)
			}
			target, e = s.copyPublishedResource(ctx, actor.ID, source)
			if e != nil {
				return nil, cleanup(e)
			}
			copies[sourceID] = target
		}
		meta := node["metadata"].(map[string]any)
		meta["storageKey"] = "resource:" + target.ID
		meta["content"] = assets.FileURL(target.ID)
		meta["mimeType"] = target.MimeType
		meta["status"] = "success"
	}
	now := time.Now().UTC()
	canvasID := newID()
	title := w.Title + " · 同款"
	if preview {
		title = w.Title + " · 审核试开"
	}
	doc := map[string]any{"id": canvasID, "title": title, "createdAt": now, "updatedAt": now, "nodes": graph.Nodes, "connections": graph.Connections, "chatSessions": []any{}, "activeChatId": nil, "previsScenes": []any{}, "backgroundMode": "dots", "showImageInfo": true, "viewport": map[string]any{"x": 0, "y": 0, "k": 1}}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, cleanup(err)
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, cleanup(err)
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	err = s.repo.Transaction(func(tx *repository.Repository) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		live, e := tx.PlazaWork(id, true)
		if e != nil {
			return plazaNotFound(e)
		}
		if e = s.checkPlazaCopy(actor, live, preview); e != nil {
			return e
		}
		if live.SnapshotJSON != w.SnapshotJSON || live.FocusNodeID != w.FocusNodeID || (!live.UpdatedAt.Equal(w.UpdatedAt) && preview) {
			return BadAuthRequest("作品已更新，请重新打开")
		}
		usage, e := tx.UserStructuredStorageUsage(actor.ID)
		if e != nil {
			return e
		}
		if e = validateStructuredStorageQuotaWithPolicy(usage, "canvas", true, int64(len(raw)), policy.Resource); e != nil {
			return e
		}
		item := &model.CanvasProject{ID: canvasID, UserID: actor.ID, Title: title, PayloadJSON: string(raw), CreatedAt: now, UpdatedAt: now}
		if e = canvas.SaveDocumentWithHistory(tx, nil, item, "plaza_remix"); e != nil {
			return e
		}
		if e = tx.Save(&model.PlazaCanvasOrigin{CanvasID: canvasID, WorkID: w.ID, Author: w.Author, SourcePlatform: w.SourcePlatform, SourceURL: w.SourceURL}); e != nil {
			return e
		}
		if preview {
			return tx.MarkPlazaPreviewed(id)
		}
		return nil
	})
	if err != nil {
		return nil, cleanup(err)
	}
	return &PlazaCanvasCopy{ProjectID: canvasID, FocusNodeID: w.FocusNodeID}, nil
}
