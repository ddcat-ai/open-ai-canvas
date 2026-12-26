package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	cloudAgentPrevisMaxOperations     = 32
	cloudAgentPrevisMaxScenes         = 32
	cloudAgentPrevisMaxShots          = 64
	cloudAgentPrevisMaxObjects        = 128
	cloudAgentPrevisMaxCameras        = 32
	cloudAgentPrevisMaxLights         = 64
	cloudAgentPrevisDocumentLimit     = 1 << 20
	cloudAgentPrevisTextLimit         = 160
	cloudAgentPrevisWorkstationWidth  = 520.0
	cloudAgentPrevisWorkstationHeight = 340.0
)

type cloudAgentPrevisSceneCreateArgs struct {
	CanvasSnapshotHash string `json:"canvasSnapshotHash"`
	SceneID            string `json:"sceneId"`
	Title              string `json:"title"`
	TemplateID         string `json:"templateId"`
	NodeID             string `json:"nodeId,omitempty"`
	NodeTitle          string `json:"nodeTitle,omitempty"`
}

type cloudAgentPrevisApplyPatchArgs struct {
	SnapshotHash string                           `json:"snapshotHash"`
	SceneID      string                           `json:"sceneId"`
	Operations   []cloudAgentPrevisPatchOperation `json:"operations"`
}

// cloudAgentPrevisPatchOperation is deliberately a closed semantic contract.
// It has no generic path, metadata, URL, storage key or raw scene field.
type cloudAgentPrevisPatchOperation struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	Name      *string `json:"name"`
	Title     *string `json:"title"`
	Kind      string  `json:"kind"`
	Primitive string  `json:"primitive"`
	Archetype string  `json:"archetype"` // adult/child/elderly/man/woman/monster
	Color     *string `json:"color"`
	ParentID  *string `json:"parentId"`
	Visible   *bool   `json:"visible"`
	Pose      string  `json:"pose"`
	Motion    string  `json:"motion"`

	CharacterAssetID   *string `json:"characterAssetId"`
	CharacterVersionID *string `json:"characterVersionId"`
	ReferenceNodeID    *string `json:"referenceNodeId"`
	CharacterName      *string `json:"characterName"`

	Position *[]float64 `json:"position"`
	Rotation *[]float64 `json:"rotation"`
	Scale    *[]float64 `json:"scale"`
	Target   *[]float64 `json:"target"`

	KeyframeID   *string     `json:"keyframeId"`
	Time         *float64    `json:"time"`
	Easing       string      `json:"easing"`
	PathPoints   [][]float64 `json:"pathPoints"`
	PathSpeed    string      `json:"pathSpeed"`
	StartDelay   *float64    `json:"startDelay"`
	OrientToPath *bool       `json:"orientToPath"`

	// object_motion_path_set：pathId 引用用户画的参考轨迹（scene.paths 的标签或 ID）。
	PathID *string `json:"pathId"`

	CameraID    *string  `json:"cameraId"`
	Duration    *float64 `json:"duration"`
	FPS         *int     `json:"fps"`
	ShotSize    string   `json:"shotSize"`
	AspectRatio string   `json:"aspectRatio"`
	CameraMove  string   `json:"cameraMove"`
	Prompt      *string  `json:"prompt"`
	FocalLength *float64 `json:"focalLength"`

	LightType  *string  `json:"lightType"`
	Intensity  *float64 `json:"intensity"`
	Angle      *float64 `json:"angle"`
	Penumbra   *float64 `json:"penumbra"`
	CastShadow *bool    `json:"castShadow"`

	Background           *string  `json:"background"`
	EnvironmentIntensity *float64 `json:"environmentIntensity"`
	GridVisible          *bool    `json:"gridVisible"`
	ActiveShotID         *string  `json:"activeShotId"`

	// kind=prop：目录道具；kind=layout：程序化布景。白名单见 cloud_agent_previs_catalog.go。
	PropID         string   `json:"propId"`
	Variant        *int     `json:"variant"`
	LayoutTemplate string   `json:"layoutTemplate"`
	Seed           *int     `json:"seed"`
	Size           *float64 `json:"size"`
	Density        *float64 `json:"density"`
	Crowd          *bool    `json:"crowd"`
	// 参数化组件参数（building 的 floors/width/style…）；键与范围见 cloud_agent_previs_params.go。
	Params map[string]any `json:"params"`

	// object_array_add：批量摆放同一道具。
	Count   *int     `json:"count"`
	Pattern string   `json:"pattern"`
	Spacing *float64 `json:"spacing"`
	Columns *int     `json:"columns"`
	Facing  string   `json:"facing"`
	Vary    *float64 `json:"vary"`

	// actor_travel：A→B 位移；起终点可用右键标记点标签或 pathPoints。
	TravelStyle string   `json:"travelStyle"`
	FromMarker  *string  `json:"fromMarker"`
	ToMarker    *string  `json:"toMarker"`
	Height      *float64 `json:"height"`

	// camera_move：运镜手法与跟拍 / 环绕主体；参数走 params，白名单见 cloud_agent_previs_camera.go。
	// recipe 与 technique 二选一：按大师手法表一次展开成多段运镜，见 cloud_agent_previs_camera_recipes.go。
	Technique string  `json:"technique"`
	Recipe    string  `json:"recipe"`
	SubjectID *string `json:"subjectId"`

	// world_update：时间、天气、远景、地面范围；worldEnabled=false 关闭世界环境。
	TimeOfDay    *float64 `json:"timeOfDay"`
	Weather      string   `json:"weather"`
	Ground       string   `json:"ground"`
	GroundSize   *int     `json:"groundSize"`
	Horizon      *bool    `json:"horizon"`
	WorldEnabled *bool    `json:"worldEnabled"`
}

type cloudAgentPrevisMutationPlan struct {
	Canvas             *model.CanvasProject
	Document           map[string]any
	BeforeJSON         string
	BeforeSnapshotHash string
	AfterSnapshotHash  string
	ResultSnapshotHash string
	Operation          string
	Preview            cloudAgentApprovalPreview
	SceneID            string
	NodeID             string
	ShotID             string
}

func cloudAgentPrevisSceneCreateSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"canvasSnapshotHash": map[string]any{"type": "string", "description": "previs_scene_read 场景目录返回的 canvasSnapshotHash；创建前画布必须未变化"},
			"sceneId":            map[string]any{"type": "string", "maxLength": 80, "description": "新的稳定场景 ID"},
			"title":              map[string]any{"type": "string", "maxLength": cloudAgentPrevisTextLimit, "description": "场景标题"},
			"templateId":         map[string]any{"type": "string", "enum": []string{"empty", "monologue", "dialogue", "blocking", "product", "action_chase", "interior", "crowd"}, "description": "模板：empty/monologue/dialogue/blocking/product/action_chase/interior/crowd"},
			"nodeId":             map[string]any{"type": "string", "maxLength": 80, "description": "可选的世界引擎视频工作站节点 ID；省略时由 sceneId 派生稳定 ID"},
			"nodeTitle":          map[string]any{"type": "string", "maxLength": cloudAgentPrevisTextLimit, "description": "可选的世界引擎视频工作站节点标题"},
		},
		"required":             []string{"canvasSnapshotHash", "sceneId", "title", "templateId"},
		"additionalProperties": false,
	}
}

func cloudAgentPrevisPatchOperationSchema() map[string]any {
	vec3 := map[string]any{"type": "array", "minItems": 3, "maxItems": 3, "items": map[string]any{"type": "number"}}
	properties := map[string]any{
		"type":               map[string]any{"type": "string", "enum": []string{"scene_update", "world_update", "object_array_add", "actor_travel", "camera_move", "camera_move_remove", "shot_add", "shot_update", "shot_remove", "object_add", "object_update", "object_remove", "object_keyframe_upsert", "object_keyframe_remove", "object_motion_path_set", "object_motion_path_clear", "actor_motion_add", "actor_motion_remove", "camera_add", "camera_update", "camera_remove", "camera_keyframe_upsert", "camera_keyframe_remove", "light_add", "light_update", "light_remove"}},
		"id":                 map[string]any{"type": "string", "maxLength": 80, "description": "目标或新建资源 ID"},
		"name":               map[string]any{"type": "string", "maxLength": cloudAgentPrevisTextLimit},
		"title":              map[string]any{"type": "string", "maxLength": cloudAgentPrevisTextLimit},
		"kind":               map[string]any{"type": "string", "enum": []string{"prop", "layout", "actor", "primitive"}},
		"primitive":          map[string]any{"type": "string", "enum": []string{"box", "sphere", "cylinder", "plane", "character"}},
		"archetype":          map[string]any{"type": "string", "enum": []string{"adult", "child", "elderly", "man", "woman", "monster"}, "description": "演员体型原型"},
		"characterAssetId":   map[string]any{"type": "string", "maxLength": 120},
		"characterVersionId": map[string]any{"type": "string", "maxLength": 120},
		"referenceNodeId":    map[string]any{"type": "string", "maxLength": 120},
		"characterName":      map[string]any{"type": "string", "maxLength": cloudAgentPrevisTextLimit},
		"pose":               map[string]any{"type": "string", "enum": cloudAgentPrevisPoseIDs, "description": "演员姿态"},
		"color":              map[string]any{"type": "string", "maxLength": 9, "pattern": `^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`, "description": "十六进制颜色"},
		"parentId":           map[string]any{"type": "string", "maxLength": 80},
		"visible":            map[string]any{"type": "boolean"},
		"motion":             map[string]any{"type": "string", "enum": cloudAgentPrevisMotionIDs, "description": "actor_motion_add 动作；time=开始秒，duration=时长，intensity=幅度0.2-2；remove 用 keyframeId 传动作 id"},

		"position":             vec3,
		"rotation":             vec3,
		"scale":                vec3,
		"target":               vec3,
		"keyframeId":           map[string]any{"type": "string", "maxLength": 120},
		"time":                 map[string]any{"type": "number", "minimum": 0, "maximum": 60},
		"easing":               map[string]any{"type": "string", "enum": []string{"step", "linear", "smooth", "ease_in", "ease_out"}},
		"pathPoints":           map[string]any{"type": "array", "minItems": 2, "maxItems": 64, "items": vec3},
		"pathSpeed":            map[string]any{"type": "string", "enum": []string{"slow", "walk", "run"}},
		"startDelay":           map[string]any{"type": "number", "minimum": 0, "maximum": 60},
		"orientToPath":         map[string]any{"type": "boolean"},
		"cameraId":             map[string]any{"type": "string", "maxLength": 80},
		"duration":             map[string]any{"type": "number", "minimum": 0.1, "maximum": 60},
		"fps":                  map[string]any{"type": "integer", "minimum": 1, "maximum": 60},
		"shotSize":             map[string]any{"type": "string", "enum": cloudAgentPrevisShotSizeIDs},
		"aspectRatio":          map[string]any{"type": "string", "enum": cloudAgentPrevisAspectRatios},
		"cameraMove":           map[string]any{"type": "string", "enum": cloudAgentPrevisCameraMoveIDs},
		"prompt":               map[string]any{"type": "string", "maxLength": 2000},
		"focalLength":          map[string]any{"type": "number", "minimum": 1, "maximum": 300},
		"lightType":            map[string]any{"type": "string", "enum": cloudAgentPrevisLightTypeIDs},
		"intensity":            map[string]any{"type": "number", "minimum": 0, "maximum": 100},
		"angle":                map[string]any{"type": "number", "minimum": 0, "maximum": 6.29},
		"penumbra":             map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		"castShadow":           map[string]any{"type": "boolean"},
		"background":           map[string]any{"type": "string", "maxLength": 32},
		"environmentIntensity": map[string]any{"type": "number", "minimum": 0, "maximum": 100},
		"gridVisible":          map[string]any{"type": "boolean"},
		"activeShotId":         map[string]any{"type": "string", "maxLength": 80},
		"propId":               map[string]any{"type": "string", "maxLength": 40},
		"variant":              map[string]any{"type": "integer", "minimum": 0, "maximum": 7},
		"layoutTemplate":       map[string]any{"type": "string", "enum": cloudAgentPrevisLayoutIDs},
		"seed":                 map[string]any{"type": "integer", "minimum": 0, "maximum": 999999999},
		"size":                 map[string]any{"type": "number", "minimum": 50, "maximum": 1200},
		"density":              map[string]any{"type": "number", "minimum": 0.2, "maximum": 1},
		"crowd":                map[string]any{"type": "boolean"},
		"timeOfDay":            map[string]any{"type": "number", "minimum": 0, "maximum": 24},
		"weather":              map[string]any{"type": "string", "enum": cloudAgentPrevisWeathers},
		"ground":               map[string]any{"type": "string", "enum": cloudAgentPrevisGroundTypes},
		"groundSize":           map[string]any{"type": "integer", "enum": []int{1000, 2000, 4000}},
		"horizon":              map[string]any{"type": "boolean"},
		"worldEnabled":         map[string]any{"type": "boolean"},
		"params":               map[string]any{"type": "object"},
		"count":                map[string]any{"type": "integer", "minimum": 1, "maximum": cloudAgentPrevisArrayMax},
		"pattern":              map[string]any{"type": "string", "enum": []string{"line", "grid", "ring", "scatter"}},
		"spacing":              map[string]any{"type": "number", "minimum": 0.2, "maximum": 500},
		"columns":              map[string]any{"type": "integer", "minimum": 1, "maximum": 30},
		"facing":               map[string]any{"type": "string", "enum": []string{"same", "center", "outward"}},
		"vary":                 map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		"travelStyle":          map[string]any{"type": "string", "enum": cloudAgentPrevisTravelStyles},
		"fromMarker":           map[string]any{"type": "string", "maxLength": 8},
		"toMarker":             map[string]any{"type": "string", "maxLength": 8},
		"height":               map[string]any{"type": "number", "minimum": 0, "maximum": 50},
		"technique":            map[string]any{"type": "string", "maxLength": 24},
		"recipe":               map[string]any{"type": "string", "maxLength": 32},
		"subjectId":            map[string]any{"type": "string", "maxLength": 80},
		"pathId":               map[string]any{"type": "string", "maxLength": 80},
	}
	return map[string]any{"type": "object", "properties": properties, "required": []string{"type", "id"}, "additionalProperties": false}
}

func cloudAgentPrevisApplyPatchSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"snapshotHash": map[string]any{"type": "string", "description": "previs_scene_read 聚焦读取返回的场景 snapshotHash；只代表该场景"},
			"sceneId":      map[string]any{"type": "string", "maxLength": 80, "description": "要修改的场景 ID"},
			"operations":   map[string]any{"type": "array", "minItems": 1, "maxItems": cloudAgentPrevisMaxOperations, "items": cloudAgentPrevisPatchOperationSchema(), "description": "受限语义操作；不能替换整个场景或写任意 JSON"},
		},
		"required":             []string{"snapshotHash", "sceneId", "operations"},
		"additionalProperties": false,
	}
}

func cloudAgentPrevisValidateText(value, label string, maxRunes int, required bool) error {
	if required && strings.TrimSpace(value) == "" {
		return BadAuthRequest(label + "不能为空")
	}
	if !utf8.ValidString(value) || strings.TrimSpace(value) != value {
		return BadAuthRequest(label + "不能包含首尾空白或无效字符")
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return fmt.Errorf("%s不能超过 %d 个字符", label, maxRunes)
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return BadAuthRequest(label + "不能包含控制字符")
		}
	}
	return nil
}

// cloudAgentPrevisValidatePose validates pose against the canonical enum.
var cloudAgentPrevisPoseIDs = []string{"stand", "sit", "walk", "run", "wave", "think", "fight", "kick", "throw", "push", "reach", "arms_crossed", "phone", "bow", "kneel_single", "kneel_double", "lean", "squat", "hands_hips", "neutral", "t_pose"}

func cloudAgentPrevisValidatePose(pose string) error {
	if !containsString(cloudAgentPrevisPoseIDs, pose) {
		return BadAuthRequest(fmt.Sprintf("pose 值 %q 不受支持；请使用 stand/sit/walk/run/wave/think/fight 等", pose))
	}
	return nil
}

func cloudAgentPrevisValidateEnum(value, label string, allowed ...string) error {
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return BadAuthRequest(label + "不受支持")
}

