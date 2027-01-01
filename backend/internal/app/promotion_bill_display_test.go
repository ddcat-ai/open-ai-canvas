package app

import (
	"encoding/json"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestPromotionBillDisplayJSON(t *testing.T) {
	f := newShareFixture(t)
	f.order(t, "display-order", "stranger", f.base.Add(time.Hour), 100_000_000, cost(10_000_000))
	parent, _ := f.refresh(t, "partner")
	for _, actor := range []*model.User{f.partner, f.admin} {
		page, err := f.s.PromotionStatementDetails(actor, parent.ID, 1, 15)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Statement map[string]any   `json:"statement"`
			Items     []map[string]any `json:"items"`
		}
		if err = json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if got.Statement["downlineYuan"] == nil || got.Statement["downlinePending"] != false {
			t.Fatal(string(raw))
		}
		roles := map[string]bool{}
		for _, row := range got.Items {
			roles[row["role"].(string)] = true
		}
		if !roles["direct"] || !roles["downline_share"] {
			t.Fatal(roles)
		}
	}
	child, _ := f.refresh(t, "invitee")
	page, err := f.s.PromotionStatementDetails(f.invitee, child.ID, 1, 15)
	if err != nil {
		t.Fatal(err)
	}
	obj := assertL2JSON(t, page)
	s := obj["statement"].(map[string]any)
	for _, key := range []string{"downlineYuan", "downlinePending", "nominalYuan"} {
		if _, ok := s[key]; ok {
			t.Fatal("leaked", key)
		}
	}
	for _, item := range obj["items"].([]any) {
		row := item.(map[string]any)
		if row["effectiveRateBasisPoints"] == nil {
			t.Fatal("missing historical effective rate")
		}
	}
	// Only the L2 portion can be pending while the parent order count is zero.
	if err := f.db.Model(&model.PromotionStatement{}).Where("id = ?", parent.ID).Updates(map[string]any{"pending_order_count": 0, "downline_pending": true}).Error; err != nil {
		t.Fatal(err)
	}
	list, err := f.s.PromotionStatementList(f.partner, "partner", 1, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || !list.Items[0].DownlinePending || list.Items[0].PendingOrderCount != 0 {
		t.Fatal("lost downline-only flag")
	}
}
