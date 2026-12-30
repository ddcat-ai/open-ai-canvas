package canvas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

var canvasOperationFields = []string{"title", "projectId", "chatSessions", "activeChatId", "starterMode", "appearance", "backgroundMode", "showImageInfo", "previsScenes", "timeline"}
var canvasOptionalOperationFields = map[string]struct{}{"projectId": {}, "starterMode": {}, "appearance": {}, "timeline": {}}

// CanvasOperationsRequest is the durable write envelope shared by the editor,
// Agent and media callbacks. MutationID is the retry identity: a lost response
// must be replayed with the same ID and payload.
type CanvasOperationsRequest struct {
	MutationID            string                  `json:"mutationId"`
	BaseRevision          *int64                  `json:"baseRevision,omitempty"`
	Operations            []CanvasOperation       `json:"operations"`
	EditProofs            []model.CanvasEditProof `json:"editProofs,omitempty"`
	TrustedServerMutation bool                    `json:"-"`
}

var (
	ErrCanvasOperationConflict = errors.New("画布操作冲突")
	ErrCanvasObjectMissing     = errors.New("画布对象不存在")
)

type CanvasOperation struct {
	Type        string                     `json:"type"`
	ID          string                     `json:"id,omitempty"`
	Node        json.RawMessage            `json:"node,omitempty"`
	Connection  json.RawMessage            `json:"connection,omitempty"`
	Field       string                     `json:"field,omitempty"`
	Value       json.RawMessage            `json:"value,omitempty"`
	Patch       map[string]json.RawMessage `json:"patch,omitempty"`
	Before      map[string]json.RawMessage `json:"before,omitempty"`
	BeforeValue json.RawMessage            `json:"beforeValue,omitempty"`
	Expected    json.RawMessage            `json:"expected,omitempty"`
	// reorder_connections：参考顺序即 connections 数组顺序，纯排序也要持久化。
	ConnectionIDs         []string `json:"connectionIds,omitempty"`
	ExpectedConnectionIDs []string `json:"expectedConnectionIds,omitempty"`
}

