package app

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// canvas_build_board 把一份分镜脚本一次展开成制作看板。布局是确定性的服务端计算，
// 不让模型 20 个一批地摆坐标：同样的分镜得到同样的看板，重复调用只补缺失的占位。
const (
	cloudAgentBoardMaxAssets   = 30
	cloudAgentBoardMaxActs     = 12
	cloudAgentBoardColumns     = 6
	cloudAgentBoardAssetWidth  = 360.0
	cloudAgentBoardAssetHeight = 203.0
	cloudAgentBoardShotWidth   = 400.0
	cloudAgentBoardShotHeight  = 225.0
	cloudAgentBoardGap         = 32.0
	cloudAgentBoardFramePad    = 24.0
	cloudAgentBoardFrameHeader = 36.0
)

// 背板颜色只存语义名，前端按主题把它映射成具体颜色。
var cloudAgentBoardFrameColors = []string{"blue", "green", "violet", "amber", "rose", "teal"}

type cloudAgentBoardArgs struct {
	SnapshotHash     string `json:"snapshotHash"`
	StoryboardNodeID string `json:"storyboardNodeId"`
	Overview         string `json:"overview"`
	Assets           []struct {
		ID       string   `json:"id"`
		Category string   `json:"category"`
		Title    string   `json:"title"`
		Prompt   string   `json:"prompt"`
		RowIDs   []string `json:"rowIds"`
	} `json:"assets"`
	Keyframes *bool `json:"keyframes"`
	Videos    *bool `json:"videos"`
	Acts      []struct {
		Label  string   `json:"label"`
		RowIDs []string `json:"rowIds"`
	} `json:"acts"`
}

type cloudAgentBoardPlan struct {
	Canvas     *model.CanvasProject
	Document   map[string]any
	BeforeHash string
	Preview    cloudAgentApprovalPreview
	Counts     map[string]int
	Rows       []map[string]any
	Assets     []string
	Missing    []string
}

func cloudAgentBoardRowPrompt(rows []map[string]any, index int, primary string) string {
	row := rows[index]
	prompt := strings.TrimSpace(stringValue(row[primary]))
	if prompt == "" {
		prompt = strings.TrimSpace(stringValue(row["plotDescription"]))
	}
	appendField := func(key, label string) {
		text := strings.TrimSpace(stringValue(row[key]))
		if text == "" || strings.Contains(prompt, text) {
			return
		}
		if key == "dialogue" || key == "audioEffects" {
			switch text {
			case "-", "—", "/", "无", "暂无", "无台词", "无旁白", "无对白", "无音效", "（无）", "(无)":
				return
			}
		}
		if prompt != "" {
			prompt += "\n"
		}
		prompt += label + "：" + text
	}
	video := primary == "videoMotionPrompt"
	appendField("shotSize", "景别")
	appendField("camera", "机位")
	if video {
		appendField("motion", "运动")
	}
	appendField("lightingAndAtmosphere", "光线与氛围")
	appendField("performanceBlocking", "表演调度")
	if video && prompt != "" {
		appendField("timeBeats", "节拍")
		appendField("dialogue", "台词/旁白")
		appendField("audioEffects", "音效")
		appendField("continuityOut", "落幅")
	}
	if sourceID := stringValue(row["continuityFromRowId"]); index > 0 && sourceID != "" && sourceID == stringValue(rows[index-1]["id"]) {
		return appendStoryboardContinuity(prompt, stringValue(rows[index-1]["continuityOut"]))
	}
	return prompt
}

type cloudAgentBoardActGroup struct {
	label string
	rows  []int
}

type cloudAgentBoardBuilder struct {
	userID            string
	canvasID          string
	args              *cloudAgentBoardArgs
	nodes             []map[string]any
	edges             []map[string]any
	existing          map[string]bool
	rows              []map[string]any
	storyboard        map[string]any
	plan              *cloudAgentBoardPlan
	originX           float64
	originY           float64
	overviewHeight    float64
	assetColumnHeight float64
	keyframes         bool
	videos            bool
	keyframeOfRow     map[string]string
	videoOfRow        map[string]string
}

