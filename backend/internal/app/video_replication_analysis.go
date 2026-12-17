package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

// 爆款复刻分析：ffmpeg 解析参考视频 → 识图模型理解镜头 → 识图模型建立商品/模特档案 → 策划模型重构原创分镜。
// 识图与策划模型复用后台为电商 Agent 配置的系统模型（同一套渠道、密钥只在服务端）；
// 分析阶段按用户确认的上限单独预扣，视频生成按模型报价结算。

const (
	videoReplicationAnalysisLease    = 25 * time.Minute
	videoReplicationAnalysisTimeout  = 24 * time.Minute
	videoReplicationAnalysisVideos   = 4
	videoReplicationVisionFrameLimit = 12
	videoReplicationProfileImages    = 4
)

// videoReplicationAnalysisSlots 限制单个进程同时运行的分析数，避免 ffmpeg 与模型调用挤占后端。
var videoReplicationAnalysisSlots = make(chan struct{}, 2)

type videoReplicationFrame struct {
	Ref     string
	DataURL string
}

// videoReplicationTextConfig 解析分析所用的文本模型：优先使用「爆款复刻」后台指定的视频理解 / 分镜策划模型，
// 未指定时沿用电商 Agent 的识图 / 策划模型。
func (s *Service) videoReplicationTextConfig(userID string, vision bool) (ecommerceProviderConfig, error) {
	// 分镜要一次写完整条分镜与口播，输出长，慢渠道上常超过 150 秒；识图输入大但输出短。
	timeout := map[bool]time.Duration{true: 240 * time.Second, false: 360 * time.Second}[vision]
	cfg := ecommerceProviderConfig{Mode: "live", TextTimeout: timeout}
	stage := map[bool]string{true: "视频理解", false: "分镜策划"}[vision]
	replication, err := s.videoReplicationSetting()
	if err != nil {
		return cfg, err
	}
	selected := replication.Planning
	if vision {
		selected = replication.Vision
	}
	var ref EcommerceAgentModelRef
	source := "爆款复刻后台"
	if !videoReplicationRefEmpty(selected) {
		ref = *selected
	} else {
		setting, err := s.EcommerceAgentSetting()
		if err != nil {
			return cfg, err
		}
		ref, source = setting.planningRef(), "电商 Agent（爆款复刻后台未单独指定）"
		if vision {
			ref = setting.visionRef()
		}
	}
	resolved, err := s.ecommerceConfiguredTextFor(userID, cfg, ref, stage)
	if err != nil {
		return resolved, &AppError{Status: 503, Code: 503, Message: "爆款复刻的" + stage + "模型不可用（来源：" + source + "）：" + err.Error()}
	}
	return resolved, nil
}

// videoReplicationRequirement 返回当前视频类型缺少的素材说明；空串表示素材齐全。
func videoReplicationRequirement(videoType string, params VideoReplicationParameters, assets []model.VideoReplicationAsset) string {
	counts := map[string]int{}
	for _, asset := range assets {
		counts[asset.Category]++
	}
	if params.Viral != nil {
		if counts[model.VideoReplicationAssetProductImage] == 0 {
			return "请至少上传 1 张商品素材"
		}
		return ""
	}
	// 只有参考视频是必需的；商品 / 模特 / 服饰 / 人脸都是可选的替换目标，选了哪个就需要对应的参考图。
	if counts[model.VideoReplicationAssetReferenceVideo] == 0 {
		return "请先上传参考视频"
	}
	for _, target := range videoReplicationTargets(videoType) {
		category := videoReplicationTargetCategory[target]
		if counts[category] == 0 {
			return "已选择替换「" + videoReplicationTargetLabel(target) + "」，请上传至少 1 张" + videoReplicationCategoryLabels[category] + "，或取消该替换目标"
		}
	}
	if videoReplicationHasTarget(videoType, VideoReplicationTypeFace) && !params.FaceConsent {
		return "使用人脸照片前，请确认已取得肖像授权"
	}
	// 替换音频：成片里人物要用用户上传的声音说原视频台词，没有参考音色就无法保证声音来源，不能用模型随机音色冒充。
	if params.AudioMode == "replace" && counts[model.VideoReplicationAssetVoiceAudio] == 0 {
		return "替换音频需要上传参考音色（1–3 段）；重新生成时请先点「编辑」上传参考音色"
	}
	return ""
}

func videoReplicationTargetLabel(target string) string {
	return map[string]string{VideoReplicationTypeProduct: "商品", VideoReplicationTypeModel: "模特", VideoReplicationTypeApparel: "服饰", VideoReplicationTypeFace: "人脸", VideoReplicationTypeBackground: "背景"}[target]
}

func (s *Service) StartVideoReplicationAnalysis(userID, projectID string, maxAnalysisMicrocredits int64) (*VideoReplicationProjectView, error) {
	return s.startVideoReplicationAnalysis(userID, projectID, nil, maxAnalysisMicrocredits)
}

