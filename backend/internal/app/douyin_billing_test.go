package app

import (
	"errors"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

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
		o, e := s.reserveViralFee("user", "project", nil, false)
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
