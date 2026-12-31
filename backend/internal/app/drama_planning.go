package app

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"yingce/backend/internal/model"
)

func (r *dramaRun) enqueue(kind, episodeID, shotID, castID string, priority int, label string, payload any) bool {
	if r.active == nil {
		r.active = map[string]bool{}
	}
	key := dramaJobKey(kind, episodeID, shotID, castID)
	if r.active[key] {
		return false
	}
	r.active[key] = true
	now := time.Now()
	job := model.DramaJob{ID: newID(), ProjectID: r.project.ID, Status: model.DramaJobQueued, Kind: kind, EpisodeID: episodeID, ShotID: shotID, CastID: castID, Priority: priority, Label: truncateRunes(label, 200), CreatedAt: now, UpdatedAt: now}
	if payload != nil {
		encoded, _ := json.Marshal(payload)
		job.PayloadJSON = string(encoded)
	}
	r.newJobs = append(r.newJobs, job)
	return true
}

// plan 根据业务对象的当前状态推导需要的工作；它是幂等的，重复执行只会跳过已排队项。
func (r *dramaRun) plan() error {
	p := r.production
	if p.Stage == model.DramaStageBible {
		r.enqueue(model.DramaJobBible, "", "", "", dramaPriorityBible, "建立作品圣经：角色、场景与风格", nil)
		return nil
	}
	chapters, err := r.s.repo.DramaChapterSummaries(r.project.ID)
	if err != nil {
		return fmt.Errorf("load drama chapter summaries: %w", err)
	}
	if err := r.planEpisodeBatches(chapters); err != nil {
		return err
	}
	if err := r.planCastImages(); err != nil {
		return err
	}
	episodes, err := r.s.repo.DramaEpisodes(r.project.ID)
	if err != nil {
		return fmt.Errorf("load drama episodes: %w", err)
	}
	allDone, err := r.advancePlanEpisodes(episodes)
	if err != nil {
		return err
	}
	pending, err := r.planSegmentPrompts(episodes)
	if err != nil {
		return err
	}
	if allDone && !pending {
		p.Status, p.Stage = model.DramaStatusCompleted, model.DramaStageDone
	}
	return nil
}

func (r *dramaRun) planEpisodeBatches(chapters []model.ProjectUnit) error {
	p := r.production
	if p.PlanDone {
		return nil
	}
	if p.PlanCursor >= len(chapters) {
		p.PlanDone = true
		return nil
	}
	if r.settings.EpisodeMode == DramaEpisodeModeChapter {
		// 规划中途改成按章分集：剩余章节直接分组建集，在途的规划结果因游标前移作废。
		return r.groupRemainingChapters(chapters)
	}
	if r.active[dramaJobKey(model.DramaJobPlan, "", "", "")] {
		return nil
	}
	end, runes := p.PlanCursor, 0
	for end < len(chapters) && end-p.PlanCursor < dramaPlanBatchChapters && (runes == 0 || runes+chapters[end].WordCount <= dramaPlanBatchRunes) {
		runes += chapters[end].WordCount
		end++
	}
	r.enqueue(model.DramaJobPlan, "", "", "", dramaPriorityPlan, fmt.Sprintf("分集规划：第 %d-%d 章", p.PlanCursor+1, end), dramaTextJobPayload{Start: p.PlanCursor, End: end})
	return nil
}

// 用户手工保存的是草稿。手动模式中“全部放行”只排队当时的草稿，后续新草稿仍需单独请求。
func dramaCastImageRequested(cast model.DramaCast, settings DramaSettings, p *model.DramaProduction) bool {
	if cast.Locked || !dramaCastHasImageBrief(cast) {
		return false
	}
	switch cast.ImageStatus {
	case model.DramaMediaQueued:
		return true
	case "":
		return p.Status == model.DramaStatusRunning && (settings.MediaMode != DramaMediaManual || p.AssetsReleased)
	case model.DramaMediaDraft:
		return p.Status == model.DramaStatusRunning && settings.MediaMode != DramaMediaManual
	}
	return false
}

func (r *dramaRun) planCastImages() error {
	for i := range r.casts {
		cast := &r.casts[i]
		if !dramaCastImageRequested(*cast, r.settings, r.production) {
			continue
		}
		if err := r.planCastImage(cast); err != nil {
			return err
		}
	}
	return nil
}