func (s *Service) startVideoReplicationAnalysis(userID, projectID string, startValues map[string]any, maxAnalysisMicrocredits int64) (*VideoReplicationProjectView, error) {
	if err := s.requireVideoReplication(); err != nil {
		return nil, err
	}
	project, err := s.repo.VideoReplicationProject(userID, projectID)
	if err != nil {
		return nil, videoReplicationNotFound(err)
	}
	if raw, ok := startValues["parameters_json"].(string); ok {
		project.ParametersJSON = raw
	}
	if err := s.videoReplicationKindDisabled(videoReplicationParameters(project)); err != nil {
		return nil, err
	}
	if project.Stage == viralDirectSubmitting {
		return nil, BadAuthRequest("正在提交视频，请稍候")
	}
	assets, err := s.repo.VideoReplicationAssets(userID, projectID)
	if err != nil {
		return nil, err
	}
	params := videoReplicationParameters(project)
	if missing := videoReplicationRequirement(project.VideoType, params, assets); missing != "" {
		return nil, BadAuthRequest(missing)
	}
	// 单独调用 /analyze 时没有经过一键启动的素材校验。
	if startValues == nil {
		if _, err := s.videoReplicationFaceAssets(project, params, assets); err != nil {
			return nil, err
		}
	}
	if params.Viral == nil {
		s.applyVideoReplicationModelLimits(userID, &params)
		if params.ReplaceMode != "" && !params.Dance && params.ReferenceMode == "first_frame" {
			return nil, BadAuthRequest("当前模型只能使用首帧，请换用支持参考图的视频模型")
		}
		if _, err := videoReplicationPreparedReferences(project.VideoType, params, assets, nil); err != nil {
			return nil, err
		}
		raw, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		if startValues == nil {
			startValues = map[string]any{}
		}
		startValues["parameters_json"] = string(raw)
	}
	if err := s.validateViralPlanSubmission(project, assets); err != nil {
		return nil, err
	}
	if _, err := videoReplicationMentions(project.Prompt, assets); err != nil {
		return nil, err
	}
	runs, err := s.repo.VideoReplicationRuns(userID, projectID)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		if videoReplicationRunActive(run.Status) {
			return nil, BadAuthRequest("镜头仍在生成中，请等待完成或取消后再重新分析")
		}
	}
	needsVideo := videoReplicationParameters(project).Viral == nil
	for _, asset := range assets {
		if asset.Category == model.VideoReplicationAssetReferenceVideo {
			needsVideo = true
		}
	}
	if _, err := renderFfmpegBinary(); needsVideo && (err != nil || !mediaProbeAvailable()) {
		return nil, &AppError{Status: 503, Code: 503, Message: "服务器缺少 ffmpeg/ffprobe，暂时无法解析参考视频", Retryable: true}
	}
	visionCfg, err := s.videoReplicationTextConfig(userID, true)
	if err != nil {
		return nil, err
	} else if needsVideo {
		if err := s.validateVideoReplicationVisionProtocol(visionCfg); err != nil {
			return nil, err
		}
	}
	if _, err := s.videoReplicationTextConfig(userID, false); err != nil {
		return nil, err
	}
	lease := time.Now().Add(videoReplicationAnalysisLease).UTC().Truncate(time.Second)
	analysisReused := false
	if params.Viral != nil && params.Viral.Stage == "recognize" {
		_, _, analysisReused = s.viralProductAnalysisCache(userID, params, assets, visionCfg.TextModel)
	}
	// 爆款策划识别 / 脚本按后台价格先冻结积分，认领失败或分析失败时退回。
	fee, err := s.reserveViralFee(userID, projectID, params.Viral, analysisReused, maxAnalysisMicrocredits)
	if err != nil {
		return nil, err
	}
	claimed, err := s.repo.ClaimVideoReplicationAnalysis(userID, projectID, lease, startValues)
	if err != nil || !claimed {
		s.finishViralFee(fee, errors.New("分析未开始"))
	}
	if err != nil {
		return nil, err
	}
	if !claimed {
		if key := params.SubmissionID; startValues != nil && key != "" {
			if current, err := s.repo.VideoReplicationProject(userID, projectID); err == nil && videoReplicationParameters(current).SubmissionID == key {
				return s.VideoReplicationProject(userID, projectID)
			}
		}
		return nil, BadAuthRequest("参考视频正在分析中")
	}
	go func() {
		if err := s.runVideoReplicationAnalysisWithFee(userID, projectID, lease, fee); err != nil {
			s.finishViralFee(fee, err)
		}
	}()
	return s.VideoReplicationProject(userID, projectID)
}

func (s *Service) runVideoReplicationAnalysis(userID, projectID string, lease time.Time) error {
	return s.runVideoReplicationAnalysisWithFee(userID, projectID, lease, nil)
}

func (s *Service) runVideoReplicationAnalysisWithFee(userID, projectID string, lease time.Time, fee *model.BillingOrder) (result error) {
	ctx, cancel := context.WithTimeout(withVideoReplicationCostScope(context.Background(), userID, projectID), videoReplicationAnalysisTimeout)
	defer cancel()
	delivered := false
	update := func(values map[string]any) {
		if _, err := s.repo.UpdateVideoReplicationAnalysis(userID, projectID, lease, values); err != nil {
			slog.Warn("video replication analysis update failed", "projectId", projectID, "error", err)
		}
	}
	fail := func(err error) {
		result = err
		slog.Warn("video replication analysis failed", "projectId", projectID, "error", err)
		message := videoReplicationFriendlyError(err.Error())
		var rejected *viralScriptReviewRejection
		if errors.As(err, &rejected) && rejected.repairError == "" {
			if shots := rejected.continuityShots(); len(shots) > 0 {
				message = "请检查第" + strings.Join(shots, "、") + "镜与前后镜头的动作衔接。自动修订后仍未通过，剧情和资产已保留，可重写分镜。"
			}
		}
		update(map[string]any{"status": model.VideoReplicationStatusFailed, "stage": "分析失败", "error": clipText(message, 600), "analysis_lease_until": nil})
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			if delivered {
				slog.Warn("video replication post-delivery continuation panicked", "projectId", projectID, "panic", recovered)
				return
			}
			fail(fmt.Errorf("分析异常：%v", recovered))
		}
	}()
	select {
	case videoReplicationAnalysisSlots <- struct{}{}:
		defer func() { <-videoReplicationAnalysisSlots }()
	case <-ctx.Done():
		fail(ctx.Err())
		return
	}
	analysis, storyboard, err := s.analyzeVideoReplication(ctx, userID, projectID, lease, func(stage string, progress int) {
		update(map[string]any{"stage": stage, "progress": progress})
	})
	if err != nil {
		fail(err)
		return
	}
	analysisJSON, _ := json.Marshal(analysis)
	voiceCastJSON, _ := json.Marshal(analysis.voiceCast)
	storyboardJSON, _ := json.Marshal(storyboard)
	stage := "分镜已生成，等待确认"
	if analysis.Viral != nil {
		stage = "商品识别完成，请确认信息"
		if analysis.Viral.ScriptReady {
			stage = "视频脚本已生成"
		}
	}
	project, readErr := s.repo.VideoReplicationProject(userID, projectID)
	direct := false
	var params VideoReplicationParameters
	if readErr == nil {
		params = videoReplicationParameters(project)
		if params.ConfirmFirst {
			stage = "复刻方案已生成，确认后开始生成"
		} else if params.Auto && params.Viral == nil && params.ViralSource == "" {
			stage = "正在提交生成任务"
		}
		if params.Viral != nil && params.Viral.Stage == "story" && analysis.Viral != nil && analysis.Viral.StudioStory != nil {
			stage = "剧情已写好，准备素材"
		}
		direct = !project.Paused && params.Viral != nil && params.Viral.Mode == "direct" && analysis.Viral != nil && analysis.Viral.ScriptReady
		if direct {
			stage = viralDirectSubmitting
		}
	}
	saved, saveErr := s.repo.UpdateVideoReplicationAnalysis(userID, projectID, lease, map[string]any{
		"status": model.VideoReplicationStatusAnalyzed, "stage": stage, "progress": 100, "error": "",
		"analysis_preview": "",
		"analysis_json":    string(analysisJSON), "storyboard_json": string(storyboardJSON), "voice_cast_json": string(voiceCastJSON),
		"storyboard_revision": gorm.Expr("storyboard_revision + 1"), "analysis_lease_until": nil,
	})
	if saveErr != nil {
		fail(saveErr)
		return result
	}
	if !saved {
		return fmt.Errorf("分析任务已失效")
	}
	delivered = true
	// 分析结果已落盘交付，先落交付凭据并立即结算，避免后续耗时自动续跑或重启导致已交付分析被误退款。
	s.settleDeliveredViralFee(fee)
	if direct {
		batch := analysis.Viral.Batches[len(analysis.Viral.Batches)-1]
		created, err := s.generateViralVideo(userID, projectID, viralDirectInput(params, batch), "", true)
		stage, reason := "已提交视频", ""
		if errors.Is(err, errViralDirectPaused) {
			stage = "视频脚本已生成"
		} else if err != nil || created == nil || created.Status == model.VideoReplicationStatusFailed {
			stage, reason = "视频提交失败", "脚本已保存，可以打开草稿查看"
			if err != nil {
				reason = videoReplicationFriendlyError(err.Error())
			} else if created != nil && created.Error != "" {
				reason = created.Error
			}
		}
		if err := s.repo.FinishViralDirectSubmission(userID, projectID, project.StoryboardRevision+1, stage, clipText(reason, 600)); err != nil {
			slog.Warn("viral direct submission status update failed", "projectId", projectID, "error", err)
		}
		return nil
	}
	// 一键生成：分析完成后直接按分段提交生成，全部完成后由同步阶段自动合成成片。
	s.continueVideoReplicationAuto(userID, projectID)
	return nil
}

