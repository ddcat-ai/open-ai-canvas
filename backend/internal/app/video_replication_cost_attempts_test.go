package app

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestVideoReplicationCostCountsOnlyDistinctIncurredAttempts(t *testing.T) {
	for _, mode := range []string{"fixed_request", "per_second"} {
		for _, finish := range []string{"settle", "recover", "recreate"} {
			t.Run(mode+"-"+finish, func(t *testing.T) {
				f := newVideoReplicationCostFixture(t)
				if err := f.db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "tier-cm-asr").Update("billing_mode", mode).Error; err != nil {
					t.Fatal(err)
				}
				provider := providerConfig{Model: "asr-test", ChannelID: "ch-1", ChannelModelKey: "asr-test"}
				_, meter := f.svc.meterVideoReplicationCall(withVideoReplicationCostScope(context.Background(), "owner", "project"), "asr", "audio", &provider, 30)
				if meter == nil || meter.order == nil || meter.order.CostQuantity != 0 {
					t.Fatalf("reservation counted as cost: %+v", meter)
				}
				report := func(id string, billable, usage bool, status model.ApiCallStatus) {
					meter.record(model.ApiCallLog{ID: id, UserID: "owner", TaskID: meter.callID, BillingOrderID: meter.order.ID, ChannelID: "ch-1", Model: "asr-test", Capability: "audio", RequestKind: "create", Billable: billable, UsageAvailable: usage, Status: status, ProviderRequestID: "supplier-reuses-this-id"})
				}
				report("before-request-failure", true, false, model.ApiCallStatusFailed)
				report("nonbillable", false, true, model.ApiCallStatusSucceeded)
				report("incurred-failure", true, true, model.ApiCallStatusFailed)
				report("incurred-success", true, false, model.ApiCallStatusSucceeded)
				report("incurred-success", true, false, model.ApiCallStatusSucceeded)
				units := int64(2)
				if mode == "per_second" {
					units *= 30
				}
				before, err := f.svc.repo.BillingOrder(meter.order.ID)
				if err != nil || before.CostQuantity != units {
					t.Fatalf("persisted attempts=%+v err=%v want units=%d", before, err, units)
				}
				switch finish {
				case "recover":
					if got := f.svc.recoverVideoReplicationCostOrders(time.Now().Add(videoReplicationCostRecoveryAfter + time.Minute)); got != 1 {
						t.Fatalf("recovered=%d", got)
					}
				case "recreate":
					if err := f.db.Delete(&model.BillingOrder{}, "id = ?", meter.order.ID).Error; err != nil {
						t.Fatal(err)
					}
					f.svc.settleVideoReplicationMeter(meter)
				default:
					f.svc.settleVideoReplicationMeter(meter)
					f.svc.settleVideoReplicationMeter(meter)
				}
				order, err := f.svc.repo.BillingOrder(meter.order.ID)
				if err != nil || order.Status != model.BillingStatusSettled || order.CostQuantity != units || order.ActualAmountMicrocredits != 0 {
					t.Fatalf("order=%+v err=%v", order, err)
				}
				if cost := orderCost(t, *order); cost != units*10_000 {
					t.Fatalf("cost=%d want=%d", cost, units*10_000)
				}
				if logs := f.logs(t); len(logs) != 4 {
					t.Fatalf("duplicate receipt persisted: logs=%d", len(logs))
				}
			})
		}
	}
}