func CanvasOperationsDigest(req CanvasOperationsRequest) string {
	// A committed mutation remains replayable after its transient lease expires.
	req.EditProofs = nil
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// DiffCanvasDocuments turns a full document into object-scoped operations.
// Existing nodes are patched by leaf path so concurrent writers can merge
// unrelated fields without replacing an entire node.
func DiffCanvasDocuments(before, after map[string]any) []CanvasOperation {
	operations := make([]CanvasOperation, 0)
	beforeNodes := indexedCanvasObjects(before["nodes"])
	afterNodes := indexedCanvasObjects(after["nodes"])
	for _, node := range orderedCanvasObjects(after["nodes"]) {
		id := canvasString(node["id"])
		previous, exists := beforeNodes[id]
		if !exists {
			operations = append(operations, CanvasOperation{Type: canvasOpCreateNode, Node: jsonRawValue(node)})
			continue
		}
		patch, previousValues := diffCanvasObject(previous, node, "")
		if len(patch) > 0 {
			operations = append(operations, CanvasOperation{Type: canvasOpPatchNode, ID: id, Patch: patch, Before: previousValues})
		}
	}
	for _, node := range orderedCanvasObjects(before["nodes"]) {
		id := canvasString(node["id"])
		if _, exists := afterNodes[id]; !exists {
			operations = append(operations, CanvasOperation{Type: canvasOpRemoveNode, ID: id, Expected: jsonRawValue(node)})
		}
	}
	beforeEdges := indexedCanvasObjects(before["connections"])
	afterEdges := indexedCanvasObjects(after["connections"])
	for _, edge := range orderedCanvasObjects(after["connections"]) {
		id := canvasString(edge["id"])
		if previous, exists := beforeEdges[id]; !exists {
			operations = append(operations, CanvasOperation{Type: canvasOpCreateConnection, Connection: jsonRawValue(edge)})
		} else if !jsonEqual(previous, edge) {
			operations = append(operations, CanvasOperation{Type: canvasOpUpdateConnection, ID: id, Connection: jsonRawValue(edge), Expected: jsonRawValue(previous)})
		}
	}
	for _, edge := range orderedCanvasObjects(before["connections"]) {
		id := canvasString(edge["id"])
		if _, exists := afterEdges[id]; !exists {
			operations = append(operations, CanvasOperation{Type: canvasOpRemoveConnection, ID: id, Expected: jsonRawValue(edge)})
		}
	}
	beforeOrder := canvasObjectIDs(orderedCanvasObjects(before["connections"]))
	afterOrder := canvasObjectIDs(orderedCanvasObjects(after["connections"]))
	if !equalStringSlices(filterStringSlice(beforeOrder, afterEdges), filterStringSlice(afterOrder, beforeEdges)) {
		operations = append(operations, CanvasOperation{Type: canvasOpReorderConnections, ConnectionIDs: afterOrder, ExpectedConnectionIDs: beforeOrder})
	}
	for _, field := range canvasOperationFields {
		if !jsonEqual(before[field], after[field]) {
			operations = append(operations, CanvasOperation{Type: canvasOpSetField, Field: field, Value: jsonRawValue(after[field]), BeforeValue: jsonRawValue(before[field])})
		}
	}
	return operations
}

func orderedCanvasObjects(value any) []map[string]any {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var values []map[string]any
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	return values
}

func indexedCanvasObjects(value any) map[string]map[string]any {
	result := map[string]map[string]any{}
	for _, item := range orderedCanvasObjects(value) {
		if id := canvasString(item["id"]); id != "" {
			result[id] = item
		}
	}
	return result
}

func canvasString(value any) string {
	text, _ := value.(string)
	return text
}

func diffCanvasObject(before, after map[string]any, prefix string) (map[string]json.RawMessage, map[string]json.RawMessage) {
	patch, previous := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		oldValue, oldExists := before[key]
		newValue, newExists := after[key]
		if oldExists && newExists {
			oldObject, oldOK := oldValue.(map[string]any)
			newObject, newOK := newValue.(map[string]any)
			if oldOK && newOK {
				nested, nestedBefore := diffCanvasObject(oldObject, newObject, path)
				for k, v := range nested {
					patch[k] = v
				}
				for k, v := range nestedBefore {
					previous[k] = v
				}
				continue
			}
			if jsonEqual(oldValue, newValue) {
				continue
			}
		}
		if oldExists {
			previous[path] = jsonRawValue(oldValue)
		} else {
			previous[path] = json.RawMessage("null")
		}
		if newExists {
			patch[path] = jsonRawValue(newValue)
		} else {
			patch[path] = json.RawMessage("null")
		}
	}
	return patch, previous
}

func setCanvasPath(target map[string]any, path string, raw json.RawMessage) error {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return errors.New("节点字段路径无效")
	}
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	key := parts[len(parts)-1]
	if string(raw) == "null" {
		delete(current, key)
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	current[key] = value
	return nil
}

// canvasNodeBookkeepingFields 是节点顶层的写入簿记字段，补丁按后写覆盖，不参与冲突基线校验。
var canvasNodeBookkeepingFields = map[string]struct{}{"updatedAt": {}}

func canvasOperationConflict(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCanvasOperationConflict, fmt.Sprintf(format, args...))
}

func canvasObjectMissing(id string) error {
	return fmt.Errorf("%w: 节点 %q 已删除，迟到更新未应用", ErrCanvasObjectMissing, id)
}

func canvasPathValue(target map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return nil, false
	}
	var current any = target
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, exists := object[part]
		if !exists {
			return nil, false
		}
		current = value
	}
	return current, true
}

func hasTaskIdentityFence(node map[string]any, before map[string]json.RawMessage) bool {
	raw, ok := before["metadata.taskId"]
	if !ok {
		return false
	}
	var taskID string
	if json.Unmarshal(raw, &taskID) != nil || strings.TrimSpace(taskID) == "" {
		return false
	}
	actual, exists := canvasPathValue(node, "metadata.taskId")
	currentTaskID, ok := actual.(string)
	return exists && ok && currentTaskID == taskID
}

func taskTimestampPatchIsMergeable(patch map[string]json.RawMessage, before map[string]json.RawMessage) bool {
	raw, ok := patch["metadata.taskUpdatedAt"]
	if !ok || string(raw) == "null" {
		return false
	}
	var timestamp string
	if json.Unmarshal(raw, &timestamp) != nil || strings.TrimSpace(timestamp) == "" {
		return false
	}
	if _, hasTaskIDPatch := patch["metadata.taskId"]; hasTaskIDPatch {
		return false
	}
	if _, hasWholeMetadataPatch := patch["metadata"]; hasWholeMetadataPatch {
		return false
	}
	_, hasTaskIDBefore := before["metadata.taskId"]
	return hasTaskIDBefore
}

