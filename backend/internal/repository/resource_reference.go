package repository

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrAssetBusinessReferenced 表示素材仍被项目、镜头或候选等业务引用。
var ErrAssetBusinessReferenced = errors.New("素材仍被业务记录引用")

// AssetBusinessReferenceError 携带事务内复查到的业务引用来源，供上层生成可读提示。
type AssetBusinessReferenceError struct {
	References []ResourceDirectReference
}

func (e *AssetBusinessReferenceError) Error() string { return ErrAssetBusinessReferenced.Error() }
func (e *AssetBusinessReferenceError) Unwrap() error { return ErrAssetBusinessReferenced }

// ResourceReferenceDocument 是资源删除校验使用的只读业务文档快照。
// repository 只按用户范围读取记录；JSON 中的资源引用合同由 service 统一解释。
type ResourceReferenceDocument struct {
	Kind          string
	ID            string
	Title         string
	PrimaryJSON   string
	SecondaryJSON string
	TaskStatus    model.TaskStatus
}

type ResourceDirectReference struct {
	Kind             string
	ID               string
	Title            string
	ResourceID       string
	TaskStatus       model.TaskStatus
	TaskResourceRole string
}

type ResourceReferenceSnapshot struct {
	Documents []ResourceReferenceDocument
	Direct    []ResourceDirectReference
}

func (r *Repository) AssetResourceRecords(assetID string) ([]model.AssetVersion, []model.AssetRepresentation, error) {
	return r.AssetsResourceRecords([]string{assetID})
}

func (r *Repository) AssetVersionsForAssets(assetIDs []string) ([]model.AssetVersion, error) {
	var versions []model.AssetVersion
	err := r.db.Where("asset_id IN ?", assetIDs).Find(&versions).Error
	return versions, err
}

func (r *Repository) AssetsResourceRecords(assetIDs []string) ([]model.AssetVersion, []model.AssetRepresentation, error) {
	versions, err := r.AssetVersionsForAssets(assetIDs)
	if err != nil {
		return nil, nil, err
	}
	if len(versions) == 0 {
		return versions, nil, nil
	}
	versionIDs := make([]string, 0, len(versions))
	for _, version := range versions {
		versionIDs = append(versionIDs, version.ID)
	}
	var representations []model.AssetRepresentation
	if err := r.db.Where("asset_version_id IN ?", versionIDs).Find(&representations).Error; err != nil {
		return nil, nil, err
	}
	return versions, representations, nil
}

// OtherAssetResourceReferences 只查询整批删除范围之外的素材，不扫描任务和画布。
func (r *Repository) OtherAssetResourceReferences(userID string, excludedAssetIDs []string) (ResourceReferenceSnapshot, error) {
	snapshot := ResourceReferenceSnapshot{}
	var assets []model.Asset
	if err := r.db.Where("user_id = ? AND id NOT IN ?", userID, excludedAssetIDs).Find(&assets).Error; err != nil {
		return snapshot, err
	}
	ids := make([]string, 0, len(assets))
	for _, asset := range assets {
		ids = append(ids, asset.ID)
		snapshot.Documents = append(snapshot.Documents, ResourceReferenceDocument{Kind: "素材", ID: asset.ID, PrimaryJSON: asset.PayloadJSON})
	}
	if len(ids) == 0 {
		return snapshot, nil
	}
	versions, representations, err := r.AssetsResourceRecords(ids)
	if err != nil {
		return snapshot, err
	}
	for _, version := range versions {
		snapshot.Documents = append(snapshot.Documents, ResourceReferenceDocument{Kind: "素材", ID: version.ID, PrimaryJSON: version.DefinitionJSON})
	}
	for _, representation := range representations {
		snapshot.Direct = append(snapshot.Direct, ResourceDirectReference{Kind: "素材", ID: representation.ID, ResourceID: representation.ResourceID})
		snapshot.Documents = append(snapshot.Documents, ResourceReferenceDocument{Kind: "素材", ID: representation.ID, PrimaryJSON: representation.MetadataJSON})
	}
	return snapshot, nil
}

func (r *Repository) ResourcesForUserIDs(userID string, resourceIDs []string) ([]model.Resource, error) {
	if len(resourceIDs) == 0 {
		return []model.Resource{}, nil
	}
	var resources []model.Resource
	err := r.db.Where("user_id = ? AND id IN ?", userID, resourceIDs).Find(&resources).Error
	return resources, err
}

func (r *Repository) ResourcesByIDs(resourceIDs []string) ([]model.Resource, error) {
	if len(resourceIDs) == 0 {
		return []model.Resource{}, nil
	}
	var resources []model.Resource
	err := r.db.Where("id IN ?", resourceIDs).Find(&resources).Error
	return resources, err
}

