package app

import (
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionTransferEffectiveMonthQuota(t *testing.T) {
	f := newShareFixture(t)
	now := f.monthEnd.Add(-time.Hour)
	row, err := f.s.repo.TransferPromotionCustomer("invitee", "stranger", "partner", "first", "退回", now)
	if err != nil {
		t.Fatal(err)
	}
	if !row.StartsAt.Equal(f.monthEnd) {
		t.Fatalf("生效时间错误: %v", row.StartsAt)
	}
	replay, err := f.s.repo.TransferPromotionCustomer("invitee", "stranger", "partner", "first", "退回", now)
	if err != nil || replay.ID != row.ID {
		t.Fatalf("重复请求未幂等: %v", err)
	}
	if _, err := f.s.repo.TransferPromotionCustomer("invitee", "stranger", "partner", "different", "退回", now); err == nil {
		t.Fatal("待生效期间允许不同请求")
	}
	before, err := f.s.repo.PromotionTransferCustomers("invitee", row.StartsAt.Add(-time.Nanosecond))
	if err != nil || len(before) != 1 || before[0].PartnerID != "invitee" || before[0].PendingPartnerID != "partner" {
		t.Fatalf("零点前归属错误: %+v %v", before, err)
	}
	after, err := f.s.repo.PromotionTransferCustomers("invitee", row.StartsAt)
	if err != nil || len(after) != 0 {
		t.Fatalf("零点后旧归属未结束: %+v %v", after, err)
	}
	// L1 can assign the same customer again without spending the L2 quota.
	assigned, err := f.s.repo.TransferPromotionCustomer("partner", "stranger", "invitee", "assign", "下放", row.StartsAt.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.repo.TransferPromotionCustomer("invitee", "stranger", "partner", "second", "退回", assigned.StartsAt.Add(time.Hour)); err == nil {
		t.Fatal("生效月内第二次L2转出未被拒绝")
	}
	var count int64
	if err := f.db.Model(&model.PromotionBindingHistory{}).Where("user_id = ?", "stranger").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("拒绝或重放产生额外历史: %d", count)
	}
	if _, err := f.s.repo.TransferPromotionCustomer("invitee", "stranger", "partner", "next-month", "退回", f.monthEnd.AddDate(0, 1, 0).Add(time.Hour)); err != nil {
		t.Fatalf("下月额度未恢复: %v", err)
	}
}

func TestPromotionTransferRejectsOtherCustomer(t *testing.T) {
	f := newShareFixture(t)
	if _, err := f.s.repo.TransferPromotionCustomer("invitee", "customer", "partner", "foreign", "", f.base); err == nil {
		t.Fatal("允许L2转出别人的客户")
	}
}