func prepareCloudAgentBuildBoard(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentBoardPlan, error) {
	args, err := decodeCloudAgentBoardArgs(call)
	if err != nil {
		return nil, err
	}
	canvas, doc, beforeHash, nodes, edges, err := cloudAgentLoadBoardCanvas(repo, userID, canvasID, args)
	if err != nil {
		return nil, err
	}
	storyboard, rows, rowIndex, err := cloudAgentBoardStoryboard(nodes, args)
	if err != nil {
		return nil, err
	}
	if err := validateCloudAgentBoardAssets(args, rowIndex); err != nil {
		return nil, err
	}
	actOfRow, err := cloudAgentBoardActRows(args, rowIndex)
	if err != nil {
		return nil, err
	}
	groups := cloudAgentBoardActGroups(args, rows, rowIndex, actOfRow)
	existing := map[string]bool{}
	for _, node := range nodes {
		existing[stringValue(node["id"])] = true
	}
	originX, originY := cloudAgentBoardOrigin(doc, storyboard)
	plan := &cloudAgentBoardPlan{Canvas: canvas, Document: doc, BeforeHash: beforeHash, Counts: map[string]int{}}
	builder := &cloudAgentBoardBuilder{
		userID: userID, canvasID: canvasID, args: args, nodes: nodes, edges: edges,
		existing: existing, rows: rows, storyboard: storyboard, plan: plan,
		originX: originX, originY: originY,
		keyframes:     args.Keyframes == nil || *args.Keyframes,
		videos:        args.Videos == nil || *args.Videos,
		keyframeOfRow: map[string]string{}, videoOfRow: map[string]string{},
	}
	overviewHeight, cursorX := builder.buildOverview()
	builder.assetColumnHeight = builder.buildAssets(cursorX)
	builder.overviewHeight = overviewHeight
	builder.buildShots(groups)
	if err := builder.buildConnections(); err != nil {
		return nil, err
	}
	doc["nodes"], doc["connections"] = builder.nodes, builder.edges
	plan.Rows = cloudAgentBoardPlanRows(rows, builder.keyframeOfRow, builder.videoOfRow)
	plan.Preview = cloudAgentBoardPreview(plan, len(rows))
	return plan, nil
}

func decodeCloudAgentBoardArgs(call cloudAgentCall) (*cloudAgentBoardArgs, error) {
	var args cloudAgentBoardArgs
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if strings.TrimSpace(args.SnapshotHash) == "" {
		return nil, cloudAgentFieldError("snapshotHash", "required", "搭建看板需要先读取画布并传入 snapshotHash")
	}
	if len(args.Assets) > cloudAgentBoardMaxAssets {
		return nil, cloudAgentFieldError("assets", "item_count", fmt.Sprintf("资产最多 %d 个", cloudAgentBoardMaxAssets))
	}
	if len(args.Acts) > cloudAgentBoardMaxActs {
		return nil, cloudAgentFieldError("acts", "item_count", fmt.Sprintf("分组最多 %d 个", cloudAgentBoardMaxActs))
	}
	if utf8.RuneCountInString(args.Overview) > 4000 {
		return nil, cloudAgentFieldError("overview", "length_exceeded", "总控说明最多 4000 字")
	}
	return &args, nil
}