// ResourceStorageReferenceCount 返回未包含在 excludedResourceIDs 中、但指向同一物理对象的资源记录数。
// 这用于兼容历史数据中多个 Resource 行复用一个对象路径的情况。
func (r *Repository) ResourceStorageReferenceCount(resource *model.Resource, excludedResourceIDs []string) (int64, error) {
	if resource == nil {
		return 0, nil
	}
	query := r.db.Model(&model.Resource{}).
		Where("endpoint = ? AND bucket = ? AND object_key = ?", resource.Endpoint, resource.Bucket, resource.ObjectKey)
	if strings.TrimSpace(resource.Provider) == "" || strings.EqualFold(strings.TrimSpace(resource.Provider), "local") {
		query = query.Where("provider IN ?", []string{"", "local"})
	} else {
		query = query.Where("provider = ?", resource.Provider)
	}
	if len(excludedResourceIDs) > 0 {
		query = query.Where("id NOT IN ?", excludedResourceIDs)
	}
	if resource.ObjectID != "" {
		// 全局对象引用不受账号归属限制，接收方的独立资源同样保护原始文件。
		provider := resource.Provider
		if provider == "" {
			provider = "local"
		}
		query = r.db.Model(&model.Resource{}).Where("(object_id = ? OR (endpoint = ? AND bucket = ? AND object_key = ? AND COALESCE(NULLIF(provider, ''), 'local') = ?))", resource.ObjectID, resource.Endpoint, resource.Bucket, resource.ObjectKey, provider)
		if len(excludedResourceIDs) > 0 {
			query = query.Where("id NOT IN ?", excludedResourceIDs)
		}
	}
	var count int64
	err := query.Count(&count).Error
	return count, err
}

func (r *Repository) ResourceReferenceSnapshot(userID string, excludingAssetID string, resourceIDs []string) (ResourceReferenceSnapshot, error) {
	return r.ResourceReferenceSnapshotExcludingAssets(userID, []string{excludingAssetID}, resourceIDs)
}

const (
	resourceReferenceTaskLogChunk = 100
	resourceReferenceResultChunk  = 50
)

type resourceReferenceTaskLog struct {
	model.TaskLog
	TaskStatus model.TaskStatus
}

type resourceReferenceResult struct {
	model.Result
	TaskStatus model.TaskStatus
}

type resourceReferenceJoinedDocument struct {
	ID            string
	Title         string
	PrimaryJSON   string
	SecondaryJSON string
}

type resourceReferenceJoinedRepresentation struct {
	ID           string
	Title        string
	ResourceID   string
	MetadataJSON string
}

type resourceReferenceJoinedShotArtifact struct {
	ID         string
	Title      string
	ResourceID string
}

type resourceReferenceCollector struct {
	repo              *Repository
	userID            string
	resourceIDs       []string
	resourceSet       map[string]struct{}
	excludingAssetIDs []string
	team              bool
	snapshot          ResourceReferenceSnapshot
}

func (r *Repository) ResourceReferenceSnapshotExcludingAssets(userID string, excludingAssetIDs []string, resourceIDs []string) (ResourceReferenceSnapshot, error) {
	snapshot := ResourceReferenceSnapshot{Documents: []ResourceReferenceDocument{}, Direct: []ResourceDirectReference{}}
	_, team := model.TeamIDFromContentKey(userID)
	if len(resourceIDs) == 0 && (!team || len(excludingAssetIDs) == 0) {
		return snapshot, nil
	}
	resourceSet := make(map[string]struct{}, len(resourceIDs))
	for _, id := range resourceIDs {
		resourceSet[id] = struct{}{}
	}
	collector := &resourceReferenceCollector{
		repo:              r,
		userID:            userID,
		resourceIDs:       resourceIDs,
		resourceSet:       resourceSet,
		excludingAssetIDs: excludingAssetIDs,
		team:              team,
		snapshot:          snapshot,
	}
	steps := []func() error{
		collector.collectCanvasHistory,
		collector.collectConversationLinks,
		collector.collectDramaLinks,
		collector.collectAPICallLogs,
		collector.collectAgentLeases,
		collector.collectTools,
		collector.collectWorkbenchTools,
		collector.collectAssets,
		collector.collectCanvases,
		collector.collectTeamCanvasHistory,
		collector.collectTeamConversationMessages,
		collector.collectTasks,
		collector.collectCreationRuns,
		collector.collectCreationSubmissions,
		collector.collectTaskLogs,
		collector.collectResults,
		collector.collectProjects,
		collector.collectEcommerceProjects,
		collector.collectStyles,
		collector.collectAssetVersions,
		collector.collectAssetCandidates,
		collector.collectWorkflowSteps,
		collector.collectShotArtifacts,
		collector.collectAssetRepresentations,
		collector.collectVoiceProfiles,
		collector.collectUserAppearance,
		collector.collectShotArtifactResources,
		collector.collectAnnouncements,
		collector.collectAnnouncementDrafts,
		collector.collectFeedbacks,
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return collector.snapshot, err
		}
	}
	return collector.snapshot, nil
}

