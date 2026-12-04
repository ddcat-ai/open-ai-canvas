package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 派发并发池：文字（作品圣经、分集规划、剧本、段提示词）、参考图、段视频与成片合成各按“同时生成数”计算，
// 互不占用。段视频在上游一跑就是几分钟到十几分钟，共用一个池时会把提示词和参考图堵在后面；大批参考图
// 排队时也会反过来挡住视频。
const (
	dramaPoolText   = "text"
	dramaPoolImage  = "image"
	dramaPoolVideo  = "video"
	dramaPoolRender = "render"
)

var dramaPoolLabels = map[string]string{dramaPoolText: "文字", dramaPoolImage: "参考图", dramaPoolVideo: "段视频", dramaPoolRender: "成片合成"}

func dramaDispatchPool(kind string) string {
	switch kind {
	case model.DramaJobCastImage:
		return dramaPoolImage
	case model.DramaJobSegmentVideo:
		return dramaPoolVideo
	case model.DramaJobRender, model.DramaJobCompose:
		return dramaPoolRender
	}
	return dramaPoolText
}

func (settings DramaSettings) poolLimit(pool string) int {
	if pool == dramaPoolImage && settings.ImageConcurrency > 0 {
		return settings.ImageConcurrency
	}
	if pool == dramaPoolVideo && settings.VideoConcurrency > 0 {
		return settings.VideoConcurrency
	}
	return settings.Concurrency
}

// 作业优先级：作品级工作（圣经、分集规划、后出现设定补全、参考图）在前；单集工作先按集号排，前面的集整体优先，
// 同一集内再按 成片 > 剧本 > 段提示词 > 段视频。分池以后优先级只在同一池内、以及账号同时任务数
// 用满时决定谁先提交：例如第 1 集的段提示词排在第 5 集的剧本前面，第 1 集更早进入出片。
const (
	dramaPriorityBible       = 30_000_000
	dramaPriorityPlan        = 20_000_000
	dramaPriorityCastExtract = 10_500_000
	dramaPriorityCastImage   = 10_100_000

	dramaRankRender = 900
	dramaRankScript = 800
	dramaRankPrompt = 700
	dramaRankVideo  = 300
	// dramaRankSegmentSpan 是同一集内按段序再细分的范围，保证段序不会越过相邻的作业类型。
	dramaRankSegmentSpan = 299
)

// episodePriority 是第 number 集某类作业的优先级；集号越小越靠前，每集占 1000 的区间。
func episodePriority(rank int, number int) int {
	return (10000-min(max(number, 1), 9999))*1000 + rank
}

// segmentPriority 在同一集同类作业里让前面的段先提交。
func segmentPriority(rank int, number int, segmentIndex int) int {
	return episodePriority(rank, number) - min(max(segmentIndex, 0), dramaRankSegmentSpan)
}

func castImagePriority(position int) int {
	return dramaPriorityCastImage - min(max(position, 0), 99_999)
}

// sortDramaJobsForDispatch 是派发顺序：优先级高的在前，同优先级先排队的在前。
func sortDramaJobsForDispatch(jobs []model.DramaJob) {
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].Priority != jobs[j].Priority {
			return jobs[i].Priority > jobs[j].Priority
		}
		return jobs[i].CreatedAt.Before(jobs[j].CreatedAt)
	})
}

func (r *dramaRun) applyPromptDependencies(queued []model.DramaJob, waits map[string]string) {
	scopedEpisodes := map[string]bool{}
	for _, job := range queued {
		if job.Kind == model.DramaJobSegmentPrompt && job.RunWhilePaused {
			scopedEpisodes[job.EpisodeID] = true
		}
	}
	for index := range queued {
		job := &queued[index]
		if job.Kind == model.DramaJobCastExtract && scopedEpisodes[job.EpisodeID] {
			job.RunWhilePaused = true
		}
		if job.Kind == model.DramaJobSegmentPrompt && r.episodeCastExtractPending(job.EpisodeID) {
			waits[job.ID] = "等待本集新增设定的外貌描述补全"
		}
	}
}

// dramaProductionWait 是作品层面挡住所有提交的原因；空串表示作品在运行。
func dramaProductionWait(p *model.DramaProduction) string {
	switch {
	case p.Status == model.DramaStatusPaused:
		if reason := strings.TrimSpace(p.PauseReason); reason != "" {
			return "制作已暂停：" + reason
		}
		return "制作已暂停"
	case p.Status != model.DramaStatusRunning:
		return "制作未在运行，点“继续制作”后开始"
	}
	return ""
}

type dramaDispatchWaitSnapshot struct {
	state      *repository.DramaVideoWaitState
	castLookup func(string) (model.DramaCast, bool)
}

