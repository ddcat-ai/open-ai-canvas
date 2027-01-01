package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

const bindingTestCompanyID = "0123456789abcdef0123456789abcdef"

func companyBindingFixture(t *testing.T) *promotionSimulation {
	t.Helper()
	f := newPromotionSimulation(t)
	if err := f.db.AutoMigrate(&model.Team{}); err != nil {
		t.Fatal(err)
	}
	for _, team := range []model.Team{
		{ID: bindingTestCompanyID, Name: "示例公司", OwnerUserID: "private-owner", Status: model.TeamActive},
		{ID: strings.Repeat("b", 32), Name: "不可见小组", ParentID: bindingTestCompanyID, Status: model.TeamActive},
		{ID: strings.Repeat("c", 32), Name: "停用公司", Status: "disabled"},
	} {
		if err := f.db.Create(&team).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.ConfigurePromotionPartner(f.admin, PromotionPartnerRequest{UserID: f.admin.ID, Enabled: true, RateBasisPoints: 100}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPromotionCompanyBindingScopeAndIdentity(t *testing.T) {
	f := companyBindingFixture(t)
	options, err := f.s.AdminPromotionCompanies(f.admin)
	if err != nil || len(options) != 1 || options[0].ID != bindingTestCompanyID || options[0].Name != "示例公司" {
		t.Fatalf("company picker: %+v, %v", options, err)
	}
	for _, actor := range []*model.User{nil, f.partner, {ID: "disabled-admin", Role: model.UserRoleAdmin, Status: "disabled"}} {
		if _, err := f.s.AdminPromotionCompanies(actor); err == nil {
			t.Fatal("unauthorized company directory")
		}
		if err := f.s.BindPromotionCustomer(actor, PromotionBindingRequest{PartnerID: "partner", CompanyID: bindingTestCompanyID}); err == nil {
			t.Fatal("unauthorized bind")
		}
		if err := f.s.TransferPromotionCompany(actor, bindingTestCompanyID, "partner", "admin", "交接"); err == nil {
			t.Fatal("unauthorized transfer")
		}
	}
	key := model.PromotionCompanyKey(bindingTestCompanyID)
	// Prove the personal write paths reject the reserved namespace, not just a missing user.
	if err := f.db.Create(&model.User{ID: key, Username: "reserved-key", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	for _, req := range []PromotionBindingRequest{
		{PartnerID: "partner", CompanyID: "invalid"}, {PartnerID: "partner", CompanyID: strings.Repeat("d", 32)},
		{PartnerID: "partner", CompanyID: strings.Repeat("b", 32)}, {PartnerID: "partner", CompanyID: strings.Repeat("c", 32)},
		{PartnerID: "partner", CompanyID: bindingTestCompanyID, UserID: "customer"}, {PartnerID: "partner", UserID: key, CustomerLabel: "fake"},
		{PartnerID: "customer", CompanyID: bindingTestCompanyID},
	} {
		if err := f.s.BindPromotionCustomer(f.admin, req); err == nil {
			t.Fatalf("invalid bind accepted: %+v", req)
		}
	}
	if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "partner", CompanyID: bindingTestCompanyID, CustomerLabel: "伪造公司名"}); err != nil {
		t.Fatal(err)
	}
	if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "admin", CompanyID: bindingTestCompanyID}); err == nil {
		t.Fatal("duplicate overwrote company")
	}
	if _, err := f.s.TransferPromotionCustomer(f.partner, PromotionTransferRequest{CustomerID: key, TargetPartnerID: "admin", RequestID: "spoof"}); err == nil {
		t.Fatal("company passed personal transfer")
	}
	userRows, err := f.s.PromotionMyCustomers(f.partner)
	if err != nil || len(userRows) != 2 {
		t.Fatalf("missing personal/company customers: %+v %v", userRows, err)
	}
	var found bool
	for _, row := range userRows {
		if row.CustomerType != "company" {
			continue
		}
		found = true
		if row.CompanyID != bindingTestCompanyID || row.CompanyName != "示例公司" || row.CustomerID != "" || row.CanTransfer {
			t.Fatalf("bad company projection: %+v", row)
		}
		data, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{key, "private-owner", "伪造公司名", "customerId", "username", "ownerUserId", "member", "actorId"} {
			if strings.Contains(string(data), private) {
				t.Fatalf("projected private or personal key %s: %s", private, data)
			}
		}
	}
	if !found {
		t.Fatal("company missing from partner view")
	}
	adminRows, err := f.s.PromotionCustomers(f.admin, "partner")
	if err != nil || len(adminRows) != 2 {
		t.Fatalf("admin view: %v %v", adminRows, err)
	}
	var company, personal bool
	for _, r := range adminRows {
		company = company || (r.CompanyName == "示例公司" && r.CompanyID == bindingTestCompanyID && r.UserID == "")
		personal = personal || (r.CustomerType == "personal" && r.UserID == "customer" && r.CompanyID == "")
	}
	if !company || !personal {
		t.Fatalf("incorrect admin projection %+v", adminRows)
	}
}

func TestPromotionCompanyTransferAtomicIntervals(t *testing.T) {
	f := companyBindingFixture(t)
	company := bindingTestCompanyID
	key := model.PromotionCompanyKey(company)
	if err := f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: "partner", CompanyID: company}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][3]string{{"", "admin", "交接"}, {"partner", "admin", "  "}, {"stale", "admin", "交接"}, {"partner", "partner", "交接"}, {"partner", "customer", "交接"}} {
		if err := f.s.TransferPromotionCompany(f.admin, company, args[0], args[1], args[2]); err == nil {
			t.Fatalf("invalid transfer accepted %+v", args)
		}
	}
	// A later audit failure must undo both history writes.
	if err := f.db.Exec(`CREATE TRIGGER fail_company_audit BEFORE INSERT ON promotion_audits WHEN NEW.action='company.transfer' BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.TransferPromotionCompany(f.admin, company, "partner", "admin", "交接"); err == nil {
		t.Fatal("audit failure committed transfer")
	}
	if err := f.db.Exec(`DROP TRIGGER fail_company_audit`).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.TransferPromotionCompany(f.admin, company, "partner", "admin", "  正式交接  "); err != nil {
		t.Fatal(err)
	}
	if err := f.s.TransferPromotionCompany(f.admin, company, "partner", "admin", "旧页面重试"); err == nil {
		t.Fatal("stale owner accepted")
	}
	var rows []model.PromotionBindingHistory
	if err := f.db.Where("user_id = ?", key).Order("starts_at").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].EndsAt == nil || !rows[0].EndsAt.Equal(rows[1].StartsAt) || rows[1].EndsAt != nil || rows[1].PartnerID != "admin" || rows[1].Operator != "admin" || !strings.HasSuffix(rows[1].Reason, "正式交接") {
		t.Fatalf("bad intervals %+v", rows)
	}
	for _, check := range []struct {
		owner string
		at    time.Time
		want  bool
	}{{"partner", rows[1].StartsAt.Add(-time.Nanosecond), true}, {"admin", rows[1].StartsAt.Add(-time.Nanosecond), false}, {"partner", rows[1].StartsAt, false}, {"admin", rows[1].StartsAt, true}} {
		items, err := f.s.repo.PromotionTransferCustomers(check.owner, check.at)
		if err != nil {
			t.Fatal(err)
		}
		got := false
		for _, r := range items {
			got = got || r.CompanyID == company
		}
		if got != check.want {
			t.Fatalf("ownership at boundary: %+v, got %+v", check, items)
		}
	}
	for _, owner := range []string{"partner", "admin"} {
		items, err := f.s.AdminPromotionOwnershipHistory(f.admin, owner)
		if err != nil {
			t.Fatal(err)
		}
		states := map[string]int{}
		for _, r := range items {
			if r.CompanyID == company {
				if r.CompanyName != "示例公司" || r.CustomerID != "" {
					t.Fatalf("history projection %+v", r)
				}
				states[r.State]++
			}
		}
		if states["history"] != 1 || states["current"] != 1 || len(states) != 2 {
			t.Fatalf("missing history for %s: %+v", owner, items)
		}
	}
}

func TestPromotionCompanyCompetingBinds(t *testing.T) {
	f := companyBindingFixture(t)
	db, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, p := range []string{"partner", "admin"} {
		go func(partner string) {
			<-start
			results <- f.s.BindPromotionCustomer(f.admin, PromotionBindingRequest{PartnerID: partner, CompanyID: bindingTestCompanyID})
		}(p)
	}
	close(start)
	a, b := <-results, <-results
	if (a == nil) == (b == nil) {
		t.Fatalf("expected exactly one winner: %v / %v", a, b)
	}
	key := model.PromotionCompanyKey(bindingTestCompanyID)
	for _, m := range []any{&model.PromotionBinding{}, &model.PromotionBindingHistory{}} {
		var count int64
		if err := f.db.Model(m).Where("user_id = ?", key).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("winner rows %T: %d %v", m, count, err)
		}
	}
}