func (c *resourceReferenceCollector) addDocument(documents ...ResourceReferenceDocument) {
	c.snapshot.Documents = append(c.snapshot.Documents, documents...)
}

func (c *resourceReferenceCollector) addDirect(references ...ResourceDirectReference) {
	c.snapshot.Direct = append(c.snapshot.Direct, references...)
}

func (c *resourceReferenceCollector) referencesResource(resourceID string) bool {
	_, ok := c.resourceSet[resourceID]
	return ok
}

func (c *resourceReferenceCollector) collectCanvasHistory() error {
	history, err := c.repo.CanvasHistoryResourceReferences(c.resourceIDs)
	if err != nil {
		return err
	}
	c.addDirect(history...)
	return nil
}

func (c *resourceReferenceCollector) collectConversationLinks() error {
	var links []model.CreationConversationResource
	if err := c.repo.db.Where("user_id = ? AND resource_id IN ?", c.userID, c.resourceIDs).Find(&links).Error; err != nil {
		return err
	}
	for _, link := range links {
		c.addDirect(ResourceDirectReference{Kind: "创作对话", ID: link.ConversationID, Title: "创作历史中的媒体", ResourceID: link.ResourceID})
	}
	return nil
}

func (c *resourceReferenceCollector) collectDramaLinks() error {
	references, err := c.repo.DramaResourceReferences(c.userID, c.resourceIDs)
	if err != nil {
		return err
	}
	c.addDirect(references...)
	return nil
}

func (c *resourceReferenceCollector) collectAPICallLogs() error {
	references, err := c.repo.APICallLogResourceReferences(c.userID, c.resourceIDs)
	if err != nil {
		return err
	}
	c.addDirect(references...)
	return nil
}

func (c *resourceReferenceCollector) collectAgentLeases() error {
	var leases []model.CloudAgentResourceLease
	if err := c.repo.db.Where("user_id = ? AND resource_id IN ? AND expires_at > ?", c.userID, c.resourceIDs, time.Now()).Find(&leases).Error; err != nil {
		return err
	}
	for _, lease := range leases {
		c.addDirect(ResourceDirectReference{Kind: "Agent 待执行引用", ID: lease.OwnerID, Title: "已准备的生成输入", ResourceID: lease.ResourceID})
	}
	return nil
}

func (c *resourceReferenceCollector) collectTools() error {
	var toolRecords []model.Tool
	if err := c.repo.db.Where("owner_id = ?", c.userID).Find(&toolRecords).Error; err != nil {
		return err
	}
	for _, tool := range toolRecords {
		var extra []string
		if tool.ExtraInfoJSON != "" {
			if err := json.Unmarshal([]byte(tool.ExtraInfoJSON), &extra); err != nil {
				return err
			}
		}
		payload, err := json.Marshal(map[string]any{"coverUrl": tool.Cover, "url": tool.MediaURL, "referenceUrls": extra})
		if err != nil {
			return err
		}
		c.addDocument(ResourceReferenceDocument{Kind: "工具", ID: strconv.FormatInt(tool.ID, 10), Title: tool.Label, PrimaryJSON: string(payload)})
	}
	return nil
}

func (c *resourceReferenceCollector) collectWorkbenchTools() error {
	var workbenchTools []model.WorkbenchTool
	if err := c.repo.db.Where("(icon_resource_id IN ? OR cover_resource_id IN ?) AND enabled = ?", c.resourceIDs, c.resourceIDs, true).Find(&workbenchTools).Error; err != nil {
		return err
	}
	for _, tool := range workbenchTools {
		if tool.IconResourceID != "" && c.referencesResource(tool.IconResourceID) {
			c.addDirect(ResourceDirectReference{Kind: "工作台工具图标", ID: tool.ID, Title: tool.Name, ResourceID: tool.IconResourceID})
		}
		if tool.CoverResourceID != "" && c.referencesResource(tool.CoverResourceID) {
			c.addDirect(ResourceDirectReference{Kind: "工作台工具封面", ID: tool.ID, Title: tool.Name, ResourceID: tool.CoverResourceID})
		}
	}
	return nil
}