// canvasPatchAlreadyApplied 判断补丁路径的当前值是否已等于目标值。
// 多个观察者或重放写入同一结果时按幂等收敛处理；只出现在 before 里的断言（如 taskId 围栏）不在 patch 中，仍严格校验。
func canvasPatchAlreadyApplied(node map[string]any, patch map[string]json.RawMessage, path string) bool {
	desired, ok := patch[path]
	if !ok {
		return false
	}
	actual, exists := canvasPathValue(node, path)
	return canvasExpectedValueMatches(actual, exists, desired)
}

func mergeTaskUpdatedAtMonotonically(node map[string]any, raw json.RawMessage) error {
	var incoming string
	if err := json.Unmarshal(raw, &incoming); err != nil || strings.TrimSpace(incoming) == "" {
		return errors.New("任务更新时间无效")
	}
	incomingTime, err := time.Parse(time.RFC3339Nano, incoming)
	if err != nil {
		return errors.New("任务更新时间无效")
	}
	current, exists := canvasPathValue(node, "metadata.taskUpdatedAt")
	if exists {
		currentText, ok := current.(string)
		if !ok {
			return errors.New("当前任务更新时间无效")
		}
		currentTime, err := time.Parse(time.RFC3339Nano, currentText)
		if err != nil {
			return errors.New("当前任务更新时间无效")
		}
		if !incomingTime.After(currentTime) {
			return nil
		}
	}
	return setCanvasPath(node, "metadata.taskUpdatedAt", raw)
}

func canvasExpectedValueMatches(actual any, exists bool, expected json.RawMessage) bool {
	if len(expected) == 0 {
		return true
	}
	if string(expected) == "null" {
		return !exists || actual == nil
	}
	if !exists {
		return false
	}
	var expectedValue any
	if json.Unmarshal(expected, &expectedValue) != nil {
		return false
	}
	return jsonEqual(actual, expectedValue)
}

// canvasObjectExpectedMatches 比较整对象基线。顶层簿记字段（updatedAt）由服务端写入随时刷新，
// 与 patch_node 一样不参与比较，否则 Agent 或生成回写碰过的节点会让删除、连线更新整笔冲突。
func canvasObjectExpectedMatches(actual map[string]any, expected json.RawMessage) bool {
	if len(expected) == 0 {
		return true
	}
	var expectedValue map[string]any
	if json.Unmarshal(expected, &expectedValue) != nil {
		return false
	}
	return jsonEqual(withoutCanvasBookkeeping(actual), withoutCanvasBookkeeping(expectedValue))
}

func withoutCanvasBookkeeping(object map[string]any) map[string]any {
	result := make(map[string]any, len(object))
	for key, value := range object {
		if _, bookkeeping := canvasNodeBookkeepingFields[key]; !bookkeeping {
			result[key] = value
		}
	}
	return result
}

const (
	canvasOpCreateNode         = "create_node"
	canvasOpPatchNode          = "patch_node"
	canvasOpRemoveNode         = "remove_node"
	canvasOpCreateConnection   = "create_connection"
	canvasOpUpdateConnection   = "update_connection"
	canvasOpRemoveConnection   = "remove_connection"
	canvasOpReorderConnections = "reorder_connections"
	canvasOpSetField           = "set_field"

	canvasTaskUpdatedAtPath = "metadata.taskUpdatedAt"
	canvasNullLiteral       = "null"
)

type canvasOperationState struct {
	payload     map[string]json.RawMessage
	nodes       []map[string]any
	connections []map[string]any
}

func applyCanvasOperations(payload map[string]json.RawMessage, operations []CanvasOperation) error {
	state := canvasOperationState{
		payload:     payload,
		nodes:       orderedCanvasObjects(rawJSON(payload["nodes"])),
		connections: orderedCanvasObjects(rawJSON(payload["connections"])),
	}
	for _, op := range operations {
		if err := state.apply(op); err != nil {
			return err
		}
	}
	payload["nodes"], _ = json.Marshal(state.nodes)
	payload["connections"], _ = json.Marshal(state.connections)
	return nil
}