func cloudAgentPrevisIsHexColor(value string) bool {
	if len(value) != 4 && len(value) != 7 && len(value) != 9 || value[0] != '#' {
		return false
	}
	for _, r := range value[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

func cloudAgentPrevisNormalizeLegacyColor(value string) string {
	trimmed := strings.TrimSpace(value)
	if cloudAgentPrevisIsHexColor(trimmed) {
		return strings.ToLower(trimmed)
	}
	lower := strings.ToLower(trimmed)
	var raw string
	var rgba bool
	switch {
	case strings.HasPrefix(lower, "rgb(") && strings.HasSuffix(lower, ")"):
		raw = trimmed[4 : len(trimmed)-1]
	case strings.HasPrefix(lower, "rgba(") && strings.HasSuffix(lower, ")"):
		raw = trimmed[5 : len(trimmed)-1]
		rgba = true
	default:
		return value
	}
	parts := strings.Split(raw, ",")
	if len(parts) != 3 && len(parts) != 4 {
		return value
	}
	channels := make([]int, 3)
	for index := range channels {
		channel, err := strconv.Atoi(strings.TrimSpace(parts[index]))
		if err != nil || channel < 0 || channel > 255 {
			return value
		}
		channels[index] = channel
	}
	if !rgba && len(parts) == 4 {
		return value
	}
	result := fmt.Sprintf("#%02x%02x%02x", channels[0], channels[1], channels[2])
	if rgba && len(parts) == 4 {
		alpha, err := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
		if err != nil {
			return value
		}
		if alpha <= 1 {
			alpha = math.Round(alpha * 255)
		}
		if alpha < 0 || alpha > 255 {
			return value
		}
		result += fmt.Sprintf("%02x", int(alpha))
	}
	return result
}

// Legacy scenes can contain CSS rgb/rgba colors from the browser-era editor.
// Normalize those values before strict validation so a harmless scene read or
// patch is not blocked by historical presentation data.
func cloudAgentPrevisNormalizeSceneColor(value, fallback string) string {
	normalized := cloudAgentPrevisNormalizeLegacyColor(value)
	if cloudAgentPrevisIsHexColor(normalized) {
		return normalized
	}
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func cloudAgentPrevisValidateColor(value, label string) error {
	if err := cloudAgentPrevisValidateText(value, label, 32, true); err != nil {
		return err
	}
	if !cloudAgentPrevisIsHexColor(value) {
		return BadAuthRequest(label + "必须是十六进制颜色")
	}
	return nil
}

func cloudAgentPrevisFiniteInRange(value float64, label string, minimum, maximum float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < minimum || value > maximum {
		return BadAuthRequest(label + "超出限制")
	}
	return nil
}

func cloudAgentPrevisValidateTemplateID(value string) error {
	valid := map[string]bool{"empty": true, "monologue": true, "dialogue": true, "blocking": true, "product": true, "action_chase": true, "interior": true, "crowd": true}
	if !valid[value] {
		return BadAuthRequest("templateId 不受支持；有效值：empty/monologue/dialogue/blocking/product/action_chase/interior/crowd")
	}
	return nil
}

func cloudAgentPrevisValidateVec3(value []float64, label string) error {
	if len(value) != 3 {
		return BadAuthRequest(label + "必须是包含3个数字的数组")
	}
	for _, number := range value {
		if math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > 100000 {
			return BadAuthRequest(label + "包含无效或超出范围的数字")
		}
	}
	return nil
}

func cloudAgentPrevisVec3(value []float64) []any {
	return []any{value[0], value[1], value[2]}
}

func cloudAgentPrevisNumberVec3(value any) ([]float64, bool) {
	result := make([]float64, 3)
	switch items := value.(type) {
	case []float64:
		if len(items) != 3 {
			return nil, false
		}
		copy(result, items)
	case []any:
		if len(items) != 3 {
			return nil, false
		}
		for index, item := range items {
			result[index] = numberValue(item, math.NaN())
		}
	default:
		return nil, false
	}
	for _, number := range result {
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, false
		}
	}
	return result, true
}

func cloudAgentPrevisOptionalVec3(value *[]float64, label string) error {
	if value == nil {
		return nil
	}
	return cloudAgentPrevisValidateVec3(*value, label)
}

func cloudAgentPrevisCanvas(repo *repository.Repository, userID, canvasID string) (*model.CanvasProject, map[string]any, error) {
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, nil, err
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		return nil, nil, err
	}
	return canvas, doc, nil
}

func cloudAgentPrevisScenesSize(scenes []map[string]any) error {
	encoded, err := json.Marshal(scenes)
	if err != nil || len(encoded) > cloudAgentPrevisDocumentLimit {
		return BadAuthRequest("世界引擎场景数据超过限制")
	}
	return nil
}

func cloudAgentPrevisIDSet(items []map[string]any, label string) (map[string]map[string]any, error) {
	result := make(map[string]map[string]any, len(items))
	for _, item := range items {
		id := stringValue(item["id"])
		if err := validateCloudAgentID(id, label, 80); err != nil {
			return nil, err
		}
		if _, exists := result[id]; exists {
			return nil, BadAuthRequest(label + "重复")
		}
		result[id] = item
	}
	return result, nil
}

func cloudAgentPrevisFinite(value any) bool {
	number := numberValue(value, math.NaN())
	return !math.IsNaN(number) && !math.IsInf(number, 0)
}

func cloudAgentPrevisValidateTransform(value any, label string) error {
	transform, ok := value.(map[string]any)
	if !ok {
		return BadAuthRequest(label + "缺少 transform")
	}
	for _, key := range []string{"position", "rotation", "scale"} {
		items, ok := transform[key].([]any)
		if !ok || len(items) != 3 {
			return BadAuthRequest(label + "的 transform." + key + " 必须包含3个数字")
		}
		for _, item := range items {
			if !cloudAgentPrevisFinite(item) {
				return BadAuthRequest(label + "的 transform 包含无效数字")
			}
		}
	}
	return nil
}

func cloudAgentPrevisValidateScene(scene map[string]any) error {
	if err := cloudAgentPrevisValidateSceneHeader(scene); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateMarkersAndTravels(scene); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateSketchPaths(scene); err != nil {
		return err
	}
	objects := creationMaps(scene["objects"])
	cameras := creationMaps(scene["cameras"])
	lights := creationMaps(scene["lights"])
	shots := creationMaps(scene["shots"])
	if len(objects) > cloudAgentPrevisMaxObjects || len(cameras) > cloudAgentPrevisMaxCameras || len(lights) > cloudAgentPrevisMaxLights || len(shots) > cloudAgentPrevisMaxShots {
		return BadAuthRequest("世界引擎场景对象、摄影机、灯光或镜头数量超过限制")
	}
	objectByID, err := cloudAgentPrevisIDSet(objects, "导演对象 ID")
	if err != nil {
		return err
	}
	cameraByID, err := cloudAgentPrevisIDSet(cameras, "导演摄影机 ID")
	if err != nil {
		return err
	}
	if _, err := cloudAgentPrevisIDSet(lights, "导演灯光 ID"); err != nil {
		return err
	}
	shotByID, err := cloudAgentPrevisIDSet(shots, "导演镜头 ID")
	if err != nil {
		return err
	}
	if len(shots) == 0 || stringValue(scene["activeShotId"]) == "" || shotByID[stringValue(scene["activeShotId"])] == nil {
		return BadAuthRequest("世界引擎场景必须包含有效的 activeShotId")
	}
	for id, object := range objectByID {
		if err := cloudAgentPrevisValidateSceneObject(id, object, objectByID); err != nil {
			return err
		}
	}
	for id, camera := range cameraByID {
		if err := cloudAgentPrevisValidateSceneCamera(id, camera); err != nil {
			return err
		}
	}
	for id, shot := range shotByID {
		if err := cloudAgentPrevisValidateSceneShot(id, shot, cameraByID); err != nil {
			return err
		}
	}
	for _, light := range lights {
		if err := cloudAgentPrevisValidateSceneLight(light); err != nil {
			return err
		}
	}
	return cloudAgentPrevisValidateSceneParentGraph(objectByID)
}

func cloudAgentPrevisValidateSceneHeader(scene map[string]any) error {
	if err := validateCloudAgentID(stringValue(scene["id"]), "导演场景 ID", 80); err != nil {
		return err
	}
	if numberValue(scene["version"], 0) != 1 {
		return BadAuthRequest("世界引擎场景版本不受支持")
	}
	if err := cloudAgentPrevisValidateText(stringValue(scene["title"]), "场景标题", cloudAgentPrevisTextLimit, true); err != nil {
		return err
	}
	background := cloudAgentPrevisNormalizeSceneColor(stringValue(scene["background"]), "#111827")
	scene["background"] = background
	if err := cloudAgentPrevisValidateColor(stringValue(scene["background"]), "场景背景色"); err != nil {
		return err
	}
	if err := cloudAgentPrevisFiniteInRange(numberValue(scene["environmentIntensity"], math.NaN()), "环境光强度", 0, 100); err != nil {
		return err
	}
	if world, ok := scene["world"].(map[string]any); ok {
		if err := cloudAgentPrevisValidateWorld(world); err != nil {
			return err
		}
	}
	return nil
}

func cloudAgentPrevisValidateSceneObject(id string, object map[string]any, objectByID map[string]map[string]any) error {
	if err := cloudAgentPrevisValidateSceneObjectKind(id, object); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateSceneObjectAppearance(id, object); err != nil {
		return err
	}
	if keyframes, ok := object["keyframes"]; ok {
		if err := cloudAgentPrevisValidateKeyframes(keyframes, "对象关键帧", true); err != nil {
			return err
		}
	}
	if motionPath, ok := object["motionPath"].(map[string]any); ok {
		if err := cloudAgentPrevisValidateMotionPath(motionPath); err != nil {
			return err
		}
	}
	return cloudAgentPrevisValidateSceneObjectParent(id, object, objectByID)
}

func cloudAgentPrevisValidateSceneObjectKind(id string, object map[string]any) error {
	if err := cloudAgentPrevisValidateText(stringValue(object["name"]), "导演对象名称", cloudAgentPrevisTextLimit, true); err != nil {
		return err
	}
	kind := stringValue(object["kind"])
	if err := cloudAgentPrevisValidateEnum(kind, "导演对象类型", "primitive", "model", "actor", "billboard", "prop", "layout"); err != nil {
		// 整场景校验：任何一个对象不合法都会拒绝整次补丁，必须指明是哪个对象，否则 Agent 会误以为是自己要改的对象有问题。
		return BadAuthRequest(fmt.Sprintf("场景中的对象 %s（%s）类型 %q 不受当前服务支持；这不是本次操作对象的问题，请把错误原样告知用户（可能需要更新后端）", id, truncateRunes(stringValue(object["name"]), 40), kind))
	}
	if kind == "prop" {
		if _, ok := cloudAgentPrevisFindProp(stringValue(object["propId"])); !ok {
			return BadAuthRequest("世界引擎道具 " + id + " 的 propId 不在目录中")
		}
		if params, ok := object["params"].(map[string]any); ok {
			if _, err := cloudAgentPrevisNormalizeParams(stringValue(object["propId"]), nil, params); err != nil {
				return err
			}
		}
	}
	if kind == "layout" {
		layout, _ := object["layout"].(map[string]any)
		if layout == nil {
			return BadAuthRequest("世界引擎布景 " + id + " 缺少 layout")
		}
		if err := cloudAgentPrevisValidateLayout(layout); err != nil {
			return err
		}
	}
	if primitive := stringValue(object["primitive"]); primitive != "" {
		if err := cloudAgentPrevisValidateEnum(primitive, "导演对象 primitive", "box", "sphere", "cylinder", "plane", "character"); err != nil {
			return err
		}
	}
	return nil
}

func cloudAgentPrevisValidateSceneObjectAppearance(id string, object map[string]any) error {
	objectColor := cloudAgentPrevisNormalizeSceneColor(stringValue(object["color"]), "#8795a5")
	object["color"] = objectColor
	if err := cloudAgentPrevisValidateColor(stringValue(object["color"]), "导演对象颜色"); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateTransform(object["transform"], "导演对象 "+id); err != nil {
		return err
	}
	binding, ok := object["characterBinding"].(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"characterAssetId", "characterVersionId", "referenceNodeId"} {
		if err := validateCloudAgentID(stringValue(binding[key]), "角色绑定 "+key, 120); err != nil {
			return err
		}
	}
	if name := stringValue(binding["characterName"]); name != "" {
		if err := cloudAgentPrevisValidateText(name, "角色绑定 characterName", cloudAgentPrevisTextLimit, true); err != nil {
			return err
		}
	}
	return nil
}

func cloudAgentPrevisValidateKeyframes(keyframes any, label string, allowLift bool) error {
	seenKeyframeIDs := make(map[string]bool)
	for _, keyframe := range creationMaps(keyframes) {
		keyframeID := stringValue(keyframe["id"])
		if seenKeyframeIDs[keyframeID] {
			return BadAuthRequest(label + " ID 重复: " + keyframeID)
		}
		seenKeyframeIDs[keyframeID] = true
		if err := validateCloudAgentID(keyframeID, label+" ID", 120); err != nil {
			return err
		}
		if err := cloudAgentPrevisFiniteInRange(numberValue(keyframe["time"], math.NaN()), label+" time", 0, 60); err != nil {
			return err
		}
		if err := cloudAgentPrevisValidateTransform(keyframe["transform"], label+" "+stringValue(keyframe["id"])); err != nil {
			return err
		}
		if !allowLift {
			continue
		}
		if lift, ok := keyframe["lift"]; ok && lift != nil {
			if err := cloudAgentPrevisFiniteInRange(numberValue(lift, math.NaN()), "对象关键帧 lift（离地高度）", 0, 1000); err != nil {
				return err
			}
		}
	}
	return nil
}

func cloudAgentPrevisValidateSceneObjectParent(id string, object map[string]any, objectByID map[string]map[string]any) error {
	parentID := stringValue(object["parentId"])
	if parentID == "" {
		return nil
	}
	if err := validateCloudAgentID(parentID, "导演对象 parentId", 80); err != nil {
		return err
	}
	if objectByID[parentID] == nil || parentID == id {
		return BadAuthRequest("世界引擎对象 parentId 无效")
	}
	return nil
}

func cloudAgentPrevisValidateSceneCamera(id string, camera map[string]any) error {
	if err := cloudAgentPrevisValidateText(stringValue(camera["name"]), "导演摄影机名称", cloudAgentPrevisTextLimit, true); err != nil {
		return err
	}
	if err := cloudAgentPrevisFiniteInRange(numberValue(camera["focalLength"], math.NaN()), "摄影机焦段", 1, 300); err != nil {
		return err
	}
	target, targetOK := cloudAgentPrevisNumberVec3(camera["target"])
	if !targetOK {
		return BadAuthRequest("导演摄影机 " + id + " target 必须包含3个数字")
	}
	if err := cloudAgentPrevisValidateVec3(target, "导演摄影机 "+id+" target"); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateTransform(camera["transform"], "导演摄影机 "+id); err != nil {
		return err
	}
	if keyframes, ok := camera["keyframes"]; ok {
		if err := cloudAgentPrevisValidateKeyframes(keyframes, "摄影机关键帧", false); err != nil {
			return err
		}
	}
	if err := cloudAgentPrevisValidateCameraMoves(id, camera); err != nil {
		return err
	}
	if motionPath, ok := camera["motionPath"].(map[string]any); ok {
		if err := cloudAgentPrevisValidateMotionPath(motionPath); err != nil {
			return err
		}
	}
	return nil
}

func cloudAgentPrevisValidateSceneShot(id string, shot map[string]any, cameraByID map[string]map[string]any) error {
	cameraID := stringValue(shot["cameraId"])
	if cameraByID[cameraID] == nil {
		return BadAuthRequest("导演镜头 " + id + " 引用了不存在的摄影机")
	}
	duration := numberValue(shot["duration"], math.NaN())
	fps := numberValue(shot["fps"], math.NaN())
	if err := cloudAgentPrevisFiniteInRange(duration, "导演镜头时长", 0.1, 60); err != nil {
		return err
	}
	if err := cloudAgentPrevisFiniteInRange(fps, "导演镜头帧率", 1, 60); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateText(stringValue(shot["name"]), "导演镜头名称", cloudAgentPrevisTextLimit, true); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateEnum(stringValue(shot["shotSize"]), "导演景别", cloudAgentPrevisShotSizeIDs...); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateEnum(stringValue(shot["cameraMove"]), "导演运镜", cloudAgentPrevisCameraMoveIDs...); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateText(stringValue(shot["prompt"]), "导演镜头提示词", 2000, false); err != nil {
		return err
	}
	if aspect, ok := shot["aspectRatio"]; ok && aspect != nil {
		if err := cloudAgentPrevisValidateEnum(stringValue(aspect), "导演镜头画幅", cloudAgentPrevisAspectRatios...); err != nil {
			return err
		}
	}
	return nil
}

func cloudAgentPrevisValidateSceneLight(light map[string]any) error {
	lightID := stringValue(light["id"])
	if err := cloudAgentPrevisValidateText(stringValue(light["name"]), "导演灯光名称", cloudAgentPrevisTextLimit, true); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateEnum(stringValue(light["type"]), "导演灯光类型", cloudAgentPrevisLightTypeIDs...); err != nil {
		return err
	}
	lightColor := cloudAgentPrevisNormalizeSceneColor(stringValue(light["color"]), "#ffffff")
	light["color"] = lightColor
	if err := cloudAgentPrevisValidateColor(stringValue(light["color"]), "导演灯光颜色"); err != nil {
		return err
	}
	if err := cloudAgentPrevisFiniteInRange(numberValue(light["intensity"], math.NaN()), "导演灯光强度", 0, 100); err != nil {
		return err
	}
	if angle, ok := light["angle"]; ok {
		if err := cloudAgentPrevisFiniteInRange(numberValue(angle, math.NaN()), "导演灯光 "+lightID+" angle", 0, 6.29); err != nil {
			return err
		}
	}
	if penumbra, ok := light["penumbra"]; ok {
		if err := cloudAgentPrevisFiniteInRange(numberValue(penumbra, math.NaN()), "导演灯光 "+lightID+" penumbra", 0, 1); err != nil {
			return err
		}
	}
	return cloudAgentPrevisValidateTransform(light["transform"], "导演灯光 "+lightID)
}

func cloudAgentPrevisValidateSceneParentGraph(objectByID map[string]map[string]any) error {
	// Parent links are a small directed graph. Walk every chain to reject cycles.
	for id := range objectByID {
		seen := map[string]bool{}
		for current := id; current != ""; {
			if seen[current] {
				return BadAuthRequest("世界引擎对象 parentId 不能形成环")
			}
			seen[current] = true
			current = stringValue(objectByID[current]["parentId"])
			if current != "" && objectByID[current] == nil {
				return BadAuthRequest("世界引擎对象 parentId 引用不存在对象")
			}
		}
	}
	return nil
}

func cloudAgentPrevisSceneCreateTemplate(args cloudAgentPrevisSceneCreateArgs) (map[string]any, error) {
	if err := validateCloudAgentID(args.SceneID, "导演场景 ID", 80); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisValidateText(args.Title, "场景标题", cloudAgentPrevisTextLimit, true); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisValidateTemplateID(args.TemplateID); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	cameraID := args.SceneID + "-camera-1"
	shotID := args.SceneID + "-shot-1"
	camera := map[string]any{
		"id": cameraID, "name": "主摄影机",
		"transform": map[string]any{"position": []any{4.8, 2.7, 6.8}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}},
		"target":    []any{0, 1, 0}, "focalLength": 35, "fov": 50, "aperture": 2.8, "focusDistance": 5, "near": 0.05, "far": 500, "keyframes": []any{},
	}
	objects := []any{}
	lights := []any{
		map[string]any{"id": args.SceneID + "-light-key", "name": "主光", "type": "directional", "transform": map[string]any{"position": []any{4, 6, 4}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}, "color": "#ffffff", "intensity": 2.4, "angle": 0.7853981634, "penumbra": 0.35, "castShadow": true},
		map[string]any{"id": args.SceneID + "-light-fill", "name": "轮廓光", "type": "directional", "transform": map[string]any{"position": []any{-4, 3, -2}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}, "color": "#ffffff", "intensity": 1.1, "angle": 0.7853981634, "penumbra": 0.35, "castShadow": true},
		map[string]any{"id": args.SceneID + "-light-ambient", "name": "环境光", "type": "ambient", "transform": map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}, "color": "#ffffff", "intensity": 0.65, "angle": 0.7853981634, "penumbra": 0.35, "castShadow": false},
	}
	if args.TemplateID == "action_chase" {
		// Two actors: pursuer behind, target ahead, side-angle camera for kinetic energy
		objects = append(objects,
			map[string]any{"id": args.SceneID + "-actor-1", "name": "追逐者", "kind": "actor", "primitive": "character", "transform": map[string]any{"position": []any{0, 0, -1.2}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}, "color": "#2f7de1", "visible": true, "castShadow": true, "receiveShadow": true, "pose": "run", "archetype": "man", "keyframes": []any{}, "boneTracks": []any{}, "boneOverrides": map[string]any{}, "motionClips": []any{}},
			map[string]any{"id": args.SceneID + "-actor-2", "name": "逃跑者", "kind": "actor", "primitive": "character", "transform": map[string]any{"position": []any{0, 0, 2.0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}, "color": "#d84949", "visible": true, "castShadow": true, "receiveShadow": true, "pose": "run", "archetype": "adult", "keyframes": []any{}, "boneTracks": []any{}, "boneOverrides": map[string]any{}, "motionClips": []any{}},
		)
		camera["transform"] = map[string]any{"position": []any{3.8, 1.4, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
		camera["target"] = []any{0, 1, 0.5}
		camera["focalLength"] = 50
		camera["fov"] = 39.6
	}
	if args.TemplateID == "interior" {
		// Room sketch: floor plane, 3 wall planes, sofa-scale box, table-scale box
		objects = append(objects,
			map[string]any{"id": args.SceneID + "-wall-back", "name": "后墙", "kind": "primitive", "primitive": "plane", "transform": map[string]any{"position": []any{0, 2.0, -3.0}, "rotation": []any{0, 0, 0}, "scale": []any{6, 4, 1}}, "color": "#d8dde3", "visible": true, "castShadow": false, "receiveShadow": true, "keyframes": []any{}},
			map[string]any{"id": args.SceneID + "-wall-left", "name": "左墙", "kind": "primitive", "primitive": "plane", "transform": map[string]any{"position": []any{-3.0, 2.0, 0}, "rotation": []any{0, 1.5708, 0}, "scale": []any{6, 4, 1}}, "color": "#d8dde3", "visible": true, "castShadow": false, "receiveShadow": true, "keyframes": []any{}},
			map[string]any{"id": args.SceneID + "-sofa", "name": "沙发", "kind": "primitive", "primitive": "box", "transform": map[string]any{"position": []any{0, 0.45, -1.8}, "rotation": []any{0, 0, 0}, "scale": []any{2.2, 0.9, 0.9}}, "color": "#8795a5", "visible": true, "castShadow": true, "receiveShadow": true, "keyframes": []any{}},
			map[string]any{"id": args.SceneID + "-table", "name": "茶几", "kind": "primitive", "primitive": "box", "transform": map[string]any{"position": []any{0, 0.23, 0.2}, "rotation": []any{0, 0, 0}, "scale": []any{1.1, 0.46, 0.65}}, "color": "#6b7580", "visible": true, "castShadow": true, "receiveShadow": true, "keyframes": []any{}},
			map[string]any{"id": args.SceneID + "-actor-1", "name": "演员 1", "kind": "actor", "primitive": "character", "transform": map[string]any{"position": []any{-0.6, 0, 0.6}, "rotation": []any{0, -0.4, 0}, "scale": []any{1, 1, 1}}, "color": "#2f7de1", "visible": true, "castShadow": true, "receiveShadow": true, "pose": "sit", "archetype": "adult", "keyframes": []any{}, "boneTracks": []any{}, "boneOverrides": map[string]any{}, "motionClips": []any{}},
		)
		camera["transform"] = map[string]any{"position": []any{3.2, 1.65, 3.0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
		camera["target"] = []any{-0.2, 1.0, 0}
		camera["focalLength"] = 35
	}
	if args.TemplateID == "crowd" {
		// 3x3 crowd grid with distinct colors
		crowdColors := []string{"#2f7de1", "#d84949", "#dfae3f", "#34a276", "#8b5cf6", "#e879f9", "#2f7de1", "#d84949", "#dfae3f"}
		for row := 0; row < 3; row++ {
			for col := 0; col < 3; col++ {
				idx := row*3 + col
				id := fmt.Sprintf("%s-actor-%d", args.SceneID, idx+1)
				x := float64(col-1) * 1.2
				z := float64(row-1) * 1.2
				objects = append(objects, map[string]any{
					"id": id, "name": fmt.Sprintf("群众 %d", idx+1), "kind": "actor", "primitive": "character",
					"transform": map[string]any{"position": []any{x, 0, z}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}},
					"color":     crowdColors[idx], "visible": true, "castShadow": true, "receiveShadow": true,
					"pose": "stand", "archetype": "adult", "keyframes": []any{}, "boneTracks": []any{}, "boneOverrides": map[string]any{}, "motionClips": []any{},
				})
			}
		}
		camera["transform"] = map[string]any{"position": []any{0.5, 4.5, 6.5}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
		camera["target"] = []any{0, 0.8, 0}
		camera["focalLength"] = 28
		camera["fov"] = 65.0
	}
	if args.TemplateID == "monologue" || args.TemplateID == "dialogue" || args.TemplateID == "blocking" {
		objects = append(objects, map[string]any{"id": args.SceneID + "-actor-1", "name": "演员 1", "kind": "actor", "primitive": "character", "transform": map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}, "color": "#f1f3f5", "visible": true, "castShadow": true, "receiveShadow": true, "pose": "stand", "keyframes": []any{}, "boneTracks": []any{}, "boneOverrides": map[string]any{}, "motionClips": []any{}})
	}
	if args.TemplateID == "dialogue" || args.TemplateID == "blocking" {
		objects = append(objects, map[string]any{"id": args.SceneID + "-actor-2", "name": "演员 2", "kind": "actor", "primitive": "character", "transform": map[string]any{"position": []any{1.8, 0, -0.8}, "rotation": []any{0, 0.2, 0}, "scale": []any{1, 1, 1}}, "color": "#2f7de1", "visible": true, "castShadow": true, "receiveShadow": true, "pose": "stand", "keyframes": []any{}, "boneTracks": []any{}, "boneOverrides": map[string]any{}, "motionClips": []any{}})
	}
	if args.TemplateID == "product" {
		objects = append(objects, map[string]any{"id": args.SceneID + "-product-1", "name": "产品", "kind": "primitive", "primitive": "box", "transform": map[string]any{"position": []any{0, 0.6, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1.2, 1.2, 1.2}}, "color": "#8795a5", "visible": true, "castShadow": true, "receiveShadow": true, "keyframes": []any{}})
	}
	scene := map[string]any{
		"id": args.SceneID, "version": 1, "title": args.Title, "background": "#d8dde3", "environmentIntensity": 0.7, "gridVisible": true,
		"objects": objects, "cameras": []any{camera}, "lights": lights,
		"shots":        []any{map[string]any{"id": shotID, "name": "镜头 1", "cameraId": cameraID, "duration": 5, "fps": 24, "shotSize": "medium", "cameraMove": "static", "prompt": "", "cuts": []any{}}},
		"activeShotId": shotID, "createdAt": now, "updatedAt": now,
	}
	return scene, cloudAgentPrevisValidateScene(scene)
}

func cloudAgentPrevisWorkstationNodeID(sceneID string) string {
	candidate := "previs-" + sceneID
	if utf8.RuneCountInString(candidate) <= 80 {
		return candidate
	}
	return "previs-" + creationHash(map[string]any{"sceneId": sceneID})[:40]
}

func cloudAgentPrevisActiveShot(scene map[string]any) (string, string, int, error) {
	activeShotID := stringValue(scene["activeShotId"])
	for index, shot := range creationMaps(scene["shots"]) {
		if activeShotID != "" && stringValue(shot["id"]) != activeShotID {
			continue
		}
		shotID := stringValue(shot["id"])
		if shotID == "" {
			return "", "", 0, BadAuthRequest("世界引擎场景的活动镜头缺少稳定 ID")
		}
		shotTitle := stringValue(shot["name"])
		if shotTitle == "" {
			shotTitle = fmt.Sprintf("镜头 %d", index+1)
		}
		return shotID, shotTitle, index + 1, nil
	}
	return "", "", 0, BadAuthRequest("世界引擎场景没有可绑定的活动镜头")
}

func cloudAgentPrevisWorkstationPosition(nodes []map[string]any) (float64, float64) {
	right := math.Inf(-1)
	y := 80.0
	for _, node := range nodes {
		position, _ := node["position"].(map[string]any)
		x := numberValue(position["x"], 0)
		width := numberValue(node["width"], 340)
		if x+width > right {
			right = x + width
			y = math.Max(80, numberValue(position["y"], 80))
		}
	}
	if math.IsInf(right, -1) {
		return 80, 80
	}
	return math.Max(80, right+80), y
}

func cloudAgentPrevisEnsureWorkstationNode(doc map[string]any, scene map[string]any, requestedNodeID, requestedTitle string) (string, string, bool, error) {
	sceneID := stringValue(scene["id"])
	if err := validateCloudAgentID(sceneID, "导演场景 ID", 80); err != nil {
		return "", "", false, err
	}
	shotID, shotTitle, shotIndex, err := cloudAgentPrevisActiveShot(scene)
	if err != nil {
		return "", "", false, err
	}

	nodeID := strings.TrimSpace(requestedNodeID)
	if nodeID != "" {
		if err := validateCloudAgentID(nodeID, "世界引擎工作站节点 ID", 80); err != nil {
			return "", "", false, err
		}
	} else {
		nodeID = cloudAgentPrevisWorkstationNodeID(sceneID)
	}
	title := strings.TrimSpace(requestedTitle)
	if title == "" {
		title = stringValue(scene["title"])
	}
	if title == "" {
		title = shotTitle
	}
	if err := cloudAgentPrevisValidateText(title, "世界引擎工作站标题", cloudAgentPrevisTextLimit, true); err != nil {
		return "", "", false, err
	}

	nodes := creationMaps(doc["nodes"])
	var bound map[string]any
	for _, node := range nodes {
		metadata, _ := node["metadata"].(map[string]any)
		if stringValue(metadata["previsSceneId"]) != sceneID {
			continue
		}
		if stringValue(node["type"]) != "video" {
			return "", "", false, BadAuthRequest("世界引擎场景已绑定非视频节点，无法修复工作站")
		}
		if bound != nil && stringValue(bound["id"]) != stringValue(node["id"]) {
			return "", "", false, BadAuthRequest("世界引擎场景绑定了多个工作站节点，无法自动选择")
		}
		bound = node
	}

	var requested map[string]any
	for _, node := range nodes {
		if stringValue(node["id"]) == nodeID {
			requested = node
			break
		}
	}
	if requested != nil {
		if stringValue(requested["type"]) != "video" {
			return "", "", false, BadAuthRequest("世界引擎工作站节点 ID 已被非视频节点占用")
		}
		metadata, _ := requested["metadata"].(map[string]any)
		otherSceneID := stringValue(metadata["previsSceneId"])
		if otherSceneID != "" && otherSceneID != sceneID {
			return "", "", false, BadAuthRequest("世界引擎工作站节点 ID 已绑定其他场景")
		}
		if bound != nil && stringValue(bound["id"]) != nodeID {
			return "", "", false, BadAuthRequest("世界引擎场景已有其他工作站节点绑定")
		}
		if otherSceneID == "" {
			workflowKind := stringValue(metadata["workflowKind"])
			content := strings.TrimSpace(stringValue(metadata["content"]))
			if content == "" {
				content = strings.TrimSpace(stringValue(requested["content"]))
			}
			if workflowKind != "" || content != "" {
				return "", "", false, BadAuthRequest("工作站节点 ID 已被占用（节点已有工作流设置或产物），请改用新节点 ID")
			}
		}
		bound = requested
	}

	created := false
	if bound == nil {
		positionX, positionY := cloudAgentPrevisWorkstationPosition(nodes)
		metadata := map[string]any{
			"content":            "",
			"status":             "idle",
			"workflowKind":       "shot",
			"workflowTitle":      shotTitle,
			"shotIndex":          float64(shotIndex),
			"generationMode":     "video",
			"videoEditOperation": "text_to_video",
			"composerContent":    "",
			"previsSceneId":      sceneID,
			"previsShotId":       shotID,
		}
		width, height := cloudAgentPrevisWorkstationWidth, cloudAgentPrevisWorkstationHeight
		op := CreationCanvasOp{Type: "add_node", ID: nodeID, NodeType: "video", Title: title, X: &positionX, Y: &positionY, Width: &width, Height: &height, Metadata: metadata}
		nodes = append(nodes, creationAddedNode(op))
		doc["nodes"] = nodes
		return nodeID, shotID, true, nil
	}

	metadata, _ := bound["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["workflowKind"] = "shot"
	metadata["workflowTitle"] = shotTitle
	metadata["shotIndex"] = float64(shotIndex)
	if _, exists := metadata["generationMode"]; !exists {
		metadata["generationMode"] = "video"
	}
	if _, exists := metadata["videoEditOperation"]; !exists {
		metadata["videoEditOperation"] = "text_to_video"
	}
	metadata["previsSceneId"] = sceneID
	metadata["previsShotId"] = shotID
	if _, exists := metadata["status"]; !exists {
		metadata["status"] = "idle"
	}
	if _, exists := metadata["composerContent"]; !exists {
		metadata["composerContent"] = ""
	}
	bound["metadata"] = metadata
	if stringValue(bound["title"]) == "" || strings.TrimSpace(requestedTitle) != "" {
		bound["title"] = title
	}
	doc["nodes"] = nodes
	return stringValue(bound["id"]), shotID, created, nil
}

func prepareCloudAgentPrevisSceneCreate(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentPrevisMutationPlan, error) {
	var args cloudAgentPrevisSceneCreateArgs
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if strings.TrimSpace(args.CanvasSnapshotHash) == "" {
		return nil, cloudAgentFieldError("canvasSnapshotHash", "required", "创建世界引擎场景前必须先读取场景目录")
	}
	if err := validateCloudAgentID(args.SceneID, "导演场景 ID", 80); err != nil {
		return nil, cloudAgentFieldError("sceneId", "invalid_value", cloudAgentSafeToolError(err))
	}
	if args.NodeID != "" {
		if err := validateCloudAgentID(args.NodeID, "世界引擎工作站节点 ID", 80); err != nil {
			return nil, cloudAgentFieldError("nodeId", "invalid_value", cloudAgentSafeToolError(err))
		}
	}
	if args.NodeTitle != "" {
		if err := cloudAgentPrevisValidateText(args.NodeTitle, "世界引擎工作站标题", cloudAgentPrevisTextLimit, false); err != nil {
			return nil, cloudAgentFieldError("nodeTitle", "invalid_value", cloudAgentSafeToolError(err))
		}
	}
	canvas, doc, err := cloudAgentPrevisCanvas(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeHash := cloudAgentCanvasHash(doc)
	if beforeHash != args.CanvasSnapshotHash {
		return nil, &cloudAgentFieldArgumentError{error: &cloudAgentArgumentError{creationConflict("画布已变化，本次未创建场景；请重新读取场景目录")}, Field: "canvasSnapshotHash", Issue: "stale_snapshot"}
	}
	scenes := creationMaps(doc["previsScenes"])
	if len(scenes) >= cloudAgentPrevisMaxScenes {
		return nil, BadAuthRequest("当前画布的世界引擎场景数量已达到限制")
	}
	if _, exists := findPrevisScene(scenes, args.SceneID); exists {
		return nil, BadAuthRequest("世界引擎场景 ID 已存在")
	}
	scene, err := cloudAgentPrevisSceneCreateTemplate(args)
	if err != nil {
		return nil, err
	}
	scenes = append(scenes, scene)
	if err := cloudAgentPrevisScenesSize(scenes); err != nil {
		return nil, err
	}
	doc["previsScenes"] = scenes
	nodeID, shotID, _, err := cloudAgentPrevisEnsureWorkstationNode(doc, scene, args.NodeID, args.NodeTitle)
	if err != nil {
		return nil, err
	}
	details := []string{"创建受控白模场景", "模板：" + args.TemplateID, "绑定世界引擎视频工作站：" + nodeID}
	return &cloudAgentPrevisMutationPlan{Canvas: canvas, Document: doc, BeforeJSON: canvas.PayloadJSON, BeforeSnapshotHash: beforeHash, AfterSnapshotHash: cloudAgentCanvasHash(doc), ResultSnapshotHash: creationHash(scene), Operation: "previs_scene_create", SceneID: args.SceneID, NodeID: nodeID, ShotID: shotID, Preview: cloudAgentPrevisMutationApprovalPreview("previs_scene_create", args.SceneID, args.Title, details)}, nil
}

func prepareCloudAgentPrevisApplyPatch(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (*cloudAgentPrevisMutationPlan, error) {
	var args cloudAgentPrevisApplyPatchArgs
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if strings.TrimSpace(args.SnapshotHash) == "" {
		return nil, cloudAgentFieldError("snapshotHash", "required", "应用世界引擎补丁前必须先读取指定场景")
	}
	if len(args.Operations) < 1 || len(args.Operations) > cloudAgentPrevisMaxOperations {
		return nil, cloudAgentFieldError("operations", "item_count", fmt.Sprintf("世界引擎补丁 operations 必须包含1到%d项操作", cloudAgentPrevisMaxOperations))
	}
	if err := validateCloudAgentID(args.SceneID, "导演场景 ID", 80); err != nil {
		return nil, err
	}
	canvas, doc, err := cloudAgentPrevisCanvas(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	scenes := creationMaps(doc["previsScenes"])
	scene, ok := findPrevisScene(scenes, args.SceneID)
	if !ok {
		return nil, BadAuthRequest("导演场景不存在或不属于当前画布")
	}
	canvasSnapshotHash := cloudAgentCanvasHash(doc)
	sceneSnapshotHash := creationHash(scene)
	if sceneSnapshotHash != args.SnapshotHash {
		return nil, &cloudAgentFieldArgumentError{error: &cloudAgentArgumentError{creationConflict("世界引擎场景已变化，本次未写入；请重新读取并重新申请审批")}, Field: "snapshotHash", Issue: "stale_snapshot"}
	}
	items := make([]cloudAgentApprovalPreviewItem, 0, len(args.Operations))
	for index, operation := range args.Operations {
		if err := cloudAgentPrevisValidateCharacterBindingInCanvas(doc, operation); err != nil {
			return nil, err
		}
		item, err := cloudAgentPrevisApplyPatchOperation(scene, operation, index)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	cloudAgentPrevisGroundScene(scene)
	scene["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
	if err := cloudAgentPrevisValidateScene(scene); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisScenesSize(scenes); err != nil {
		return nil, err
	}
	doc["previsScenes"] = scenes
	nodeID, shotID, workstationCreated, err := cloudAgentPrevisEnsureWorkstationNode(doc, scene, "", "")
	if err != nil {
		return nil, err
	}
	details := itemsToDetails(items)
	if workstationCreated {
		details = append(details, "创建并绑定世界引擎视频工作站："+nodeID)
	}
	return &cloudAgentPrevisMutationPlan{Canvas: canvas, Document: doc, BeforeJSON: canvas.PayloadJSON, BeforeSnapshotHash: canvasSnapshotHash, AfterSnapshotHash: cloudAgentCanvasHash(doc), ResultSnapshotHash: creationHash(scene), Operation: "previs_apply_patch", SceneID: args.SceneID, NodeID: nodeID, ShotID: shotID, Preview: cloudAgentPrevisMutationApprovalPreview("previs_apply_patch", args.SceneID, stringValue(scene["title"]), details)}, nil
}

func itemsToDetails(items []cloudAgentApprovalPreviewItem) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item.Summary != "" {
			result = append(result, item.Summary)
		}
	}
	return result
}

func cloudAgentPrevisMutationApprovalPreview(operation, sceneID, title string, details []string) cloudAgentApprovalPreview {
	if len(details) > 12 {
		details = details[:12]
	}
	return cloudAgentApprovalPreview{Kind: "previs_mutation", Title: "确认世界引擎修改", Description: fmt.Sprintf("Agent 准备修改世界引擎场景《%s》。批准后才会写入当前画布。", truncateRunes(title, cloudAgentPrevisTextLimit)), Items: []cloudAgentApprovalPreviewItem{{Operation: operation, NodeID: sceneID, NodeTitle: truncateRunes(title, cloudAgentPrevisTextLimit), Details: details, Summary: fmt.Sprintf("修改世界引擎场景《%s》", truncateRunes(title, cloudAgentPrevisTextLimit))}}}
}

func cloudAgentPrevisMapTransform(item map[string]any) map[string]any {
	if transform, ok := item["transform"].(map[string]any); ok {
		return transform
	}
	transform := map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
	item["transform"] = transform
	return transform
}

func cloudAgentPrevisApplyTransform(item map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if err := cloudAgentPrevisOptionalVec3(operation.Position, "position"); err != nil {
		return err
	}
	if err := cloudAgentPrevisOptionalVec3(operation.Rotation, "rotation"); err != nil {
		return err
	}
	if err := cloudAgentPrevisOptionalVec3(operation.Scale, "scale"); err != nil {
		return err
	}
	transform := cloudAgentPrevisMapTransform(item)
	if operation.Position != nil {
		transform["position"] = cloudAgentPrevisVec3(*operation.Position)
	}
	if operation.Rotation != nil {
		transform["rotation"] = cloudAgentPrevisVec3(*operation.Rotation)
	}
	if operation.Scale != nil {
		transform["scale"] = cloudAgentPrevisVec3(*operation.Scale)
	}
	return nil
}

// cloudAgentPrevisGroundScene mirrors web/src/lib/canvas/previs/previs-grounding.ts:
// every object, actors included, may be raised (an actor standing on a table or roof
// keeps its Y as the feet height) but never sinks below the ground. Actor motion
// path points are feet positions and get the same floor.
func cloudAgentPrevisGroundScene(scene map[string]any) {
	for _, object := range creationMaps(scene["objects"]) {
		if transform, ok := object["transform"].(map[string]any); ok {
			cloudAgentPrevisGroundPosition(transform)
		}
		for _, keyframe := range creationMaps(object["keyframes"]) {
			if transform, ok := keyframe["transform"].(map[string]any); ok {
				cloudAgentPrevisGroundPosition(transform)
			}
		}
		if stringValue(object["kind"]) != "actor" && stringValue(object["primitive"]) != "character" {
			continue
		}
		// 路径点的 Y 是离地高度（演员悬空移动时写进关键帧 lift），只把地下的点拉回 0。
		if path, ok := object["motionPath"].(map[string]any); ok {
			if points, ok := path["points"].([]any); ok {
				for _, point := range points {
					if vec, ok := point.([]any); ok && len(vec) == 3 {
						cloudAgentPrevisGroundY(vec)
					}
				}
			}
		}
	}
}

func cloudAgentPrevisGroundPosition(transform map[string]any) {
	if position, ok := transform["position"].([]any); ok && len(position) == 3 {
		cloudAgentPrevisGroundY(position)
	}
}

func cloudAgentPrevisGroundY(position []any) {
	y := numberValue(position[1], 0)
	if math.IsNaN(y) || math.IsInf(y, 0) || y < -0.005 {
		position[1] = 0.0
	}
}

func cloudAgentPrevisApplyName(item map[string]any, value *string, label string) error {
	if value == nil {
		return nil
	}
	if err := cloudAgentPrevisValidateText(*value, label, cloudAgentPrevisTextLimit, true); err != nil {
		return err
	}
	item["name"] = *value
	return nil
}

func cloudAgentPrevisApplyCharacterBinding(item map[string]any, operation cloudAgentPrevisPatchOperation) error {
	// characterName is descriptive metadata for a real character-card binding;
	// a name on an actor from an ordinary reference image must not trigger binding.
	provided := operation.CharacterAssetID != nil || operation.CharacterVersionID != nil || operation.ReferenceNodeID != nil
	if !provided {
		return nil
	}
	if operation.CharacterAssetID == nil || operation.CharacterVersionID == nil || operation.ReferenceNodeID == nil {
		return BadAuthRequest("角色绑定需要 characterAssetId、characterVersionId 和 referenceNodeId")
	}
	for value, label := range map[*string]string{
		operation.CharacterAssetID:   "characterAssetId",
		operation.CharacterVersionID: "characterVersionId",
		operation.ReferenceNodeID:    "referenceNodeId",
	} {
		if value == nil || strings.TrimSpace(*value) == "" {
			return BadAuthRequest(label + " 不能为空")
		}
		if err := validateCloudAgentID(*value, label, 120); err != nil {
			return err
		}
	}
	binding := map[string]any{
		"characterAssetId":   *operation.CharacterAssetID,
		"characterVersionId": *operation.CharacterVersionID,
		"referenceNodeId":    *operation.ReferenceNodeID,
	}
	if operation.CharacterName != nil {
		if err := cloudAgentPrevisValidateText(*operation.CharacterName, "characterName", cloudAgentPrevisTextLimit, true); err != nil {
			return err
		}
		binding["characterName"] = *operation.CharacterName
	}
	item["characterBinding"] = binding
	item["sourceNodeId"] = *operation.ReferenceNodeID
	return nil
}

func cloudAgentPrevisValidateCharacterBindingInCanvas(doc map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if operation.CharacterAssetID == nil && operation.CharacterVersionID == nil && operation.ReferenceNodeID == nil {
		return nil
	}
	if operation.CharacterAssetID == nil || operation.CharacterVersionID == nil || operation.ReferenceNodeID == nil {
		return BadAuthRequest("角色绑定需要 characterAssetId、characterVersionId 和 referenceNodeId")
	}
	for _, node := range creationMaps(doc["nodes"]) {
		if stringValue(node["id"]) != *operation.ReferenceNodeID {
			continue
		}
		metadata, _ := node["metadata"].(map[string]any)
		if stringValue(metadata["workflowKind"]) != "character" || stringValue(metadata["characterAssetId"]) != *operation.CharacterAssetID || stringValue(metadata["characterVersionId"]) != *operation.CharacterVersionID {
			return BadAuthRequest("referenceNodeId 必须是匹配 characterAssetId 和 characterVersionId 的角色卡节点")
		}
		return nil
	}
	return BadAuthRequest("referenceNodeId 不属于当前画布")
}

func cloudAgentPrevisShotDuration(scene map[string]any) float64 {
	for _, shot := range creationMaps(scene["shots"]) {
		if stringValue(shot["id"]) == stringValue(scene["activeShotId"]) {
			return numberValue(shot["duration"], 5)
		}
	}
	return 5
}

func cloudAgentPrevisKeyframeTransform(item map[string]any, operation cloudAgentPrevisPatchOperation) (map[string]any, error) {
	transform := cloudAgentPrevisMapTransform(item)
	result := map[string]any{}
	for _, key := range []string{"position", "rotation", "scale"} {
		value, ok := cloudAgentPrevisNumberVec3(transform[key])
		if !ok {
			return nil, BadAuthRequest("关键帧目标对象 transform 无效")
		}
		result[key] = cloudAgentPrevisVec3(value)
	}
	for value, key := range map[*[]float64]string{operation.Position: "position", operation.Rotation: "rotation", operation.Scale: "scale"} {
		if value == nil {
			continue
		}
		if err := cloudAgentPrevisValidateVec3(*value, key); err != nil {
			return nil, err
		}
		result[key] = cloudAgentPrevisVec3(*value)
	}
	return result, nil
}

func cloudAgentPrevisValidateEasing(value string) error {
	if value == "" {
		return nil
	}
	return cloudAgentPrevisValidateEnum(value, "关键帧 easing", "step", "linear", "smooth")
}

func cloudAgentPrevisUpsertKeyframe(item map[string]any, operation cloudAgentPrevisPatchOperation, duration float64) error {
	if operation.Time == nil {
		return BadAuthRequest("关键帧操作需要 time")
	}
	if err := cloudAgentPrevisFiniteInRange(*operation.Time, "关键帧 time", 0, duration); err != nil {
		return err
	}
	if err := cloudAgentPrevisValidateEasing(operation.Easing); err != nil {
		return err
	}
	transform, err := cloudAgentPrevisKeyframeTransform(item, operation)
	if err != nil {
		return err
	}
	keyframes := creationMaps(item["keyframes"])
	keyframeID := ""
	if operation.KeyframeID != nil {
		if err := validateCloudAgentID(*operation.KeyframeID, "keyframeId", 120); err != nil {
			return err
		}
		keyframeID = *operation.KeyframeID
	}
	match := -1
	if keyframeID != "" {
		for index, keyframe := range keyframes {
			if stringValue(keyframe["id"]) == keyframeID {
				match = index
				break
			}
		}
	}
	if match < 0 {
		for index, keyframe := range keyframes {
			if math.Abs(numberValue(keyframe["time"], math.NaN())-*operation.Time) < 0.001 {
				if keyframeID != "" {
					return BadAuthRequest("目标时间已存在其他关键帧，请调整 time 或修改原关键帧的 keyframeId")
				}
				match = index
				break
			}
		}
	}
	if match < 0 {
		if keyframeID == "" {
			used := make(map[string]bool, len(keyframes))
			for _, keyframe := range keyframes {
				used[stringValue(keyframe["id"])] = true
			}
			for seq := len(keyframes) + 1; ; seq++ {
				candidate := fmt.Sprintf("%s-kf-%d", stringValue(item["id"]), seq)
				if !used[candidate] {
					keyframeID = candidate
					break
				}
			}
		}
		keyframe := map[string]any{"id": keyframeID, "time": *operation.Time, "transform": transform}
		if operation.Easing != "" {
			keyframe["easing"] = operation.Easing
		}
		keyframes = append(keyframes, keyframe)
	} else {
		keyframes[match]["id"] = keyframeIDOrExisting(keyframeID, keyframes[match])
		keyframes[match]["time"] = *operation.Time
		keyframes[match]["transform"] = transform
		if operation.Easing == "" {
			delete(keyframes[match], "easing")
		} else {
			keyframes[match]["easing"] = operation.Easing
		}
	}
	for i := range keyframes {
		for j := i + 1; j < len(keyframes); j++ {
			if numberValue(keyframes[j]["time"], 0) < numberValue(keyframes[i]["time"], 0) {
				keyframes[i], keyframes[j] = keyframes[j], keyframes[i]
			}
		}
	}
	item["keyframes"] = keyframes
	return nil
}

func keyframeIDOrExisting(requested string, existing map[string]any) string {
	if requested != "" {
		return requested
	}
	return stringValue(existing["id"])
}

func cloudAgentPrevisRemoveKeyframe(item map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if operation.KeyframeID == nil || strings.TrimSpace(*operation.KeyframeID) == "" {
		return BadAuthRequest("删除关键帧需要 keyframeId")
	}
	if err := validateCloudAgentID(*operation.KeyframeID, "keyframeId", 120); err != nil {
		return err
	}
	keyframes := creationMaps(item["keyframes"])
	filtered := make([]map[string]any, 0, len(keyframes))
	for _, keyframe := range keyframes {
		if stringValue(keyframe["id"]) != *operation.KeyframeID {
			filtered = append(filtered, keyframe)
		}
	}
	if len(filtered) == len(keyframes) {
		return BadAuthRequest("目标关键帧不存在")
	}
	item["keyframes"] = filtered
	return nil
}

// cloudAgentPrevisFocalToFov 按 36mm 传感器宽度换算水平视角，与前端 previsHorizontalFov 一致。
func cloudAgentPrevisFocalToFov(focalLength float64) float64 {
	return 2 * math.Atan(36.0/(2*math.Max(1, focalLength))) * 180 / math.Pi
}

var cloudAgentPrevisPathSpeeds = map[string]float64{"slow": 0.7, "walk": 1.4, "run": 3.5}

var cloudAgentPrevisArchetypes = map[string]bool{"adult": true, "child": true, "elderly": true, "man": true, "woman": true, "monster": true}

func cloudAgentPrevisApplyObjectPatch(objects *[]map[string]any, operation cloudAgentPrevisPatchOperation, index int) (cloudAgentApprovalPreviewItem, error) {
	items := *objects
	byID, err := cloudAgentPrevisIDSet(items, "导演对象 ID")
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if err := validateCloudAgentID(operation.ID, fmt.Sprintf("operations[%d].id", index), 80); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	existing := byID[operation.ID]
	summary := ""
	addedTitle := ""
	switch operation.Type {
	case "object_add":
		if existing != nil {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("新增对象 ID 已存在")
		}
		item, title, addSummary, err := cloudAgentPrevisNewObject(items, operation)
		if err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		items = append(items, item)
		addedTitle = title
		summary = addSummary
	case "object_update":
		if existing == nil {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("要更新的对象不存在")
		}
		if err := cloudAgentPrevisMutateObject(existing, operation); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		summary = fmt.Sprintf("修改对象《%s》", stringValue(existing["name"]))
	case "object_remove":
		if existing == nil {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("要删除的对象不存在")
		}
		next, err := cloudAgentPrevisRemoveObject(items, operation.ID)
		if err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		items = next
		summary = fmt.Sprintf("删除对象《%s》", stringValue(existing["name"]))
	default:
		return cloudAgentApprovalPreviewItem{}, nil
	}
	*objects = items
	nodeTitle := cloudAgentPrevisObjectNodeTitle(existing, addedTitle, operation)
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: truncateRunes(nodeTitle, cloudAgentPrevisTextLimit), Summary: summary}, nil
}

func cloudAgentPrevisNewObject(items []map[string]any, operation cloudAgentPrevisPatchOperation) (map[string]any, string, string, error) {
	if operation.Kind == "prop" || operation.Kind == "layout" {
		item, title, err := cloudAgentPrevisNewCatalogObject(operation)
		if err != nil {
			return nil, "", "", err
		}
		summary := fmt.Sprintf("新增道具《%s》", title)
		if operation.Kind == "layout" {
			summary = fmt.Sprintf("搭建布景《%s》", title)
		}
		return item, title, summary, nil
	}
	if operation.Kind != "primitive" && operation.Kind != "actor" {
		return nil, "", "", BadAuthRequest("新增对象 kind 只支持 prop、layout、actor 或 primitive")
	}
	item, err := cloudAgentPrevisNewPrimitiveObject(items, operation)
	if err != nil {
		return nil, "", "", err
	}
	return item, "", fmt.Sprintf("新增对象《%s》", stringValue(item["name"])), nil
}

func cloudAgentPrevisNewCatalogObject(operation cloudAgentPrevisPatchOperation) (map[string]any, string, error) {
	position, rotation, scale := []float64{0, 0, 0}, []float64{0, 0, 0}, []float64{1, 1, 1}
	if operation.Position != nil {
		position = *operation.Position
	}
	if operation.Rotation != nil {
		rotation = *operation.Rotation
	}
	if operation.Scale != nil {
		scale = *operation.Scale
	}
	for label, value := range map[string][]float64{"position": position, "rotation": rotation, "scale": scale} {
		if err := cloudAgentPrevisValidateVec3(value, label); err != nil {
			return nil, "", err
		}
	}
	if operation.Color != nil {
		if err := cloudAgentPrevisValidateColor(*operation.Color, "对象颜色"); err != nil {
			return nil, "", err
		}
	}
	name := ""
	if operation.Name != nil {
		name = *operation.Name
	}
	return cloudAgentPrevisAddCatalogObject(operation, name, position, rotation, scale)
}

func cloudAgentPrevisNewPrimitiveObject(items []map[string]any, operation cloudAgentPrevisPatchOperation) (map[string]any, error) {
	primitive := operation.Primitive
	if primitive == "" {
		// 演员缺省必须是人形；旧逻辑默认 box 会让 Agent 新增的演员渲染成方块。
		primitive = "box"
		if operation.Kind == "actor" {
			primitive = "character"
		}
	}
	if primitive != "box" && primitive != "sphere" && primitive != "cylinder" && primitive != "plane" && primitive != "character" {
		return nil, BadAuthRequest("新增对象 primitive 不受支持")
	}
	name := "新对象"
	if operation.Name != nil {
		name = *operation.Name
	}
	if err := cloudAgentPrevisValidateText(name, "对象名称", cloudAgentPrevisTextLimit, true); err != nil {
		return nil, err
	}
	position, rotation, scale, err := cloudAgentPrevisPrimitiveTransform(operation, primitive)
	if err != nil {
		return nil, err
	}
	if operation.Color != nil {
		if err := cloudAgentPrevisValidateColor(*operation.Color, "对象颜色"); err != nil {
			return nil, err
		}
	}
	if operation.Pose != "" {
		if err := cloudAgentPrevisValidatePose(operation.Pose); err != nil {
			return nil, err
		}
	}
	if operation.ParentID != nil && *operation.ParentID != "" {
		if err := validateCloudAgentID(*operation.ParentID, "对象 parentId", 80); err != nil {
			return nil, err
		}
	}
	item := cloudAgentPrevisPrimitiveItem(items, operation, name, primitive, position, rotation, scale)
	if operation.Archetype != "" {
		if !cloudAgentPrevisArchetypes[operation.Archetype] {
			return nil, BadAuthRequest("archetype 值不受支持")
		}
		item["archetype"] = operation.Archetype
	}
	if operation.ParentID != nil && *operation.ParentID != "" {
		item["parentId"] = *operation.ParentID
	}
	if err := cloudAgentPrevisApplyCharacterBinding(item, operation); err != nil {
		return nil, err
	}
	return item, nil
}

func cloudAgentPrevisPrimitiveTransform(operation cloudAgentPrevisPatchOperation, primitive string) ([]float64, []float64, []float64, error) {
	position, rotation, scale := []float64{0, 0.5, 0}, []float64{0, 0, 0}, []float64{1, 1, 1}
	if operation.Kind == "actor" || primitive == "character" {
		// 演员原点在脚底：省略 position 时站在地面上，而不是悬在几何体默认的 0.5m。
		position = []float64{0, 0, 0}
	}
	if operation.Position != nil {
		position = *operation.Position
	}
	if operation.Rotation != nil {
		rotation = *operation.Rotation
	}
	if operation.Scale != nil {
		scale = *operation.Scale
	}
	if err := cloudAgentPrevisValidateVec3(position, "position"); err != nil {
		return nil, nil, nil, err
	}
	if err := cloudAgentPrevisValidateVec3(rotation, "rotation"); err != nil {
		return nil, nil, nil, err
	}
	if err := cloudAgentPrevisValidateVec3(scale, "scale"); err != nil {
		return nil, nil, nil, err
	}
	return position, rotation, scale, nil
}

func cloudAgentPrevisPrimitiveItem(items []map[string]any, operation cloudAgentPrevisPatchOperation, name, primitive string, position, rotation, scale []float64) map[string]any {
	defaultColor := "#8795a5"
	if operation.Kind == "actor" {
		// Assign a distinct colour based on current actor count so each new actor stands out
		actorCount := 0
		for _, obj := range items {
			if stringValue(obj["kind"]) == "actor" {
				actorCount++
			}
		}
		actorColors := []string{"#2f7de1", "#d84949", "#dfae3f", "#34a276", "#8b5cf6", "#e879f9"}
		defaultColor = actorColors[actorCount%len(actorColors)]
	}
	item := map[string]any{"id": operation.ID, "name": name, "kind": operation.Kind, "primitive": primitive, "transform": map[string]any{"position": cloudAgentPrevisVec3(position), "rotation": cloudAgentPrevisVec3(rotation), "scale": cloudAgentPrevisVec3(scale)}, "color": defaultColor, "visible": true, "castShadow": true, "receiveShadow": true, "keyframes": []any{}}
	if operation.Color != nil {
		item["color"] = *operation.Color
	}
	if operation.Visible != nil {
		item["visible"] = *operation.Visible
	}
	if operation.Pose != "" {
		item["pose"] = operation.Pose
	}
	if operation.Kind == "actor" && operation.Pose == "" {
		item["pose"] = "stand"
	}
	if operation.Kind == "actor" {
		item["archetype"] = "adult"
		item["boneTracks"] = []any{}
		item["boneOverrides"] = map[string]any{}
		item["motionClips"] = []any{}
	}
	return item
}

func cloudAgentPrevisMutateObject(existing map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if err := cloudAgentPrevisApplyName(existing, operation.Name, "对象名称"); err != nil {
		return err
	}
	if operation.Color != nil {
		if err := cloudAgentPrevisValidateColor(*operation.Color, "对象颜色"); err != nil {
			return err
		}
		existing["color"] = *operation.Color
	}
	if operation.Visible != nil {
		existing["visible"] = *operation.Visible
	}
	if operation.Pose != "" {
		if err := cloudAgentPrevisValidatePose(operation.Pose); err != nil {
			return err
		}
		existing["pose"] = operation.Pose
	}
	if operation.ParentID != nil {
		if *operation.ParentID == "" {
			delete(existing, "parentId")
		} else {
			if err := validateCloudAgentID(*operation.ParentID, "对象 parentId", 80); err != nil {
				return err
			}
			existing["parentId"] = *operation.ParentID
		}
	}
	if err := cloudAgentPrevisApplyCharacterBinding(existing, operation); err != nil {
		return err
	}
	if err := cloudAgentPrevisApplyObjectCatalogParams(existing, operation); err != nil {
		return err
	}
	return cloudAgentPrevisApplyTransform(existing, operation)
}

func cloudAgentPrevisApplyObjectCatalogParams(existing map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if operation.Params != nil {
		if stringValue(existing["kind"]) != "prop" {
			return BadAuthRequest("params 只适用于 kind=prop 的参数化组件")
		}
		base, _ := existing["params"].(map[string]any)
		params, err := cloudAgentPrevisNormalizeParams(stringValue(existing["propId"]), base, operation.Params)
		if err != nil {
			return err
		}
		existing["params"] = params
	}
	if operation.Variant != nil {
		if stringValue(existing["kind"]) != "prop" || *operation.Variant < 0 || *operation.Variant > 7 {
			return BadAuthRequest("variant 只适用于目录道具，范围 0-7")
		}
		existing["variant"] = *operation.Variant
	}
	if operation.LayoutTemplate != "" || operation.Seed != nil || operation.Size != nil || operation.Density != nil || operation.Crowd != nil {
		layout, _ := existing["layout"].(map[string]any)
		if stringValue(existing["kind"]) != "layout" || layout == nil {
			return BadAuthRequest("布景参数只适用于 kind=layout 对象")
		}
		next := make(map[string]any, len(layout))
		for key, value := range layout {
			next[key] = value
		}
		cloudAgentPrevisMergeLayout(next, operation)
		// 参数变化后实例序号重排，已拆出的序号失效。
		delete(next, "removed")
		if err := cloudAgentPrevisValidateLayout(next); err != nil {
			return err
		}
		existing["layout"] = next
	}
	return nil
}

func cloudAgentPrevisRemoveObject(items []map[string]any, id string) ([]map[string]any, error) {
	for _, candidate := range items {
		if stringValue(candidate["parentId"]) == id {
			return nil, BadAuthRequest("存在子对象时不能删除父对象")
		}
	}
	for i, candidate := range items {
		if stringValue(candidate["id"]) == id {
			return append(items[:i], items[i+1:]...), nil
		}
	}
	return items, nil
}

func cloudAgentPrevisObjectNodeTitle(existing map[string]any, addedTitle string, operation cloudAgentPrevisPatchOperation) string {
	nodeTitle := stringValue(existing["name"])
	if nodeTitle == "" {
		nodeTitle = addedTitle
	}
	if nodeTitle == "" && operation.Type == "object_add" {
		nodeTitle = "新对象"
		if operation.Name != nil {
			nodeTitle = *operation.Name
		}
	}
	return nodeTitle
}

func cloudAgentPrevisFindByID(items []map[string]any, id string) map[string]any {
	for _, item := range items {
		if stringValue(item["id"]) == id {
			return item
		}
	}
	return nil
}

type cloudAgentPrevisPatchContext struct {
	scene     map[string]any
	objects   []map[string]any
	cameras   []map[string]any
	lights    []map[string]any
	shots     []map[string]any
	operation cloudAgentPrevisPatchOperation
	index     int
}

type cloudAgentPrevisPatchHandler func(*cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error)

var cloudAgentPrevisPatchHandlers = map[string]cloudAgentPrevisPatchHandler{
	"scene_update":             cloudAgentPrevisApplySceneUpdate,
	"world_update":             cloudAgentPrevisApplyWorldUpdate,
	"actor_travel":             cloudAgentPrevisApplyActorTravelOperation,
	"actor_motion_add":         cloudAgentPrevisApplyActorMotionOperation,
	"actor_motion_remove":      cloudAgentPrevisApplyActorMotionOperation,
	"object_add":               cloudAgentPrevisApplyObjectOperation,
	"object_update":            cloudAgentPrevisApplyObjectOperation,
	"object_remove":            cloudAgentPrevisApplyObjectOperation,
	"object_array_add":         cloudAgentPrevisApplyObjectArrayOperation,
	"object_motion_path_set":   cloudAgentPrevisApplyObjectMotionPathOperation,
	"object_motion_path_clear": cloudAgentPrevisApplyObjectMotionPathOperation,
	"object_keyframe_upsert":   cloudAgentPrevisApplyObjectKeyframeOperation,
	"object_keyframe_remove":   cloudAgentPrevisApplyObjectKeyframeOperation,
	"shot_add":                 cloudAgentPrevisApplyShotAdd,
	"shot_update":              cloudAgentPrevisApplyShotUpdate,
	"shot_remove":              cloudAgentPrevisApplyShotRemove,
	"camera_move":              cloudAgentPrevisApplyCameraMoveOperation,
	"camera_move_remove":       cloudAgentPrevisApplyCameraMoveOperation,
	"camera_add":               cloudAgentPrevisApplyCameraAdd,
	"camera_update":            cloudAgentPrevisApplyCameraUpdate,
	"camera_remove":            cloudAgentPrevisApplyCameraRemove,
	"camera_keyframe_upsert":   cloudAgentPrevisApplyCameraKeyframeOperation,
	"camera_keyframe_remove":   cloudAgentPrevisApplyCameraKeyframeOperation,
	"light_add":                cloudAgentPrevisApplyLightAdd,
	"light_update":             cloudAgentPrevisApplyLightUpdate,
	"light_remove":             cloudAgentPrevisApplyLightRemove,
}

func cloudAgentPrevisApplyPatchOperation(scene map[string]any, operation cloudAgentPrevisPatchOperation, index int) (cloudAgentApprovalPreviewItem, error) {
	if err := cloudAgentPrevisValidateText(operation.Type, fmt.Sprintf("operations[%d].type", index), 40, true); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if err := validateCloudAgentID(operation.ID, fmt.Sprintf("operations[%d].id", index), 80); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if (operation.Type == "scene_update" || operation.Type == "world_update") && operation.ID != stringValue(scene["id"]) {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest(operation.Type + " 的 id 必须是当前场景 ID")
	}
	handler, ok := cloudAgentPrevisPatchHandlers[operation.Type]
	if !ok {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("不支持的世界引擎语义操作")
	}
	return handler(&cloudAgentPrevisPatchContext{
		scene:     scene,
		objects:   creationMaps(scene["objects"]),
		cameras:   creationMaps(scene["cameras"]),
		lights:    creationMaps(scene["lights"]),
		shots:     creationMaps(scene["shots"]),
		operation: operation,
		index:     index,
	})
}

func cloudAgentPrevisApplySceneUpdate(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	scene, operation := ctx.scene, ctx.operation
	if operation.Title != nil {
		if err := cloudAgentPrevisValidateText(*operation.Title, "场景标题", cloudAgentPrevisTextLimit, true); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		scene["title"] = *operation.Title
	}
	if operation.Background != nil {
		if err := cloudAgentPrevisValidateColor(*operation.Background, "场景背景色"); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		scene["background"] = *operation.Background
	}
	if operation.EnvironmentIntensity != nil {
		if err := cloudAgentPrevisFiniteInRange(*operation.EnvironmentIntensity, "environmentIntensity", 0, 100); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		scene["environmentIntensity"] = *operation.EnvironmentIntensity
	}
	if operation.GridVisible != nil {
		scene["gridVisible"] = *operation.GridVisible
	}
	if operation.ActiveShotID != nil {
		if *operation.ActiveShotID == "" {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("activeShotId 不能为空")
		}
		if err := validateCloudAgentID(*operation.ActiveShotID, "activeShotId", 80); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		scene["activeShotId"] = *operation.ActiveShotID
	}
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: stringValue(scene["id"]), NodeTitle: stringValue(scene["title"]), Summary: "修改场景级设置"}, nil
}

func cloudAgentPrevisApplyWorldUpdate(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	summary, err := cloudAgentPrevisApplyWorld(ctx.scene, ctx.operation)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: stringValue(ctx.scene["id"]), NodeTitle: stringValue(ctx.scene["title"]), Summary: summary}, nil
}

func cloudAgentPrevisApplyActorTravelOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	object := cloudAgentPrevisFindByID(ctx.objects, ctx.operation.ID)
	if object == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标演员不存在")
	}
	summary, err := cloudAgentPrevisApplyActorTravel(ctx.scene, object, ctx.operation)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	ctx.scene["objects"] = ctx.objects
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: truncateRunes(stringValue(object["name"]), cloudAgentPrevisTextLimit), Summary: summary}, nil
}

func cloudAgentPrevisApplyActorMotionOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	object := cloudAgentPrevisFindByID(ctx.objects, ctx.operation.ID)
	if object == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标对象不存在")
	}
	if err := cloudAgentPrevisApplyActorMotion(object, ctx.operation, cloudAgentPrevisShotDuration(ctx.scene)); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	ctx.scene["objects"] = ctx.objects
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(object["name"]), Summary: fmt.Sprintf("修改演员《%s》的动作", stringValue(object["name"]))}, nil
}

func cloudAgentPrevisApplyObjectOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	item, err := cloudAgentPrevisApplyObjectPatch(&ctx.objects, ctx.operation, ctx.index)
	if err == nil {
		ctx.scene["objects"] = ctx.objects
	}
	return item, err
}

func cloudAgentPrevisApplyObjectArrayOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	if err := validateCloudAgentID(ctx.operation.ID, fmt.Sprintf("operations[%d].id", ctx.index), 72); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	item, err := cloudAgentPrevisApplyArrayAdd(&ctx.objects, ctx.operation, ctx.index)
	if err == nil {
		ctx.scene["objects"] = ctx.objects
	}
	return item, err
}

func cloudAgentPrevisApplyObjectMotionPathOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	// 路径可以给演员、道具，也可以给摄影机（运镜路径）。
	item := cloudAgentPrevisFindByID(ctx.objects, ctx.operation.ID)
	locked := item != nil && (stringValue(item["kind"]) == "actor" || stringValue(item["primitive"]) == "character" || stringValue(item["kind"]) == "layout")
	if item == nil {
		item = cloudAgentPrevisFindByID(ctx.cameras, ctx.operation.ID)
	}
	if item == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标对象或摄影机不存在")
	}
	summary := fmt.Sprintf("清除《%s》的路径动画", stringValue(item["name"]))
	if ctx.operation.Type == "object_motion_path_set" {
		var err error
		if summary, err = cloudAgentPrevisSetMotionPath(ctx.scene, item, ctx.operation, cloudAgentPrevisShotDuration(ctx.scene), locked); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
	} else {
		delete(item, "motionPath")
		item["keyframes"] = []map[string]any{}
	}
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(item["name"]), Summary: summary}, nil
}

