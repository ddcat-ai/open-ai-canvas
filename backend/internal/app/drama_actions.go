package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

// 用户操作只写自己负责的列：业务意图（文本、锁定、审阅）和把槽位重置为待生成。
// 调度循环的结果写入带状态条件，因此两边并发时以用户最新意图为准。

func (s *Service) UpdateDramaSettings(userID string, projectID string, req UpdateDramaSettingsRequest) (DramaSummary, error) {
	_, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaSummary{}, err
	}
	fields := map[string]any{}
	if req.ExpectedRevision != nil && productionRow.Revision != *req.ExpectedRevision {
		return DramaSummary{}, dramaSettingsConflict()
	}
	if req.Settings != nil {
		next, err := s.prepareDramaSettings(userID, productionRow, *req.Settings)
		if err != nil {
			return DramaSummary{}, err
		}
		fields["settings_json"] = encodeDramaSettings(next)
	}
	if req.BudgetMicrocredits != nil {
		budget := *req.BudgetMicrocredits
		if budget < 0 {
			return DramaSummary{}, BadAuthRequest("预算不能为负数")
		}
		fields["budget_microcredits"] = budget
		if productionRow.PauseReason == dramaBudgetPauseReason {
			spent, err := s.dramaTotalSpent(productionRow)
			if err != nil {
				return DramaSummary{}, err
			}
			if budget == 0 || spent < budget {
				fields["pause_reason"] = ""
			}
		}
	}
	if len(fields) > 0 {
		if req.ExpectedRevision != nil {
			applied, err := s.repo.UpdateDramaSettingsIfRevision(userID, projectID, *req.ExpectedRevision, fields)
			if err != nil {
				return DramaSummary{}, err
			}
			if !applied {
				return DramaSummary{}, dramaSettingsConflict()
			}
		} else if err := s.repo.UpdateDramaProduction(productionRow.ProjectID, fields); err != nil {
			return DramaSummary{}, err
		}
	}
	return s.DramaSummary(userID, projectID)
}

func dramaSettingsConflict() error {
	return &AppError{Status: 409, Code: 409, Reason: "drama_settings_revision_conflict", Message: "作品设置已变化，请重新读取后再保存"}
}

func (s *Service) prepareDramaSettings(userID string, row *model.DramaProduction, settings DramaSettings) (DramaSettings, error) {
	if err := settings.validateBatchOptions(); err != nil {
		return DramaSettings{}, err
	}
	current, next := parseDramaSettings(row.SettingsJSON), settings.normalized()
	if next.SoundMode == "" {
		next.SoundMode = current.SoundMode
	}
	if next.NovelDialogueMode != production.NovelDialogueVerbatim && next.NovelDialogueMode != production.NovelDialogueAdapted {
		return next, BadAuthRequest("小说对白模式仅支持原文摘句或有出处的口语化改编")
	}
	if err := next.TextThinking.validate(); err != nil {
		return next, err
	}
	if !production.ValidAspectRatio(next.AspectRatio) {
		return next, BadAuthRequest("不支持的画幅：" + next.AspectRatio)
	}
	if problem := production.ValidateAssetPrompts(next.Assets); problem != "" {
		return next, BadAuthRequest(problem)
	}
	if err := s.validateDramaSkills(userID, next); err != nil {
		return next, err
	}
	if err := s.validateDramaModelOverrides(userID, next.Models); err != nil {
		return next, err
	}
	if row.Stage != model.DramaStageBible && next.AspectRatio != current.AspectRatio {
		return next, BadAuthRequest("制作开始后不能修改画幅")
	}
	if next.EpisodeMode != current.EpisodeMode || next.ChaptersPerEpisode != current.ChaptersPerEpisode {
		if row.PlanDone {
			return next, BadAuthRequest("已完成分集，不能再修改分集方式；之后可在制作台逐集追加新的一集")
		}
		if next.EpisodeMode == "" {
			next.EpisodeMode, next.ChaptersPerEpisode = current.EpisodeMode, current.ChaptersPerEpisode
		}
	}
	models, err := s.resolveDramaModels(userID, next)
	if err != nil {
		return next, err
	}
	if err := s.validateDramaImageSettings(models, next.Assets); err != nil {
		return next, err
	}
	next.Models = models
	return next, s.validateDramaVideoSettings(next)
}

func (s *Service) SetDramaRunning(userID string, projectID string, running bool) (DramaSummary, error) {
	_, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaSummary{}, err
	}
	if running {
		if err := s.resumeDrama(productionRow); err != nil {
			return DramaSummary{}, err
		}
	} else if productionRow.Status == model.DramaStatusRunning {
		if err := s.repo.UpdateDramaProduction(productionRow.ProjectID, map[string]any{"status": model.DramaStatusPaused}); err != nil {
			return DramaSummary{}, err
		}
	}
	s.wakeDramaScheduler()
	return s.DramaSummary(userID, projectID)
}

// resumeDrama 校验模型与预算后恢复作品的自动调度。
func (s *Service) resumeDrama(productionRow *model.DramaProduction) error {
	settings := parseDramaSettings(productionRow.SettingsJSON)
	models, err := s.resolveDramaModels(productionRow.UserID, settings)
	if err != nil {
		return err
	}
	if missing := missingDramaCapabilities(models); len(missing) > 0 {
		return BadAuthRequest("还没有可用的" + strings.Join(missing, "、") + "模型")
	}
	if exhausted, err := s.dramaBudgetExhausted(productionRow); err != nil {
		return err
	} else if exhausted {
		return BadAuthRequest("已达到预算上限（含画布精修花费），请先提高预算")
	}
	settings.Models = models
	// 开工后草稿表单不再使用，清掉避免长期保存第二份原文。
	fields := map[string]any{"status": model.DramaStatusRunning, "pause_reason": "", "settings_json": encodeDramaSettings(settings), "draft_json": ""}
	if productionRow.Status == model.DramaStatusCompleted {
		fields["stage"] = model.DramaStageProduce
	}
	if err := s.repo.UpdateDramaProduction(productionRow.ProjectID, fields); err != nil {
		return err
	}
	productionRow.Status, productionRow.PauseReason = model.DramaStatusRunning, ""
	return nil
}

// reopenDrama 在用户修改已完成内容后让调度循环重新接手；只改内容不代表要开始花钱，暂停中的制作保持暂停。
func (s *Service) reopenDrama(productionRow *model.DramaProduction) error {
	if productionRow.Status == model.DramaStatusCompleted {
		if err := s.repo.UpdateDramaProduction(productionRow.ProjectID, map[string]any{"status": model.DramaStatusRunning, "stage": model.DramaStageProduce}); err != nil {
			return err
		}
	}
	s.wakeDramaScheduler()
	return nil
}

// requestDramaWork 用于用户显式要求产出的操作（重新改编、生成、重试、放行、确认）：
// 暂停或已完成的制作直接恢复运行，否则请求只会写进状态而没有调度循环接手。
func (s *Service) requestDramaWork(productionRow *model.DramaProduction) error {
	if productionRow.Status == model.DramaStatusPaused || productionRow.Status == model.DramaStatusCompleted {
		if err := s.resumeDrama(productionRow); err != nil {
			return err
		}
	}
	s.wakeDramaScheduler()
	return nil
}

var dramaStageOrder = map[string]int{model.DramaEpisodeQueued: 0, model.DramaEpisodeScript: 1, model.DramaEpisodePrompts: 2, model.DramaEpisodeReview: 3, model.DramaEpisodeVideo: 4, model.DramaEpisodeRender: 5, model.DramaEpisodeDone: 6}

