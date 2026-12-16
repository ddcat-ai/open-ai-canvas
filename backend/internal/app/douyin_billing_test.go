package app

import (
	"errors"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestViralAnalysisChargeLimit(t *testing.T) {
	s, db, _ := executionFixture(t)
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", "user").Update("available_microcredits", 10*CreditScale).Error; err != nil {
		t.Fatal(err)
	}
	setPrice := func(value string) {
		t.Helper()
		if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: value}); err != nil {
			t.Fatal(err)
		}
	}
	setPrice(`{"viralRecognizeCredits":0.5}`)
	quote, err := s.VideoReplicationConfig()
	if err != nil {
		t.Fatal(err)
	}
	setPrice(`{"viralRecognizeCredits":2,"viralScriptCredits":0.25}`)
	for _, tc := range []struct {
		name        string
		options     *ViralPlanOptions
		reused      bool
		limit, want int64
	}{
		{"涨价", nil, false, viralFeeMicro(quote.ViralRecognizeCredits), -1},
		{"免费转付费", nil, false, 0, -1},
		{"同价", nil, false, 2_000_000, 2_000_000},
		{"降价", nil, false, 3_000_000, 2_000_000},
		{"缓存复用", &ViralPlanOptions{Stage: "recognize"}, true, 0, 0},
		{"只收脚本费", &ViralPlanOptions{Stage: "recognize", Mode: "direct"}, true, 250_000, 250_000},
		{"脚本按条计", &ViralPlanOptions{Stage: "script", Count: 3}, false, 500_000, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order, err := s.reserveViralFee("user", "project", tc.options, tc.reused, tc.limit)
			switch {
			case tc.want < 0:
				var e *AppError
				if order != nil || !errors.As(err, &e) || e.Status != 409 || e.Reason != "analysis_price_changed" {
					t.Fatalf("expected a new confirmation: order=%v error=%v", order, err)
				}
			case tc.want == 0:
				if err != nil || order != nil {
					t.Fatalf("cache hit created an order: %v %v", order, err)
				}
			default:
				if err != nil || order == nil || order.ReservedAmountMicrocredits != tc.want {
					t.Fatalf("unexpected reservation: %v %v", order, err)
				}
				s.finishViralFee(order, nil)
			}
		})
	}
	account, err := s.repo.CreditAccount("user")
	if err != nil || account.AvailableMicrocredits != 5_750_000 || account.ReservedMicrocredits != 0 {
		t.Fatalf("unexpected settlement: %+v %v", account, err)
	}
}

func TestViralAnalysisRecoverySettlesDeliveredAndRefundsInterruptedOnce(t *testing.T) {
	s, db, _ := executionFixture(t)
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", "user").Update("available_microcredits", 5*CreditScale).Error; err != nil {
		t.Fatal(err)
	}
	reserve := func(scene, key string) *model.BillingOrder {
		t.Helper()
		order, err := s.reserveAnalysisOrder("user", scene, key, "分析", CreditScale, 1)
		if err != nil {
			t.Fatal(err)
		}
		return order
	}
	marked := reserve(BillingSceneViralPlan, viralFeeIdempotencyBase+"removed:"+newID())
	if err := s.repo.MarkBillingOrderDelivered(marked.ID); err != nil {
		t.Fatal(err)
	}
	saved := reserve(sceneRemixAgent, viralFeeIdempotencyBase+"saved:"+newID())
	if err := db.Create(&model.VideoReplicationProject{
		ID: "saved", UserID: "user", Status: model.VideoReplicationStatusAnalyzed,
		AnalysisJSON: `{"product":"茶杯"}`, UpdatedAt: saved.CreatedAt.Add(time.Second),
	}).Error; err != nil {
		t.Fatal(err)
	}
	interrupted := reserve(sceneHotAnalysis, "hot-analysis:"+newID())
	s.recoverViralFees(time.Now())
	check := func(available, reserved int64) {
		t.Helper()
		account, err := s.repo.CreditAccount("user")
		if err != nil || account.AvailableMicrocredits != available || account.ReservedMicrocredits != reserved {
			t.Fatalf("want available=%d reserved=%d, got %+v, err=%v", available, reserved, account, err)
		}
	}
	check(2*CreditScale, 3*CreditScale)
	for range 2 {
		s.recoverViralFees(time.Now().Add(viralFeeRecoveryAfter + time.Minute))
		check(3*CreditScale, 0)
		for id, want := range map[string]model.BillingStatus{
			marked.ID: model.BillingStatusSettled, saved.ID: model.BillingStatusSettled, interrupted.ID: model.BillingStatusRefunded,
		} {
			order, err := s.repo.BillingOrder(id)
			if err != nil || order.Status != want {
				t.Fatalf("order %s: want %s, got %+v, err=%v", id, want, order, err)
			}
		}
	}
}