func cloudAgentPrevisApplyObjectKeyframeOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	object := cloudAgentPrevisFindByID(ctx.objects, ctx.operation.ID)
	if object == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标对象不存在")
	}
	var err error
	if ctx.operation.Type == "object_keyframe_upsert" {
		err = cloudAgentPrevisUpsertKeyframe(object, ctx.operation, cloudAgentPrevisShotDuration(ctx.scene))
	} else {
		err = cloudAgentPrevisRemoveKeyframe(object, ctx.operation)
	}
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	ctx.scene["objects"] = ctx.objects
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(object["name"]), Summary: fmt.Sprintf("修改对象《%s》的动画", stringValue(object["name"]))}, nil
}

func cloudAgentPrevisApplyShotAdd(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	operation := ctx.operation
	if cloudAgentPrevisFindByID(ctx.shots, operation.ID) != nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("新增镜头 ID 已存在")
	}
	cameraID, err := cloudAgentPrevisShotCameraID(ctx.cameras, operation)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	name := "新镜头"
	if operation.Name != nil {
		name = *operation.Name
	}
	if err := cloudAgentPrevisValidateText(name, "镜头名称", cloudAgentPrevisTextLimit, true); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	shot, err := cloudAgentPrevisBuildShot(operation, cameraID, name)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	ctx.scene["shots"] = append(ctx.shots, shot)
	if stringValue(ctx.scene["activeShotId"]) == "" {
		ctx.scene["activeShotId"] = operation.ID
	}
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: name, Summary: fmt.Sprintf("新增镜头《%s》", name)}, nil
}