func (r *dramaRun) planCastImage(cast *model.DramaCast) error {
	// 造型以角色本体参考图为底图：本体失败或已删除时直接落失败，避免每轮重复排队又被取消。
	if cast.ParentID == "" {
		r.enqueue(model.DramaJobCastImage, "", "", cast.ID, castImagePriority(cast.Position), "参考图："+cast.Name, nil)
		return nil
	}
	base, ok := r.castLookup(cast.ParentID)
	switch {
	case !ok:
		return r.failCastLook(cast, "角色本体已被删除，无法生成造型参考图")
	case base.ImageStatus == model.DramaMediaFailed:
		return r.failCastLook(cast, "角色本体参考图生成失败，请先重试本体")
	case base.ImageStatus == model.DramaMediaRunning || dramaCastImageRequested(base, r.settings, r.production):
		return nil
	case base.ImageStatus != model.DramaMediaReady || base.ImageResourceID == "":
		return r.failCastLook(cast, "角色本体没有可用参考图，请先生成本体后重试造型")
	default:
		r.enqueue(model.DramaJobCastImage, "", "", cast.ID, castImagePriority(cast.Position), "参考图："+cast.Name, nil)
		return nil
	}
}

func (r *dramaRun) advancePlanEpisodes(episodes []model.DramaEpisode) (bool, error) {
	inFlight := 0
	var queued []*model.DramaEpisode
	checkCastFailures := r.settings.StrictCastReferences && slices.ContainsFunc(r.casts, dramaCoreCharacterFailed)
	allDone := r.production.PlanDone && len(episodes) > 0
	for i := range episodes {
		episode := &episodes[i]
		if episode.Stage != model.DramaEpisodeDone || episode.FinalStale {
			allDone = false
		}
		loadedStage := episode.Stage
		if r.pendingShotDeletes[episode.ID] {
			continue
		}
		if loadedStage == model.DramaEpisodeRender || (loadedStage == model.DramaEpisodeDone && !episode.FinalStale) {
			continue
		}
		if episode.Stage == model.DramaEpisodeQueued {
			queued = append(queued, episode)
			continue
		}
		segments, err := r.s.repo.DramaSegments(episode.ID)
		if err != nil {
			return false, err
		}
		var shots []model.DramaShot
		if checkCastFailures && loadedStage == model.DramaEpisodeVideo && !r.mediaHeld(episode) &&
			slices.ContainsFunc(segments, func(seg model.DramaSegment) bool {
				return seg.VideoStatus == "" || seg.VideoStatus == model.DramaMediaQueued
			}) {
			// 窗口判断和本轮派发使用同一份镜头，避免每集重复查询。
			shots, err = r.s.repo.DramaShots(episode.ID)
			if err != nil {
				return false, err
			}
		}
		if r.usesEpisodeWindow(episode, segments, shots) {
			inFlight++
		}
		if err := r.advanceEpisode(episode, loadedStage, segments, shots); err != nil {
			return false, err
		}
	}
	for _, episode := range queued {
		if inFlight >= dramaEpisodeWindow {
			break
		}
		episode.Stage = model.DramaEpisodeScript
		inFlight++
		if err := r.advanceEpisode(episode, model.DramaEpisodeQueued, nil, nil); err != nil {
			return false, err
		}
	}
	return allDone, nil
}

// 待人工处理的集仍推进其他可运行段，但不占用后续集的启动窗口。
func (r *dramaRun) usesEpisodeWindow(e *model.DramaEpisode, segments []model.DramaSegment, shots []model.DramaShot) bool {
	if r.mediaHeld(e) {
		return false
	}
	switch e.Stage {
	case model.DramaEpisodeScript:
		return e.Error == ""
	case model.DramaEpisodePrompts, model.DramaEpisodeVideo:
		for _, segment := range segments {
			if !dramaPromptReady(segment) && segment.PromptStatus != "" && !mediaBusyStatus(segment.PromptStatus) {
				return false
			}
			switch segment.VideoStatus {
			case model.DramaMediaFailed, model.DramaMediaSkipped, model.DramaMediaStale:
				return false
			case "", model.DramaMediaQueued:
				if len(shots) > 0 && len(dramaFailedCoreCharacters(segment.SegmentIndex, shots, r.castLookup)) > 0 {
					return false
				}
			}
		}
		return len(segments) > 0
	}
	return false
}