func cloudAgentLoadBoardCanvas(repo *repository.Repository, userID, canvasID string, args *cloudAgentBoardArgs) (*model.CanvasProject, map[string]any, string, []map[string]any, []map[string]any, error) {
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, nil, "", nil, nil, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return nil, nil, "", nil, nil, err
	}
	beforeHash := cloudAgentCanvasHash(doc)
	if beforeHash != strings.TrimSpace(args.SnapshotHash) {
		return nil, nil, "", nil, nil, &cloudAgentFieldArgumentError{
			error: &cloudAgentArgumentError{creationConflict("画布已变化，本次未搭建看板；请重新读取画布后再调用")},
			Field: "snapshotHash", Issue: "stale_snapshot",
		}
	}
	return canvas, doc, beforeHash, creationMaps(doc["nodes"]), creationMaps(doc["connections"]), nil
}

func cloudAgentBoardStoryboard(nodes []map[string]any, args *cloudAgentBoardArgs) (map[string]any, []map[string]any, map[string]int, error) {
	storyboard := cloudAgentNodeByID(nodes, args.StoryboardNodeID)
	if storyboard == nil || stringValue(storyboard["type"]) != "script" {
		return nil, nil, nil, cloudAgentFieldError("storyboardNodeId", "not_found", "分镜脚本节点不存在；请先用 canvas_create_storyboard 建好分镜")
	}
	storyMeta, _ := storyboard["metadata"].(map[string]any)
	if storyMeta["locked"] == true {
		return nil, nil, nil, cloudAgentFieldError("storyboardNodeId", "target_locked", "分镜已锁定，无法搭建看板")
	}
	table, _ := storyMeta["storyboard"].(map[string]any)
	rows := creationMaps(table["rows"])
	if len(rows) == 0 {
		return nil, nil, nil, cloudAgentFieldError("storyboardNodeId", "invalid_value", "分镜脚本里还没有镜头行")
	}
	rowIndex := map[string]int{}
	for index, row := range rows {
		rowIndex[stringValue(row["id"])] = index
	}
	return storyboard, rows, rowIndex, nil
}

func validateCloudAgentBoardAssets(args *cloudAgentBoardArgs, rowIndex map[string]int) error {
	assetIDs := map[string]bool{}
	for index, asset := range args.Assets {
		field := func(name string) string { return fmt.Sprintf("assets[%d].%s", index, name) }
		if err := validateCloudAgentID(asset.ID, "资产节点 ID", 80); err != nil {
			return cloudAgentFieldError(field("id"), "invalid_value", cloudAgentSafeToolError(err))
		}
		if assetIDs[asset.ID] {
			return cloudAgentFieldError(field("id"), "duplicate", "资产节点 ID 重复")
		}
		assetIDs[asset.ID] = true
		if asset.Category != "character" && asset.Category != "environment" && asset.Category != "prop" {
			return cloudAgentFieldError(field("category"), "invalid_value", "资产类别只能是 character、environment 或 prop")
		}
		if strings.TrimSpace(asset.Title) == "" || utf8.RuneCountInString(asset.Title) > 120 {
			return cloudAgentFieldError(field("title"), "invalid_value", "资产名不能为空且不超过 120 字")
		}
		if strings.TrimSpace(asset.Prompt) == "" || utf8.RuneCountInString(asset.Prompt) > 4000 {
			return cloudAgentFieldError(field("prompt"), "invalid_value", "资产提示词不能为空且不超过 4000 字")
		}
		for position, rowID := range asset.RowIDs {
			if _, ok := rowIndex[rowID]; !ok {
				return cloudAgentFieldError(fmt.Sprintf("assets[%d].rowIds[%d]", index, position), "not_found", "镜头行不存在；请用 canvas_read_storyboard 返回的 rowId")
			}
		}
	}
	return nil
}