func cloudAgentPrevisShotCameraID(cameras []map[string]any, operation cloudAgentPrevisPatchOperation) (string, error) {
	cameraID := ""
	if operation.CameraID != nil {
		if err := validateCloudAgentID(*operation.CameraID, "摄影机 ID", 80); err != nil {
			return "", err
		}
		cameraID = *operation.CameraID
	} else if len(cameras) > 0 {
		cameraID = stringValue(cameras[0]["id"])
	}
	if cloudAgentPrevisFindByID(cameras, cameraID) == nil {
		return "", BadAuthRequest("新增镜头必须引用现有摄影机")
	}
	return cameraID, nil
}

func cloudAgentPrevisBuildShot(operation cloudAgentPrevisPatchOperation, cameraID, name string) (map[string]any, error) {
	duration, fps := 5.0, 24
	if operation.Duration != nil {
		duration = *operation.Duration
	}
	if operation.FPS != nil {
		fps = *operation.FPS
	}
	if err := cloudAgentPrevisFiniteInRange(duration, "镜头时长", 0.1, 60); err != nil {
		return nil, err
	}
	if fps < 1 || fps > 60 {
		return nil, BadAuthRequest("镜头帧率超出限制")
	}
	shotSize, cameraMove := operation.ShotSize, operation.CameraMove
	if shotSize == "" {
		shotSize = "medium"
	}
	if cameraMove == "" {
		cameraMove = "static"
	}
	if err := cloudAgentPrevisValidateEnum(shotSize, "镜头景别", cloudAgentPrevisShotSizeIDs...); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisValidateEnum(cameraMove, "镜头运镜", cloudAgentPrevisCameraMoveIDs...); err != nil {
		return nil, err
	}
	shot := map[string]any{"id": operation.ID, "name": name, "cameraId": cameraID, "duration": duration, "fps": fps, "shotSize": shotSize, "cameraMove": cameraMove, "prompt": "", "cuts": []any{}}
	if operation.AspectRatio != "" {
		if err := cloudAgentPrevisValidateEnum(operation.AspectRatio, "镜头画幅 aspectRatio", cloudAgentPrevisAspectRatios...); err != nil {
			return nil, err
		}
		shot["aspectRatio"] = operation.AspectRatio
	}
	if operation.Prompt != nil {
		if err := cloudAgentPrevisValidateText(*operation.Prompt, "镜头提示词", 2000, false); err != nil {
			return nil, err
		}
		shot["prompt"] = *operation.Prompt
	}
	return shot, nil
}