func (r *dramaRun) planSegmentPrompts(episodes []model.DramaEpisode) (bool, error) {
	// 完整视频提示词只花文本费用，剧本一写好就撰写，不受手动生图放行限制。
	segments, err := r.s.repo.PendingDramaSegments(r.project.ID)
	if err != nil {
		return false, fmt.Errorf("load pending drama segments: %w", err)
	}
	episodeByID := map[string]model.DramaEpisode{}
	for _, episode := range episodes {
		episodeByID[episode.ID] = episode
	}
	pending := false
	for _, segment := range segments {
		episode := episodeByID[segment.EpisodeID]
		if r.pendingShotDeletes[episode.ID] {
			continue
		}
		if episode.RewriteReviewRequired && episode.Stage == model.DramaEpisodeScript {
			continue
		}
		number := episode.Number
		r.enqueue(model.DramaJobSegmentPrompt, segment.EpisodeID, segment.ID, "", segmentPriority(dramaRankPrompt, number, segment.SegmentIndex), fmt.Sprintf("第 %d 集第 %d 段 视频提示词", number, segment.SegmentIndex+1), nil)
		pending = true
	}
	return pending, nil
}

// failCastLook 把等待本体的造型落为失败，并写一条失败作业供「待处理」展示原因；
// 按造型版本号更新，同一次失败只落一条记录。
func (r *dramaRun) failCastLook(cast *model.DramaCast, reason string) error {
	applied, err := r.s.repo.UpdateDramaCastRevision(cast.ID, cast.Revision, map[string]any{"image_status": model.DramaMediaFailed})
	if err != nil || !applied {
		return err
	}
	cast.ImageStatus = model.DramaMediaFailed
	now := time.Now()
	job := model.DramaJob{
		ID: newID(), ProjectID: r.project.ID, Status: model.DramaJobFailed, Kind: model.DramaJobCastImage, CastID: cast.ID,
		Priority: castImagePriority(cast.Position), Label: truncateRunes("参考图："+cast.Name, 200), Error: truncateRunes(reason, 500),
		CreatedAt: now, UpdatedAt: now, FinishedAt: &now,
	}
	r.newJobs = append(r.newJobs, job)
	return nil
}

func (r *dramaRun) manualMedia() bool { return r.settings.MediaMode == DramaMediaManual }

func (r *dramaRun) assetsReleased() bool { return !r.manualMedia() || r.production.AssetsReleased }

// mediaHeld 表示用户尚未放行本集的参考图和段视频。
func (r *dramaRun) mediaHeld(episode *model.DramaEpisode) bool {
	return dramaMediaHeld(r.settings, episode)
}

func dramaMediaHeld(settings DramaSettings, e *model.DramaEpisode) bool {
	return e.RewriteReviewRequired || (settings.MediaMode == DramaMediaManual && !e.MediaReleased && (e.Stage == model.DramaEpisodePrompts || e.Stage == model.DramaEpisodeReview || e.Stage == model.DramaEpisodeVideo))
}

func (r *dramaRun) sampleBlocked(episode *model.DramaEpisode) bool {
	return r.settings.ReviewMode == DramaReviewSample && !r.production.SampleApproved && episode.Number != 1
}

func (r *dramaRun) needsReview(e *model.DramaEpisode) bool {
	return r.settings.ReviewMode == DramaReviewEvery && !e.Approved
}