func (s *Service) analyzeVideoReplicationBase(ctx context.Context, userID, projectID string, lease time.Time, progress func(string, int)) (*VideoReplicationAnalysis, *VideoReplicationStoryboard, error) {
	project, err := s.repo.VideoReplicationProject(userID, projectID)
	if err != nil {
		return nil, nil, err
	}
	assets, err := s.repo.VideoReplicationAssets(userID, projectID)
	if err != nil {
		return nil, nil, err
	}
	params := videoReplicationParameters(project)
	modelAssets, err := s.videoReplicationFaceAssets(project, params, assets)
	if err != nil {
		return nil, nil, err
	}
	views := videoReplicationAssetViews(modelAssets)
	setting, err := s.videoReplicationSetting()
	if err != nil {
		return nil, nil, err
	}
	var videos, products, models, backgrounds []VideoReplicationAssetView
	for _, view := range views {
		switch view.Category {
		case model.VideoReplicationAssetReferenceVideo:
			videos = append(videos, view)
		case model.VideoReplicationAssetProductImage, model.VideoReplicationAssetApparelImage, model.VideoReplicationAssetProductDetailImage, model.VideoReplicationAssetPackagingImage:
			products = append(products, view)
		case model.VideoReplicationAssetModelImage, model.VideoReplicationAssetFaceImage:
			view.whiteFaceReference = project.VideoType == VideoReplicationTypeFace && view.Category == model.VideoReplicationAssetFaceImage
			models = append(models, view)
		case model.VideoReplicationAssetBackgroundImage:
			backgrounds = append(backgrounds, view)
		}
	}
	sortPrimaryFirst := func(items []VideoReplicationAssetView) {
		sort.SliceStable(items, func(i, j int) bool { return items[i].IsPrimary && !items[j].IsPrimary })
	}
	sortPrimaryFirst(videos)
	sortPrimaryFirst(products)
	sort.SliceStable(products, func(i, j int) bool {
		main := func(view VideoReplicationAssetView) bool {
			return view.Category == model.VideoReplicationAssetProductImage || view.Category == model.VideoReplicationAssetApparelImage
		}
		return main(products[i]) && !main(products[j])
	})
	sortPrimaryFirst(models)
	if len(videos) > videoReplicationAnalysisVideos {
		return nil, nil, BadAuthRequest(fmt.Sprintf("最多同时理解 %d 段参考视频，请减少素材；未开始分析", videoReplicationAnalysisVideos))
	}
	// 素材没变时复用已保存的视频理解结果，只重新规划分段（要求、单段时长等变化），不再调用识图模型。
	if saved := videoReplicationSavedAnalysis(project); params.Viral == nil && params.ConfirmFirst && saved != nil && replicationProfilesComplete(saved, assets) && saved.MediaDigest != "" && saved.MediaDigest == videoReplicationAnalysisDigest(assets, params) {
		progress("素材未变化，复用已保存的视频分析，重新规划分段", 75)
		planningCfg, err := s.videoReplicationTextConfig(userID, false)
		if err != nil {
			return nil, nil, err
		}
		saved.PlanningModel = planningCfg.TextModel
		return s.planVideoReplicationAuto(ctx, planningCfg, project, params, assets, saved, progress)
	}
	visionCfg, err := s.videoReplicationTextConfig(userID, true)
	if err != nil {
		return nil, nil, err
	}
	if err := s.validateVideoReplicationVisionProtocol(visionCfg); err != nil {
		return nil, nil, err
	}
	if _, _, _, err := s.videoReplicationInputBudget(visionCfg, len(videos)); err != nil {
		return nil, nil, err
	}
	visionCfg.TextTimeout = 5 * time.Minute

	// 第二步：ffprobe/ffmpeg 解析每个参考视频。
	ffmpegBin, err := renderFfmpegBinary()
	if err != nil {
		return nil, nil, err
	}
	analysis := &VideoReplicationAnalysis{FFmpegSceneMode: fmt.Sprintf("ffmpeg scene>%.2f", videoReplicationSceneThreshold)}
	frames := []videoReplicationFrame{}
	fullVideos := make([]string, 0, len(videos))
	inlineMedia := make([]videoReplicationInlineMedia, 0, len(videos))
	identity := lease.Format("20060102150405")
	for videoIndex, video := range videos {
		progress(fmt.Sprintf("解析参考视频 %d/%d：镜头检测与关键帧", videoIndex+1, len(videos)), 8+videoIndex*20/len(videos))
		item := VideoReplicationVideoAnalysis{AssetID: video.ID, Name: video.Label, Primary: video.IsPrimary}
		err := s.withVideoReplicationResourceFile(userID, video.ResourceID, videoReplicationMaxVideoBytes, func(_ *model.Resource, path string) error {
			probe, err := probeVideoReplicationFile(ctx, path)
			if err != nil {
				return err
			}
			// 框选：在原视频（裁剪前）对应时间的画面上画红框，让识图模型说出要替换的目标。
			if videoIndex == 0 && len(params.Regions) > 0 {
				progress("识别你框选的替换目标", 6)
				if videoReplicationProductLocked(params) && (probe.DurationMs <= 0 || params.RegionFrameMs >= probe.DurationMs || (videoReplicationTrimmed(params) && (params.RegionFrameMs < params.TrimStartMs || params.RegionFrameMs >= params.TrimEndMs))) {
					return BadAuthRequest("商品框选画面超出了有效视频区间，请重新框选")
				}
				atMs := min(params.RegionFrameMs, max(0, probe.DurationMs-100))
				if videoReplicationProductLocked(params) {
					atMs = params.RegionFrameMs
				}
				marked := filepath.Join(filepath.Dir(path), "regions.jpg")
				if err := drawVideoReplicationRegions(ctx, ffmpegBin, path, atMs, params.Regions, marked); err != nil {
					return err
				}
				if saved, err := s.saveVideoReplicationFile(userID, marked, video.Label+"-框选目标.jpg", "image", 0, 0, 0, "video-replication-regions:"+video.ID+":"+identity); err == nil {
					analysis.RegionFrameResourceID = saved.ID
				} else if videoReplicationProductLocked(params) {
					return fmt.Errorf("保存商品框选定位图失败：%w", err)
				}
				analysis.RegionTarget, err = s.describeVideoReplicationRegions(ctx, visionCfg, projectID, marked, params)
				if err != nil {
					return err
				}
			}
			// 裁剪：后续镜头检测、视频理解、音轨与分段都只用选定的这一段。
			if videoIndex == 0 {
				params = replicationAnalyzedInterval(params, assets)
			}
			if videoIndex == 0 && videoReplicationTrimmed(params) && (params.TrimStartMs > 0 || params.TrimEndMs < probe.DurationMs) {
				progress("按你选的区间裁剪参考视频", 7)
				end := params.TrimEndMs
				if probe.DurationMs > 0 && end > probe.DurationMs {
					end = probe.DurationMs
				}
				if end-params.TrimStartMs < videoReplicationMinDurationMs-videoReplicationDurationSlackMs {
					return BadAuthRequest("裁剪后的参考视频不足 4 秒，请重新裁剪")
				}
				trimmed, err := trimVideoReplicationFile(ctx, ffmpegBin, path, params.TrimStartMs, end)
				if err != nil {
					return err
				}
				path = trimmed
				if probe, err = probeVideoReplicationFile(ctx, path); err != nil {
					return err
				}
			}
			if videoIndex == 0 && fixedReplicationDuration(params) && params.TargetSeconds > 0 {
				if probe.DurationMs+videoReplicationDurationSlackMs < int64(params.TargetSeconds)*1000 {
					return BadAuthRequest("参考视频时长与登记不符，请重新上传")
				}
				probe.DurationMs = int64(params.TargetSeconds) * 1000
			}
			if err := validateVideoReplicationDurationLimit(probe.DurationMs, videoReplicationMaxReferenceSeconds(setting)); err != nil {
				return err
			}
			item.DurationMs, item.Width, item.Height, item.FPS, item.HasAudio = probe.DurationMs, probe.Width, probe.Height, probe.FPS, probe.HasAudio
			progress(fmt.Sprintf("准备完整视频与音轨 %d/%d", videoIndex+1, len(videos)), 10+videoIndex*20/len(videos))
			fullVideo, err := s.prepareVideoReplicationVisionInput(ctx, visionCfg, userID, projectID, identity+":"+video.ID, ffmpegBin, path, probe, len(videos))
			if err != nil {
				return err
			}
			fullVideos = append(fullVideos, fullVideo)
			cuts, err := detectVideoReplicationCuts(ctx, ffmpegBin, path)
			if err != nil {
				return err
			}
			item.CutCount = len(cuts)
			spans := videoReplicationSpans(cuts, probe.DurationMs)
			frameBudget := 2
			if videoIndex == 0 {
				frameBudget = videoReplicationVisionFrameLimit - 2*(len(videos)-1)
			}
			for shotIndex, span := range spans {
				shot := VideoReplicationSourceShot{Index: shotIndex, StartMs: span.StartMs, EndMs: span.EndMs}
				output := filepath.Join(filepath.Dir(path), fmt.Sprintf("frame-%02d.jpg", shotIndex))
				if err := extractVideoReplicationFrame(ctx, ffmpegBin, path, (span.StartMs+span.EndMs)/2, output); err != nil {
					return err
				}
				saved, err := s.saveVideoReplicationFile(userID, output, fmt.Sprintf("%s-镜头%02d.jpg", video.Label, shotIndex+1), "image", 0, 0, 0, "video-replication-frame:"+video.ID+":"+identity+":"+fmt.Sprint(shotIndex))
				if err != nil {
					return err
				}
				shot.KeyframeResourceID = saved.ID
				if shotIndex < frameBudget || shotIndex == len(spans)-1 && len(frames) < videoReplicationVisionFrameLimit {
					data, err := os.ReadFile(output)
					if err != nil {
						return err
					}
					frames = append(frames, videoReplicationFrame{Ref: fmt.Sprintf("V%d-S%d", videoIndex+1, shotIndex+1), DataURL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)})
				}
				item.Shots = append(item.Shots, shot)
			}
			if probe.HasAudio {
				audioPath := filepath.Join(filepath.Dir(path), "audio.m4a")
				if err := extractVideoReplicationAudio(ctx, ffmpegBin, path, audioPath); err == nil {
					if saved, err := s.saveVideoReplicationFile(userID, audioPath, video.Label+"-音轨.m4a", "audio", 0, 0, probe.DurationMs, "video-replication-audio:"+video.ID+":"+identity); err == nil {
						item.AudioResourceID = saved.ID
					}
				}
			}
			// 一键生成默认不做语音识别：成片沿用参考视频原音轨或静音时用不到台词。
			// 先分析再生成（ConfirmFirst）要给出台词时间轴与声音处理建议；替换音频要让人物用参考音色说原台词，都需要识别。
			if videoIndex == 0 && (videoReplicationNeedsTranscript(params) || videoReplicationAdaptVoice(project.VideoType, params, project.Prompt)) {
				progress("提取口播与旁白（ASR）", 30)
				if setting.asrVisionMode() && visionCfg.TextProvider != nil && qwenOmniChatVideo(*visionCfg.TextProvider) && len(fullVideos) > 0 && probe.HasAudio {
					transcriber, _ := s.replicationDictation(visionCfg, setting.ASR.Language, projectID, fullVideos[0], probe.DurationMs)
					analysis.Voice = videoReplicationTranscribedVoice(ctx, transcriber, "")
				} else {
					transcriber, unavailable := s.videoReplicationTranscriberFor(userID)
					analysis.Voice = transcribeVideoReplicationAudio(ctx, path, probe, transcriber, unavailable)
				}
			}
			return nil
		})
		if err != nil {
			return nil, nil, fmt.Errorf("%s 解析失败：%w", video.Label, err)
		}
		analysis.Videos = append(analysis.Videos, item)
	}
	if len(frames) > videoReplicationVisionFrameLimit {
		frames = frames[:videoReplicationVisionFrameLimit]
	}

	// 第三步 + 第四步：并发执行「视频理解」与「商品/模特/背景素材建档」，显著缩短分析耗时。
	progress("AI 理解完整视频、动作、声音、字幕与上传素材", 35)
	analysis.VisionModel = visionCfg.TextModel
	needProfile := params.Viral == nil && len(products)+len(models)+len(backgrounds) > 0
	var (
		profileAnalysis VideoReplicationAnalysis
		profileErr      error
		profileWG       sync.WaitGroup
	)
	if needProfile {
		profileWG.Add(1)
		go func() {
			defer profileWG.Done()
			profileErr = s.profileVideoReplicationAssets(ctx, visionCfg, userID, projectID, &profileAnalysis, products, models, params.ProductName, backgrounds...)
		}()
	}
	understandErr := s.understandVideoReplicationShots(ctx, visionCfg, projectID, analysis, frames, inlineMedia, fullVideos, params.Viral != nil, replicationSkillText(project.VideoType, params, "inspect"))
	profileWG.Wait()
	if understandErr != nil {
		return nil, nil, fmt.Errorf("视频理解失败：%w", understandErr)
	}
	if params.Viral != nil {
		return analysis, &VideoReplicationStoryboard{}, nil
	}
	if needProfile {
		if profileErr != nil {
			return nil, nil, fmt.Errorf("上传素材识别失败：%w", profileErr)
		}
		analysis.Product = profileAnalysis.Product
		analysis.Model = profileAnalysis.Model
		analysis.Background = profileAnalysis.Background
		analysis.Materials = profileAnalysis.Materials
		for _, photo := range models {
			if photo.whiteFaceReference {
				analysis.FaceReferenceResourceIDs = append(analysis.FaceReferenceResourceIDs, photo.ResourceID)
			}
		}
		if len(products) > 0 && analysis.Product == nil {
			return nil, nil, BadAuthRequest("未能从商品主图中确认商品本体，请补充清晰的实物图。包装图和参数表会分别使用。")
		}
	}

	// 第五步：策划模型重构原创分镜。
	progress("AI 重构原创分镜", 75)
	planningCfg, err := s.videoReplicationTextConfig(userID, false)
	if err != nil {
		return nil, nil, err
	}
	analysis.PlanningModel = planningCfg.TextModel
	analysis.MediaDigest = videoReplicationAnalysisDigest(assets, params)
	// Use the same source-timed plan for manual product projects without
	// enabling automatic submission in the saved project.
	if !params.Auto && replicationPhysicalRequired(project.VideoType, params) {
		params.Auto, params.ConfirmFirst = true, true
	}
	if params.Auto {
		return s.planVideoReplicationAuto(ctx, planningCfg, project, params, assets, analysis, progress)
	}
	storyboard, err := s.planVideoReplicationStoryboard(ctx, planningCfg, project, params, assets, analysis)
	if err != nil {
		return nil, nil, fmt.Errorf("分镜重构失败：%w", err)
	}
	progress("Agent 推荐说话人音色", 92)
	analysis.voiceCast = s.recommendVideoReplicationVoices(ctx, planningCfg, project, assets, analysis, storyboard)
	analysis.AnalyzedAt = time.Now()
	return analysis, storyboard, nil
}