// episodeRewind 累积一次用户操作对多集的影响，最后统一写回并递增各集版本。
type episodeRewind struct {
	s        *Service
	project  string
	episodes map[string]*model.DramaEpisode
	targets  map[string]string
}

func (s *Service) newEpisodeRewind(projectID string) *episodeRewind {
	return &episodeRewind{s: s, project: projectID, episodes: map[string]*model.DramaEpisode{}, targets: map[string]string{}}
}

func (e *episodeRewind) to(episodeID string, stage string) error {
	if _, ok := e.episodes[episodeID]; !ok {
		episode, err := e.s.repo.DramaEpisode(e.project, episodeID)
		if err != nil {
			return err
		}
		e.episodes[episodeID] = episode
	}
	if current, ok := e.targets[episodeID]; !ok || dramaStageOrder[stage] < dramaStageOrder[current] {
		e.targets[episodeID] = stage
	}
	return nil
}

// commit 把集阶段回退到受影响的最早阶段；已有成片保留但标记过期。
func (e *episodeRewind) commit() error {
	for id, episode := range e.episodes {
		target := e.targets[id]
		fields := map[string]any{"error": ""}
		if dramaStageOrder[episode.Stage] > dramaStageOrder[target] {
			fields["stage"] = target
		}
		if episode.FinalResourceID != "" {
			fields["final_stale"] = true
		}
		if err := e.s.repo.UpdateDramaEpisodeUser(id, fields); err != nil {
			return err
		}
	}
	return nil
}

type ApproveDramaEpisodeRequest struct {
	UseExistingPrompts bool   `json:"useExistingPrompts"`
	Revision           *int64 `json:"revision"`
}

func (s *Service) ApproveDramaEpisode(userID, projectID, episodeID string, req ApproveDramaEpisodeRequest) (DramaEpisodeDetail, error) {
	project, p, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	if req.UseExistingPrompts {
		if req.Revision == nil || *req.Revision < 0 {
			return DramaEpisodeDetail{}, BadAuthRequest("需要本集当前版本")
		}
		if !episode.RewriteReviewRequired {
			return DramaEpisodeDetail{}, BadAuthRequest("本集当前无需处理重写失败")
		}
	}
	settings := parseDramaSettings(p.SettingsJSON)
	if episode.RewriteReviewRequired {
		if err := s.approveEpisodeRewrite(episode, req); err != nil {
			return DramaEpisodeDetail{}, err
		}
		s.wakeDramaScheduler()
		return s.DramaEpisodeDetail(userID, projectID, episodeID)
	} else if settings.ReviewMode == DramaReviewSample {
		if episode.Number != 1 || episode.Stage != model.DramaEpisodeDone || episode.FinalResourceID == "" || episode.FinalStale {
			return DramaEpisodeDetail{}, BadAuthRequest("样片完成后才能确认样片")
		}
		if err := s.repo.UpdateDramaProduction(project.ID, map[string]any{"sample_approved": true}); err != nil {
			return DramaEpisodeDetail{}, err
		}
	} else {
		if settings.ReviewMode != DramaReviewEvery || episode.Stage != model.DramaEpisodeReview || episode.Approved {
			return DramaEpisodeDetail{}, BadAuthRequest("本集当前不在等待审阅")
		}
		segments, err := s.repo.DramaSegments(episode.ID)
		if err != nil {
			return DramaEpisodeDetail{}, err
		}
		if len(segments) == 0 {
			return DramaEpisodeDetail{}, BadAuthRequest("尚无视频提示词")
		}
		for _, seg := range segments {
			if !dramaPromptReady(seg) {
				return DramaEpisodeDetail{}, BadAuthRequest("所有剧情段视频提示词就绪后才能确认")
			}
		}
		if err := s.repo.UpdateDramaEpisodeUser(episode.ID, map[string]any{"approved": true, "stage": model.DramaEpisodeVideo}); err != nil {
			return DramaEpisodeDetail{}, err
		}
	}
	if err := s.requestDramaWork(p); err != nil {
		return DramaEpisodeDetail{}, err
	}
	return s.DramaEpisodeDetail(userID, projectID, episodeID)
}

// RescriptDramaEpisode 重新改编一集；旧镜头的产物版本保留在版本库中。
func (s *Service) RescriptDramaEpisode(userID string, projectID string, episodeID string) (DramaEpisodeDetail, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	if episode.RewriteReviewRequired {
		return DramaEpisodeDetail{}, BadAuthRequest("请在本集重写面板重新选择分镜与提示词步骤")
	}
	if err := s.repo.CancelQueuedDramaJobs(project.ID, func(db *gorm.DB) *gorm.DB { return db.Where("episode_id = ?", episode.ID) }); err != nil {
		return DramaEpisodeDetail{}, err
	}
	fields := map[string]any{"stage": model.DramaEpisodeScript, "shot_count": 0, "duration_ms": 0, "approved": false, "error": "", "warning": ""}
	if episode.FinalResourceID != "" {
		fields["final_stale"] = true
	}
	if _, err := s.repo.ApplyDramaScript(episode.ID, nil, fields, nil); err != nil {
		return DramaEpisodeDetail{}, err
	}
	if err := s.requestDramaWork(productionRow); err != nil {
		return DramaEpisodeDetail{}, err
	}
	return s.DramaEpisodeDetail(userID, projectID, episodeID)
}

type dramaRenderRevision struct {
	Revision   int64 `json:"revision"`
	Incomplete bool  `json:"incomplete,omitempty"`
}

type SaveDramaFinalRequest struct {
	ResourceID string `json:"resourceId"`
	Revision   *int64 `json:"revision"`
}

func (s *Service) SaveDramaFinal(userID, projectID, episodeID string, req SaveDramaFinalRequest) (model.DramaEpisode, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return model.DramaEpisode{}, err
	}
	if req.Revision == nil || *req.Revision < 0 || strings.TrimSpace(req.ResourceID) == "" {
		return model.DramaEpisode{}, BadAuthRequest("需要本集版本与已上传的成片资源")
	}
	var saved model.DramaEpisode
	err = s.repo.Transaction(func(repo *repository.Repository) error {
		episode, err := repo.DramaEpisode(project.ID, episodeID)
		if err != nil {
			return err
		}
		if episode.Stage == model.DramaEpisodeDone && !episode.FinalStale && episode.Revision-1 == *req.Revision && episode.FinalResourceID == req.ResourceID {
			saved = *episode
			return nil
		}
		if episode.Revision != *req.Revision {
			return NewAppError(409, "本集已修改，请刷新后重新导出")
		}
		if episode.Stage != model.DramaEpisodeRender && episode.Stage != model.DramaEpisodeDone {
			return BadAuthRequest("本集视频就绪后可保存成片，当前剪辑可下载到本机")
		}
		resource, err := repo.ResourceForUser(userID, req.ResourceID)
		if err != nil {
			return err
		}
		if resource.Kind != "video" || resource.Status != model.ResourceStatusReady || resource.MimeType != "video/mp4" || resource.DurationMs <= 0 {
			return BadAuthRequest("成片必须是已就绪且带时长的 MP4 视频")
		}
		applied, err := repo.UpdateDramaEpisodeIfRevision(episode.ID, episode.Revision, map[string]any{
			"stage": model.DramaEpisodeDone, "final_resource_id": resource.ID, "duration_ms": resource.DurationMs,
			"subtitle_srt": "", "final_stale": false, "error": "", "revision": episode.Revision + 1,
		})
		if err != nil {
			return err
		}
		if !applied {
			return NewAppError(409, "本集已修改，请刷新后重新导出")
		}
		if err := repo.CreateDramaTake(&model.DramaTake{ID: newID(), ProjectID: project.ID, OwnerID: episode.ID, Kind: "final", ResourceID: resource.ID, DurationMs: resource.DurationMs, CreatedAt: time.Now()}); err != nil {
			return err
		}
		updated, err := repo.DramaEpisode(project.ID, episode.ID)
		if err == nil {
			saved = *updated
		}
		return err
	})
	if err == nil {
		s.wakeDramaScheduler()
	}
	return saved, err
}