// dramaDispatchWaits 说明已排队的作业为什么还没提交，判断与 dispatch 同源：作品状态、账号同时任务上限、
// 本池同时生成数，以及池内排在它前面的作业。返回的函数对下一轮调度就会提交的作业给出空串。
func (s *Service) dramaDispatchWaits(p *model.DramaProduction, snapshot *dramaDispatchWaitSnapshot) (func(job DramaJobView) string, error) {
	settings := parseDramaSettings(p.SettingsJSON)
	jobs, err := s.repo.DramaJobsByStatus(p.ProjectID, model.DramaJobQueued, model.DramaJobRunning)
	if err != nil {
		return nil, err
	}
	run := dramaRun{s: s, production: p, settings: settings, active: map[string]bool{}}
	running := map[string]int{}
	queued := make([]model.DramaJob, 0, len(jobs))
	for _, job := range jobs {
		if job.Kind == model.DramaJobCastExtract {
			run.active[dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)] = true
		}
		if job.Status == model.DramaJobRunning {
			running[dramaDispatchPool(job.Kind)]++
		} else {
			queued = append(queued, job)
		}
	}
	waits, err := run.queuedVideoWaits(queued, snapshot)
	if err != nil {
		return nil, err
	}
	run.applyPromptDependencies(queued, waits)
	sortDramaJobsForDispatch(queued)
	ahead := make(map[string]int, len(queued))
	productionWait := dramaProductionWait(p)
	seen := map[string]int{}
	for _, job := range queued {
		pool := dramaDispatchPool(job.Kind)
		ahead[job.ID] = seen[pool]
		if job.NextRetryAt != nil && time.Now().Before(*job.NextRetryAt) {
			waits[job.ID] = fmt.Sprintf("自动重试 %d/%d，等待退避", job.AutoRetry, job.RetryLimit)
		}
		if p.Status != model.DramaStatusRunning && !job.RunWhilePaused && job.Kind != model.DramaJobCompose {
			waits[job.ID] = productionWait
		}
		if waits[job.ID] != "" {
			continue
		}
		seen[pool]++
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	active, err := s.repo.ActiveTaskCountForUser(p.UserID)
	if err != nil {
		return nil, err
	}
	limit := policy.Task.ActiveTaskLimit
	return func(job DramaJobView) string {
		position, ok := ahead[job.ID]
		if job.Status != model.DramaJobQueued || !ok {
			return ""
		}
		if wait := waits[job.ID]; wait != "" {
			return wait
		}
		if limit > 0 && active >= int64(limit) {
			return fmt.Sprintf("等待账号空位：同时排队或运行的任务已达 %d 个上限（含画布等其他任务），有任务完成后自动提交", limit)
		}
		pool := dramaDispatchPool(job.Kind)
		poolLimit := settings.poolLimit(pool)
		if poolLimit-running[pool] > position {
			return ""
		}
		label := dramaPoolLabels[pool]
		if position == 0 {
			return fmt.Sprintf("等待作品空位：%s同时生成 %d 个已满，完成一个后提交", label, poolLimit)
		}
		return fmt.Sprintf("等待作品空位：%s同时生成 %d 个已满，前面还有 %d 项排队", label, poolLimit, position)
	}, nil
}

func (r *dramaRun) queuedVideoWaits(queued []model.DramaJob, snapshot *dramaDispatchWaitSnapshot) (map[string]string, error) {
	waits := map[string]string{}
	byEpisode := map[string]map[string]model.DramaJob{}
	for _, job := range queued {
		if job.Kind == model.DramaJobSegmentVideo && (job.RunWhilePaused || job.PayloadJSON != "") {
			if byEpisode[job.EpisodeID] == nil {
				byEpisode[job.EpisodeID] = map[string]model.DramaJob{}
			}
			byEpisode[job.EpisodeID][job.ShotID] = job
		}
	}
	if len(byEpisode) == 0 {
		return waits, nil
	}
	lookup := r.castLookup
	if snapshot != nil {
		lookup = snapshot.castLookup
	} else if err := r.loadCasts(); err != nil {
		return nil, err
	}
	episodeIDs := make([]string, 0, len(byEpisode))
	for episodeID := range byEpisode {
		if snapshot == nil || snapshot.state.Episode.ID != episodeID {
			episodeIDs = append(episodeIDs, episodeID)
		}
	}
	states, err := r.s.repo.DramaVideoWaitStates(r.production.ProjectID, episodeIDs)
	if err != nil {
		return nil, err
	}
	if snapshot != nil {
		states[snapshot.state.Episode.ID] = snapshot.state
	}
	for episodeID, selected := range byEpisode {
		state := states[episodeID]
		extractPending := r.episodeCastExtractPending(episodeID)
		for index, segment := range state.Segments {
			if job, ok := selected[segment.ID]; ok {
				waits[job.ID] = dramaVideoWaitReason(r.settings, r.production, state.Episode, state.Segments, index, state.Shots, lookup, extractPending, job.RunWhilePaused)
			}
		}
	}
	return waits, nil
}

// fillDramaJobWaits 为排队中的作业补上等待原因；没有排队作业时不读库。
func (s *Service) fillDramaJobWaits(p *model.DramaProduction, snapshot *dramaDispatchWaitSnapshot, views ...*DramaJobView) error {
	needed := false
	for _, view := range views {
		if view != nil && view.Status == model.DramaJobQueued {
			needed = true
			break
		}
	}
	if !needed {
		return nil
	}
	wait, err := s.dramaDispatchWaits(p, snapshot)
	if err != nil {
		return err
	}
	for _, view := range views {
		if view != nil {
			view.Wait = wait(*view)
		}
	}
	return nil
}