func (c *resourceReferenceCollector) collectAssets() error {
	var assets []model.Asset
	query := c.repo.db.Where("user_id = ?", c.userID)
	if len(c.excludingAssetIDs) > 0 {
		query = query.Where("id NOT IN ?", c.excludingAssetIDs)
	}
	if err := query.Find(&assets).Error; err != nil {
		return err
	}
	for _, asset := range assets {
		c.addDocument(ResourceReferenceDocument{Kind: "素材", ID: asset.ID, Title: asset.Title, PrimaryJSON: asset.PayloadJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectCanvases() error {
	var canvases []model.CanvasProject
	if err := c.repo.db.Where("user_id = ?", c.userID).Find(&canvases).Error; err != nil {
		return err
	}
	for _, canvas := range canvases {
		c.addDocument(ResourceReferenceDocument{Kind: "画布", ID: canvas.ID, Title: canvas.Title, PrimaryJSON: canvas.PayloadJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectTeamCanvasHistory() error {
	if !c.team || len(c.excludingAssetIDs) == 0 {
		return nil
	}
	var snapshots []model.CanvasSnapshot
	if err := c.repo.db.Select("id, title, payload_json").Where("user_id = ? AND payload_json LIKE ?", c.userID, `%"assetId"%`).Find(&snapshots).Error; err != nil {
		return err
	}
	for _, row := range snapshots {
		c.addDocument(ResourceReferenceDocument{Kind: "画布历史", ID: row.ID, Title: row.Title, PrimaryJSON: row.PayloadJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectTeamConversationMessages() error {
	if !c.team || len(c.excludingAssetIDs) == 0 {
		return nil
	}
	var messages []ResourceReferenceDocument
	err := c.repo.db.Table("creation_conversation_messages AS m").Select("m.conversation_id AS id, c.title, m.payload_json AS primary_json").
		Joins("JOIN creation_conversations AS c ON c.user_id = m.user_id AND c.id = m.conversation_id").
		Where("m.user_id = ? AND c.deleted = ? AND m.deleted = ? AND m.payload_json LIKE ?", c.userID, false, false, `%"assetId"%`).Scan(&messages).Error
	if err != nil {
		return err
	}
	for _, message := range messages {
		message.Kind = "创作对话"
		c.addDocument(message)
	}
	return nil
}

func (c *resourceReferenceCollector) collectTasks() error {
	if c.team && len(c.excludingAssetIDs) > 0 && c.excludingAssetIDs[0] != "" {
		// Team asset deletion also needs assetId references in the task documents.
		var tasks []model.Task
		if err := c.repo.db.Select("id", "prompt", "status", "input_json", "result_json").Where("user_id = ?", c.userID).Find(&tasks).Error; err != nil {
			return err
		}
		for _, task := range tasks {
			c.addDocument(ResourceReferenceDocument{Kind: "任务", ID: task.ID, Title: task.Prompt, PrimaryJSON: task.InputJSON, SecondaryJSON: task.ResultJSON, TaskStatus: task.Status})
		}
		return nil
	}
	references, err := c.repo.taskResourceReferences(c.userID, c.resourceIDs)
	if err != nil {
		return err
	}
	c.addDirect(references...)
	return nil
}

func (c *resourceReferenceCollector) collectCreationRuns() error {
	var runs []model.CreationRun
	if err := c.repo.db.Where("user_id = ?", c.userID).Find(&runs).Error; err != nil {
		return err
	}
	for _, run := range runs {
		c.addDocument(ResourceReferenceDocument{Kind: "创作会话", ID: run.ID, Title: "智能创作", PrimaryJSON: run.StateJSON, SecondaryJSON: run.ApprovedOperationsJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectCreationSubmissions() error {
	var submissions []model.CreationSubmission
	if err := c.repo.db.Where("user_id = ? AND revoked_at IS NULL", c.userID).Find(&submissions).Error; err != nil {
		return err
	}
	for _, submission := range submissions {
		c.addDocument(ResourceReferenceDocument{Kind: "创作执行项", ID: submission.ID, Title: submission.ItemKey, PrimaryJSON: submission.RequestJSON})
	}
	return nil
}

func likeResourceCondition(columns []string, resourceIDs []string) (string, []interface{}) {
	var conditions []string
	args := make([]interface{}, 0, len(columns)*len(resourceIDs))
	for _, resourceID := range resourceIDs {
		pattern := "%" + resourceID + "%"
		for _, column := range columns {
			conditions = append(conditions, column+" LIKE ?")
			args = append(args, pattern)
		}
	}
	return strings.Join(conditions, " OR "), args
}

// collectTaskLogs 与 collectResults 在 SQL 中按资源 ID 分批过滤；resourceIDs 为空时直接跳过，
// 避免整表读取用户全部日志与结果。子串匹配是上层 JSON 引用的超集（resource:<id>、/api/resources/<id>/ 均含 id）。
func (c *resourceReferenceCollector) collectTaskLogs() error {
	for start := 0; start < len(c.resourceIDs); start += resourceReferenceTaskLogChunk {
		chunk := c.resourceIDs[start:min(start+resourceReferenceTaskLogChunk, len(c.resourceIDs))]
		condition, args := likeResourceCondition([]string{"task_logs.payload"}, chunk)
		var taskLogs []resourceReferenceTaskLog
		if err := c.repo.db.Table("task_logs").
			Select("task_logs.id, task_logs.message, task_logs.payload, COALESCE(tasks.status, '') AS task_status").
			Joins("LEFT JOIN tasks ON tasks.id = task_logs.task_id AND tasks.user_id = task_logs.user_id").
			Where("task_logs.user_id = ? AND ("+condition+")", append([]interface{}{c.userID}, args...)...).Scan(&taskLogs).Error; err != nil {
			return err
		}
		for _, taskLog := range taskLogs {
			c.addDocument(ResourceReferenceDocument{Kind: "任务日志", ID: taskLog.ID, Title: taskLog.Message, PrimaryJSON: taskLog.Payload, TaskStatus: taskLog.TaskStatus})
		}
	}
	return nil
}

func (c *resourceReferenceCollector) collectResults() error {
	for start := 0; start < len(c.resourceIDs); start += resourceReferenceResultChunk {
		chunk := c.resourceIDs[start:min(start+resourceReferenceResultChunk, len(c.resourceIDs))]
		condition, args := likeResourceCondition([]string{"results.url", "results.payload"}, chunk)
		var results []resourceReferenceResult
		if err := c.repo.db.Table("results").
			Select("results.id, results.kind, results.url, results.payload, COALESCE(tasks.status, '') AS task_status").
			Joins("LEFT JOIN tasks ON tasks.id = results.task_id AND tasks.user_id = results.user_id").
			Where("results.user_id = ? AND ("+condition+")", append([]interface{}{c.userID}, args...)...).Scan(&results).Error; err != nil {
			return err
		}
		for _, result := range results {
			c.addDocument(ResourceReferenceDocument{Kind: "任务结果", ID: result.ID, Title: result.Kind, PrimaryJSON: result.URL, SecondaryJSON: result.Payload, TaskStatus: result.TaskStatus})
		}
	}
	return nil
}

func (c *resourceReferenceCollector) collectProjects() error {
	var projects []model.Project
	if err := c.repo.db.Where("user_id = ?", c.userID).Find(&projects).Error; err != nil {
		return err
	}
	for _, project := range projects {
		c.addDocument(ResourceReferenceDocument{Kind: "项目", ID: project.ID, Title: project.Name, PrimaryJSON: project.StyleProfileJSON})
		if project.CoverResourceID != "" && c.referencesResource(project.CoverResourceID) {
			c.addDirect(ResourceDirectReference{Kind: "项目主图", ID: project.ID, Title: project.Name, ResourceID: project.CoverResourceID})
		}
	}
	return nil
}

func (c *resourceReferenceCollector) collectEcommerceProjects() error {
	var projects []model.EcommerceProject
	if err := c.repo.db.Where("user_id = ?", c.userID).Find(&projects).Error; err != nil {
		return err
	}
	for _, project := range projects {
		c.addDocument(ResourceReferenceDocument{Kind: "电商项目", ID: project.ID, Title: project.Name, PrimaryJSON: project.DraftJSON, SecondaryJSON: project.PlanJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectStyles() error {
	var styles []model.StyleProfile
	if err := c.repo.db.Where("user_id = ?", c.userID).Find(&styles).Error; err != nil {
		return err
	}
	for _, style := range styles {
		c.addDocument(ResourceReferenceDocument{Kind: "风格", ID: style.ID, Title: style.Name, PrimaryJSON: style.CoverURL, SecondaryJSON: style.ProfileJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectAssetVersions() error {
	var versions []resourceReferenceJoinedDocument
	query := c.repo.db.Table("asset_versions").
		Select("asset_versions.id, assets.title, asset_versions.definition_json AS primary_json").
		Joins("JOIN assets ON assets.id = asset_versions.asset_id").
		Where("assets.user_id = ?", c.userID)
	if len(c.excludingAssetIDs) > 0 {
		query = query.Where("assets.id NOT IN ?", c.excludingAssetIDs)
	}
	if err := query.Scan(&versions).Error; err != nil {
		return err
	}
	for _, version := range versions {
		c.addDocument(ResourceReferenceDocument{Kind: "素材", ID: version.ID, Title: version.Title, PrimaryJSON: version.PrimaryJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectAssetCandidates() error {
	var candidates []resourceReferenceJoinedDocument
	if err := c.repo.db.Table("project_asset_candidates").
		Select("project_asset_candidates.id, projects.name AS title, project_asset_candidates.details_json AS primary_json").
		Joins("JOIN projects ON projects.id = project_asset_candidates.project_id").
		Where("projects.user_id = ?", c.userID).
		Scan(&candidates).Error; err != nil {
		return err
	}
	for _, candidate := range candidates {
		c.addDocument(ResourceReferenceDocument{Kind: "项目", ID: candidate.ID, Title: candidate.Title, PrimaryJSON: candidate.PrimaryJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectWorkflowSteps() error {
	var steps []resourceReferenceJoinedDocument
	if err := c.repo.db.Table("workflow_step_instances").
		Select("workflow_step_instances.id, workflow_step_instances.name AS title, workflow_step_instances.input_json AS primary_json, workflow_step_instances.output_json AS secondary_json").
		Joins("JOIN workflow_instances ON workflow_instances.id = workflow_step_instances.workflow_instance_id").
		Joins("JOIN projects ON projects.id = workflow_instances.project_id").
		Where("projects.user_id = ?", c.userID).
		Scan(&steps).Error; err != nil {
		return err
	}
	for _, step := range steps {
		c.addDocument(ResourceReferenceDocument{Kind: "工作流", ID: step.ID, Title: step.Title, PrimaryJSON: step.PrimaryJSON, SecondaryJSON: step.SecondaryJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectShotArtifacts() error {
	var artifacts []resourceReferenceJoinedDocument
	if err := c.repo.db.Table("shot_artifacts").
		Select("shot_artifacts.id, shots.title, shot_artifacts.metadata_json AS primary_json").
		Joins("JOIN shots ON shots.id = shot_artifacts.shot_id").
		Joins("JOIN projects ON projects.id = shots.project_id").
		Where("projects.user_id = ?", c.userID).
		Scan(&artifacts).Error; err != nil {
		return err
	}
	for _, artifact := range artifacts {
		c.addDocument(ResourceReferenceDocument{Kind: "镜头产物", ID: artifact.ID, Title: artifact.Title, PrimaryJSON: artifact.PrimaryJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectAssetRepresentations() error {
	var representations []resourceReferenceJoinedRepresentation
	query := c.repo.db.Table("asset_representations").
		Select("asset_representations.id, assets.title, asset_representations.resource_id, asset_representations.metadata_json").
		Joins("JOIN asset_versions ON asset_versions.id = asset_representations.asset_version_id").
		Joins("JOIN assets ON assets.id = asset_versions.asset_id").
		Where("assets.user_id = ?", c.userID)
	if len(c.excludingAssetIDs) > 0 {
		query = query.Where("assets.id NOT IN ?", c.excludingAssetIDs)
	}
	if err := query.Scan(&representations).Error; err != nil {
		return err
	}
	for _, representation := range representations {
		c.addDirect(ResourceDirectReference{Kind: "素材", ID: representation.ID, Title: representation.Title, ResourceID: representation.ResourceID})
		c.addDocument(ResourceReferenceDocument{Kind: "素材", ID: representation.ID, Title: representation.Title, PrimaryJSON: representation.MetadataJSON})
	}
	return nil
}

func (c *resourceReferenceCollector) collectUserAppearance() error {
	preference, err := c.repo.UserAppearance(c.userID)
	if err != nil {
		return err
	}
	for _, field := range []struct{ id, title string }{
		{preference.BackgroundResourceID, "日间背景"},
		{preference.DarkBackgroundResourceID, "夜间背景"},
		{preference.AssistantResourceID, "助手形象"},
	} {
		if c.referencesResource(field.id) {
			c.addDirect(ResourceDirectReference{Kind: "个人外观", ID: c.userID, Title: field.title, ResourceID: field.id})
		}
	}
	return nil
}

func (c *resourceReferenceCollector) collectVoiceProfiles() error {
	var voices []model.VoiceProfile
	if err := c.repo.db.Where("user_id = ? AND sample_resource_id IN ?", c.userID, c.resourceIDs).Find(&voices).Error; err != nil {
		return err
	}
	for _, voice := range voices {
		c.addDirect(ResourceDirectReference{Kind: "声音", ID: voice.ID, Title: voice.Name, ResourceID: voice.SampleResourceID})
	}
	return nil
}

func (c *resourceReferenceCollector) collectShotArtifactResources() error {
	var artifacts []resourceReferenceJoinedShotArtifact
	if err := c.repo.db.Table("shot_artifacts").
		Select("shot_artifacts.id, shots.title, shot_artifacts.resource_id").
		Joins("JOIN shots ON shots.id = shot_artifacts.shot_id").
		Joins("JOIN projects ON projects.id = shots.project_id").
		Where("projects.user_id = ? AND shot_artifacts.resource_id IN ?", c.userID, c.resourceIDs).
		Scan(&artifacts).Error; err != nil {
		return err
	}
	for _, artifact := range artifacts {
		c.addDirect(ResourceDirectReference{Kind: "镜头产物", ID: artifact.ID, Title: artifact.Title, ResourceID: artifact.ResourceID})
	}
	return nil
}

func (c *resourceReferenceCollector) collectAnnouncements() error {
	var announcements []model.Announcement
	if err := c.repo.db.Where("created_by = ? AND image_resource_id IN ?", c.userID, c.resourceIDs).Find(&announcements).Error; err != nil {
		return err
	}
	for _, announcement := range announcements {
		c.addDirect(ResourceDirectReference{Kind: "公告", ID: announcement.ID, Title: announcement.Title, ResourceID: announcement.ImageResourceID})
	}
	return nil
}

func (c *resourceReferenceCollector) collectAnnouncementDrafts() error {
	var drafts []model.AnnouncementImageDraft
	if err := c.repo.db.Where("user_id = ? AND resource_id IN ?", c.userID, c.resourceIDs).Find(&drafts).Error; err != nil {
		return err
	}
	for _, draft := range drafts {
		c.addDirect(ResourceDirectReference{Kind: "公告草稿", ID: draft.ResourceID, ResourceID: draft.ResourceID})
	}
	return nil
}

func (c *resourceReferenceCollector) collectFeedbacks() error {
	// 反馈附件只记录在 user_feedbacks.attachments 中，不进入素材或画布；漏掉会被孤儿清理删除，后台收件箱无法查看。
	var feedbacks []model.UserFeedback
	if err := c.repo.db.Select("id", "title", "attachments").Where("user_id = ? AND attachments <> ? AND attachments <> ?", c.userID, "", "[]").Find(&feedbacks).Error; err != nil {
		return err
	}
	for _, feedback := range feedbacks {
		c.addDocument(ResourceReferenceDocument{Kind: FeedbackResourceReferenceKind, ID: feedback.ID, Title: feedback.Title, PrimaryJSON: feedback.Attachments})
	}
	return nil
}

func (r *Repository) AssetBusinessReferences(userID string, assetID string) ([]ResourceDirectReference, error) {
	type projectReference struct {
		ID    string
		Title string
	}
	var projects []projectReference
	if err := r.db.Table("project_asset_links").
		Distinct("projects.id, projects.name AS title").
		Joins("JOIN projects ON projects.id = project_asset_links.project_id").
		Where("projects.user_id = ? AND project_asset_links.asset_id = ?", userID, assetID).
		Scan(&projects).Error; err != nil {
		return nil, err
	}
	var shotProjects []projectReference
	if err := r.db.Table("shot_asset_references").
		Distinct("projects.id, projects.name AS title").
		Joins("JOIN asset_versions ON asset_versions.id = shot_asset_references.asset_version_id").
		Joins("JOIN shots ON shots.id = shot_asset_references.shot_id").
		Joins("JOIN projects ON projects.id = shots.project_id").
		Where("projects.user_id = ? AND asset_versions.asset_id = ?", userID, assetID).
		Scan(&shotProjects).Error; err != nil {
		return nil, err
	}
	var candidateProjects []projectReference
	if err := r.db.Table("project_asset_candidates").
		Distinct("projects.id, projects.name AS title").
		Joins("JOIN projects ON projects.id = project_asset_candidates.project_id").
		Where("projects.user_id = ? AND project_asset_candidates.resolved_asset_id = ?", userID, assetID).
		Scan(&candidateProjects).Error; err != nil {
		return nil, err
	}
	result := make([]ResourceDirectReference, 0, len(projects)+len(shotProjects)+len(candidateProjects))
	for _, project := range append(append(projects, shotProjects...), candidateProjects...) {
		result = append(result, ResourceDirectReference{Kind: "项目", ID: project.ID, Title: project.Title})
	}
	return result, nil
}

func (r *Repository) DeleteAssetAndResources(userID string, assetID string, resourceIDs []string, deletionJobs []model.ResourceDeletionJob, deleteReferencedResources bool) error {
	return r.DeleteAssetsAndResources(userID, []string{assetID}, resourceIDs, deletionJobs, deleteReferencedResources)
}

func (r *Repository) DeleteAssetsAndResources(userID string, assetIDs []string, resourceIDs []string, deletionJobs []model.ResourceDeletionJob, deleteReferencedResources bool) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		logReferences, err := New(tx).APICallLogResourceReferences(userID, resourceIDs)
		if err != nil {
			return err
		}
		if len(logReferences) > 0 {
			return ErrAdminResourceStillReferenced
		}
		var ownedAssets []model.Asset
		query := tx.Where("user_id = ? AND id IN ?", userID, assetIDs).Order("id")
		if r.Dialect() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := query.Find(&ownedAssets).Error; err != nil {
			return err
		}
		if len(assetIDs) == 0 || len(ownedAssets) != len(assetIDs) {
			return gorm.ErrRecordNotFound
		}
		// 在持有 assets 行锁的同一事务内复查项目、镜头与候选引用，关闭事务外检查的并发窗口。
		var businessRefs []ResourceDirectReference
		for _, assetID := range assetIDs {
			refs, refErr := New(tx).AssetBusinessReferences(userID, assetID)
			if refErr != nil {
				return refErr
			}
			businessRefs = append(businessRefs, refs...)
		}
		if len(businessRefs) > 0 {
			return &AssetBusinessReferenceError{References: businessRefs}
		}
		retained, err := New(tx).OfficialRecommendationResourceIDs()
		if err != nil {
			return err
		}
		for _, resourceID := range resourceIDs {
			if _, exists := retained[resourceID]; exists {
				return ErrOfficialResourceReferenced
			}
		}
		if deleteReferencedResources {
			// 彻底删除：移除被删资源的画布历史索引，让删除 worker 可以释放物理对象；
			// 历史快照正文保留，恢复该版本时由画布断链修复处理失效媒体。
			if len(resourceIDs) > 0 {
				// 与历史快照写入串行化，避免清除索引后又插入外键引用。
				if r.Dialect() == "postgres" {
					var resources []model.Resource
					if err := tx.Select("id").Where("id IN ?", resourceIDs).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&resources).Error; err != nil {
						return err
					}
				}
				if err := tx.Where("resource_id IN ?", resourceIDs).Delete(&model.CanvasSnapshotResource{}).Error; err != nil {
					return err
				}
			}
		} else {
			if r.Dialect() == "postgres" && len(resourceIDs) > 0 {
				var lockedResources []model.Resource
				if err := tx.Select("id").Where("id IN ?", resourceIDs).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&lockedResources).Error; err != nil {
					return err
				}
			}
			if err := New(tx).RequireNoCanvasHistoryReferences(resourceIDs); err != nil {
				return err
			}
			references, err := New(tx).taskResourceReferences(userID, resourceIDs)
			if err != nil {
				return err
			}
			for _, reference := range references {
				if reference.BlocksAssetDelete() {
					return ErrResourceCleanupStillReferenced
				}
			}
		}
		versionIDs := tx.Model(&model.AssetVersion{}).Select("id").Where("asset_id IN ?", assetIDs)
		if err := tx.Where("asset_version_id IN (?)", versionIDs).Delete(&model.ShotAssetReference{}).Error; err != nil {
			return err
		}
		if err := tx.Where("asset_version_id IN (?)", versionIDs).Delete(&model.CharacterVoiceBinding{}).Error; err != nil {
			return err
		}
		if err := tx.Where("asset_version_id IN (?)", versionIDs).Delete(&model.AssetRepresentation{}).Error; err != nil {
			return err
		}
		if err := tx.Where("asset_id IN ?", assetIDs).Delete(&model.ProjectAssetLink{}).Error; err != nil {
			return err
		}
		if err := tx.Where("resolved_asset_id IN ?", assetIDs).Delete(&model.ProjectAssetCandidate{}).Error; err != nil {
			return err
		}
		if err := tx.Where("asset_id IN ?", assetIDs).Delete(&model.AssetVersion{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&model.Asset{}, "id IN ? AND user_id = ?", assetIDs, userID).Error; err != nil {
			return err
		}
		if len(deletionJobs) > 0 {
			if err := tx.Create(&deletionJobs).Error; err != nil {
				return err
			}
		}
		if len(resourceIDs) == 0 {
			return nil
		}
		if err := tx.Where("resource_id IN ?", resourceIDs).Delete(&model.ArkPrivateAssetBinding{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ? AND id IN ?", userID, resourceIDs).Delete(&model.Resource{}).Error
	})
}