// UpdateDramaShot 修改镜头内容，并只把受影响的下游槽位标为过期。
func (s *Service) UpdateDramaShot(userID, projectID, shotID string, req UpdateDramaShotRequest) (model.DramaShot, error) {
	plan, err := s.prepareDramaShotUpdate(userID, projectID, shotID, req)
	if err != nil {
		return model.DramaShot{}, err
	}
	if len(plan.Fields) == 0 {
		return plan.Shot, nil
	}
	rows, err := s.repo.DramaSegments(plan.Shot.EpisodeID)
	if err != nil {
		return model.DramaShot{}, err
	}
	var segment *model.DramaSegment
	for i := range rows {
		if rows[i].SegmentIndex == plan.Shot.SegmentIndex {
			segment = &rows[i]
			break
		}
	}
	if segment == nil {
		return model.DramaShot{}, dramaSegmentChangedError()
	}
	detail, err := s.DramaEpisodeDetail(userID, projectID, plan.Shot.EpisodeID)
	if err != nil {
		return model.DramaShot{}, err
	}
	duplicates, maxChars, headerChars := 0, 0, 0
	for _, row := range detail.Shots {
		if row.SegmentIndex == plan.Shot.SegmentIndex && row.Dialogue == plan.Before.Dialogue {
			duplicates++
		}
	}
	for _, row := range detail.Segments {
		if row.ID == segment.ID {
			maxChars, headerChars = row.Request.PromptMaxChars, utf8.RuneCountInString(row.Request.Header)+2
		}
	}
	promptFields := dramaShotPromptEdit(*segment, plan.Before, plan.Fields, duplicates, maxChars, headerChars)
	if err := s.repo.UpdateDramaShotScript(plan.Before, plan.Fields, *segment, promptFields); err != nil {
		if errors.Is(err, repository.ErrDramaSegmentChanged) {
			return model.DramaShot{}, dramaSegmentChangedError()
		}
		return model.DramaShot{}, err
	}
	return plan.Shot, s.reopenDrama(plan.Production)
}

type dramaShotUpdatePlan struct {
	Before     model.DramaShot
	Shot       model.DramaShot
	Production *model.DramaProduction
	Fields     map[string]any
}

// 人工保存和助手审批预览共用业务校验；此阶段不写库，也不唤醒制作调度。
func (s *Service) prepareDramaShotUpdate(userID, projectID, shotID string, req UpdateDramaShotRequest) (*dramaShotUpdatePlan, error) {
	project, p, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	shot, err := s.repo.DramaShot(project.ID, shotID)
	if err != nil {
		return nil, err
	}
	before := *shot
	fields := map[string]any{}
	for _, f := range []struct {
		column string
		target *string
		value  *string
		limit  int
	}{
		{"speaker", &shot.Speaker, req.Speaker, 60}, {"dialogue", &shot.Dialogue, req.Dialogue, dramaMaxDialogueRunes}, {"action", &shot.Action, req.Action, 1000},
		{"shot_size", &shot.ShotSize, req.ShotSize, 30}, {"image_prompt", &shot.ImagePrompt, req.ImagePrompt, 2000}, {"camera", &shot.Camera, req.Camera, 60}, {"video_prompt", &shot.VideoPrompt, req.VideoPrompt, 2000},
	} {
		if f.value == nil {
			continue
		}
		value := strings.TrimSpace(*f.value)
		if utf8.RuneCountInString(value) > f.limit {
			return nil, BadAuthRequest("镜头内容过长")
		}
		if value != *f.target {
			*f.target = value
			fields[f.column] = value
		}
	}
	if req.Transition != nil {
		value := production.NormalizeTransition(*req.Transition)
		if value != shot.Transition {
			shot.Transition = value
			fields["transition"] = value
		}
	}
	if req.DurationSeconds != nil {
		value := *req.DurationSeconds
		if value < 1 || value > production.MaxStoryboardShotSeconds {
			return nil, BadAuthRequest("镜头时长超出范围")
		}
		duration := int64(value * 1000)
		if duration != shot.DurationMs {
			// 一个剧情段一次生成，段总时长不能超过该段视频模型的单次上限。
			if err := s.checkDramaSegmentDuration(project.ID, p, *shot, duration); err != nil {
				return nil, err
			}
			shot.DurationMs = duration
			fields["duration_ms"] = duration
		}
	}
	return &dramaShotUpdatePlan{Shot: *shot, Before: before, Production: p, Fields: fields}, nil
}

func (s *Service) UpdateDramaCast(userID string, projectID string, castID string, req UpdateDramaCastRequest) (model.DramaCast, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return model.DramaCast{}, err
	}
	cast, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return model.DramaCast{}, dramaLookupError(err)
	}
	fields, err := applyDramaCastImageFields(cast, req.ImagePrompt, req.ImageStyleID, req.ImageStyleName, req.ImageStylePrompt)
	if err != nil {
		return model.DramaCast{}, err
	}
	if req.Category != nil {
		if cast.ParentID != "" {
			return model.DramaCast{}, BadAuthRequest("造型的创作分类由所属角色决定")
		}
		category := strings.TrimSpace(*req.Category)
		if err := validateDramaCastText(category, "创作分类", 32, false); err != nil {
			return model.DramaCast{}, err
		}
		if category != cast.Category {
			fields["category"] = category
		}
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 60 {
			return model.DramaCast{}, BadAuthRequest("名称需为 1 到 60 字")
		}
		fields["name"] = name
	}
	if req.Aliases != nil {
		aliases := []string{}
		for _, alias := range *req.Aliases {
			if alias = strings.TrimSpace(alias); alias != "" && len(aliases) < 20 {
				aliases = append(aliases, truncateRunes(alias, 40))
			}
		}
		encoded, _ := json.Marshal(aliases)
		fields["aliases_json"] = string(encoded)
	}
	for _, field := range []struct {
		column string
		value  *string
		limit  int
	}{{"appearance", req.Appearance, 1000}, {"description", req.Description, 1000}, {"voice_instructions", req.VoiceInstructions, 500}} {
		if field.value != nil {
			value := strings.TrimSpace(*field.value)
			if err := validateDramaCastText(value, field.column, field.limit, field.column == "appearance"); err != nil {
				return model.DramaCast{}, err
			}
			fields[field.column] = value
		}
	}
	if req.Locked != nil {
		fields["locked"] = *req.Locked
	}
	if len(fields) > 0 {
		if err := s.repo.UpdateDramaCastFields(cast.ID, fields); err != nil {
			return model.DramaCast{}, err
		}
	}
	updated, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return model.DramaCast{}, dramaLookupError(err)
	}
	return *updated, nil
}