func (s *Service) understandVideoReplicationShots(ctx context.Context, cfg ecommerceProviderConfig, projectID string, analysis *VideoReplicationAnalysis, frames []videoReplicationFrame, inlineMedia []videoReplicationInlineMedia, fullVideos []string, requireCreativeBrief bool, skills ...string) error {
	type timing struct {
		Ref      string  `json:"ref"`
		Video    string  `json:"video"`
		Primary  bool    `json:"primary"`
		StartSec float64 `json:"startSec"`
		EndSec   float64 `json:"endSec"`
		HasImage bool    `json:"hasImage"`
	}
	withImage := map[string]bool{}
	imageOrder := make([]string, 0, len(frames))
	for _, frame := range frames {
		withImage[frame.Ref] = true
		imageOrder = append(imageOrder, frame.Ref)
	}
	timings := []timing{}
	for videoIndex, video := range analysis.Videos {
		for _, shot := range video.Shots {
			ref := fmt.Sprintf("V%d-S%d", videoIndex+1, shot.Index+1)
			timings = append(timings, timing{Ref: ref, Video: video.Name, Primary: video.Primary, StartSec: math.Round(float64(shot.StartMs)/100) / 10, EndSec: math.Round(float64(shot.EndMs)/100) / 10, HasImage: withImage[ref]})
		}
	}
	timingJSON, _ := json.Marshal(timings)
	transcript := "没有可用的语音识别结果"
	if analysis.Voice != nil {
		switch {
		case !analysis.Voice.HasAudio:
			transcript = "参考视频没有音轨"
		case analysis.Voice.ASRAvailable && len(analysis.Voice.Segments) > 0:
			parts := []string{}
			for _, segment := range analysis.Voice.Segments {
				parts = append(parts, fmt.Sprintf("[%.1f-%.1fs]%s", float64(segment.StartMs)/1000, float64(segment.EndMs)/1000, strings.TrimSpace(segment.Text)))
			}
			transcript = clipText(strings.Join(parts, " "), 3000)
		case analysis.Voice.ASRAvailable:
			transcript = "语音识别未发现人声台词"
		}
	}
	system := "你是资深广告片导演与分镜师。请实际观看提供的完整视频并聆听音轨，按时间顺序分析动作、运镜、场景、字幕和声音，输出严格 JSON。不识别或猜测真实人物身份。不确定的细节明确写无法判断。"
	system += videoReplicationDeliveryAnalysisRule
	if len(skills) > 0 && skills[0] != "" {
		system += "\n本轮只分析原片，在对应镜头的已有字段标注这些可见事实，禁止猜测尚未提供的新品信息。\n" + skills[0]
		system += "\n每个 shots 项另写 productEffect，记录商品实际演示的主要可见输出：projection（投出成像）、light（仅亮灯或光束）、spray（喷射）、display（屏幕内容）、motion（驱动运动），没有或看不清则留空。productDisplay 按时间记录触发、正背侧、出口朝向、落点、图案运动及人物互动，区分点亮和出现投影图案的时刻。环境光、阴影、仅印在包装上的演示图不算。"
	}
	prompt := fmt.Sprintf(`附件按 V1、V2 顺序提供完整参考视频（保留原有音轨），请完整理解时间线。以下是 ffmpeg 检测得到的镜头时间，仅用于对齐 ref；界面预览帧索引为 %s，预览帧不代替视频输入。
镜头列表：%s
主参考视频语音识别（带时间戳）：%s
请输出 JSON：
{"overall":{"scenes":"场景数量与概括","people":"出镜人物数量","products":"出现的商品数量","voiceType":"on_camera(人物对镜口播)/narration(画外旁白)/dialogue(多人对话)/music(纯背景音乐)/silent(无声)/unknown 之一，结合语音文本与画面中人物是否对镜说话判断","speakerCount":"说话人数推断","music":"背景音乐判断","soundEffects":"音效判断","marketing":"营销结构（如 痛点-卖点-证明-行动号召）","speakers":[{"id":"S1","label":"说话人称呼，如 出镜女主播 / 画外旁白","gender":"男/女/不确定","age":"年龄段","tone":"语气语速","onCamera":true}]},
"summary":{`+viralCreativeSchema+`,"structure":"整体镜头结构与叙事顺序","rhythm":"节奏（慢/中/快及依据）","editingPace":"剪辑节奏与平均镜头时长","style":"视觉风格","mood":"氛围","hook":"开场钩子","subtitles":"字幕形式与内容概括，没有则写无","voiceover":"口播/旁白推断，无法判断写无法判断"},
"shots":[{"ref":"V1-S1","shotSize":"景别","camera":"运镜","scene":"场景","action":"主体动作","personAction":"人物动作与表情神态（如微笑、眨眼、看向镜头、开口说话），无人物写无","productDisplay":"商品外形和可见结构、开口与连接点、软硬材质；按时间写手如何操作、物体如何接合及松手后的支撑或运动，明确遮挡和不可见部分，不猜测功能","lighting":"光线","composition":"构图","subtitle":"画面字幕原文，没有写空串","voiceover":"这个镜头时间段内音轨里人物说出的台词原文（逐字听写，不改写、不总结；背景音乐歌词不算），没有人声写空串"}],
"recommendation":{"camera":"推荐运镜（一句话）","rhythm":"慢节奏/正常/快速/跟随参考视频 之一","lighting":"自然光/柔光/电影光/商业棚拍 之一或组合","mood":"推荐氛围（一句话）"}}
shots 必须包含所有镜头，按视频时间线实际观察动作、运镜、声音与字幕，不要从静态图片猜测。`, strings.Join(imageOrder, "、"), string(timingJSON), transcript)
	prompt += `
每个 shots 条目另填 speechDetected 布尔值。仅当本镜头清楚有说话或旁白时为 true，即使听不清具体台词也要标出。音乐、歌词、文字贴纸和无声口型不算。
在 summary 中增加 delivery：{"mode":"livestream/review/explanation/unknown 之一","pace":"实际听到的快慢变化","pauses":"停顿、换气与展示时机","emphasis":"重音落点与语调变化，不抄旧优惠词","interaction":"观众互动与表情手势的配合","evidence":"原视频时间区间和可听见的判断依据"}；每个 shots 项增加 speechDelivery，描述该镜头内的局部声音表达节奏，无人声留空。`
	var result struct {
		Summary        VideoReplicationSummary `json:"summary"`
		Shots          []map[string]any        `json:"shots"`
		Recommendation VideoReplicationRecommendation
	}
	var raw map[string]any
	if len(skills) > 0 && skills[0] != "" {
		prompt += "\n仅在实物清晰可辨时给每项 shots 写 sourceView，表示相机看到商品的面，取正面/背面/左侧/右侧/斜前/斜后/俯视/仰视/转动/局部/对称/多向之一。方向变化写转动，在 productDisplay 写清起止朝向（例如俯视开箱，托起转向镜头见正面）。同时多件方向不同写多向。不明确留空。productDisplay 分别记录支撑、接触位置、活动部件和动作结束状态。若可见按键触发光束，记录发生时刻，格式为约N秒按下，N 为原片起算的秒数，看不清时间就省略。"
		prompt = strings.Replace(prompt, `"productDisplay":"商品外形`, `"productEffect":"light/projection/spray/display/motion 或空串，仅写一个代码，光束未成像写 light","projectionView":"只看原片光轴，向画面纵深投射写 away，向相机写 toward，向画面左或右写 left 或 right，不明或无投影留空。composition 写机身、出口、投影中心的相对方位和远近","productDisplay":"商品外形`, 1)
	}
	if len(skills) > 0 && skills[0] != "" {
		prompt += "\n仅当整个镜头是固定机位、前景底部唯一一台投影设备背向相机静置、首中尾都在同一位置且无人手或其他遮挡时，给这一项 shots 补充 projectorBox：[左,上,右,下] 四个整数，画面左上角为0,0，右下角为1000,1000。只紧贴实物机身，排除光束、投影内容和人物。camera 写固定机位，productDisplay 写明投影设备、静置及前景底部位置。任一条件无法确认就省略此框。"
	}
	const observationRule = "只按附件观察参考片的题材和画风。看不到年代线索时把年代写入 uncertainty，不编造年代。evidence 至少一条具体观察，video 从 1 开始，start/end 用该片段内的秒数。"
	prompt += "\n" + observationRule
	if len(fullVideos) == 0 || len(inlineMedia) > 0 {
		return fmt.Errorf("需要完整视频输入，关键帧不能替代视频理解")
	}
	// A timed-out provider request may already be billable; the user owns retries.
	call := func(question string, out any) error {
		return s.videoReplicationChatJSON(ctx, cfg, "vision", projectID, system, question, nil, fullVideos, out)
	}
	err := call(prompt, &raw)
	if err != nil {
		return err
	}
	encoded, _ := json.Marshal(raw)
	_ = json.Unmarshal(encoded, &result)
	if recommendation, ok := raw["recommendation"].(map[string]any); ok {
		result.Recommendation = VideoReplicationRecommendation{Camera: stringValue(recommendation["camera"]), Rhythm: stringValue(recommendation["rhythm"]), Lighting: stringValue(recommendation["lighting"]), Mood: stringValue(recommendation["mood"])}
	}
	if len(result.Shots) == 0 {
		return fmt.Errorf("模型未返回镜头拆解")
	}
	if requireCreativeBrief {
		normalizeViralCreativeBrief(result.Summary.CreativeBrief)
		if err := validateViralReferenceBrief(result.Summary.CreativeBrief, analysis.Videos); err != nil {
			var retry struct {
				CreativeBrief *ViralCreativeBrief `json:"creativeBrief"`
			}
			request := "前一次参考片档案未通过校验：" + err.Error() + "。请重新观察相同附件，仅输出 {" + viralCreativeSchema + "}。" + observationRule + "\n镜头时间范围：" + string(timingJSON)
			if err := call(request, &retry); err != nil {
				return fmt.Errorf("补充识别参考片题材与画风：%w", err)
			}
			normalizeViralCreativeBrief(retry.CreativeBrief)
			if err := validateViralReferenceBrief(retry.CreativeBrief, analysis.Videos); err != nil {
				return err
			}
			result.Summary.CreativeBrief = retry.CreativeBrief
		}
	}
	byRef := map[string]map[string]any{}
	for _, shot := range result.Shots {
		byRef[strings.ToUpper(strings.TrimSpace(stringValue(shot["ref"])))] = shot
	}
	for videoIndex := range analysis.Videos {
		for shotIndex := range analysis.Videos[videoIndex].Shots {
			shot := &analysis.Videos[videoIndex].Shots[shotIndex]
			detail := byRef[fmt.Sprintf("V%d-S%d", videoIndex+1, shot.Index+1)]
			if detail == nil {
				continue
			}
			shot.ShotSize, shot.Camera, shot.Scene, shot.Action = stringValue(detail["shotSize"]), stringValue(detail["camera"]), stringValue(detail["scene"]), stringValue(detail["action"])
			shot.PersonAction, shot.ProductDisplay, shot.Lighting, shot.Composition = stringValue(detail["personAction"]), stringValue(detail["productDisplay"]), stringValue(detail["lighting"]), stringValue(detail["composition"])
			shot.ProductEffect = replicationEffectType(stringValue(detail["productEffect"]))
			if len(skills) > 0 && skills[0] != "" {
				shot.ProductEffect = replicationSourceEffect(*shot)
				shot.ProjectionView = stringValue(detail["projectionView"])
				shot.ProjectionView = replicationProjectionView(*shot)
				shot.ProjectorBox = replicationNormalizedBox(detail["projectorBox"])
				shot.SourceView = replicationView(stringValue(detail["sourceView"]))
			}
			shot.Subtitle, shot.Voiceover = stringValue(detail["subtitle"]), stringValue(detail["voiceover"])
			shot.SpeechDetected, _ = detail["speechDetected"].(bool)
			shot.SpeechDelivery = videoReplicationClipRunes(strings.TrimSpace(stringValue(detail["speechDelivery"])), 300)
		}
	}
	analysis.Summary = result.Summary
	analysis.Recommendation = result.Recommendation
	shotCount := 0
	for _, video := range analysis.Videos {
		shotCount += len(video.Shots)
	}
	analysis.Counts.Shots = shotCount
	if overall, ok := raw["overall"].(map[string]any); ok {
		analysis.Counts.Scenes, analysis.Counts.People, analysis.Counts.Products = stringValue(overall["scenes"]), stringValue(overall["people"]), stringValue(overall["products"])
		analysis.Marketing = stringValue(overall["marketing"])
		if analysis.Voice == nil {
			analysis.Voice = &VideoReplicationVoice{Type: "unknown"}
		}
		analysis.Voice.Music, analysis.Voice.SoundEffects, analysis.Voice.SpeakerCount = stringValue(overall["music"]), stringValue(overall["soundEffects"]), stringValue(overall["speakerCount"])
		if speakers, ok := overall["speakers"].([]any); ok {
			for index, item := range speakers {
				speaker, _ := item.(map[string]any)
				if speaker == nil || index >= 8 {
					continue
				}
				onCamera, _ := speaker["onCamera"].(bool)
				analysis.Voice.Speakers = append(analysis.Voice.Speakers, VideoReplicationSpeaker{ID: clipText(firstNonEmpty(stringValue(speaker["id"]), fmt.Sprintf("S%d", index+1)), 24), Label: clipText(stringValue(speaker["label"]), 30), Gender: clipText(stringValue(speaker["gender"]), 8), Age: clipText(stringValue(speaker["age"]), 16), Tone: clipText(stringValue(speaker["tone"]), 40), OnCamera: onCamera})
			}
		}
		// 无音轨不推断口播。听写为空但完整视频检测到讲话时，保留冲突，交给逐镜听写和缺词校验。
		if analysis.Voice.HasAudio && (analysis.Voice.Type != "music" || analysis.Voice.ASRAvailable && len(analysis.Voice.Segments) == 0) {
			switch kind := strings.TrimSpace(stringValue(overall["voiceType"])); kind {
			case "on_camera", "narration", "dialogue", "music", "silent":
				analysis.Voice.Type = kind
			}
		}
	}
	if analysis.Voice != nil {
		analysis.Voice.TypeLabel = videoReplicationVoiceLabel(analysis.Voice.Type)
		analysis.Voice.LipSyncNeeded = analysis.Voice.Type == "on_camera" || analysis.Voice.Type == "dialogue"
	}
	if len(analysis.Videos) > 0 {
		primary := analysis.Videos[0]
		analysis.Recommendation.Seconds = int(math.Round(float64(primary.DurationMs) / 1000))
		analysis.Recommendation.Ratio = videoReplicationRatioName(primary.Width, primary.Height)
	}
	return nil
}

