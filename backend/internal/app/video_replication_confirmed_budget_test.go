package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func confirmedBudgetFixture(t *testing.T, shots int, budget float64) (*Service, *gorm.DB, *model.VideoReplicationProject, *VideoReplicationPlan) {
	t.Helper()
	s, db, _ := agentMediaFixture(t)
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"videoWorkbenchEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.VideoReplicationProject{}, &model.VideoReplicationAsset{}, &model.VideoReplicationShotRun{}, &model.VideoReplicationOutput{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", "user").Update("available_microcredits", 100_000_000).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-tier").Update("unit_price_microcredits", 1_000_000).Error; err != nil {
		t.Fatal(err)
	}
	params := VideoReplicationParameters{ChannelID: "channel", Model: "seedance-test", ReferenceMode: "reference", MaxReferenceImages: 2, ShotSeconds: []int{5}, Ratio: "16:9", Resolution: "720p"}
	board := VideoReplicationStoryboard{}
	for i := 0; i < shots; i++ {
		board.Shots = append(board.Shots, VideoReplicationShot{ID: fmt.Sprintf("shot_%d", i), DurationSec: 5, Prompt: "展示商品", Voiceover: "看看这款商品。"})
	}
	rawParams, _ := json.Marshal(params)
	rawBoard, _ := json.Marshal(board)
	p := &model.VideoReplicationProject{ID: newID(), UserID: "user", VideoType: VideoReplicationTypeProduct, Status: model.VideoReplicationStatusAnalyzed, ParametersJSON: string(rawParams), StoryboardJSON: string(rawBoard), StoryboardRevision: 1}
	if err := s.repo.CreateVideoReplicationProject(p); err != nil {
		t.Fatal(err)
	}
	for _, a := range []model.VideoReplicationAsset{
		{ID: newID(), ProjectID: p.ID, UserID: p.UserID, Category: model.VideoReplicationAssetReferenceVideo, ResourceID: "ref-video", DurationMs: int64(shots) * 5000, IsPrimary: true},
		{ID: newID(), ProjectID: p.ID, UserID: p.UserID, Category: model.VideoReplicationAssetProductImage, ResourceID: "ref-one", IsPrimary: true},
	} {
		if err := s.repo.CreateVideoReplicationAsset(&a); err != nil {
			t.Fatal(err)
		}
	}
	refreshVideoReplicationPhysicalFixture(t, s, p)
	plan, err := buildVideoReplicationPlan(p, VideoReplicationPlanInput{Strategy: VideoReplicationStrategySegmented, AudioMode: videoReplicationAudioMute, BudgetCredits: budget, EstimatedCredits: 0})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, p, plan
}

func assertConfirmedBudgetCharges(t *testing.T, db *gorm.DB, want int64, count int) {
	t.Helper()
	var orders []model.BillingOrder
	if err := db.Where("user_id = ? AND status <> ?", "user", model.BillingStatusRefunded).Find(&orders).Error; err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, o := range orders {
		total += o.AmountMicrocredits
		if !o.ChargeLimitSet || o.ChargeLimitMicrocredits != o.AmountMicrocredits {
			t.Fatalf("missing durable quote ceiling: %+v", o)
		}
	}
	if total != want || len(orders) != count {
		t.Fatalf("charges=%d orders=%d, want %d/%d", total, len(orders), want, count)
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "user").Error; err != nil {
		t.Fatal(err)
	}
	if account.ReservedMicrocredits != want || account.AvailableMicrocredits != 100_000_000-want {
		t.Fatalf("unexpected account: %+v", account)
	}
}

func TestVideoReplicationStaleStructureStopsBeforeCharging(t *testing.T) {
	s, db, p, plan := confirmedBudgetFixture(t, 1, 5)
	p.AnalysisJSON = ""
	n, _, err := s.submitVideoReplication(p, plan, "stale-structure", nil, false, "")
	if err == nil || !strings.Contains(err.Error(), "重新分析") || n != 0 || len(videoReplicationRunsByShot(t, s, p)) != 0 {
		t.Fatalf("legacy analysis should stop before submission, submitted=%d err=%v", n, err)
	}
	assertConfirmedBudgetCharges(t, db, 0, 0)
}