// AddDramaCastLook 为角色新增一套造型：造型是角色的子行，只承载这套造型的名称、外观与默认适用章节；
// 名称、别名与声音沿用所属角色。新造型只保存为草稿，用户单独请求生成后才进入调度。
func (s *Service) AddDramaCastLook(userID, projectID, castID string, req DramaCastLookRequest) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	character, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return nil, dramaLookupError(err)
	}
	if character.Kind != "character" || character.ParentID != "" {
		return nil, BadAuthRequest("只能为角色添加造型")
	}
	name := strings.TrimSpace(req.LookName)
	appearance := strings.TrimSpace(req.Appearance)
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return nil, BadAuthRequest("造型名需为 1 到 60 字")
	}
	if production.IsBaseLookName(name) {
		return nil, BadAuthRequest("造型名不能与基础造型重名")
	}
	if err := validateDramaCastText(appearance, "这套造型的外观描述", 1000, true); err != nil {
		return nil, err
	}
	existing, err := s.repo.DramaCasts(project.ID)
	if err != nil {
		return nil, err
	}
	looks := dramaLooksForCharacter(existing, character.ID)
	if len(looks) >= production.MaxCharacterLooks {
		return nil, BadAuthRequest(fmt.Sprintf("每个角色最多 %d 套造型", production.MaxCharacterLooks))
	}
	from, to := dramaNormalizeLookRange(req.FromChapter, req.ToChapter)
	look := model.DramaCast{ID: newID(), ProjectID: project.ID, Kind: "character", ParentID: character.ID, Name: character.Name, LookName: truncateRunes(name, 60), Appearance: truncateRunes(appearance, 1000), LookFromChapter: from, LookToChapter: to, Position: character.Position*100 + len(looks) + 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	look.ImageStatus = model.DramaMediaDraft
	if _, err := applyDramaCastImageFields(&look, req.ImagePrompt, req.ImageStyleID, req.ImageStyleName, req.ImageStylePrompt); err != nil {
		return nil, err
	}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{look}); err != nil {
		return nil, err
	}
	return map[string]any{"look": look}, nil
}

// UpdateDramaCastLook 只保存造型设定；外观变化可按请求标记下游视频过期，图片始终由用户单独请求生成。
func (s *Service) UpdateDramaCastLook(userID, projectID, lookID string, req DramaCastLookRequest) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	look, err := s.repo.DramaCast(project.ID, lookID)
	if err != nil {
		return nil, dramaLookupError(err)
	}
	if look.ParentID == "" {
		return nil, BadAuthRequest("只能修改造型")
	}
	if look.ImageStatus == model.DramaMediaQueued || look.ImageStatus == model.DramaMediaRunning {
		return nil, BadAuthRequest("造型正在生成，请完成后再修改")
	}
	fields, err := applyDramaCastImageFields(look, req.ImagePrompt, req.ImageStyleID, req.ImageStyleName, req.ImageStylePrompt)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.LookName) != "" {
		name := strings.TrimSpace(req.LookName)
		if utf8.RuneCountInString(name) > 60 || production.IsBaseLookName(name) {
			return nil, BadAuthRequest("造型名无效")
		}
		fields["look_name"] = name
	}
	if req.Appearance != "" && strings.TrimSpace(req.Appearance) != look.Appearance {
		if err := validateDramaCastText(strings.TrimSpace(req.Appearance), "这套造型的外观描述", 1000, true); err != nil {
			return nil, err
		}
		fields["appearance"] = strings.TrimSpace(req.Appearance)
	}
	if req.FromChapter != nil || req.ToChapter != nil {
		from, to := dramaNormalizeLookRange(req.FromChapter, req.ToChapter)
		fields["look_from_chapter"], fields["look_to_chapter"] = from, to
	}
	if len(fields) == 0 {
		return map[string]any{"look": look}, nil
	}
	// 保存只更新设定；参考图保留到用户明确生成或替换图片。
	if err := s.repo.UpdateDramaCastFields(look.ID, fields); err != nil {
		return nil, err
	}
	affected := 0
	if _, ok := fields["appearance"]; ok && req.RestyleSegments {
		if affected, err = s.restyleDramaCastSegments(project.ID, look.ID); err != nil {
			return nil, err
		}
	}
	updated, err := s.repo.DramaCast(project.ID, lookID)
	if err != nil {
		return nil, dramaLookupError(err)
	}
	s.wakeDramaScheduler()
	return map[string]any{"look": updated, "affectedSegments": affected}, nil
}

// DeleteDramaCastLook 删除一套造型；引用它的镜头回退到角色本体，受影响的剧情段视频过期需重做。
func (s *Service) DeleteDramaCastLook(userID, projectID, lookID string, restyleSegments bool) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	look, err := s.repo.DramaCast(project.ID, lookID)
	if err != nil {
		return nil, dramaLookupError(err)
	}
	if look.ParentID == "" {
		return nil, BadAuthRequest("只能删除造型")
	}
	affected := 0
	if restyleSegments {
		if affected, err = s.restyleDramaCastSegments(project.ID, look.ID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.DeleteDramaCastLook(project.ID, lookID); err != nil {
		return nil, err
	}
	s.wakeDramaScheduler()
	return map[string]any{"affectedSegments": affected}, nil
}

// dramaNormalizeLookRange 归一造型的默认适用章节：负数按 0（不限），起止颠倒时交换。
func dramaNormalizeLookRange(from, to *int) (int, int) {
	fromValue, toValue := 0, 0
	if from != nil {
		fromValue = max(*from, 0)
	}
	if to != nil {
		toValue = max(*to, 0)
	}
	if fromValue > 0 && toValue > 0 && fromValue > toValue {
		fromValue, toValue = toValue, fromValue
	}
	return fromValue, toValue
}

// SetDramaCastVoice 为角色指定声音：从声音库选一条带样本音频的声音，或用刚上传 / 录制的样本（自动登记到声音库）。
// clear=true 时清除，只按声线描述生成。视频模型支持参考音频时，该角色说话的剧情段会带上这段样本；
// restyleSegments=true 时让引用该角色的剧情段视频过期，需重新生成。造型沿用所属角色的声音，不能单独指定。
func (s *Service) SetDramaCastVoice(userID, projectID, castID string, req SetDramaCastVoiceRequest, clear bool) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	cast, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	if cast.Kind != "character" || cast.ParentID != "" {
		return nil, BadAuthRequest("只能为角色指定声音，造型沿用所属角色的声音")
	}
	fields := map[string]any{"voice_profile_id": "", "voice_sample_resource_id": ""}
	if !clear {
		profile, err := s.resolveVoiceProfile(userID, req.VoiceProfileID, req.SampleResourceID, firstNonEmpty(req.VoiceName, cast.Name+"的声音"))
		if err != nil {
			return nil, err
		}
		// 视频模型只能参考真实音频；声音库里只有音色名、没有样本的内置声音无法随视频请求发送。
		if strings.TrimSpace(profile.SampleResourceID) == "" {
			return nil, BadAuthRequest("这个声音没有样本音频，视频模型无法参考；请上传或录制一段角色的声音")
		}
		fields["voice_profile_id"], fields["voice_sample_resource_id"] = profile.ID, profile.SampleResourceID
	}
	if err := s.repo.UpdateDramaCastFields(cast.ID, fields); err != nil {
		return nil, err
	}
	affected := 0
	if req.RestyleSegments {
		if affected, err = s.restyleDramaCastSegments(project.ID, cast.ID); err != nil {
			return nil, err
		}
	}
	updated, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	s.wakeDramaScheduler()
	return map[string]any{"cast": updated, "affectedSegments": affected}, nil
}