func cloudAgentBoardActRows(args *cloudAgentBoardArgs, rowIndex map[string]int) (map[string]int, error) {
	actOfRow := map[string]int{}
	for index, act := range args.Acts {
		if strings.TrimSpace(act.Label) == "" || utf8.RuneCountInString(act.Label) > 60 {
			return nil, cloudAgentFieldError(fmt.Sprintf("acts[%d].label", index), "invalid_value", "分组名不能为空且不超过 60 字")
		}
		for position, rowID := range act.RowIDs {
			if _, ok := rowIndex[rowID]; !ok {
				return nil, cloudAgentFieldError(fmt.Sprintf("acts[%d].rowIds[%d]", index, position), "not_found", "镜头行不存在；请用 canvas_read_storyboard 返回的 rowId")
			}
			if _, taken := actOfRow[rowID]; taken {
				return nil, cloudAgentFieldError(fmt.Sprintf("acts[%d].rowIds[%d]", index, position), "duplicate", "一个镜头行只能属于一个分组")
			}
			actOfRow[rowID] = index
		}
	}
	return actOfRow, nil
}

func cloudAgentBoardActGroups(args *cloudAgentBoardArgs, rows []map[string]any, rowIndex map[string]int, actOfRow map[string]int) []cloudAgentBoardActGroup {
	groups := []cloudAgentBoardActGroup{}
	for _, act := range args.Acts {
		group := cloudAgentBoardActGroup{label: act.Label}
		for _, rowID := range act.RowIDs {
			group.rows = append(group.rows, rowIndex[rowID])
		}
		groups = append(groups, group)
	}
	leftover := cloudAgentBoardActGroup{label: "其他镜头"}
	for index, row := range rows {
		if _, grouped := actOfRow[stringValue(row["id"])]; !grouped {
			leftover.rows = append(leftover.rows, index)
		}
	}
	if len(leftover.rows) > 0 {
		if len(groups) == 0 {
			leftover.label = ""
		}
		groups = append(groups, leftover)
	}
	return groups
}

func cloudAgentBoardOrigin(doc map[string]any, storyboard map[string]any) (float64, float64) {
	// 看板放在现有内容右侧，保证不压住用户已经摆好的节点。
	originX, originY := 80.0, 80.0
	if position, ok := storyboard["position"].(map[string]any); ok {
		originY, _ = position["y"].(float64)
	}
	for _, node := range cloudAgentLayoutNodes(doc) {
		width := node.Width
		if width <= 0 {
			width = 340
		}
		originX = math.Max(originX, node.X+width+200)
	}
	return originX, originY
}

func (b *cloudAgentBoardBuilder) add(node map[string]any) {
	b.nodes = append(b.nodes, node)
	b.existing[stringValue(node["id"])] = true
}

func (b *cloudAgentBoardBuilder) newNode(id, nodeType, title string, x, y, width, height float64, metadata map[string]any) map[string]any {
	return creationAddedNode(CreationCanvasOp{Type: "add_node", ID: id, NodeType: nodeType, Title: truncateRunes(title, 200), X: &x, Y: &y, Width: &width, Height: &height, Metadata: metadata})
}

func (b *cloudAgentBoardBuilder) mediaMetadata(nodeType, prompt string) map[string]any {
	descriptor, _ := cloudAgentNodeCapabilityForType(nodeType)
	return descriptor.Metadata(prompt)
}

func (b *cloudAgentBoardBuilder) frameNode(id, title, color string, x, y, width, height float64) map[string]any {
	return b.newNode(id, "frame", title, x, y, width, height, map[string]any{"frame": map[string]any{"collapsed": false, "expandedWidth": width, "expandedHeight": height, "color": color}})
}

func (b *cloudAgentBoardBuilder) buildOverview() (float64, float64) {
	cursorX := b.originX
	overviewHeight := 0.0
	text := strings.TrimSpace(b.args.Overview)
	if text == "" {
		return overviewHeight, cursorX
	}
	id := cloudAgentID(b.userID, fmt.Sprintf("board:%s:%s:overview", b.canvasID, b.args.StoryboardNodeID))
	if !b.existing[id] {
		descriptor, _ := cloudAgentNodeCapabilityForType("markdown")
		b.add(b.newNode(id, "markdown", "总控 · "+truncateRunes(stringValue(b.storyboard["title"]), 60), cursorX, b.originY, 420, 320, descriptor.Metadata(text)))
		b.plan.Counts["overview"]++
	}
	cursorX += 420 + 80
	return 320, cursorX
}