func videoReplicationRatioName(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	value := float64(width) / float64(height)
	best, bestDiff := "", math.MaxFloat64
	for name, ratio := range map[string]float64{"9:16": 9.0 / 16, "3:4": 0.75, "1:1": 1, "4:3": 4.0 / 3, "16:9": 16.0 / 9} {
		if diff := math.Abs(value - ratio); diff < bestDiff {
			best, bestDiff = name, diff
		}
	}
	return best
}

func videoReplicationMaterialPrompt(item VideoReplicationAssetView, productName string) string {
	if item.whiteFaceReference {
		return `本张是换脸专用的白底人脸参考。只描述可见的五官、脸型和肤色。白色是裁剪底色，忽略发型、服装、环境、光线及图中文字。看不清的细节不推测。
只输出 JSON {"model":{"appearance":"可见的面部特征","consistency":"不同角度下需保持一致的面部特征"}}`
	}
	prompt := fmt.Sprintf(`附带图片依次是：%s。商品图片是同一商品的不同角度/细节/场景；服饰图片是要换穿的服装；模特图片与人脸照片是同一人物形象的参考。
请输出 JSON：
{"product":{"category":"品类","appearance":"整体外观","structure":"结构与形态","colors":"主色与配色","material":"材质质感","details":"必须保留的细节（logo 位置、纹理、按钮、包装文字区域等）","sellingPoints":["可视化卖点"],"deliveryTone":"根据这件新商品选择自然的口语情绪、重音与停顿，例如食品的品尝分享或服饰的试穿讲解；这是表演建议，不推断功效或成分"},
"model":{"appearance":"外观气质","hair":"发型发色","outfit":"服装","framing":"照片中呈现的身体范围（正面/侧面/半身/全身）","consistency":"生成时需保持一致的要点"}}
没有商品图片时 product 为 null；没有模特图片时 model 为 null。`, item.Label+"（"+item.Category+"）")
	prompt += "\n本次只读取这一张素材，请同时记录用户所选的素材用途及图中实际可见内容。细节/参数/包装图描述可见资料，不把包装当成商品。商品图中的纸箱、桌面、背景和环境光晕/投影不属于商品本体，请勿写进商品外观或发光属性。背景图请输出 background 对象（environment、perspective、lighting、ground、occlusion、people、consistency），说明环境、透视、光向、地面、遮挡及需要排除的人物；不要将背景中的人物当作人物参考。看不清的细节明确写无法判断，不补造。"
	prompt += "\n" + replicationMaterialInstructions(item.Category)
	if productName != "" && item.Category == model.VideoReplicationAssetProductImage {
		prompt += "\n" + videoReplicationProductNameRule(productName)
	}
	return prompt
}