// RegenerateDramaCast 重做参考图；restyleSegments=true 时让引用该设定的剧情段视频过期，需重新生成。
// 段提示词只引用“参考图N”编号，不随图片内容变化，保持不变。
func (s *Service) RegenerateDramaCast(userID string, projectID string, castID string, restyleSegments bool) (map[string]any, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	cast, err := s.repo.DramaCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	if cast.Locked {
		return nil, BadAuthRequest("设定已锁定，请先解锁")
	}
	if !dramaCastHasImageBrief(*cast) {
		return nil, BadAuthRequest("请先填写外貌或外形描述，再生成参考图")
	}
	// queued 表示用户明确请求：手动生图模式下即使资产尚未整体放行也会生成。
	if err := s.repo.UpdateDramaCastFields(cast.ID, map[string]any{"image_status": model.DramaMediaQueued}); err != nil {
		return nil, err
	}
	// 重试角色本体时，把它因本体失败而落败的造型一起重新排队。
	if cast.ParentID == "" {
		casts, err := s.repo.DramaCasts(project.ID)
		if err != nil {
			return nil, err
		}
		for _, look := range casts {
			if look.ParentID != cast.ID || look.ImageStatus != model.DramaMediaFailed {
				continue
			}
			if _, err := s.repo.UpdateDramaCastIf(look.ID, []string{model.DramaMediaFailed}, map[string]any{"image_status": model.DramaMediaQueued}); err != nil {
				return nil, err
			}
		}
	}
	affected := 0
	if restyleSegments {
		if affected, err = s.restyleDramaCastSegments(project.ID, cast.ID); err != nil {
			return nil, err
		}
	}
	if err := s.requestDramaWork(productionRow); err != nil {
		return nil, err
	}
	return map[string]any{"affectedSegments": affected}, nil
}

// restyleDramaCastSegments 让引用该设定、已生成或生成中的剧情段视频过期，并把所在集退回视频阶段。返回过期的段数。
func (s *Service) restyleDramaCastSegments(projectID, castID string) (int, error) {
	shots, err := s.repo.DramaShotsReferencingCast(projectID, castID)
	if err != nil {
		return 0, err
	}
	rewind := s.newEpisodeRewind(projectID)
	marked := map[string]bool{}
	affected := 0
	for _, shot := range shots {
		key := shot.EpisodeID + "|" + itoa(shot.SegmentIndex)
		if marked[key] {
			continue
		}
		marked[key] = true
		changed, err := s.repo.MarkDramaSegmentVideoStale(shot.EpisodeID, shot.SegmentIndex)
		if err != nil {
			return 0, err
		}
		if !changed {
			continue
		}
		if err := rewind.to(shot.EpisodeID, model.DramaEpisodeVideo); err != nil {
			return 0, err
		}
		affected++
	}
	return affected, rewind.commit()
}

// DramaAssetSchemeCatalog 是参考图方案目录：内置方案的默认提示词与可用变量。
type DramaAssetSchemeCatalog struct {
	Schemes            []production.AssetScheme `json:"schemes"`
	ScenePrompt        string                   `json:"scenePrompt"`
	PropPrompt         string                   `json:"propPrompt"`
	CharacterVariables []string                 `json:"characterVariables"`
	SceneVariables     []string                 `json:"sceneVariables"`
	PropVariables      []string                 `json:"propVariables"`
}

func (s *Service) DramaAssetSchemes() DramaAssetSchemeCatalog {
	return DramaAssetSchemeCatalog{Schemes: production.AssetSchemes(), ScenePrompt: production.DefaultScenePrompt(), PropPrompt: production.DefaultPropPrompt(), CharacterVariables: production.CharacterAssetVariables, SceneVariables: production.SceneAssetVariables, PropVariables: production.PropAssetVariables}
}

type RegenerateDramaCastsRequest struct {
	Kind            string `json:"kind"`
	RestyleSegments bool   `json:"restyleSegments"`
}

// RegenerateDramaCasts 按当前参考图方案重做某一类（角色/道具/场景）全部未锁定的参考图（换方案后使用）。
func (s *Service) RegenerateDramaCasts(userID string, projectID string, req RegenerateDramaCastsRequest) (map[string]any, error) {
	if req.Kind != "character" && req.Kind != "prop" && req.Kind != "scene" {
		return nil, BadAuthRequest("请选择要重做的是角色、道具还是场景")
	}
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	casts, err := s.repo.DramaCasts(project.ID)
	if err != nil {
		return nil, err
	}
	casted, skipped, shots := 0, 0, 0
	for _, cast := range casts {
		if cast.Kind != req.Kind {
			continue
		}
		if cast.Locked || cast.ImageStatus == model.DramaMediaQueued || cast.ImageStatus == model.DramaMediaRunning {
			skipped++
			continue
		}
		result, err := s.RegenerateDramaCast(userID, projectID, cast.ID, req.RestyleSegments)
		if err != nil {
			return nil, err
		}
		if affected, ok := result["affectedSegments"].(int); ok {
			shots += affected
		}
		casted++
	}
	return map[string]any{"queued": casted, "skipped": skipped, "affectedSegments": shots}, nil
}

// DramaCastImpact 预览修改某个设定会影响多少集和镜头。
func (s *Service) DramaCastImpact(userID string, projectID string, castID string) (map[string]any, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	shots, err := s.repo.DramaShotsReferencingCast(project.ID, castID)
	if err != nil {
		return nil, err
	}
	episodes, segments := map[string]bool{}, map[string]bool{}
	for _, shot := range shots {
		episodes[shot.EpisodeID] = true
		segments[shot.EpisodeID+"|"+itoa(shot.SegmentIndex)] = true
	}
	return map[string]any{"segments": len(segments), "episodes": len(episodes)}, nil
}

// RetryFailedDrama 先恢复付费结果与保存任务，再将其余失败项交给调度循环。
func (s *Service) RetryFailedDrama(userID, projectID, scope string) (map[string]any, error) {
	project, p, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	var jobKind string
	switch scope {
	case "all":
		if err := s.requeueDramaJobsForChangedTextModel(projectID, parseDramaSettings(p.SettingsJSON)); err != nil {
			return nil, err
		}
	case "images":
		jobKind = model.DramaJobCastImage
	case "videos":
		jobKind = model.DramaJobSegmentVideo
	default:
		return nil, BadAuthRequest("未知的失败重试范围")
	}
	var segments, casts int
	err = s.repo.Transaction(func(tx *repository.Repository) error {
		targets, err := tx.FailedDramaTargetsForUpdate(project.ID, jobKind)
		if err != nil {
			return err
		}
		var replayEpisodes []string
		if scope == "all" {
			replayEpisodes, err = retryDramaScriptResults(tx, userID, project.ID)
			if err != nil {
				return err
			}
			if err := retryInvalidDramaPlan(tx, p); err != nil {
				return err
			}
			if err := retryEpisodeRewriteJobs(tx, project.ID, replayEpisodes); err != nil {
				return err
			}
			if err := tx.RetryDramaResultJobs(project.ID); err != nil {
				return err
			}
		}
		recovered, images, err := s.retryDramaMediaResults(tx, project, targets, scope == "all")
		if err != nil {
			return err
		}
		segments, casts = len(recovered), images
		if scope != "images" {
			count, err := tx.RetryFailedDramaSegments(project.ID, targets.Segments, scope == "all")
			if err != nil {
				return err
			}
			segments += count
		}
		if scope != "videos" {
			count, err := tx.RetryFailedDramaCastImages(project.ID, targets.Casts)
			if err != nil {
				return err
			}
			casts += count
		}
		if scope == "all" {
			return tx.ClearDramaEpisodeErrors(project.ID, targets.Episodes, replayEpisodes)
		}
		return nil
	})
	if errors.Is(err, repository.ErrDramaJobChanged) || errors.Is(err, repository.ErrTaskStateConflict) || errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) {
		return nil, NewAppError(409, "失败项已变化，请刷新后重试")
	}
	if err != nil {
		return nil, err
	}
	result := map[string]any{"segments": segments, "casts": casts}
	if scope != "all" && segments+casts == 0 {
		return result, nil
	}
	if casts+segments > 0 {
		s.wakeTaskDispatcher()
	}
	return result, s.requestDramaWork(p)
}