func (b *cloudAgentBoardBuilder) buildAssets(cursorX float64) float64 {
	// 资产按类别分三列，每列一个背板。
	assetColumnHeight := 0.0
	columnX := cursorX
	for _, category := range []struct{ key, label string }{{"character", "人物"}, {"environment", "场景"}, {"prop", "道具"}} {
		members := []int{}
		for index, asset := range b.args.Assets {
			if asset.Category == category.key && !b.existing[asset.ID] {
				members = append(members, index)
			}
		}
		if len(members) == 0 {
			continue
		}
		frameID := cloudAgentID(b.userID, fmt.Sprintf("board:%s:%s:assets:%s", b.canvasID, b.args.StoryboardNodeID, category.key))
		height := cloudAgentBoardFrameHeader + cloudAgentBoardFramePad*2 + float64(len(members))*cloudAgentBoardAssetHeight + float64(len(members)-1)*cloudAgentBoardGap
		width := cloudAgentBoardAssetWidth + cloudAgentBoardFramePad*2
		if !b.existing[frameID] {
			b.add(b.frameNode(frameID, "资产 · "+category.label, "slate", columnX, b.originY, width, height))
			b.plan.Counts["frames"]++
		}
		for position, index := range members {
			asset := b.args.Assets[index]
			metadata := b.mediaMetadata("image", asset.Prompt)
			metadata["assetCategory"] = asset.Category
			node := b.newNode(asset.ID, "image", asset.Title, columnX+cloudAgentBoardFramePad, b.originY+cloudAgentBoardFrameHeader+cloudAgentBoardFramePad+float64(position)*(cloudAgentBoardAssetHeight+cloudAgentBoardGap), cloudAgentBoardAssetWidth, cloudAgentBoardAssetHeight, metadata)
			node["parentId"] = frameID
			b.add(node)
			b.plan.Assets = append(b.plan.Assets, asset.ID)
			b.plan.Counts["assets"]++
		}
		assetColumnHeight = math.Max(assetColumnHeight, height)
		columnX += width + 40
	}
	return assetColumnHeight
}

func (b *cloudAgentBoardBuilder) buildShots(groups []cloudAgentBoardActGroup) {
	cellHeight := 0.0
	if b.keyframes {
		cellHeight += cloudAgentBoardShotHeight
	}
	if b.videos {
		if cellHeight > 0 {
			cellHeight += 16
		}
		cellHeight += cloudAgentBoardShotHeight
	}
	if cellHeight <= 0 {
		return
	}
	cursorY := b.originY + math.Max(b.overviewHeight, b.assetColumnHeight) + 160
	for groupIndex, group := range groups {
		cursorY += b.buildActGroup(groupIndex, group, cursorY, cellHeight)
	}
}

func (b *cloudAgentBoardBuilder) buildActGroup(groupIndex int, group cloudAgentBoardActGroup, cursorY, cellHeight float64) float64 {
	framed := group.label != ""
	columns := min(cloudAgentBoardColumns, len(group.rows))
	lines := int(math.Ceil(float64(len(group.rows)) / float64(cloudAgentBoardColumns)))
	innerX, innerY := b.originX, cursorY
	frameID := ""
	if framed {
		frameID = b.actFrame(groupIndex, group, columns, lines, cursorY, cellHeight)
		innerX, innerY = b.originX+cloudAgentBoardFramePad, cursorY+cloudAgentBoardFrameHeader+cloudAgentBoardFramePad
	}
	for position, rowPosition := range group.rows {
		row := b.rows[rowPosition]
		rowID := stringValue(row["id"])
		shot := fmt.Sprintf("S%02d", rowPosition+1)
		x := innerX + float64(position%cloudAgentBoardColumns)*(cloudAgentBoardShotWidth+cloudAgentBoardGap)
		y := innerY + float64(position/cloudAgentBoardColumns)*(cellHeight+cloudAgentBoardGap*2)
		b.buildShotCell(rowPosition, row, rowID, shot, frameID, x, y)
	}
	height := float64(lines)*cellHeight + float64(lines-1)*cloudAgentBoardGap*2
	if framed {
		height += cloudAgentBoardFramePad*2 + cloudAgentBoardFrameHeader
	}
	return height + 80
}