func cloudAgentPrevisApplyShotUpdate(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	shot := cloudAgentPrevisFindByID(ctx.shots, ctx.operation.ID)
	if shot == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标镜头不存在")
	}
	operation := ctx.operation
	if err := cloudAgentPrevisApplyName(shot, operation.Name, "镜头名称"); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if operation.CameraID != nil {
		if err := validateCloudAgentID(*operation.CameraID, "摄影机 ID", 80); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		if cloudAgentPrevisFindByID(ctx.cameras, *operation.CameraID) == nil {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("镜头引用的摄影机不存在")
		}
		shot["cameraId"] = *operation.CameraID
	}
	if operation.Duration != nil {
		if err := cloudAgentPrevisFiniteInRange(*operation.Duration, "镜头时长", 0.1, 60); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		shot["duration"] = *operation.Duration
	}
	if operation.FPS != nil {
		if *operation.FPS < 1 || *operation.FPS > 60 {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("镜头帧率超出限制")
		}
		shot["fps"] = *operation.FPS
	}
	if err := cloudAgentPrevisApplyShotEnums(shot, operation); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if operation.Prompt != nil {
		if err := cloudAgentPrevisValidateText(*operation.Prompt, "镜头提示词", 2000, false); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		shot["prompt"] = *operation.Prompt
	}
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: stringValue(shot["name"]), Summary: fmt.Sprintf("修改镜头《%s》", stringValue(shot["name"]))}, nil
}

func cloudAgentPrevisApplyShotEnums(shot map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if operation.ShotSize != "" {
		if err := cloudAgentPrevisValidateEnum(operation.ShotSize, "镜头景别", cloudAgentPrevisShotSizeIDs...); err != nil {
			return err
		}
		shot["shotSize"] = operation.ShotSize
	}
	if operation.AspectRatio != "" {
		if err := cloudAgentPrevisValidateEnum(operation.AspectRatio, "镜头画幅 aspectRatio", cloudAgentPrevisAspectRatios...); err != nil {
			return err
		}
		shot["aspectRatio"] = operation.AspectRatio
	}
	if operation.CameraMove != "" {
		if err := cloudAgentPrevisValidateEnum(operation.CameraMove, "镜头运镜", cloudAgentPrevisCameraMoveIDs...); err != nil {
			return err
		}
		shot["cameraMove"] = operation.CameraMove
	}
	return nil
}

func cloudAgentPrevisApplyShotRemove(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	shot := cloudAgentPrevisFindByID(ctx.shots, ctx.operation.ID)
	if shot == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标镜头不存在")
	}
	if len(ctx.shots) <= 1 {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("世界引擎场景至少保留一个镜头")
	}
	next := make([]map[string]any, 0, len(ctx.shots)-1)
	for _, item := range ctx.shots {
		if stringValue(item["id"]) != ctx.operation.ID {
			next = append(next, item)
		}
	}
	ctx.scene["shots"] = next
	if stringValue(ctx.scene["activeShotId"]) == ctx.operation.ID {
		ctx.scene["activeShotId"] = stringValue(next[0]["id"])
	}
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(shot["name"]), Summary: fmt.Sprintf("删除镜头《%s》", stringValue(shot["name"]))}, nil
}

func cloudAgentPrevisApplyCameraMoveOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	camera := cloudAgentPrevisFindByID(ctx.cameras, ctx.operation.ID)
	if camera == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标摄影机不存在；camera_move 的 id 是摄影机 ID")
	}
	summary, err := cloudAgentPrevisApplyCameraMove(ctx.scene, camera, ctx.operation)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: truncateRunes(stringValue(camera["name"]), cloudAgentPrevisTextLimit), Summary: summary}, nil
}

func cloudAgentPrevisApplyCameraAdd(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	operation := ctx.operation
	if cloudAgentPrevisFindByID(ctx.cameras, operation.ID) != nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("新增摄影机 ID 已存在")
	}
	name := "摄影机"
	if operation.Name != nil {
		name = *operation.Name
	}
	if err := cloudAgentPrevisValidateText(name, "摄影机名称", cloudAgentPrevisTextLimit, true); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	camera, err := cloudAgentPrevisNewCamera(operation, name)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	ctx.scene["cameras"] = append(ctx.cameras, camera)
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: name, Summary: fmt.Sprintf("新增摄影机《%s》", name)}, nil
}

func cloudAgentPrevisNewCamera(operation cloudAgentPrevisPatchOperation, name string) (map[string]any, error) {
	camPos := []float64{4.8, 2.7, 6.8}
	camRot := []float64{0, 0, 0}
	camScale := []float64{1, 1, 1}
	camTarget := []float64{0, 1, 0}
	if operation.Position != nil {
		camPos = *operation.Position
	}
	if operation.Rotation != nil {
		camRot = *operation.Rotation
	}
	if operation.Scale != nil {
		camScale = *operation.Scale
	}
	if operation.Target != nil {
		camTarget = *operation.Target
	}
	if err := cloudAgentPrevisValidateVec3(camPos, "摄影机 position"); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisValidateVec3(camTarget, "摄影机 target"); err != nil {
		return nil, err
	}
	focalLength := 35.0
	if operation.FocalLength != nil {
		focalLength = *operation.FocalLength
	}
	if err := cloudAgentPrevisFiniteInRange(focalLength, "摄影机焦段", 1, 300); err != nil {
		return nil, err
	}
	return map[string]any{
		"id": operation.ID, "name": name,
		"transform": map[string]any{"position": cloudAgentPrevisVec3(camPos), "rotation": cloudAgentPrevisVec3(camRot), "scale": cloudAgentPrevisVec3(camScale)},
		"target":    cloudAgentPrevisVec3(camTarget), "focalLength": focalLength, "fov": cloudAgentPrevisFocalToFov(focalLength),
		"aperture": 2.8, "focusDistance": 5.0, "near": 0.05, "far": 500.0, "keyframes": []any{},
	}, nil
}

func cloudAgentPrevisApplyCameraUpdate(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	camera := cloudAgentPrevisFindByID(ctx.cameras, ctx.operation.ID)
	if camera == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标摄影机不存在")
	}
	operation := ctx.operation
	if err := cloudAgentPrevisApplyName(camera, operation.Name, "摄影机名称"); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if operation.FocalLength != nil {
		if err := cloudAgentPrevisFiniteInRange(*operation.FocalLength, "摄影机焦段", 1, 300); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		camera["focalLength"] = *operation.FocalLength
		// 焦段与 fov 必须同时写：只改焦段时旧客户端仍按 fov 取景，画面会不变。
		camera["fov"] = cloudAgentPrevisFocalToFov(*operation.FocalLength)
	}
	if operation.Target != nil {
		if err := cloudAgentPrevisValidateVec3(*operation.Target, "target"); err != nil {
			return cloudAgentApprovalPreviewItem{}, err
		}
		camera["target"] = cloudAgentPrevisVec3(*operation.Target)
	}
	if err := cloudAgentPrevisApplyTransform(camera, operation); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: stringValue(camera["name"]), Summary: fmt.Sprintf("修改摄影机《%s》", stringValue(camera["name"]))}, nil
}