// requeueDramaJobsForChangedTextModel preserves the no-duplicate-generation
// retry path when the selected model is unchanged. When a user changed the
// model after a text result failed during parsing or persistence, replaying the
// old successful task would keep using that old model, so the scheduler needs
// a fresh task instead.
func (s *Service) requeueDramaJobsForChangedTextModel(projectID string, settings DramaSettings) error {
	jobs, err := s.repo.DramaJobsByStatus(projectID, model.DramaJobFailed)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		choice, ok := dramaTextChoiceForJob(settings.Models, job.Kind)
		if !ok || strings.TrimSpace(job.TaskID) == "" {
			continue
		}
		task, taskErr := s.repo.Task(job.TaskID)
		if taskErr != nil {
			if !errors.Is(taskErr, gorm.ErrRecordNotFound) {
				return taskErr
			}
			payload, payloadChanged, err := refreshDramaJobTextModel(job, choice)
			if err != nil {
				return err
			}
			if _, err := s.repo.RequeueDramaJobForNewTaskWithPayload(projectID, job.ID, job.TaskID, payload, payloadChanged); err != nil {
				return err
			}
			continue
		}
		if task.Status != model.TaskStatusSucceeded || dramaTextTaskUsesChoice(task, choice) {
			continue
		}
		payload, payloadChanged, err := refreshDramaJobTextModel(job, choice)
		if err != nil {
			return err
		}
		if _, err := s.repo.RequeueDramaJobForNewTaskWithPayload(projectID, job.ID, job.TaskID, payload, payloadChanged); err != nil {
			return err
		}
	}
	return nil
}

// refreshDramaJobTextModel drops a stale model embedded in a rewrite payload.
// Ordinary jobs resolve the current settings at submit time, while explicit
// rewrite jobs carry the originally selected model in their payload.
func refreshDramaJobTextModel(job model.DramaJob, choice DramaModelChoice) (string, bool, error) {
	if job.Kind != model.DramaJobScript && job.Kind != model.DramaJobSegmentPrompt {
		return job.PayloadJSON, false, nil
	}
	var payload dramaRevisionPayload
	if strings.TrimSpace(job.PayloadJSON) == "" {
		return job.PayloadJSON, false, nil
	}
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return "", false, err
	}
	if payload.Rewrite == nil {
		return job.PayloadJSON, false, nil
	}
	if job.Kind == model.DramaJobScript && payload.Rewrite.Script != nil {
		payload.Rewrite.Script.Model = choice
	} else if job.Kind == model.DramaJobSegmentPrompt && payload.Rewrite.Prompt != nil {
		payload.Rewrite.Prompt.Model = choice
	} else {
		return job.PayloadJSON, false, nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", false, err
	}
	return string(encoded), true, nil
}

func dramaTextChoiceForJob(models DramaModels, kind string) (DramaModelChoice, bool) {
	switch kind {
	case model.DramaJobBible:
		return models.textFor(DramaStepBible), true
	case model.DramaJobPlan:
		return models.textFor(DramaStepPlan), true
	case model.DramaJobScript:
		return models.textFor(DramaStepScript), true
	case model.DramaJobSegmentPrompt:
		return models.textFor(DramaStepPrompt), true
	default:
		return DramaModelChoice{}, false
	}
}

func dramaTextTaskUsesChoice(task *model.Task, choice DramaModelChoice) bool {
	if choice.LogicalModelID != "" {
		return task.LogicalModelID != "" && task.LogicalModelID == choice.LogicalModelID
	}
	// Very old tasks did not persist a model identity. Keep their replay behavior
	// because there is no reliable evidence that the model changed.
	if strings.TrimSpace(task.Model) == "" {
		return true
	}
	return dramaModelKeyMatches(strings.TrimSpace(task.Model), strings.TrimSpace(choice.ChannelID), strings.TrimSpace(choice.ModelKey))
}

// dramaModelKeyMatches accepts both the current channel model key and the
// historical CHANNEL_ID::MODEL_KEY value persisted by older task creators.
func dramaModelKeyMatches(actual, channelID, expected string) bool {
	actual = strings.TrimSpace(actual)
	channelID = strings.TrimSpace(channelID)
	expected = strings.TrimSpace(expected)
	if actual == expected {
		return true
	}
	if separator := strings.LastIndex(actual, "::"); separator >= 0 {
		prefix, modelKey := strings.TrimSpace(actual[:separator]), strings.TrimSpace(actual[separator+2:])
		return modelKey == expected && prefix == channelID
	}
	return false
}

type GenerateDramaSegmentsRequest struct {
	Segments     []int             `json:"segments"`
	VideoModel   *DramaModelChoice `json:"videoModel"`
	OnlySelected bool              `json:"onlySelected,omitempty"`
	RetryFailed  bool              `json:"retryFailed,omitempty"`
}

func (req GenerateDramaSegmentsRequest) segmentIndexes() ([]int, error) {
	if len(req.Segments) == 0 || len(req.Segments) > production.MaxScriptShots {
		return nil, BadAuthRequest(fmt.Sprintf("请选择 1 至 %d 个剧情段", production.MaxScriptShots))
	}
	indexes := slices.Clone(req.Segments)
	slices.Sort(indexes)
	return slices.Compact(indexes), nil
}

// GenerateDramaSegments 显式请求剧情段视频重生成，所有段先校验再统一写入。
func (s *Service) GenerateDramaSegments(userID, projectID, episodeID string, req GenerateDramaSegmentsRequest) (map[string]any, error) {
	if req.RetryFailed && (!req.OnlySelected || req.VideoModel != nil) {
		return nil, BadAuthRequest("失败重试只能使用原模型并仅处理选中的剧情段")
	}
	project, p, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	indexes, err := req.segmentIndexes()
	if err != nil {
		return nil, err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return nil, err
	}
	if episode.RewriteReviewRequired {
		return nil, BadAuthRequest("请先确认本集重写后的全部提示词，再生成视频")
	}
	settings := parseDramaSettings(p.SettingsJSON)
	if settings.ReviewMode == DramaReviewSample && episode.Number != 1 && !p.SampleApproved {
		return nil, BadAuthRequest("请先确认第 1 集样片")
	}
	var modelJSON *string
	if req.VideoModel != nil {
		encoded := ""
		if !req.VideoModel.Empty() {
			if err := s.requireDramaModelOption(userID, "video", *req.VideoModel); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(req.VideoModel)
			encoded = string(b)
		}
		modelJSON = &encoded
	}
	rows, err := s.repo.DramaSegments(episode.ID)
	if err != nil {
		return nil, err
	}
	known := map[int]model.DramaSegment{}
	for _, row := range rows {
		known[row.SegmentIndex] = row
	}
	work := dramaSegmentWork{kind: model.DramaJobSegmentVideo, videoModelJSON: modelJSON, releaseEpisode: !req.OnlySelected}
	if req.RetryFailed {
		work.retry = make(map[string]error, len(indexes))
	}
	for _, index := range indexes {
		seg, ok := known[index]
		if !ok {
			return nil, BadAuthRequest("剧情段不存在")
		}
		if req.RetryFailed && seg.VideoStatus != model.DramaMediaFailed {
			return nil, NewAppError(409, "所选视频已不在失败状态，请刷新后重试")
		}
		err := s.checkDramaVideoGeneration(seg, settings, req.VideoModel)
		if req.RetryFailed {
			// 能否复用原单须由事务确认。模型查询在锁外完成，只有新生成才需要满足这些条件。
			work.retry[seg.ID] = err
		} else if err != nil {
			return nil, err
		}
	}
	return s.queueDramaSegmentWork(project, p, episode, indexes, work)
}