func TestVideoReplicationConfirmedBudgetZeroEstimateCannotOvercharge(t *testing.T) {
	for _, strategy := range []string{VideoReplicationStrategyNative, VideoReplicationStrategySegmented} {
		t.Run(strategy, func(t *testing.T) {
			s, db, p, plan := confirmedBudgetFixture(t, 1, 4)
			plan.Strategy = strategy
			n, failure, err := s.submitVideoReplication(p, plan, "budget-zero-estimate", nil, false, "")
			if err != nil || n != 0 || !strings.Contains(failure, "预算") {
				t.Fatalf("submitted=%d failure=%q err=%v", n, failure, err)
			}
			assertConfirmedBudgetCharges(t, db, 0, 0)
			saved, _ := s.repo.VideoReplicationProject(p.UserID, p.ID)
			if !saved.Paused {
				t.Fatal("over-budget project must pause")
			}
		})
	}
}

func TestVideoReplicationConfirmedBudgetBatchUsesActualReservations(t *testing.T) {
	s, db, p, plan := confirmedBudgetFixture(t, 3, 10)
	n, failure, err := s.submitVideoReplication(p, plan, "budget-batch", nil, false, "")
	if err != nil || n != 2 || !strings.Contains(failure, "预算") {
		t.Fatalf("submitted=%d failure=%q err=%v", n, failure, err)
	}
	assertConfirmedBudgetCharges(t, db, 10_000_000, 2)
	// 价格改变后重新生成仍按当前报价和已有账单检查。
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-tier").Update("unit_price_microcredits", 2_000_000).Error; err != nil {
		t.Fatal(err)
	}
	n, failure, err = s.submitVideoReplication(p, plan, "budget-retry", []string{"shot_2"}, true, "")
	if err != nil || n != 0 || !strings.Contains(failure, "预算") {
		t.Fatalf("retry submitted=%d failure=%q err=%v", n, failure, err)
	}
	assertConfirmedBudgetCharges(t, db, 10_000_000, 2)
}

func TestVideoReplicationConfirmedBudgetCountsTaskBeforeRunWriteback(t *testing.T) {
	s, db, p, plan := confirmedBudgetFixture(t, 2, 5)
	n, _, err := s.submitVideoReplication(p, plan, "budget-interrupted", []string{"shot_0"}, false, "")
	if err != nil || n != 1 {
		t.Fatalf("first task=%d %v", n, err)
	}
	runs, err := s.repo.VideoReplicationRuns(p.UserID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpdateVideoReplicationRun(runs[0].ID, map[string]any{"task_id": ""}); err != nil {
		t.Fatal(err)
	}
	remaining, err := s.videoReplicationRemainingBudget(p, plan)
	if err != nil || remaining == nil || *remaining != 0 {
		t.Fatalf("lost task charge after interrupted writeback: remaining=%v err=%v", remaining, err)
	}
	n, failure, err := s.submitVideoReplication(p, plan, "budget-after-crash", []string{"shot_1"}, false, "")
	if err != nil || n != 0 || !strings.Contains(failure, "预算") {
		t.Fatalf("submitted=%d failure=%q err=%v", n, failure, err)
	}
	assertConfirmedBudgetCharges(t, db, 5_000_000, 1)
}

func TestVideoReplicationConfirmedBudgetRefundReleasesBudget(t *testing.T) {
	s, db, p, plan := confirmedBudgetFixture(t, 2, 5)
	if n, _, err := s.submitVideoReplication(p, plan, "budget-before-refund", []string{"shot_0"}, false, ""); err != nil || n != 1 {
		t.Fatalf("initial submission: %d %v", n, err)
	}
	runs, err := s.repo.VideoReplicationRuns(p.UserID, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.repo.TaskForUser(p.UserID, runs[0].TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.RefundBillingOrder(task.BillingOrderID, "未提交上游，测试退款"); err != nil {
		t.Fatal(err)
	}
	if n, failure, err := s.submitVideoReplication(p, plan, "budget-after-refund", []string{"shot_1"}, false, ""); err != nil || n != 1 || failure != "" {
		t.Fatalf("refund did not release budget: %d %q %v", n, failure, err)
	}
	assertConfirmedBudgetCharges(t, db, 5_000_000, 1)
}

func TestVideoReplicationConfirmedBudgetSerializesDifferentKeys(t *testing.T) {
	s, db, p, plan := confirmedBudgetFixture(t, 2, 5)
	s.coordinator = platform.NewCoordinatorWithRedis(nil, "budget-test")
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			n, failure, err := s.submitVideoReplication(p, plan, fmt.Sprintf("budget-concurrent-%d", i), []string{fmt.Sprintf("shot_%d", i)}, false, "")
			var appErr *AppError
			if err != nil && (!errors.As(err, &appErr) || appErr.Status != 409) {
				t.Errorf("unexpected concurrent failure: %v", err)
			}
			if n == 0 && err == nil && !strings.Contains(failure, "预算") {
				t.Errorf("unexpected no-op: %q", failure)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	assertConfirmedBudgetCharges(t, db, 5_000_000, 1)
}

func TestVideoReplicationConfirmedBudgetTTSIncludesVideoCharges(t *testing.T) {
	s, db, p, plan := confirmedBudgetFixture(t, 2, 7)
	profile := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIAudio), "tts-1")
	for _, row := range []any{
		&model.ChannelModel{ID: "tts-cm", ChannelID: "channel", ModelKey: "tts-1", Capability: "audio", Protocol: model.ChannelInterfaceOpenAIAudio, Enabled: true, PriceConfigured: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)},
		&model.ChannelModelPriceTier{ID: "tts-tier", ChannelModelID: "tts-cm", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 2_000_000, PriceConfigured: true, Enabled: true},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	setting := VideoReplicationSetting{TTS: &VideoReplicationTTSSetting{Model: EcommerceAgentModelRef{ChannelModelID: "tts-cm", ChannelID: "channel", ModelKey: "tts-1"}, Voices: []VideoReplicationVoiceOption{{Key: "alloy", Name: "测试"}}}}
	raw, _ := json.Marshal(setting)
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: string(raw)}); err != nil {
		t.Fatal(err)
	}
	p.VoiceCastJSON = `{"roles":[{"speakerId":"S1","voiceKey":"alloy"}]}`
	n, _, err := s.submitVideoReplication(p, plan, "budget-video", []string{"shot_0"}, false, "")
	if err != nil || n != 1 {
		t.Fatalf("video submitted=%d err=%v", n, err)
	}
	plan.AudioMode = videoReplicationAudioTTS
	n, failure, err := s.submitVideoReplicationVoiceRuns(p, plan, "budget-voice")
	if err != nil || n != 1 || !strings.Contains(failure, "预算") {
		t.Fatalf("tts submitted=%d failure=%q err=%v", n, failure, err)
	}
	assertConfirmedBudgetCharges(t, db, 7_000_000, 2)
	var tasks []model.Task
	if err := db.Where("type IN ?", []string{"canvas_video", "canvas_audio"}).Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Update("status", model.TaskStatusFailed).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := s.RetryTask(p.UserID, task.ID); err == nil || !strings.Contains(err.Error(), "项目预算") {
			t.Fatalf("generic retry bypassed project budget: %v", err)
		}
	}
}

