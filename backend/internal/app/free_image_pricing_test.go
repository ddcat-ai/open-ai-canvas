package app

import (
	"encoding/json"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func setBillingTestImagePromotion(t *testing.T, s *Service, db *gorm.DB, logicalIDs, channelIDs []string, start, end time.Time) {
	t.Helper()
	if err := s.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(model.UserGroupFreeImagePromotion{LogicalModelIDs: logicalIDs, ChannelModelIDs: channelIDs, StartsAt: start, EndsAt: end})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.UserGroup{}).Where("code = ?", model.DefaultUserGroupCode).Update("free_image_promotion_json", string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	s.invalidateUserGroups()
}

func TestGroupFreeImageUsageSettlement(t *testing.T) {
	s, db := imageBillingService(t)
	now := time.Now()
	setBillingTestImagePromotion(t, s, db, nil, []string{"image-model"}, now.Add(-time.Hour), now.Add(time.Hour))
	var tier model.ChannelModelPriceTier
	if err := db.First(&tier, "id = ?", "image-tier").Error; err != nil {
		t.Fatal(err)
	}
	tier.CostPricing = model.CreditCostPricing{Configured: true, ImagePricing: &model.ImagePricing{OutputTiers: []model.ImagePriceTier{{UnitPriceMicrocredits: 12345}}}}
	if err := db.Save(&tier).Error; err != nil {
		t.Fatal(err)
	}
	intent := ModelRequestIntent{Capability: "image", Inputs: map[string]int{"image": 1}, Options: map[string]any{"count": 1}}
	build := func(id string) *model.BillingOrder {
		t.Helper()
		order, err := s.newBillingOrderWithPriceTier("image-user", "", id, "image-channel", seedream55Model, "image", "test", 1, tokenBillingEstimate{}, tier.ID, intent)
		if err != nil {
			t.Fatal(err)
		}
		return order
	}
	order := build("grant")
	if !order.GroupFreeImage || order.AmountMicrocredits != 0 || order.ReservedAmountMicrocredits != 0 || order.CostPricing.ImagePricing.OutputTiers[0].UnitPriceMicrocredits != 12345 || order.ImageInputImages != 1 {
		t.Fatalf("order=%+v", order)
	}
	if err := s.repo.ReserveBillingOrder(order); err != nil {
		t.Fatal(err)
	}
	cancelled := build("cancel")
	if err := s.repo.ReserveBillingOrder(cancelled); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.RefundBillingOrder(cancelled.ID, "cancelled"); err != nil {
		t.Fatal(err)
	}
	setBillingTestImagePromotion(t, s, db, nil, []string{"image-model"}, now.Add(-2*time.Hour), now.Add(-time.Hour))
	paid := build("after")
	if paid.GroupFreeImage || paid.AmountMicrocredits != 280000 {
		t.Fatalf("expired order=%+v", paid)
	}
	if err := s.repo.RecordImageBillingUsage(order.ID, &model.ImageBillingUsage{InputImages: 1, Outputs: []model.ImageOutputUsage{{Index: 0, Width: 1024, Height: 1024}}, Source: "provider"}); err != nil {
		t.Fatal(err)
	}
	if err := s.repo.SettleBillingOrder(order.ID, "request"); err != nil {
		t.Fatal(err)
	}
	saved, err := s.repo.BillingOrder(order.ID)
	if err != nil || saved.Status != model.BillingStatusSettled || !saved.GroupFreeImage || saved.ActualAmountMicrocredits != 0 || saved.PlanConsumedMicrocredits != 0 || saved.PlanReservedMicrocredits != 0 || saved.CostPricing.ImagePricing.OutputTiers[0].UnitPriceMicrocredits != 12345 {
		t.Fatalf("settled=%+v err=%v", saved, err)
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "image-user").Error; err != nil || account.AvailableMicrocredits != 0 || account.ReservedMicrocredits != 0 {
		t.Fatalf("wallet=%+v err=%v", account, err)
	}
}

func TestGroupFreeImageCanvasAndLogicalSelection(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	logical := seedAgentLogicalImageModel(t, s, db)
	now := time.Now().UTC()
	end := now.Add(time.Hour)
	start := now.Add(-time.Hour)
	intent := ModelRequestIntent{Capability: "image", Options: map[string]any{"imageResolution": "1k", "quality": "medium"}}
	req := ChannelModelQuoteRequest{ChannelID: "agent-image-channel", ModelKey: "gpt-image-2.5-sunburst", Intent: intent}
	quote := func(wantDirect, wantLogical int64, directNext, logicalNext *time.Time) {
		t.Helper()
		direct, err := s.QuoteChannelModel("user", req)
		if err != nil {
			t.Fatal(err)
		}
		lq, err := s.QuoteLogicalModel("user", logical.ID, intent)
		if err != nil {
			t.Fatal(err)
		}
		access, err := s.userGroupAccess("user")
		if err != nil {
			t.Fatal(err)
		}
		catalog, err := s.PublicLogicalModels(access, &intent)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range catalog {
			if item.ID == logical.ID {
				found = true
				if (wantLogical == 0 && (item.DisplayPrice == nil || *item.DisplayPrice != 0)) || len(item.PriceTiers) == 0 || item.PriceTiers[0].UnitPriceMicrocredits != wantLogical || (item.PriceLabel == "限时免费") != (wantLogical == 0) || (item.NextPriceChangeAt == nil) != (logicalNext == nil) || logicalNext != nil && !logicalNext.Equal(*item.NextPriceChangeAt) {
					t.Fatalf("logical catalog=%+v", item)
				}
			}
		}
		if !found {
			t.Fatal("logical image model missing from catalog")
		}
		for _, row := range []struct {
			q      *LogicalModelQuote
			amount int64
			next   *time.Time
		}{{direct, wantDirect, directNext}, {lq, wantLogical, logicalNext}} {
			if row.q.AmountMicrocredits != row.amount || row.q.Estimated || (row.q.NextPriceChangeAt == nil) != (row.next == nil) || row.next != nil && !row.next.Equal(*row.q.NextPriceChangeAt) {
				t.Fatalf("quote=%+v want amount=%d next=%v", row.q, row.amount, row.next)
			}
		}
	}
	setBillingTestImagePromotion(t, s, db, []string{logical.ID}, nil, start, end)
	quote(100, 0, nil, &end)
	setBillingTestImagePromotion(t, s, db, nil, []string{"agent-image-cm"}, end, end.Add(time.Hour))
	quote(100, 100, &end, nil)
	setBillingTestImagePromotion(t, s, db, nil, []string{"agent-image-cm"}, start, end)
	quote(0, 100, &end, nil)
	access, err := s.userGroupAccess("user")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := s.publicSystemChannelCatalog(access, &intent)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, ch := range catalog {
		for _, m := range ch.Models {
			if m.ID == "agent-image-cm" {
				found = true
				if m.DisplayPrice == nil || *m.DisplayPrice != 0 || m.PriceLabel != "限时免费" || m.NextPriceChangeAt == nil || !end.Equal(*m.NextPriceChangeAt) || m.PriceTiers[0].UnitPriceMicrocredits != 0 {
					t.Fatalf("catalog=%+v", m)
				}
			}
		}
	}
	if !found {
		t.Fatal("missing image model")
	}
	if err := db.Model(&model.CreditAccount{}).Where("user_id = ?", "user").Update("available_microcredits", 0).Error; err != nil {
		t.Fatal(err)
	}
	input := quoteInput(intent, req.ModelKey)
	input["config"].(map[string]any)["channelId"] = req.ChannelID
	task, err := s.CreateTask("user", CreateTaskRequest{Type: "canvas_image", Prompt: "test", Model: req.ModelKey, Input: input})
	if err != nil {
		t.Fatal(err)
	}
	order, err := s.repo.BillingOrder(task.BillingOrderID)
	if err != nil || order == nil || !order.GroupFreeImage || order.ReservedAmountMicrocredits != 0 || task.Status != model.TaskStatusQueued {
		t.Fatalf("task=%+v order=%+v err=%v", task, order, err)
	}
}

func TestGroupFreeImageInFlightRouteSwitch(t *testing.T) {
	for _, freeAtCreation := range []bool{true, false} {
		name := "paid"
		if freeAtCreation {
			name = "free"
		}
		t.Run(name, func(t *testing.T) {
			s, db, _, _ := creationTestService(t)
			logical := seedAgentLogicalImageModel(t, s, db)
			now := time.Now()
			configure := func(active bool) {
				t.Helper()
				start := now.Add(-time.Hour)
				end := now.Add(time.Hour)
				if !active {
					start = now.Add(-2 * time.Hour)
					end = now.Add(-time.Hour)
				}
				setBillingTestImagePromotion(t, s, db, []string{logical.ID}, nil, start, end)
			}
			configure(freeAtCreation)
			intent := ModelRequestIntent{Capability: "image", Options: map[string]any{"imageResolution": "1k", "quality": "medium"}}
			task, err := s.CreateTask("user", CreateTaskRequest{Type: "canvas_image", Prompt: "test", LogicalModelID: logical.ID, Input: quoteInput(intent, logical.Code)})
			if err != nil {
				t.Fatal(err)
			}
			// Worker failover consumes the stored task including its private routing snapshot.
			if err := db.First(task, "id = ?", task.ID).Error; err != nil {
				t.Fatal(err)
			}
			configure(!freeAtCreation)
			original := task.RouteID
			var cm model.ChannelModel
			if err := db.First(&cm, "id = ?", task.ChannelModelID).Error; err != nil {
				t.Fatal(err)
			}
			cm.ID = "alternate-cm"
			cm.ModelKey = "alternate"
			if err := db.Create(&cm).Error; err != nil {
				t.Fatal(err)
			}
			var tier model.ChannelModelPriceTier
			if err := db.First(&tier, "id = ?", "agent-image-1k-medium").Error; err != nil {
				t.Fatal(err)
			}
			tier.ID = "alternate-tier"
			tier.ChannelModelID = cm.ID
			tier.UnitPriceMicrocredits = 200
			tier.CostPricing = model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 33}
			if err := db.Create(&tier).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.LogicalModelRoute{ID: "alternate-route", LogicalModelRevisionID: logical.ActiveRevisionID, ChannelModelID: cm.ID, Enabled: true, Weight: 1}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Update("status", model.TaskStatusRunning).Error; err != nil {
				t.Fatal(err)
			}
			task.Status = model.TaskStatusRunning
			if _, err := s.switchTaskToNextRoute(task, []model.RouteAttempt{{RouteID: original}}); err != nil {
				t.Fatal(err)
			}
			saved, err := s.repo.BillingOrder(task.BillingOrderID)
			want := int64(200)
			if freeAtCreation {
				want = 0
			}
			if err != nil || saved.GroupFreeImage != freeAtCreation || saved.ChannelModelID != cm.ID || saved.AmountMicrocredits != want || saved.ReservedAmountMicrocredits != want || saved.CostPricing.UnitPriceMicrocredits != 33 {
				t.Fatalf("switched order=%+v err=%v", saved, err)
			}
		})
	}
}