func (s *Service) checkDramaVideoGeneration(seg model.DramaSegment, settings DramaSettings, videoModel *DramaModelChoice) error {
	if !dramaPromptReady(seg) {
		return BadAuthRequest("请先核对并保存完整视频提示词，也可选择 AI 撰写")
	}
	if mediaBusyStatus(seg.VideoStatus) {
		return BadAuthRequest("剧情段视频正在生成或排队")
	}
	choice := segmentVideoChoice(seg, settings.Models.Video)
	if videoModel != nil && !videoModel.Empty() {
		choice = *videoModel
	}
	profile, err := s.dramaVideoProfile(choice)
	if err != nil {
		return err
	}
	if issue := profile.screen(settings.AspectRatio, profile.effectiveResolution(settings.VideoResolution)).Issue; issue != "" {
		return BadAuthRequest(issue)
	}
	// 第 1 段总用参考图或文生视频；尾帧续接的后续段才需要图生视频。
	if issue := profile.continuityIssue(settings); issue != "" && seg.SegmentIndex > 0 {
		return BadAuthRequest(issue)
	}
	return nil
}

type dramaSegmentWork struct {
	kind           string
	videoModelJSON *string
	releaseEpisode bool
	retry          map[string]error
}

func (s *Service) retrySelectedDramaVideos(tx *repository.Repository, project *model.Project, episodeID string, indexes []int, admission map[string]error) ([]int, error) {
	rows, err := tx.FailedDramaVideosForUpdate(project.ID, episodeID, indexes)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	recovered, _, err := s.retryDramaMediaResults(tx, project, repository.DramaRetryTargets{Segments: ids}, false)
	if err != nil {
		return nil, err
	}
	var generate []int
	for _, row := range rows {
		check, ok := admission[row.ID]
		if !ok {
			return nil, repository.ErrDramaSegmentChanged
		}
		if recovered[row.ID] {
			continue
		}
		if check != nil {
			return nil, check
		}
		generate = append(generate, row.SegmentIndex)
	}
	return generate, nil
}

func (s *Service) queueDramaSegmentWork(project *model.Project, row *model.DramaProduction, episode *model.DramaEpisode, indexes []int, work dramaSegmentWork) (map[string]any, error) {
	kind, videoModelJSON := work.kind, work.videoModelJSON
	var exhausted bool
	if row.Status == model.DramaStatusPaused || row.Status == model.DramaStatusCompleted && kind == model.DramaJobSegmentPrompt {
		var err error
		exhausted, err = s.dramaBudgetExhausted(row)
		if err != nil {
			return nil, err
		}
	}
	var queued, recovered int
	selected := indexes
	err := s.repo.WithDramaEpisodeRevision(row.ProjectID, episode.ID, episode.Revision, func(repo *repository.Repository) error {
		status, err := repo.DramaProductionStatusForUpdate(row.ProjectID)
		if err != nil {
			return err
		}
		row.Status = status
		if status == model.DramaStatusDraft {
			return BadAuthRequest("请先开始制作")
		}
		if work.retry != nil {
			remaining, err := s.retrySelectedDramaVideos(repo, project, episode.ID, indexes, work.retry)
			if err != nil {
				return err
			}
			recovered = len(indexes) - len(remaining)
			if len(remaining) == 0 {
				return nil
			}
			indexes = remaining
		}
		if exhausted {
			return BadAuthRequest("已达到预算上限（含画布精修花费），请先提高预算")
		}
		segments, err := repo.RequestDramaSegmentWork(row.ProjectID, episode.ID, indexes, kind, videoModelJSON)
		if err != nil {
			return err
		}
		queued = len(segments)
		if recovered > 0 {
			// 重做前段可能使刚恢复的后段过期。按事务内实际变动判断，冲突时整批回滚。
			rows, err := repo.DramaSegments(episode.ID)
			if err != nil {
				return err
			}
			for _, segment := range rows {
				if slices.Contains(selected, segment.SegmentIndex) && !slices.Contains(indexes, segment.SegmentIndex) && segment.VideoStatus != model.DramaMediaRunning {
					return NewAppError(409, "重做前段会使后段的原结果过期，请分开处理")
				}
			}
		}
		if status != model.DramaStatusPaused && kind == model.DramaJobSegmentVideo {
			if work.releaseEpisode {
				if err := releaseDramaEpisodes(repo, row.ProjectID, []string{episode.ID}); err != nil {
					return err
				}
			} else {
				shots, err := repo.DramaShots(episode.ID)
				if err != nil {
					return err
				}
				casts := map[string]bool{}
				collectDramaShotCasts(casts, shots, indexes)
				if err := queueDramaShotReferenceImages(repo, row.ProjectID, casts); err != nil {
					return err
				}
			}
		}
		rank, label := dramaRankVideo, "视频"
		if kind == model.DramaJobSegmentPrompt {
			rank, label = dramaRankPrompt, "视频提示词"
		}
		now := time.Now()
		jobs := make([]model.DramaJob, 0, len(segments))
		for _, segment := range segments {
			previous := dramaPreviousSegmentWork{Status: segment.PromptStatus, Error: segment.PromptError}
			if kind == model.DramaJobSegmentVideo {
				previous = dramaPreviousSegmentWork{Status: segment.VideoStatus, Error: segment.VideoError}
				if videoModelJSON != nil {
					previous.VideoModelJSON = &segment.VideoModelJSON
				}
			}
			payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision + 1, PreviousWork: &previous})
			jobs = append(jobs, model.DramaJob{
				ID: newID(), ProjectID: row.ProjectID, EpisodeID: episode.ID, ShotID: segment.ID, Kind: kind,
				Status: model.DramaJobQueued, RunWhilePaused: status == model.DramaStatusPaused || status == model.DramaStatusCompleted && kind == model.DramaJobSegmentPrompt, PayloadJSON: string(payload),
				Priority:  segmentPriority(rank, episode.Number, segment.SegmentIndex),
				Label:     fmt.Sprintf("第 %d 集 第 %d 段%s", episode.Number, segment.SegmentIndex+1, label),
				CreatedAt: now, UpdatedAt: now,
			})
		}
		return repo.CreateDramaJobs(jobs)
	})
	if errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) || errors.Is(err, repository.ErrDramaSegmentChanged) || errors.Is(err, repository.ErrDramaJobChanged) || errors.Is(err, repository.ErrTaskStateConflict) {
		return nil, NewAppError(409, "本集剧情段已变化，请刷新后重新生成")
	}
	if err != nil {
		return nil, err
	}
	if recovered > 0 {
		s.wakeTaskDispatcher()
	}
	if row.Status == model.DramaStatusCompleted && kind != model.DramaJobSegmentPrompt && queued > 0 {
		if err := s.resumeDrama(row); err != nil {
			return nil, err
		}
	}
	s.wakeDramaScheduler()
	return map[string]any{"queued": queued + recovered}, nil
}