func (s *Service) profileVideoReplicationMaterial(ctx context.Context, cfg ecommerceProviderConfig, userID, projectID string, analysis *VideoReplicationAnalysis, item VideoReplicationAssetView, productName string) error {
	if cfg.TextProvider != nil && cfg.TextProvider.CapabilityConfig != nil && cfg.TextProvider.CapabilityConfig.Text != nil && cfg.TextProvider.CapabilityConfig.Text.References.MaxImages < 1 {
		return BadAuthRequest("当前理解模型不支持图片，请在后台配置支持素材图片的模型")
	}
	image, err := s.videoReplicationImageDataURL(ctx, userID, item.ResourceID)
	if err != nil {
		return fmt.Errorf("%s：%w", item.Label, err)
	}
	system := "你是电商视觉策划。只描述图片中可见的外观信息，输出严格 JSON。不识别、不猜测真实人物身份、姓名、年龄或民族。"
	prompt := videoReplicationMaterialPrompt(item, productName)
	cfg.TextThinkingLevel = ThinkingLevelOff
	cfg.TextOutputTokens = 1400
	var result struct {
		Product    map[string]any `json:"product"`
		Model      map[string]any `json:"model"`
		Background map[string]any `json:"background"`
	}
	if err := s.videoReplicationChatJSON(ctx, cfg, "profile", projectID, system, prompt, []string{image}, nil, &result); err != nil {
		return err
	}
	var profile map[string]any
	switch item.Category {
	case model.VideoReplicationAssetFaceImage, model.VideoReplicationAssetModelImage:
		profile = result.Model
		if analysis.Model == nil {
			analysis.Model = profile
		}
	case model.VideoReplicationAssetBackgroundImage:
		profile = result.Background
		if analysis.Background == nil {
			analysis.Background = profile
		}
	default:
		profile = result.Product
		if profile != nil && productName != "" && (item.Category == model.VideoReplicationAssetProductImage || item.Category == model.VideoReplicationAssetApparelImage) {
			profile["name"] = productName
		}
		if analysis.Product == nil && (item.Category == model.VideoReplicationAssetProductImage || item.Category == model.VideoReplicationAssetApparelImage) && profile["visualRole"] != "packaging" && profile["visualRole"] != "card" {
			analysis.Product = profile
		}
	}
	if materialEvidence(profile) == "" {
		return fmt.Errorf("%s 未返回可用的素材理解结果", item.Label)
	}
	raw, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	if err := s.repo.UpdateVideoReplicationAssetProfile(item.ID, string(raw)); err != nil {
		return err
	}
	analysis.Materials = append(analysis.Materials, VideoReplicationMaterialProfile{AssetID: item.ID, Category: item.Category, Profile: profile})
	return nil
}

