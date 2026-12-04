package handler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestWalletHistoryHTTPFilters(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.SystemSetting{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.CreditExpiringGrant{}, &model.BillingOrder{}, &model.PaymentOrder{}, &model.Task{}, &model.LogicalModel{}, &model.ChannelModel{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "owner", Username: "owner", Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AuthSession{ID: "session", UserID: user.ID, TokenHash: auth.HashToken("token"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 4, 7, 0, 0, 0, 123000000, time.UTC)
	end := start.Add(time.Hour)
	const modelName = "Demo_v1"
	for _, row := range []model.CreditLedgerEntry{
		{ID: "inclusive", UserID: user.ID, Type: model.CreditLedgerConsume, Model: modelName, CreatedAt: start},
		{ID: "before", UserID: user.ID, Type: model.CreditLedgerConsume, Model: modelName, CreatedAt: start.Add(-time.Nanosecond)},
		{ID: "different-case", UserID: user.ID, Type: model.CreditLedgerConsume, Model: "demo_v1", CreatedAt: start},
		{ID: "model-less", UserID: user.ID, Type: model.CreditLedgerAdminGrant, CreatedAt: start},
		{ID: "other-user", UserID: "other", Type: model.CreditLedgerConsume, Model: modelName, CreatedAt: start},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []model.BillingOrder{
		{ID: "inside", UserID: user.ID, IdempotencyKey: "inside", Status: model.BillingStatusSettled, Model: modelName, CreatedAt: end.Add(-time.Nanosecond).In(time.FixedZone("UTC-1", -3600))},
		{ID: "exclusive", UserID: user.ID, IdempotencyKey: "exclusive", Status: model.BillingStatusSettled, Model: modelName, CreatedAt: end},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(repository.New(db), t.TempDir())
	t.Cleanup(func() { _ = svc.Close() })
	router := gin.New()
	RegisterFinanceRoutes(router.Group("/api"), svc)
	from := start.In(time.FixedZone("UTC+8", 8*60*60)).Format(time.RFC3339Nano)
	to := end.Format(time.RFC3339Nano)
	for _, tc := range []struct {
		name  string
		query url.Values
		total int
		first string
	}{
		{"unfiltered", nil, 6, "exclusive"},
		{"start only", url.Values{"from": {from}}, 5, "exclusive"},
		{"end only", url.Values{"to": {to}}, 5, "inside"},
		{"model only", url.Values{"model": {modelName}}, 4, "exclusive"},
		{"combined first page", url.Values{"from": {from}, "to": {to}, "model": {modelName}, "type": {"consume"}, "pageSize": {"1"}}, 2, "inside"},
		{"combined second page", url.Values{"from": {from}, "to": {to}, "model": {modelName}, "pageSize": {"1"}, "page": {"2"}}, 2, "inclusive"},
		{"combined income", url.Values{"from": {from}, "to": {to}, "model": {modelName}, "type": {"income"}}, 0, ""},
		{"literal model", url.Values{"model": {"Demo%"}}, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := profileRequest(router, http.MethodGet, "/api/wallet?"+tc.query.Encode(), "", "session.token")
			var envelope struct {
				Code int
				Data service.WalletHistorySummary
			}
			if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &envelope) != nil || envelope.Code != 0 {
				t.Fatalf("wallet returned %d %s", res.Code, res.Body.String())
			}
			page := envelope.Data
			if page.Total != int64(tc.total) || len(page.Entries) != min(tc.total, page.Limit) || (tc.first != "" && page.Entries[0].ID != tc.first) {
				t.Fatalf("total=%d entries=%+v", page.Total, page.Entries)
			}
		})
	}
	for _, query := range []url.Values{{"from": {""}}, {"from": {"2026-04-07"}}, {"to": {"bad"}}, {"from": {to}, "to": {from}}, {"from": {from}, "to": {from}}} {
		res := profileRequest(router, http.MethodGet, "/api/wallet?"+query.Encode(), "", "session.token")
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s returned %d %s", query.Encode(), res.Code, res.Body.String())
		}
	}
}