func cloudAgentPrevisApplyCameraRemove(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	camera := cloudAgentPrevisFindByID(ctx.cameras, ctx.operation.ID)
	if camera == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标摄影机不存在")
	}
	if len(ctx.cameras) <= 1 {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("世界引擎场景至少保留一台摄影机")
	}
	for _, shot := range ctx.shots {
		if stringValue(shot["cameraId"]) == ctx.operation.ID {
			return cloudAgentApprovalPreviewItem{}, BadAuthRequest("摄影机仍被镜头引用，不能删除")
		}
	}
	next := make([]map[string]any, 0, len(ctx.cameras)-1)
	for _, item := range ctx.cameras {
		if stringValue(item["id"]) != ctx.operation.ID {
			next = append(next, item)
		}
	}
	ctx.scene["cameras"] = next
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(camera["name"]), Summary: fmt.Sprintf("删除摄影机《%s》", stringValue(camera["name"]))}, nil
}

func cloudAgentPrevisApplyCameraKeyframeOperation(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	camera := cloudAgentPrevisFindByID(ctx.cameras, ctx.operation.ID)
	if camera == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标摄影机不存在")
	}
	duration := cloudAgentPrevisShotDuration(ctx.scene)
	var err error
	if ctx.operation.Type == "camera_keyframe_upsert" {
		err = cloudAgentPrevisUpsertKeyframe(camera, ctx.operation, duration)
	} else {
		err = cloudAgentPrevisRemoveKeyframe(camera, ctx.operation)
	}
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(camera["name"]), Summary: fmt.Sprintf("修改摄影机《%s》的动画", stringValue(camera["name"]))}, nil
}

func cloudAgentPrevisApplyLightAdd(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	operation := ctx.operation
	if cloudAgentPrevisFindByID(ctx.lights, operation.ID) != nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("新增灯光 ID 已存在")
	}
	name := "新灯光"
	if operation.Name != nil {
		name = *operation.Name
	}
	if err := cloudAgentPrevisValidateText(name, "灯光名称", cloudAgentPrevisTextLimit, true); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	light, err := cloudAgentPrevisNewLight(operation, name)
	if err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	ctx.scene["lights"] = append(ctx.lights, light)
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: name, Summary: fmt.Sprintf("新增灯光《%s》", name)}, nil
}

func cloudAgentPrevisNewLight(operation cloudAgentPrevisPatchOperation, name string) (map[string]any, error) {
	lightType := "point"
	if operation.LightType != nil {
		lightType = *operation.LightType
	}
	if err := cloudAgentPrevisValidateEnum(lightType, "灯光类型", cloudAgentPrevisLightTypeIDs...); err != nil {
		return nil, err
	}
	position, rotation, scale := []float64{0, 3, 0}, []float64{0, 0, 0}, []float64{1, 1, 1}
	if operation.Position != nil {
		position = *operation.Position
	}
	if operation.Rotation != nil {
		rotation = *operation.Rotation
	}
	if operation.Scale != nil {
		scale = *operation.Scale
	}
	if err := cloudAgentPrevisValidateVec3(position, "position"); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisValidateVec3(rotation, "rotation"); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisValidateVec3(scale, "scale"); err != nil {
		return nil, err
	}
	intensity := 1.0
	if operation.Intensity != nil {
		intensity = *operation.Intensity
	}
	if err := cloudAgentPrevisFiniteInRange(intensity, "灯光强度", 0, 100); err != nil {
		return nil, err
	}
	angle, penumbra := math.Pi/4, 0.35
	if operation.Angle != nil {
		angle = *operation.Angle
	}
	if operation.Penumbra != nil {
		penumbra = *operation.Penumbra
	}
	if err := cloudAgentPrevisFiniteInRange(angle, "灯光角度", 0, 6.29); err != nil {
		return nil, err
	}
	if err := cloudAgentPrevisFiniteInRange(penumbra, "灯光 penumbra", 0, 1); err != nil {
		return nil, err
	}
	color := "#ffffff"
	if operation.Color != nil {
		if err := cloudAgentPrevisValidateColor(*operation.Color, "灯光颜色"); err != nil {
			return nil, err
		}
		color = *operation.Color
	}
	castShadow := lightType != "ambient"
	if operation.CastShadow != nil {
		castShadow = *operation.CastShadow
	}
	return map[string]any{"id": operation.ID, "name": name, "type": lightType, "transform": map[string]any{"position": cloudAgentPrevisVec3(position), "rotation": cloudAgentPrevisVec3(rotation), "scale": cloudAgentPrevisVec3(scale)}, "color": color, "intensity": intensity, "angle": angle, "penumbra": penumbra, "castShadow": castShadow}, nil
}

func cloudAgentPrevisApplyLightUpdate(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	light := cloudAgentPrevisFindByID(ctx.lights, ctx.operation.ID)
	if light == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标灯光不存在")
	}
	operation := ctx.operation
	if err := cloudAgentPrevisApplyName(light, operation.Name, "灯光名称"); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if err := cloudAgentPrevisApplyLightFields(light, operation); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	if err := cloudAgentPrevisApplyTransform(light, operation); err != nil {
		return cloudAgentApprovalPreviewItem{}, err
	}
	return cloudAgentApprovalPreviewItem{Operation: operation.Type, NodeID: operation.ID, NodeTitle: stringValue(light["name"]), Summary: fmt.Sprintf("修改灯光《%s》", stringValue(light["name"]))}, nil
}

func cloudAgentPrevisApplyLightFields(light map[string]any, operation cloudAgentPrevisPatchOperation) error {
	if operation.LightType != nil {
		if err := cloudAgentPrevisValidateEnum(*operation.LightType, "灯光类型", cloudAgentPrevisLightTypeIDs...); err != nil {
			return err
		}
		light["type"] = *operation.LightType
	}
	if operation.Intensity != nil {
		if err := cloudAgentPrevisFiniteInRange(*operation.Intensity, "灯光强度", 0, 100); err != nil {
			return err
		}
		light["intensity"] = *operation.Intensity
	}
	if operation.Color != nil {
		if err := cloudAgentPrevisValidateColor(*operation.Color, "灯光颜色"); err != nil {
			return err
		}
		light["color"] = *operation.Color
	}
	if operation.Angle != nil {
		if err := cloudAgentPrevisFiniteInRange(*operation.Angle, "灯光角度", 0, 6.29); err != nil {
			return err
		}
		light["angle"] = *operation.Angle
	}
	if operation.Penumbra != nil {
		if err := cloudAgentPrevisFiniteInRange(*operation.Penumbra, "灯光 penumbra", 0, 1); err != nil {
			return err
		}
		light["penumbra"] = *operation.Penumbra
	}
	if operation.CastShadow != nil {
		light["castShadow"] = *operation.CastShadow
	}
	return nil
}

func cloudAgentPrevisApplyLightRemove(ctx *cloudAgentPrevisPatchContext) (cloudAgentApprovalPreviewItem, error) {
	light := cloudAgentPrevisFindByID(ctx.lights, ctx.operation.ID)
	if light == nil {
		return cloudAgentApprovalPreviewItem{}, BadAuthRequest("目标灯光不存在")
	}
	next := make([]map[string]any, 0, len(ctx.lights)-1)
	for _, item := range ctx.lights {
		if stringValue(item["id"]) != ctx.operation.ID {
			next = append(next, item)
		}
	}
	ctx.scene["lights"] = next
	return cloudAgentApprovalPreviewItem{Operation: ctx.operation.Type, NodeID: ctx.operation.ID, NodeTitle: stringValue(light["name"]), Summary: fmt.Sprintf("删除灯光《%s》", stringValue(light["name"]))}, nil
}

func applyCloudAgentPrevisMutation(repo *repository.Repository, userID, canvasID string, call cloudAgentCall, policy RuntimePolicySetting, recorder ...cloudAgentMutationRecorder) (any, error) {
	var plan *cloudAgentPrevisMutationPlan
	var err error
	switch call.Function.Name {
	case "previs_scene_create":
		plan, err = prepareCloudAgentPrevisSceneCreate(repo, userID, canvasID, call)
	case "previs_apply_patch":
		plan, err = prepareCloudAgentPrevisApplyPatch(repo, userID, canvasID, call)
	default:
		return nil, BadAuthRequest("不支持的世界引擎写工具")
	}
	if err != nil {
		return nil, err
	}
	appliedPreview := cloudAgentCanvasAppliedPreview(plan.Preview)
	afterCanvasHash := ""
	err = repo.Transaction(func(tx *repository.Repository) error {
		if err := saveCloudAgentDocument(tx, plan.Canvas, plan.Document, policy); err != nil {
			return err
		}
		afterCanvasHash = cloudAgentCanvasHash(plan.Document)
		if len(recorder) > 0 && recorder[0] != nil {
			return recorder[0](tx, cloudAgentMutationInput{UserID: userID, CanvasID: canvasID, StepID: call.ID, Operation: plan.Operation, BeforeSnapshotHash: plan.BeforeSnapshotHash, AfterSnapshotHash: afterCanvasHash, BeforeJSON: plan.BeforeJSON, Preview: &appliedPreview})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	afterSceneHash := plan.ResultSnapshotHash
	var reviews []map[string]any
	if scene, ok := findPrevisScene(creationMaps(plan.Document["previsScenes"]), plan.SceneID); ok {
		afterSceneHash = creationHash(scene)
		reviews = cloudAgentPrevisShotReviews(scene)
	}
	resultSnapshotHash := afterSceneHash
	if resultSnapshotHash == "" {
		resultSnapshotHash = afterCanvasHash
	}
	result := map[string]any{"canvasId": canvasID, "sceneId": plan.SceneID, "nodeId": plan.NodeID, "shotId": plan.ShotID, "snapshotHash": resultSnapshotHash, "canvasSnapshotHash": afterCanvasHash, "committed": true, "summary": appliedPreview.Description, "preview": appliedPreview}
	if len(reviews) > 0 {
		result["review"] = reviews
		result["reviewGuide"] = cloudAgentPrevisReviewGuide
	}
	return result, nil
}

// cloudAgentPrevisAspectRatios 与前端 PREVIS_ASPECT_RATIOS（previs-optics.ts）同序；auto 跟随视口，未设置时按 9:16。
var cloudAgentPrevisAspectRatios = []string{"auto", "2.39:1", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}

var cloudAgentPrevisShotSizeIDs = []string{"extreme_wide", "wide", "full", "medium", "close_up", "extreme_close_up"}
var cloudAgentPrevisCameraMoveIDs = []string{"static", "push_in", "pull_out", "pan_left", "pan_right", "tilt_up", "tilt_down", "orbit_left", "orbit_right", "handheld"}
var cloudAgentPrevisLightTypeIDs = []string{"directional", "point", "spot", "ambient"}

// cloudAgentPrevisMotionIDs 与前端 PREVIS_MOTIONS（previs-motion.ts）一一对应。
var cloudAgentPrevisMotionIDs = []string{"idle", "walk", "run", "talk", "wave", "nod", "shake_head", "look_around", "point", "phone_call", "sit_idle", "clap", "fight_idle", "punch", "jump", "fall", "cry", "cheer", "slap", "hold_hand", "hit_react"}

const cloudAgentPrevisMaxActorMotions = 32

// cloudAgentPrevisApplyActorMotion 在演员时间轴上插入/删除程序化动作片段。移动步态由位移自动推导，不需要写 walk/run。
func cloudAgentPrevisApplyActorMotion(object map[string]any, operation cloudAgentPrevisPatchOperation, duration float64) error {
	if stringValue(object["kind"]) != "actor" && stringValue(object["primitive"]) != "character" {
		return BadAuthRequest("只有演员可以添加动作")
	}
	motions := creationMaps(object["motions"])
	if operation.Type == "actor_motion_remove" {
		if operation.KeyframeID == nil || *operation.KeyframeID == "" {
			return BadAuthRequest("删除动作需要用 keyframeId 传动作 id")
		}
		filtered := make([]map[string]any, 0, len(motions))
		for _, item := range motions {
			if stringValue(item["id"]) != *operation.KeyframeID {
				filtered = append(filtered, item)
			}
		}
		if len(filtered) == len(motions) {
			return BadAuthRequest("目标动作不存在")
		}
		object["motions"] = filtered
		return nil
	}
	if err := cloudAgentPrevisValidateEnum(operation.Motion, "动作", cloudAgentPrevisMotionIDs...); err != nil {
		return err
	}
	if len(motions) >= cloudAgentPrevisMaxActorMotions {
		return BadAuthRequest("单个演员最多32个动作片段")
	}
	start := 0.0
	if operation.Time != nil {
		start = *operation.Time
	}
	if err := cloudAgentPrevisFiniteInRange(start, "动作开始时间", 0, duration); err != nil {
		return err
	}
	length := math.Max(0.2, duration-start)
	if operation.Duration != nil {
		length = *operation.Duration
	}
	if err := cloudAgentPrevisFiniteInRange(length, "动作时长", 0.2, 60); err != nil {
		return err
	}
	intensity := 1.0
	if operation.Intensity != nil {
		intensity = *operation.Intensity
	}
	if err := cloudAgentPrevisFiniteInRange(intensity, "动作幅度", 0.2, 2); err != nil {
		return err
	}
	usedMotionIDs := make(map[string]bool, len(motions))
	for _, item := range motions {
		usedMotionIDs[stringValue(item["id"])] = true
	}
	var id string
	for seq := len(motions) + 1; ; seq++ {
		candidate := fmt.Sprintf("%s-motion-%d", stringValue(object["id"]), seq)
		if !usedMotionIDs[candidate] {
			id = candidate
			break
		}
	}
	if operation.KeyframeID != nil && *operation.KeyframeID != "" {
		if err := validateCloudAgentID(*operation.KeyframeID, "动作 id", 120); err != nil {
			return err
		}
		id = *operation.KeyframeID
	}
	for _, item := range motions {
		if stringValue(item["id"]) == id {
			return BadAuthRequest("动作 id 已存在")
		}
	}
	object["motions"] = append(motions, map[string]any{"id": id, "motion": operation.Motion, "start": start, "duration": length, "intensity": intensity})
	return nil
}
