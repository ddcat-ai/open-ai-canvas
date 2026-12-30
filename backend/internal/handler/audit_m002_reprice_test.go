package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestAuditM002BatchRepriceRoutesShareContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.UserGroup{}, &model.UserGroupChannel{}, &model.ChannelWebsite{}, &model.ChannelProtocolSelection{}, &model.ModelChannel{}, &model.ChannelModel{}, &model.ChannelModelPriceTier{}, &model.IDSequence{}, &model.SystemSetting{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	const token = "m002-reprice-test"
	for _, role := range []model.UserRole{model.UserRoleAdmin, model.UserRoleUser} {
		id := string(role)
		if err := db.Create(&model.User{ID: id, Username: id, Email: id + "@example.invalid", Role: role, Status: model.UserStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AuthSession{ID: id, UserID: id, TokenHash: auth.HashToken(token), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	channel := model.ModelChannel{ID: "m002-channel", Scope: model.ChannelScopeSystem, Enabled: true, ModelsJSON: `[]`}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), t.TempDir())
	admin, _ := repository.New(db).User("admin")
	item, err := svc.SaveAdminChannelModel(admin, channel.ID, "", service.ChannelModelRequest{
		ModelKey: "m002-model", Capability: "text", Protocol: string(model.ChannelInterfaceChatCompletion),
		CapabilityConfig: service.DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceChatCompletion), "m002-model"),
		PriceTiers:       []service.ChannelModelPriceTierRequest{{BillingMode: "fixed_request", PriceConfigured: true, UnitPriceMicrocredits: 12, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 3}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	RegisterFinanceRoutes(router.Group("/api"), svc)
	call := func(role, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if role != "" {
			r.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: role + "." + token})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	paths := []string{"/api/admin/channels/" + channel.ID + "/models/batch-reprice", "/api/admin/channel-models/batch-reprice"}
	pricePayload := func(price int64) string {
		latest, err := repository.New(db).ChannelModelByID(channel.ID, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		tier := latest.PriceTiers[0]
		data, err := json.Marshal(map[string]any{"models": []any{map[string]any{
			"modelId": latest.ID, "priceVersion": latest.PriceVersion,
			"priceTiers": []any{map[string]any{"id": tier.ID, "priceVersion": tier.PriceVersion, "prices": map[string]any{"unitPriceMicrocredits": price}}},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, path := range paths {
		if w := call("", path, pricePayload(20)); w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s status=%d body=%s", path, w.Code, w.Body.String())
		}
		if w := call("user", path, pricePayload(20)); w.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s status=%d body=%s", path, w.Code, w.Body.String())
		}
		if w := call("admin", path, `{}`); w.Code != http.StatusBadRequest {
			t.Fatalf("missing models %s status=%d body=%s", path, w.Code, w.Body.String())
		}
	}
	for i, path := range paths {
		price := int64(20 + i*10)
		w := call("admin", path, pricePayload(price))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"updated":1`) {
			t.Fatalf("reprice %s status=%d body=%s", path, w.Code, w.Body.String())
		}
		stored, err := repository.New(db).ChannelModelByID(channel.ID, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := stored.PriceTiers[0].UnitPriceMicrocredits; got != price {
			t.Fatalf("reprice %s unit price=%d want %d", path, got, price)
		}
		if stored.PriceVersion == 0 {
			t.Fatalf("reprice %s did not bump price version", path)
		}
	}
}