// advanceEpisode 推进单集：剧本 → 段提示词 → 审阅 → 段视频 → 成片。
func (r *dramaRun) advanceEpisode(e *model.DramaEpisode, loadedStage string, segments []model.DramaSegment, shots []model.DramaShot) error {
	label := fmt.Sprintf("第 %d 集", e.Number)
	// 从画布采用的视频可能只写入了视频（Agent 在事务内采用不做存储 IO），尾帧在后台补抽，不阻塞调度循环；
	// 补抽结果按段版本写回，完成后唤醒调度，下一段在下一轮拿到首帧。
	started := false
	for _, segment := range segments {
		if segment.VideoStatus != model.DramaMediaReady || segment.VideoResourceID == "" || segment.TailFrameResourceID != "" {
			continue
		}
		s, userID, segment := r.s, r.project.UserID, segment
		started = s.startDramaTail(dramaTailSourceKey(segment.VideoResourceID, segment.VideoContentDurationMs), func() error {
			if err := s.backfillDramaSegmentTail(userID, segment); err != nil {
				slog.Warn("drama tail backfill failed", "project", segment.ProjectID, "segment", segment.ID, "error", err)
			}
			return nil
		}) || started
	}
	if started {
		// 后台执行器可能已同步跑完（测试），按最新状态推进本集。
		var err error
		if segments, err = r.s.repo.DramaSegments(e.ID); err != nil {
			return err
		}
	}
	if !e.RewriteReviewRequired && (e.Stage == model.DramaEpisodePrompts || e.Stage == model.DramaEpisodeReview || e.Stage == model.DramaEpisodeVideo) {
		for _, segment := range segments {
			if segment.VideoStatus == model.DramaMediaQueued {
				r.enqueueSegmentVideo(e, segment)
			}
		}
	}
	switch e.Stage {
	case model.DramaEpisodeScript:
		if e.Error != "" || e.RewriteReviewRequired || r.active[dramaJobKey(model.DramaJobScript, e.ID, "", "")] {
			break
		}
		handled, err := r.applyDirectStoryboard(e)
		if err != nil {
			return err
		}
		if handled {
			// 分镜已直接写入（阶段与版本由 ApplyDramaScript 更新）或已记录错误，本轮不再回写阶段。
			return nil
		}
		r.enqueue(model.DramaJobScript, e.ID, "", "", episodePriority(dramaRankScript, e.Number), label+" 剧本与分镜", nil)
	case model.DramaEpisodePrompts:
		ready := len(segments) > 0
		for _, seg := range segments {
			if !dramaPromptReady(seg) {
				ready = false
			}
		}
		if ready {
			e.Stage = model.DramaEpisodeReview
		} else if !r.needsReview(e) {
			if _, err := r.enqueueSegmentVideos(e, segments, shots); err != nil {
				return err
			}
		}
	case model.DramaEpisodeReview:
		if e.RewriteReviewRequired || r.sampleBlocked(e) || r.needsReview(e) {
			break
		}
		if !r.mediaHeld(e) {
			e.Stage = model.DramaEpisodeVideo
			break
		}
		// 逐段点选直至全部完成时已无需放行生图，不能因此卡在整集审阅。
		if len(segments) > 0 {
			for _, segment := range segments {
				if !dramaSegmentVideoDone(segment) {
					return nil
				}
			}
			e.Stage = model.DramaEpisodeRender
		}
	case model.DramaEpisodeVideo:
		if r.needsReview(e) {
			// 逐段生成会把本集推到视频阶段；未确认的集退回审阅，只生成用户点过的段，确认整集后再生成其余段。
			e.Stage = model.DramaEpisodeReview
			break
		}
		ready, err := r.enqueueSegmentVideos(e, segments, shots)
		if err != nil {
			return err
		}
		if ready {
			e.Stage = model.DramaEpisodeRender
		}
	case model.DramaEpisodeDone:
		if e.FinalStale {
			e.Stage = model.DramaEpisodeVideo
		}
	}
	if e.Stage != loadedStage {
		_, err := r.s.repo.UpdateDramaEpisodeIfRevision(e.ID, e.Revision, map[string]any{"stage": e.Stage})
		return err
	}
	return nil
}

func (r *dramaRun) enqueueSegmentVideo(episode *model.DramaEpisode, segment model.DramaSegment) {
	var payload any
	if segment.VideoStatus == model.DramaMediaQueued {
		payload = dramaRevisionPayload{Revision: segment.Revision}
	}
	r.enqueue(model.DramaJobSegmentVideo, episode.ID, segment.ID, "", segmentPriority(dramaRankVideo, episode.Number, segment.SegmentIndex), fmt.Sprintf("第 %d 集 第 %d 段视频", episode.Number, segment.SegmentIndex+1), payload)
}

// 逐段判断依赖，避免先在未完成段退出，导致符合换场条件的后续段永远到不了派发判断。
func (r *dramaRun) enqueueSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, shots []model.DramaShot) (bool, error) {
	ready := len(segments) > 0
	extractPending := r.episodeCastExtractPending(e.ID)
	for i, seg := range segments {
		if dramaSegmentVideoDone(seg) {
			continue
		}
		ready = false
		// 用户显式请求的 queued 段已在 advanceEpisode 加入队列，过期或失败不能自动重做。
		if seg.VideoStatus != "" {
			continue
		}
		if shots == nil {
			var err error
			if shots, err = r.s.repo.DramaShots(e.ID); err != nil {
				return false, err
			}
		}
		if dramaVideoWaitReason(r.settings, r.production, e, segments, i, shots, r.castLookup, extractPending, false) == "" {
			r.enqueueSegmentVideo(e, seg)
		}
	}
	return ready, nil
}

func (r *dramaRun) castLookup(id string) (model.DramaCast, bool) {
	cast := r.castByID[id]
	if cast == nil {
		return model.DramaCast{}, false
	}
	return *cast, true
}