func (b *cloudAgentBoardBuilder) actFrame(groupIndex int, group cloudAgentBoardActGroup, columns, lines int, cursorY, cellHeight float64) string {
	frameID := cloudAgentID(b.userID, fmt.Sprintf("board:%s:%s:act:%d", b.canvasID, b.args.StoryboardNodeID, groupIndex))
	width := float64(columns)*cloudAgentBoardShotWidth + float64(columns-1)*cloudAgentBoardGap + cloudAgentBoardFramePad*2
	height := float64(lines)*cellHeight + float64(lines-1)*cloudAgentBoardGap*2 + cloudAgentBoardFramePad*2 + cloudAgentBoardFrameHeader
	if !b.existing[frameID] {
		b.add(b.frameNode(frameID, group.label, cloudAgentBoardFrameColors[groupIndex%len(cloudAgentBoardFrameColors)], b.originX, cursorY, width, height))
		b.plan.Counts["frames"]++
	}
	return frameID
}

func (b *cloudAgentBoardBuilder) buildShotCell(rowPosition int, row map[string]any, rowID, shot, frameID string, x, y float64) {
	if b.keyframes && stringValue(row["imageNodeId"]) == "" {
		b.buildKeyframe(rowPosition, rowID, shot, frameID, x, y)
	}
	if b.videos && stringValue(row["videoNodeId"]) == "" {
		b.buildVideo(rowPosition, row, rowID, shot, frameID, x, y)
	}
}

func (b *cloudAgentBoardBuilder) buildKeyframe(rowPosition int, rowID, shot, frameID string, x, y float64) {
	prompt := cloudAgentBoardRowPrompt(b.rows, rowPosition, "imageGenerationPrompt")
	id := cloudAgentID(b.userID, fmt.Sprintf("board:%s:%s:keyframe:%s", b.canvasID, b.args.StoryboardNodeID, rowID))
	if prompt == "" {
		b.plan.Missing = append(b.plan.Missing, shot+" 关键帧")
		return
	}
	if b.existing[id] {
		return
	}
	node := b.newNode(id, "image", shot+" · 关键帧", x, y, cloudAgentBoardShotWidth, cloudAgentBoardShotHeight, b.mediaMetadata("image", prompt))
	if frameID != "" {
		node["parentId"] = frameID
	}
	b.add(node)
	b.keyframeOfRow[rowID] = id
	b.plan.Counts["keyframes"]++
}

func (b *cloudAgentBoardBuilder) buildVideo(rowPosition int, row map[string]any, rowID, shot, frameID string, x, y float64) {
	prompt := cloudAgentBoardRowPrompt(b.rows, rowPosition, "videoMotionPrompt")
	id := cloudAgentID(b.userID, fmt.Sprintf("board:%s:%s:video:%s", b.canvasID, b.args.StoryboardNodeID, rowID))
	videoY := y
	if b.keyframes {
		videoY = y + cloudAgentBoardShotHeight + 16
	}
	if prompt == "" {
		b.plan.Missing = append(b.plan.Missing, shot+" 视频")
		return
	}
	if b.existing[id] {
		return
	}
	metadata := b.mediaMetadata("video", prompt)
	if keyframeID := firstNonEmpty(stringValue(row["imageNodeId"]), b.keyframeOfRow[rowID]); keyframeID != "" {
		metadata["videoStartFrameNodeId"] = keyframeID
	}
	node := b.newNode(id, "video", shot+" · 视频", x, videoY, cloudAgentBoardShotWidth, cloudAgentBoardShotHeight, metadata)
	if frameID != "" {
		node["parentId"] = frameID
	}
	b.add(node)
	b.videoOfRow[rowID] = id
	b.plan.Counts["videos"]++
}