func (s *canvasOperationState) apply(op CanvasOperation) error {
	switch op.Type {
	case canvasOpCreateNode:
		return s.createNode(op)
	case canvasOpPatchNode:
		return s.patchNode(op)
	case canvasOpRemoveNode:
		return s.removeNode(op)
	case canvasOpCreateConnection:
		return s.createConnection(op)
	case canvasOpUpdateConnection:
		return s.updateConnection(op)
	case canvasOpRemoveConnection:
		return s.removeConnection(op)
	case canvasOpReorderConnections:
		return s.reorderConnections(op)
	case canvasOpSetField:
		return s.setField(op)
	default:
		return fmt.Errorf("不支持的画布操作")
	}
}

func (s *canvasOperationState) createNode(op CanvasOperation) error {
	var node map[string]any
	if err := json.Unmarshal(op.Node, &node); err != nil || canvasString(node["id"]) == "" {
		return fmt.Errorf("节点操作缺少有效节点")
	}
	id := canvasString(node["id"])
	if index := indexOfCanvasObject(s.nodes, id); index >= 0 {
		// 同一节点已按相同内容存在（重放或另一端已提交同一结果）时幂等通过，不覆盖任何内容。
		if canvasObjectExpectedMatches(s.nodes[index], op.Node) {
			return nil
		}
		return canvasOperationConflict("节点 %q 已存在，显式新增不能覆盖已有节点", id)
	}
	s.nodes = append(s.nodes, node)
	return nil
}

func (s *canvasOperationState) patchNode(op CanvasOperation) error {
	if strings.TrimSpace(op.ID) == "" {
		return fmt.Errorf("节点补丁缺少 ID")
	}
	if len(op.Patch) == 0 || len(op.Before) == 0 {
		return fmt.Errorf("节点补丁缺少字段基线")
	}
	index := indexOfCanvasObject(s.nodes, op.ID)
	if index < 0 {
		return canvasObjectMissing(op.ID)
	}
	node := s.nodes[index]
	mergeTaskTimestamp := hasTaskIdentityFence(node, op.Before) && taskTimestampPatchIsMergeable(op.Patch, op.Before)
	if err := validateNodePatchBaseline(node, op, mergeTaskTimestamp); err != nil {
		return err
	}
	return applyNodePatchFields(node, op.Patch, mergeTaskTimestamp)
}

func validateNodePatchBaseline(node map[string]any, op CanvasOperation, mergeTaskTimestamp bool) error {
	for path, expected := range op.Before {
		if path == "id" {
			return fmt.Errorf("节点 ID 不可修改")
		}
		// updatedAt 只是写入簿记，服务端（Agent/生成回写）会随时刷新它；
		// 用它做基线会让任何被服务端触碰过的节点永久拒绝用户保存。
		if _, bookkeeping := canvasNodeBookkeepingFields[path]; bookkeeping {
			continue
		}
		// Task timestamps are produced by independent task observers. When the
		// task identity is fenced by the same operation's before map, merge the
		// timestamp monotonically instead of treating observer order as content.
		if path == canvasTaskUpdatedAtPath && mergeTaskTimestamp {
			continue
		}
		actual, exists := canvasPathValue(node, path)
		if !canvasExpectedValueMatches(actual, exists, expected) {
			if canvasPatchAlreadyApplied(node, op.Patch, path) {
				continue
			}
			return canvasOperationConflict("节点 %q 的字段 %q 已被其他写入修改", op.ID, path)
		}
	}
	return nil
}