func TestVideoReplicationConfirmedBudgetRejectsInvalidNumbers(t *testing.T) {
	for _, v := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1), float64(math.MaxInt64) / float64(CreditScale)} {
		if _, err := videoReplicationBudgetMicrocredits(v); err == nil {
			t.Errorf("accepted invalid budget %v", v)
		}
	}
	if v, err := videoReplicationBudgetMicrocredits(0.0000019); err != nil || v != 1 {
		t.Fatalf("budget rounded above authorization: %d %v", v, err)
	}
}

func TestVideoReplicationConfirmedBudgetInternalAdmissionCeiling(t *testing.T) {
	for _, limit := range []int64{-1, 0, 99, 100, 101} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			s, db, _, _ := creationTestService(t)
			req := creationTextRequest()
			req.billingChargeLimitMicrocredits = &limit
			req.creationPrepare = &creationTaskPreparation{}
			task, err := s.CreateTask("user", req)
			if limit < 100 {
				if !errors.Is(err, repository.ErrBillingChargeLimit) {
					t.Fatalf("expected budget rejection, got %v", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				order := req.creationPrepare.Order
				if order == nil || !order.ChargeLimitSet || order.ChargeLimitMicrocredits != 100 || task.AuthorizedChargeMicrocredits != 100 {
					t.Fatalf("quote not frozen: task=%+v order=%+v", task, order)
				}
			}
			var count int64
			if err := db.Model(&model.BillingOrder{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("preparation must not charge: %d %v", count, err)
			}
		})
	}
	s, _, _, _ := creationTestService(t)
	ordinary := creationTextRequest()
	ordinary.creationPrepare = &creationTaskPreparation{}
	if _, err := s.CreateTask("user", ordinary); err != nil {
		t.Fatal(err)
	}
	if order := ordinary.creationPrepare.Order; order == nil || order.ChargeLimitSet {
		t.Fatalf("ordinary task default changed: %+v", order)
	}
	var req WorkbenchTaskInput
	if err := json.Unmarshal([]byte(`{"billingChargeLimitMicrocredits":0}`), &req); err != nil || req.BillingChargeLimitMicrocredits != nil {
		t.Fatal("client must not set internal charge limit")
	}
}