func (b *cloudAgentBoardBuilder) connect(from, to, fromHandle, assetRowID string) error {
	id := cloudAgentID(b.userID, fmt.Sprintf("board-edge:%s:%s:%s", from, to, fromHandle))
	for _, edge := range b.edges {
		if stringValue(edge["id"]) == id || (stringValue(edge["fromNodeId"]) == from && stringValue(edge["toNodeId"]) == to && stringValue(edge["fromHandleId"]) == fromHandle) {
			return nil
		}
	}
	if err := validateCloudAgentConnectionWithHandles(b.nodes, from, to, fromHandle, "", b.edges); err != nil {
		return err
	}
	edge := map[string]any{"id": id, "fromNodeId": from, "toNodeId": to}
	if fromHandle != "" {
		edge["fromHandleId"] = fromHandle
	}
	if assetRowID != "" {
		edge["relation"], edge["storyboardRowId"] = "storyboard-asset-reference", assetRowID
	}
	b.edges = append(b.edges, edge)
	b.plan.Counts["edges"]++
	return applyCloudAgentStoryboardConnection(b.nodes, from, to, fromHandle, "")
}

func (b *cloudAgentBoardBuilder) buildConnections() error {
	for _, row := range b.rows {
		if err := b.connectRow(row); err != nil {
			return err
		}
	}
	return b.connectAssetRows()
}

func (b *cloudAgentBoardBuilder) connectRow(row map[string]any) error {
	rowID := stringValue(row["id"])
	keyframeID, videoID := b.keyframeOfRow[rowID], b.videoOfRow[rowID]
	if keyframeID == "" && videoID == "" {
		return nil
	}
	if keyframeID != "" {
		if err := b.connect(b.args.StoryboardNodeID, keyframeID, "row:"+rowID, ""); err != nil {
			return err
		}
	}
	if videoID != "" {
		if err := b.connect(b.args.StoryboardNodeID, videoID, "row:"+rowID, ""); err != nil {
			return err
		}
	}
	for _, binding := range creationMaps(row["assetBindings"]) {
		assetID := stringValue(binding["nodeId"])
		source := cloudAgentNodeByID(b.nodes, assetID)
		if source == nil {
			return cloudAgentFieldError("storyboardNodeId", "not_found", fmt.Sprintf("镜头行 %s 的绑定资产 %s 已不存在，请先核对该行资产", rowID, assetID))
		}
		if keyframeID != "" && (stringValue(source["type"]) == "image" || cloudAgentCharacterNode(source)) {
			if err := b.connect(assetID, keyframeID, "", rowID); err != nil {
				return err
			}
		}
		if videoID != "" {
			if err := b.connect(assetID, videoID, "", rowID); err != nil {
				return err
			}
		}
	}
	if firstFrameID := stringValue(row["imageNodeId"]); videoID != "" && firstFrameID != "" {
		if err := b.connect(firstFrameID, videoID, "", rowID); err != nil {
			return err
		}
	}
	return nil
}