func applyNodePatchFields(node map[string]any, patch map[string]json.RawMessage, mergeTaskTimestamp bool) error {
	keys := make([]string, 0, len(patch))
	for key := range patch {
		if key == "id" {
			return fmt.Errorf("节点 ID 不可修改")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, path := range keys {
		if path == canvasTaskUpdatedAtPath && mergeTaskTimestamp {
			if err := mergeTaskUpdatedAtMonotonically(node, patch[path]); err != nil {
				return err
			}
			continue
		}
		if err := setCanvasPath(node, path, patch[path]); err != nil {
			return err
		}
	}
	return nil
}

func (s *canvasOperationState) removeNode(op CanvasOperation) error {
	if strings.TrimSpace(op.ID) == "" {
		return fmt.Errorf("删除节点缺少 ID")
	}
	if len(op.Expected) == 0 {
		return fmt.Errorf("删除节点缺少对象基线")
	}
	index := indexOfCanvasObject(s.nodes, op.ID)
	if index < 0 {
		return nil
	}
	if !canvasObjectExpectedMatches(s.nodes[index], op.Expected) {
		return canvasOperationConflict("节点 %q 已被其他写入修改，拒绝删除", op.ID)
	}
	s.nodes = append(s.nodes[:index], s.nodes[index+1:]...)
	kept := s.connections[:0]
	for _, edge := range s.connections {
		if canvasString(edge["fromNodeId"]) != op.ID && canvasString(edge["toNodeId"]) != op.ID {
			kept = append(kept, edge)
		}
	}
	s.connections = kept
	return nil
}

func decodeCanvasConnection(raw json.RawMessage, missingMessage string) (map[string]any, error) {
	var edge map[string]any
	if err := json.Unmarshal(raw, &edge); err != nil || canvasString(edge["id"]) == "" {
		return nil, errors.New(missingMessage)
	}
	return edge, nil
}

func (s *canvasOperationState) validateConnectionEndpoints(edge map[string]any) error {
	fromID := canvasString(edge["fromNodeId"])
	toID := canvasString(edge["toNodeId"])
	if fromID == "" || toID == "" || indexOfCanvasObject(s.nodes, fromID) < 0 || indexOfCanvasObject(s.nodes, toID) < 0 {
		return errors.New("连线端点节点不存在")
	}
	return nil
}

func (s *canvasOperationState) createConnection(op CanvasOperation) error {
	edge, err := decodeCanvasConnection(op.Connection, "连线操作缺少有效连线")
	if err != nil {
		return err
	}
	if err := s.validateConnectionEndpoints(edge); err != nil {
		return err
	}
	id := canvasString(edge["id"])
	if index := indexOfCanvasObject(s.connections, id); index >= 0 {
		if canvasObjectExpectedMatches(s.connections[index], op.Connection) {
			return nil
		}
		return canvasOperationConflict("连线 %q 已存在，显式新增不能覆盖已有连线", id)
	}
	s.connections = append(s.connections, edge)
	return nil
}

func (s *canvasOperationState) updateConnection(op CanvasOperation) error {
	edge, err := decodeCanvasConnection(op.Connection, "连线更新操作缺少有效连线")
	if err != nil {
		return err
	}
	if strings.TrimSpace(op.ID) == "" || op.ID != canvasString(edge["id"]) {
		return fmt.Errorf("连线操作 ID 与对象 ID 不一致")
	}
	if len(op.Expected) == 0 {
		return fmt.Errorf("连线更新缺少对象基线")
	}
	if err := s.validateConnectionEndpoints(edge); err != nil {
		return err
	}
	index := indexOfCanvasObject(s.connections, op.ID)
	if index < 0 {
		return canvasObjectMissing("连线 " + op.ID)
	}
	if !canvasObjectExpectedMatches(s.connections[index], op.Expected) && !canvasObjectExpectedMatches(s.connections[index], op.Connection) {
		return canvasOperationConflict("连线 %q 已被其他写入修改，拒绝覆盖", op.ID)
	}
	s.connections[index] = edge
	return nil
}

func (s *canvasOperationState) removeConnection(op CanvasOperation) error {
	if strings.TrimSpace(op.ID) == "" {
		return fmt.Errorf("删除连线缺少 ID")
	}
	if len(op.Expected) == 0 {
		return fmt.Errorf("删除连线缺少对象基线")
	}
	index := indexOfCanvasObject(s.connections, op.ID)
	if index < 0 {
		return nil
	}
	if !canvasObjectExpectedMatches(s.connections[index], op.Expected) {
		return canvasOperationConflict("连线 %q 已被其他写入修改，拒绝删除", op.ID)
	}
	s.connections = append(s.connections[:index], s.connections[index+1:]...)
	return nil
}

func (s *canvasOperationState) reorderConnections(op CanvasOperation) error {
	if len(op.ConnectionIDs) == 0 || len(op.ExpectedConnectionIDs) == 0 {
		return fmt.Errorf("连线排序操作缺少顺序基线")
	}
	currentOrder := canvasObjectIDs(s.connections)
	currentSet := make(map[string]struct{}, len(currentOrder))
	for _, id := range currentOrder {
		currentSet[id] = struct{}{}
	}
	expectedSet := make(map[string]struct{}, len(op.ExpectedConnectionIDs))
	for _, id := range op.ExpectedConnectionIDs {
		expectedSet[id] = struct{}{}
	}
	targetSet := make(map[string]struct{}, len(op.ConnectionIDs))
	for _, id := range op.ConnectionIDs {
		targetSet[id] = struct{}{}
	}
	// 当前顺序既不是基线也不是目标（重放）时，说明另一端改过顺序，拒绝覆盖。
	if !equalStringSlices(filterIDs(currentOrder, expectedSet), filterIDs(op.ExpectedConnectionIDs, currentSet)) &&
		!equalStringSlices(filterIDs(currentOrder, targetSet), filterIDs(op.ConnectionIDs, currentSet)) {
		return canvasOperationConflict("连线顺序已被其他写入修改，拒绝覆盖")
	}
	byID := make(map[string]map[string]any, len(s.connections))
	for _, edge := range s.connections {
		byID[canvasString(edge["id"])] = edge
	}
	reordered := make([]map[string]any, 0, len(s.connections))
	seen := make(map[string]struct{}, len(s.connections))
	for _, id := range op.ConnectionIDs {
		if edge, exists := byID[id]; exists {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				reordered = append(reordered, edge)
			}
		}
	}
	for _, edge := range s.connections {
		if _, exists := seen[canvasString(edge["id"])]; !exists {
			reordered = append(reordered, edge)
		}
	}
	s.connections = reordered
	return nil
}

func (s *canvasOperationState) setField(op CanvasOperation) error {
	if !allowedCanvasOperationField(op.Field) {
		return fmt.Errorf("不支持的画布字段操作: 字段 %q", op.Field)
	}
	value, err := canvasFieldOperationValue(op.Field, "value", op.Value)
	if err != nil {
		return err
	}
	beforeValue, err := canvasFieldOperationValue(op.Field, "beforeValue", op.BeforeValue)
	if err != nil {
		return err
	}
	current, exists := rawJSON(s.payload[op.Field]), s.payload[op.Field] != nil
	if !canvasExpectedValueMatches(current, exists, beforeValue) && !canvasExpectedValueMatches(current, exists, value) {
		return canvasOperationConflict("画布字段 %q 已被其他写入修改", op.Field)
	}
	if string(value) == canvasNullLiteral {
		delete(s.payload, op.Field)
	} else {
		s.payload[op.Field] = append(json.RawMessage(nil), value...)
	}
	return nil
}

// canvasFieldOperationValue 处理旧客户端省略可选字段的写法：把缺省值视作 JSON null，
// 让原 mutation 可重放；后续基线检查仍会拒绝覆盖已有值。
func canvasFieldOperationValue(field, name string, raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) > 0 {
		return raw, nil
	}
	if _, optional := canvasOptionalOperationFields[field]; optional {
		return json.RawMessage(canvasNullLiteral), nil
	}
	return nil, fmt.Errorf("画布字段操作缺少 %s: 字段 %q", name, field)
}

func rawJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return []any{}
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return []any{}
	}
	return value
}

func jsonRawValue(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func jsonEqual(left, right any) bool { return reflect.DeepEqual(left, right) }

func indexOfCanvasObject(items []map[string]any, id string) int {
	for i, item := range items {
		if canvasString(item["id"]) == id {
			return i
		}
	}
	return -1
}

func allowedCanvasOperationField(field string) bool {
	for _, allowed := range canvasOperationFields {
		if field == allowed {
			return true
		}
	}
	return false
}

func canvasObjectIDs(objects []map[string]any) []string {
	ids := make([]string, 0, len(objects))
	for _, object := range objects {
		if id := canvasString(object["id"]); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func filterStringSlice(ids []string, keep map[string]map[string]any) []string {
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, exists := keep[id]; exists {
			result = append(result, id)
		}
	}
	return result
}

func filterIDs(ids []string, keep map[string]struct{}) []string {
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, exists := keep[id]; exists {
			result = append(result, id)
		}
	}
	return result
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