func mediaBusyStatus(status string) bool {
	return status == model.DramaMediaQueued || status == model.DramaMediaRunning
}

// requireDramaModelOption 只接受当前目录中可由服务端执行的模型，防止提交任意渠道标识。
func (s *Service) requireDramaModelOption(userID string, capability string, choice DramaModelChoice) error {
	_, err := s.lookupDramaModelOption(userID, capability, choice)
	return err
}

func (s *Service) lookupDramaModelOption(userID string, capability string, choice DramaModelChoice) (DramaModelOption, error) {
	options, unavailable, err := s.dramaModelOptions(userID, capability)
	if err != nil {
		return DramaModelOption{}, err
	}
	for _, item := range unavailable {
		if dramaSameChoice(item.Choice, choice) {
			return DramaModelOption{}, BadAuthRequest("所选模型不能用于短剧：" + item.Reason)
		}
	}
	for _, option := range options {
		if dramaSameChoice(option.Choice, choice) {
			return option, nil
		}
	}
	return DramaModelOption{}, BadAuthRequest("所选" + map[string]string{"text": "文本", "image": "图片", "video": "视频"}[capability] + "模型不可用，请重新选择")
}

func dramaSameChoice(a, b DramaModelChoice) bool {
	if a.LogicalModelID != "" || b.LogicalModelID != "" {
		return a.LogicalModelID == b.LogicalModelID
	}
	return a.ChannelID == b.ChannelID && a.ModelKey == b.ModelKey
}

// releaseDramaEpisodes 放行指定集的视频生成，并把这些集引用、尚未请求的参考图标记为待生成。
// 含镜头挂上的造型行；草稿造型一旦被本集引用也进入排队，避免出片只带文字外观。
func releaseDramaEpisodes(repo *repository.Repository, projectID string, episodeIDs []string) error {
	if len(episodeIDs) == 0 {
		return nil
	}
	casts := map[string]bool{}
	for _, id := range episodeIDs {
		episode, err := repo.DramaEpisode(projectID, id)
		if err != nil {
			return err
		}
		if episode.RewriteReviewRequired {
			return BadAuthRequest("请先确认本集重写后的全部提示词，再放行视频")
		}
		if !episode.MediaReleased {
			if err := repo.UpdateDramaEpisodeUser(episode.ID, map[string]any{"media_released": true}); err != nil {
				return err
			}
		}
		shots, err := repo.DramaShots(episode.ID)
		if err != nil {
			return err
		}
		collectDramaShotCasts(casts, shots, nil)
	}
	return queueDramaShotReferenceImages(repo, projectID, casts)
}

func collectDramaShotCasts(casts map[string]bool, shots []model.DramaShot, indexes []int) {
	for _, shot := range shots {
		if len(indexes) > 0 && !slices.Contains(indexes, shot.SegmentIndex) {
			continue
		}
		for _, castID := range dramaShotCastIDs(shot) {
			if castID != "" {
				casts[castID] = true
			}
		}
	}
}

func queueDramaShotReferenceImages(repo *repository.Repository, projectID string, casts map[string]bool) error {
	for castID := range casts {
		cast, err := repo.DramaCast(projectID, castID)
		if err != nil {
			return err
		}
		// 没有外貌或外形描述时不排队参考图，避免只凭名字和画风生成撞脸形象。
		if cast.Locked || !dramaCastHasImageBrief(*cast) {
			continue
		}
		// 空串=从未请求，draft=造型已保存待生成；已生成、失败或锁定的保持原状。
		if _, err := repo.UpdateDramaCastIf(castID, []string{"", model.DramaMediaDraft}, map[string]any{"image_status": model.DramaMediaQueued}); err != nil {
			return err
		}
	}
	return nil
}

// queueUnrequestedDramaCastImages 把作品里尚未请求的参考图（含草稿造型）排进队列。
// 「生成全部参考图」走这里，避免造型一直停在 draft、只能手工逐个点。
func queueUnrequestedDramaCastImages(repo *repository.Repository, projectID string) error {
	casts, err := repo.DramaCasts(projectID)
	if err != nil {
		return err
	}
	for _, cast := range casts {
		if cast.Locked || !dramaCastHasImageBrief(cast) {
			continue
		}
		if _, err := repo.UpdateDramaCastIf(cast.ID, []string{"", model.DramaMediaDraft}, map[string]any{"image_status": model.DramaMediaQueued}); err != nil {
			return err
		}
	}
	return nil
}

// ReleaseDramaMedia 是手动生图模式的“开始生图”：先确认剧情、分镜和资产，再按需放行。
func (s *Service) ReleaseDramaMedia(userID string, projectID string, req ReleaseDramaMediaRequest) (DramaSummary, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaSummary{}, err
	}
	err = s.repo.Transaction(func(repo *repository.Repository) error {
		switch req.Target {
		case "episodes":
			if len(req.EpisodeIDs) == 0 || len(req.EpisodeIDs) > 500 {
				return BadAuthRequest("请选择要生成画面的集")
			}
			return releaseDramaEpisodes(repo, project.ID, req.EpisodeIDs)
		case "all":
			episodes, err := repo.DramaEpisodes(project.ID)
			if err != nil {
				return err
			}
			ids := make([]string, 0, len(episodes))
			for _, episode := range episodes {
				ids = append(ids, episode.ID)
			}
			if err := releaseDramaEpisodes(repo, project.ID, ids); err != nil {
				return err
			}
		case "assets":
		default:
			return BadAuthRequest("请选择要放行的范围")
		}
		if err := repo.UpdateDramaProduction(project.ID, map[string]any{"assets_released": true}); err != nil {
			return err
		}
		return queueUnrequestedDramaCastImages(repo, project.ID)
	})
	if err != nil {
		return DramaSummary{}, err
	}
	if err := s.requestDramaWork(productionRow); err != nil {
		return DramaSummary{}, err
	}
	return s.DramaSummary(userID, projectID)
}

func (s *Service) checkDramaSegmentDuration(projectID string, p *model.DramaProduction, shot model.DramaShot, nextMs int64) error {
	shots, err := s.repo.DramaShots(shot.EpisodeID)
	if err != nil {
		return err
	}
	total := nextMs
	for _, item := range shots {
		if item.SegmentIndex == shot.SegmentIndex && item.ID != shot.ID {
			total += item.DurationMs
		}
	}
	segments, err := s.repo.DramaSegments(shot.EpisodeID)
	if err != nil {
		return err
	}
	choice := parseDramaSettings(p.SettingsJSON).Models.Video
	for _, segment := range segments {
		if segment.SegmentIndex == shot.SegmentIndex {
			choice = segmentVideoChoice(segment, choice)
		}
	}
	profile, err := s.dramaVideoProfile(choice)
	if err != nil {
		return err
	}
	if limit := int64(profile.maxSeconds()) * 1000; total > limit {
		return BadAuthRequest(fmt.Sprintf("本段合计 %.1f 秒，超过视频模型单次最长 %d 秒；请缩短镜头或重新改编本集", float64(total)/1000, profile.maxSeconds()))
	}
	return nil
}