func videoReplicationTypeBrief(videoType string) string {
	briefs := map[string]string{
		VideoReplicationTypeProduct:    "替换商品：以用户商品图片为参考替换原视频商品，保持商品外观、结构和颜色。",
		VideoReplicationTypeModel:      "替换模特：以用户模特图片为人物参考，把原视频人物替换为用户模特，保持外观、发型与身份一致。",
		VideoReplicationTypeApparel:    "替换服饰：以用户服饰图片为参考，人物换穿该服装，保持款式、颜色与细节，保留合理的人物动作和场景。",
		VideoReplicationTypeFace:       "替换人脸：以用户已授权的人脸照片作为人物身份参考，尽量保持面部一致。",
		VideoReplicationTypeBackground: "换背景：保留原视频的人物、商品、动作与运镜，只把场景与背景换成用户背景图中的环境，光线与透视要和新背景匹配。",
	}
	parts := []string{}
	for _, target := range videoReplicationTargets(videoType) {
		parts = append(parts, briefs[target])
	}
	if len(parts) == 0 {
		return "不替换商品或人物：保留参考视频的镜头结构与节奏，按用户的创作描述重新生成。"
	}
	return strings.Join(parts, " ")
}

func (s *Service) planVideoReplicationStoryboard(ctx context.Context, cfg ecommerceProviderConfig, project *model.VideoReplicationProject, params VideoReplicationParameters, assets []model.VideoReplicationAsset, analysis *VideoReplicationAnalysis) (*VideoReplicationStoryboard, error) {
	target := params.TargetSeconds
	if target <= 0 && len(analysis.Videos) > 0 {
		target = int(math.Round(float64(analysis.Videos[0].DurationMs) / 1000))
	}
	if target <= 0 {
		target = 10
	}
	brief := map[string]any{
		"referenceAnalysis": analysis.Videos, "allMaterialProfiles": analysis.Materials, "summary": analysis.Summary, "product": analysis.Product, "productName": params.ProductName, "model": analysis.Model, "voice": analysis.Voice,
		"videoType": videoReplicationTypeBrief(project.VideoType), "userBrief": videoReplicationReadablePrompt(project.Prompt, assets),
		"targetSeconds": target, "allowedShotSeconds": params.ShotSeconds, "ratio": params.Ratio,
		"preferences": map[string]string{"camera": params.Camera, "rhythm": params.Rhythm, "lighting": params.Lighting, "mood": params.Mood},
	}
	contextJSON, _ := json.Marshal(brief)
	knowledge := replicationSkillKnowledge(s.videoReplicationKnowledgeFor(params), params)
	system := "你是商业广告导演。根据参考视频的镜头结构与节奏，为用户的商品重新设计一条原创广告分镜。只借鉴镜头语言（景别、运镜、节奏、构图、光线），不得照搬参考视频中的品牌、文案、人物身份或受版权保护的内容。输出严格 JSON。" + videoReplicationKnowledgeSystem(knowledge) + replicationSkillPlanning(project.VideoType, params)
	if videoReplicationHasTarget(project.VideoType, VideoReplicationTypeProduct) && replacementRequired(project.VideoType, params) {
		system += "\n逐镜对应 productEffect 与 productDisplay，保持原机位、整件朝向、触发和互动。说明新品出口如何对准原作用面、如何呈现与新品主题相符的动态结果，保留同用途功能演示。" + replicationProjectionTheme(params, string(contextJSON))
	}
	prompt := fmt.Sprintf(`创作上下文（JSON）：%s
要求：
1. 主参考视频（primary=true）决定镜头结构与节奏，其他参考视频只作辅助参考。
2. 镜头数 2-%d 个，durationSec 必须取 allowedShotSeconds 中的值（为空时取 4-8 的整数），总时长尽量接近 targetSeconds。
3. 每个镜头的 prompt 是交给图生视频模型的中文画面描述（80-200 字）：写清主体、商品外观要点、动作、景别、运镜、光线、背景与结尾画面；商品外观必须与商品档案一致；有模特档案时描述人物需与模特一致。
4. 用户要求 userBrief 中的 @素材名 指用户上传的素材，必须遵守。
5. subtitle 是可选的短字幕（不超过 16 字）。
6. 参考视频有口播/旁白时（见 referenceAnalysis 与 voice），为对应镜头写 voiceover：按用户商品改写成原创台词，长度适合镜头时长（约每秒 4 字），speaker 填 voice.speakers 中的说话人 id；参考视频无人声且用户没有要求配音时 voiceover 留空。
输出 JSON：{"notes":"整体创意说明（一句话）","shots":[{"title":"镜头标题","durationSec":3,"shotSize":"景别","camera":"运镜","scene":"场景","action":"动作","productFocus":"商品展示重点","lighting":"光线","mood":"氛围","subtitle":"","voiceover":"","speaker":"S1","sourceShot":"借鉴的参考镜头 ref，如 V1-S2","prompt":"画面描述"}]}`, string(contextJSON), videoReplicationMaxShotsOut)
	var storyboard VideoReplicationStoryboard
	if err := s.videoReplicationChatJSON(ctx, cfg, "planning", project.ID, system, prompt, nil, nil, &storyboard); err != nil {
		return nil, err
	}
	if knowledge != nil {
		storyboard.Knowledge, storyboard.KnowledgeID = knowledge.Name, knowledge.ID
	}
	normalized, err := normalizeVideoReplicationStoryboard(storyboard, params.ShotSeconds)
	if err != nil {
		return nil, fmt.Errorf("模型返回的分镜不可用：%w", err)
	}
	return &normalized, nil
}