func (b *cloudAgentBoardBuilder) connectAssetRows() error {
	for _, asset := range b.args.Assets {
		if !cloudAgentContainsString(b.plan.Assets, asset.ID) {
			continue
		}
		for _, rowID := range asset.RowIDs {
			if keyframeID := b.keyframeOfRow[rowID]; keyframeID != "" {
				if err := b.connect(asset.ID, keyframeID, "", ""); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func cloudAgentBoardPlanRows(rows []map[string]any, keyframeOfRow, videoOfRow map[string]string) []map[string]any {
	planRows := []map[string]any{}
	for _, row := range rows {
		rowID := stringValue(row["id"])
		entry := map[string]any{"rowId": rowID}
		if id := keyframeOfRow[rowID]; id != "" {
			entry["keyframeNodeId"] = id
		}
		if id := videoOfRow[rowID]; id != "" {
			entry["videoNodeId"] = id
		}
		if len(entry) > 1 {
			planRows = append(planRows, entry)
		}
	}
	return planRows
}

func cloudAgentBoardSummary(plan *cloudAgentBoardPlan) string {
	parts := []string{}
	for _, entry := range []struct{ key, label string }{{"overview", "总控"}, {"assets", "资产"}, {"keyframes", "关键帧"}, {"videos", "视频"}, {"frames", "分组"}, {"edges", "连线"}} {
		if count := plan.Counts[entry.key]; count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", entry.label, count))
		}
	}
	if len(parts) == 0 {
		return "看板已经完整，本次没有新增内容"
	}
	return "搭建看板：" + strings.Join(parts, "、")
}

func cloudAgentBoardPreview(plan *cloudAgentBoardPlan, rows int) cloudAgentApprovalPreview {
	summary := cloudAgentBoardSummary(plan)
	details := []string{fmt.Sprintf("分镜共 %d 个镜头行", rows), "只建空白占位并写入提示词，不提交收费生成"}
	if len(plan.Missing) > 0 {
		details = append(details, "缺提示词未建："+truncateRunes(strings.Join(plan.Missing, "、"), 160))
	}
	return cloudAgentApprovalPreview{
		Kind: "build_board", Title: "搭建制作看板", Description: summary + "；按分组着色排成镜头矩阵，可整体撤销。",
		Items: []cloudAgentApprovalPreviewItem{{Operation: "build_board", Summary: summary, Details: details}},
	}
}

func cloudAgentPreviewBuildBoard(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (cloudAgentApprovalPreview, error) {
	plan, err := prepareCloudAgentBuildBoard(repo, userID, canvasID, call)
	if err != nil {
		return cloudAgentApprovalPreview{}, err
	}
	return plan.Preview, nil
}

func applyCloudAgentBuildBoard(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	plan, err := prepareCloudAgentBuildBoard(repo, userID, canvasID, call)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, count := range plan.Counts {
		total += count
	}
	if total == 0 {
		return map[string]any{"canvasId": canvasID, "snapshotHash": plan.BeforeHash, "summary": cloudAgentBoardSummary(plan), "rows": plan.Rows}, nil
	}
	before := plan.Canvas.PayloadJSON
	if err := saveCloudAgentDocument(repo, plan.Canvas, plan.Document, policy); err != nil {
		return nil, err
	}
	if len(recorder) > 0 && recorder[0] != nil {
		if err := recorder[0](repo, cloudAgentMutationInput{
			UserID: userID, CanvasID: canvasID, StepID: call.ID, Operation: "canvas_build_board",
			BeforeSnapshotHash: plan.BeforeHash, AfterSnapshotHash: cloudAgentCanvasHash(plan.Document),
			BeforeJSON: before, Preview: &plan.Preview,
		}); err != nil {
			return nil, err
		}
	}
	result := map[string]any{
		"canvasId": canvasID, "snapshotHash": cloudAgentCanvasHash(plan.Document), "beforeSnapshotHash": plan.BeforeHash,
		"summary": cloudAgentBoardSummary(plan), "counts": plan.Counts, "assetNodeIds": plan.Assets, "rows": plan.Rows,
		"next": "先用 canvas_preflight 体检资产与关键帧（mode=image），再用 generate_media_batch 分批生成：资产 → 关键帧 → 视频",
	}
	if len(plan.Missing) > 0 {
		result["missingPrompts"] = plan.Missing
	}
	return result, nil
}