func TestDouyinPaidAnalysisAndAgent(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	price, err := s.DouyinAnalysisCredits()
	if err != nil || price != 0.5 {
		t.Fatalf("default analysis price: %v %v", price, err)
	}
	amount := viralFeeMicro(price)
	calls := 0
	ok := func() (any, error) { calls++; return "report", nil }
	check := func(want int64) {
		t.Helper()
		a, e := s.repo.CreditAccount("user")
		if e != nil || a.AvailableMicrocredits != want || a.ReservedMicrocredits != 0 {
			t.Fatalf("want %d got %+v %v", want, a, e)
		}
	}
	if _, e := s.billHotAnalysis("user", "low-funds", amount, ok); e == nil || calls != 0 {
		t.Fatal("insufficient funds")
	}
	check(10000)
	if e := db.Model(&model.CreditAccount{}).Where("user_id=?", "user").Update("available_microcredits", 3*CreditScale).Error; e != nil {
		t.Fatal(e)
	}
	if _, e := s.billHotAnalysis("user", "paid-once", amount, ok); e != nil {
		t.Fatal(e)
	}
	if _, e := s.billHotAnalysis("user", "paid-once", amount, ok); e == nil || calls != 1 {
		t.Fatal("duplicate")
	}
	check(2500000)
	if _, e := s.billHotAnalysis("user", "failed-call", amount, func() (any, error) { return nil, errors.New("upstream") }); e == nil {
		t.Fatal("failed")
	}
	check(2500000)
	if e := db.Create(&model.SystemSetting{Key: videoReplicationSettingKey, ValueJSON: `{"viralRecognizeCredits":0.75}`}).Error; e != nil {
		t.Fatal(e)
	}
	if price, err := s.DouyinAnalysisCredits(); err != nil || price != 0.5 {
		t.Fatalf("legacy settings changed the analysis price: %v %v", price, err)
	}
	agent := func() *model.BillingOrder {
		o, e := s.reserveViralFee("user", "project", nil, false, 750_000)
		if e != nil || o == nil || o.Scene != sceneRemixAgent {
			t.Fatalf("agent %v %v", o, e)
		}
		return o
	}
	o := agent()
	s.finishViralFee(o, nil)
	s.finishViralFee(o, nil)
	check(1750000)
	s.finishViralFee(agent(), errors.New("analysis failed"))
	check(1750000)
	agent()
	s.recoverViralFees(time.Now().Add(viralFeeRecoveryAfter + time.Minute))
	check(1750000)
	var n int64
	var net int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("user_id=? AND scene IN ?", "user", []string{sceneHotAnalysis, sceneRemixAgent}).Select("SUM(available_delta_microcredits)").Scan(&net).Error; err != nil || net != -1250000 {
		t.Fatal(net, err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("scene IN ? AND status=?", []string{sceneHotAnalysis, sceneRemixAgent}, model.BillingStatusSettled).Count(&n).Error; err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
