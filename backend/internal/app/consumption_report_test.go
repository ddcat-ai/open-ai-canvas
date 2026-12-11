package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type reportMail struct{ recipient, subject, body string }

func newConsumptionReportTestService(t *testing.T) (*Service, *gorm.DB, *[]reportMail) {
	t.Helper()
	t.Setenv("REDIS_URL", "")
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://canvas.example.com/")
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.SystemSetting{}, &model.CreditAccount{}, &model.CreditLedgerEntry{}, &model.BillingOrder{}, &model.EmailLog{}, &model.UserNotificationSetting{}); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(auth.EmailSettingValue{Enabled: true, Host: "smtp.example.com", Port: 587, Encryption: "starttls", FromEmail: "noreply@example.com", FromName: "影策"})
	if err := db.Create(&model.SystemSetting{Key: "email", ValueJSON: string(encoded)}).Error; err != nil {
		t.Fatal(err)
	}
	coordinator, err := platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	mails := &[]reportMail{}
	repo := repository.New(db)
	domain := auth.New(repo, nil, func(_ auth.EmailSettingValue, recipient, subject, body string) error {
		*mails = append(*mails, reportMail{recipient, subject, body})
		return nil
	})
	return &Service{repo: repo, coordinator: coordinator, auth: domain}, db, mails
}

func TestEmailBatchAudienceAndIdempotency(t *testing.T) {
	for _, mode := range []string{"all", "emails", "users"} {
		t.Run(mode, func(t *testing.T) {
			svc, db, mails := newConsumptionReportTestService(t)
			if err := db.AutoMigrate(&model.EmailBatch{}, &model.EmailBatchRecipient{}); err != nil {
				t.Fatal(err)
			}
			users := []model.User{
				{ID: "one", Username: "one", Email: "One@Example.com", Status: model.UserStatusActive},
				{ID: "two", Username: "two", Email: "two@example.com", Status: model.UserStatusDisabled},
				{ID: "no-mail", Username: "no-mail", Status: model.UserStatusActive},
			}
			if err := db.Create(&users).Error; err != nil {
				t.Fatal(err)
			}
			actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
			req := CreateEmailBatchRequest{Mode: mode, Emails: " One@Example.com \n\none@example.com\ntwo@example.com", UserIDs: []string{"one", "two", "no-mail", "one"}, Subject: "群发通知", Content: "第一行\r\n第二行 <script>", IdempotencyKey: "request-1"}
			batch, err := svc.CreateEmailBatch(actor, req)
			if err != nil {
				t.Fatal(err)
			}
			wantSkipped := 1
			if mode == "emails" {
				wantSkipped = 0
			}
			if batch.Total != 2 || batch.Counts["pending"] != 2 || batch.Skipped != wantSkipped || batch.Content != "第一行\n第二行 <script>" || len(*mails) != 0 {
				t.Fatalf("incorrect queued batch: %#v mails=%d", batch, len(*mails))
			}
			if err := db.Model(&model.User{}).Where("id = ?", "one").Update("email", "changed@example.com").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.SystemSetting{}).Where("key = ?", "email").Update("value_json", `{"enabled":false}`).Error; err != nil {
				t.Fatal(err)
			}
			repeated, err := svc.CreateEmailBatch(actor, req)
			if err != nil || repeated.ID != batch.ID {
				t.Fatalf("retry lost original batch: %#v %v", repeated, err)
			}
			req.Content = "different content"
			if _, err := svc.CreateEmailBatch(actor, req); err == nil {
				t.Fatal("changed content accepted with the same request key")
			}
			detail, err := svc.AdminEmailBatch(actor, batch.ID, 1, 1)
			if err != nil || detail.Total != 2 || len(detail.Recipients) != 1 || detail.Recipients[0].Email != "one@example.com" {
				t.Fatalf("recipient snapshot or pagination changed: %#v %v", detail, err)
			}
			page, err := svc.AdminEmailBatches(actor, 1, 20)
			if err != nil || page.Total != 1 || len(page.Batches) != 1 {
				t.Fatalf("duplicate batch created: %#v %v", page, err)
			}
		})
	}
}

func TestEmailBatchRejectsInvalidRequestBeforeQueueing(t *testing.T) {
	svc, db, mails := newConsumptionReportTestService(t)
	if err := db.AutoMigrate(&model.EmailBatch{}, &model.EmailBatchRecipient{}); err != nil {
		t.Fatal(err)
	}
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	valid := CreateEmailBatchRequest{Mode: "emails", Emails: "one@example.com", Subject: "Notice", Content: "Content", IdempotencyKey: "request"}
	for _, tc := range []struct {
		name   string
		mutate func(*CreateEmailBatchRequest)
	}{
		{"empty", func(r *CreateEmailBatchRequest) { r.Emails = "\n " }},
		{"invalid-line", func(r *CreateEmailBatchRequest) { r.Emails += "\ninvalid-address" }},
		{"display-name", func(r *CreateEmailBatchRequest) { r.Emails = "Name <one@example.com>" }},
		{"multiple-in-line", func(r *CreateEmailBatchRequest) { r.Emails = "one@example.com,two@example.com" }},
		{"header-injection", func(r *CreateEmailBatchRequest) { r.Subject = "Notice\r\nBcc: two@example.com" }},
		{"subject-too-long", func(r *CreateEmailBatchRequest) { r.Subject = strings.Repeat("字", 201) }},
		{"body-too-long", func(r *CreateEmailBatchRequest) { r.Content = strings.Repeat("字", 20001) }},
		{"unknown-mode", func(r *CreateEmailBatchRequest) { r.Mode = "other" }},
		{"no-key", func(r *CreateEmailBatchRequest) { r.IdempotencyKey = "" }},
		{"missing-user", func(r *CreateEmailBatchRequest) { r.Mode, r.UserIDs = "users", []string{"missing"} }},
		{"too-many-lines", func(r *CreateEmailBatchRequest) { r.Emails = strings.Repeat("one@example.com\n", 10001) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := valid
			tc.mutate(&req)
			if _, err := svc.CreateEmailBatch(admin, req); err == nil {
				t.Fatal("invalid request accepted")
			}
		})
	}
	member := &model.User{ID: "member", Role: model.UserRoleUser}
	if _, err := svc.CreateEmailBatch(member, valid); err == nil {
		t.Fatal("member can send broadcast")
	}
	if _, err := svc.AdminEmailBatches(member, 1, 20); err == nil {
		t.Fatal("member can read broadcasts")
	}
	if _, err := svc.AdminEmailBatch(member, "batch", 1, 20); err == nil {
		t.Fatal("member can read recipients")
	}
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", "email").Update("value_json", `{"enabled":false}`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateEmailBatch(admin, valid); err == nil {
		t.Fatal("disabled SMTP accepted a new batch")
	}
	var count int64
	if err := db.Model(&model.EmailBatch{}).Count(&count).Error; err != nil || count != 0 || len(*mails) != 0 {
		t.Fatalf("invalid request created work: %d mails=%d err=%v", count, len(*mails), err)
	}
}

func TestEmailBatchWorkerContinuesAfterFailureAndDoesNotResendInterruptedMail(t *testing.T) {
	svc, db, _ := newConsumptionReportTestService(t)
	if err := db.AutoMigrate(&model.EmailBatch{}, &model.EmailBatchRecipient{}); err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	batch, err := svc.CreateEmailBatch(actor, CreateEmailBatchRequest{Mode: "emails", Emails: "one@example.com\ntwo@example.com\nthree@example.com", Subject: "Notice", Content: "<script>content</script>\nSecond line", IdempotencyKey: "worker-test"})
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := svc.repo.EmailBatchRecipients(batch.ID, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if claimed, err := svc.repo.ClaimEmailBatchRecipient(rows[0].ID, time.Now().Add(-3*time.Minute)); err != nil || !claimed {
		t.Fatalf("claim interrupted delivery: %v %v", claimed, err)
	}
	deliveries := 0
	svc.auth.SetMailSender(func(_ auth.EmailSettingValue, recipient, subject, body string) error {
		deliveries++
		if recipient == rows[0].Email {
			t.Fatal("interrupted delivery was retried")
		}
		if subject != "Notice" || !strings.Contains(body, "Second line") {
			t.Fatalf("unexpected notice: %s %s", subject, body)
		}
		if deliveries == 1 {
			return errors.New("SMTP rejected recipient")
		}
		return nil
	})
	if err := svc.runEmailBatchTick(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := svc.runEmailBatchTick(t.Context(), time.Now()); err != nil || deliveries != 1 {
		t.Fatalf("immediate tick bypassed send rate: deliveries=%d err=%v", deliveries, err)
	}
	// Recreate the worker after one failed delivery; queued recipients survive.
	svc.coordinator, err = platform.NewCoordinator("sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.runEmailBatchTick(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.AdminEmailBatch(actor, batch.ID, 1, 20)
	if err != nil || detail.Batch.CompletedAt == nil || detail.Batch.Counts["sent"] != 1 || detail.Batch.Counts["failed"] != 1 || detail.Batch.Counts["unknown"] != 1 || deliveries != 2 {
		t.Fatalf("incorrect final status: %#v deliveries=%d err=%v", detail, deliveries, err)
	}
	logs, err := svc.auth.AdminEmailLogs(actor, auth.EmailLogQuery{Purpose: auth.EmailPurposeAdminBroadcast}, 1, 20)
	if err != nil || logs.Total != 2 {
		t.Fatalf("broadcast log filtering failed: %#v %v", logs, err)
	}
	if err := svc.runEmailBatchTick(t.Context(), time.Now()); err != nil || deliveries != 2 {
		t.Fatalf("finished deliveries replayed: %d %v", deliveries, err)
	}
}

func TestEmailBatchWorkerPausesWhileSMTPDisabled(t *testing.T) {
	svc, db, mails := newConsumptionReportTestService(t)
	if err := db.AutoMigrate(&model.EmailBatch{}, &model.EmailBatchRecipient{}); err != nil {
		t.Fatal(err)
	}
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	batch, err := svc.CreateEmailBatch(actor, CreateEmailBatchRequest{Mode: "emails", Emails: "one@example.com", Subject: "Notice", Content: "Content", IdempotencyKey: "paused"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.SystemSetting{}).Where("key = ?", "email").Update("value_json", `{"enabled":false}`).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.runEmailBatchTick(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.AdminEmailBatch(actor, batch.ID, 1, 20)
	if err != nil || detail.Batch.Counts["pending"] != 1 || detail.Batch.Counts["failed"] != 0 || len(*mails) != 0 {
		t.Fatalf("disabled SMTP consumed queued recipient: %#v %v", detail, err)
	}
}

func TestConsumptionReportSendsOnceAt2359ForSubscribedSpenders(t *testing.T) {
	svc, db, mails := newConsumptionReportTestService(t)
	day := time.Date(2026, 11, 6, 0, 0, 0, 0, consumptionReportLocation)
	users := []model.User{
		{ID: "spender", Username: "spender", DisplayName: "小王", Email: "spender@example.com", Status: model.UserStatusActive},
		{ID: "idle", Username: "idle", Email: "idle@example.com", Status: model.UserStatusActive},
		{ID: "unsubscribed", Username: "unsubscribed", Email: "off@example.com", Status: model.UserStatusActive},
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"spender", "idle"} {
		if _, err := svc.repo.SaveConsumptionReportSubscription(id, true); err != nil {
			t.Fatal(err)
		}
	}
	orders := []model.BillingOrder{{ID: "o-video", UserID: "spender", IdempotencyKey: "a", Capability: "video", Model: "Seedance"}, {ID: "o-image", UserID: "spender", IdempotencyKey: "b", Capability: "image", Model: "GPT Image"}, {ID: "o-off", UserID: "unsubscribed", IdempotencyKey: "c", Capability: "image"}}
	if err := db.Create(&orders).Error; err != nil {
		t.Fatal(err)
	}
	entries := []model.CreditLedgerEntry{
		{ID: "l1", UserID: "spender", Type: model.CreditLedgerConsume, AmountMicrocredits: -80_000_000, BillingOrderID: "o-video", Model: "Seedance", CreatedAt: day.Add(14 * time.Hour)},
		{ID: "l2", UserID: "spender", Type: model.CreditLedgerConsume, AmountMicrocredits: -20_000_000, BillingOrderID: "o-image", Model: "GPT Image", CreatedAt: day.Add(15 * time.Hour)},
		{ID: "l3", UserID: "spender", Type: model.CreditLedgerRefund, AmountMicrocredits: 5_000_000, BillingOrderID: "o-image", Model: "GPT Image", CreatedAt: day.Add(15*time.Hour + time.Minute)},
		{ID: "l4", UserID: "spender", Type: model.CreditLedgerConsume, AmountMicrocredits: -50_000_000, BillingOrderID: "o-video", Model: "Seedance", CreatedAt: day.Add(-10 * time.Hour)},
		{ID: "l5", UserID: "unsubscribed", Type: model.CreditLedgerConsume, AmountMicrocredits: -1_000_000, BillingOrderID: "o-off", CreatedAt: day.Add(9 * time.Hour)},
	}
	if err := db.Create(&entries).Error; err != nil {
		t.Fatal(err)
	}

	svc.runConsumptionReports(t.Context(), day.Add(23*time.Hour+58*time.Minute))
	if len(*mails) != 0 {
		t.Fatalf("reports must wait for 23:59, sent %d", len(*mails))
	}
	at := day.Add(23*time.Hour + 59*time.Minute + 5*time.Second)
	svc.runConsumptionReports(t.Context(), at)
	svc.runConsumptionReports(t.Context(), at.Add(20*time.Second))
	if len(*mails) != 1 {
		t.Fatalf("want exactly one report, got %#v", *mails)
	}
	mail := (*mails)[0]
	if mail.recipient != "spender@example.com" || !strings.Contains(mail.subject, "11 月 6 日") || !strings.Contains(mail.subject, "95 积分") {
		t.Fatalf("unexpected report mail: %+v", mail)
	}
	for _, want := range []string{"今日净消费：95 积分", "较昨日 ↑ 90%", "生成次数：2", "失败退回：5 积分", "视频生成：80 积分（80.0%，1 次）", "https://canvas.example.com/wallet"} {
		if !strings.Contains(mail.body, want) {
			t.Fatalf("report text missing %q:\n%s", want, mail.body)
		}
	}
	var log model.EmailLog
	if err := db.First(&log, "purpose = ?", auth.EmailPurposeConsumptionReport).Error; err != nil || log.Status != "sent" || log.UserID != "spender" {
		t.Fatalf("report delivery must be logged: %+v %v", log, err)
	}
}

func TestNotificationSubscriptionDefaultsOffAndRequiresEmail(t *testing.T) {
	svc, db, _ := newConsumptionReportTestService(t)
	withEmail := &model.User{ID: "u1", Username: "u1", Email: "u1@example.com", Status: model.UserStatusActive}
	noEmail := &model.User{ID: "u2", Username: "u2", Status: model.UserStatusActive}
	if err := db.Create([]*model.User{withEmail, noEmail}).Error; err != nil {
		t.Fatal(err)
	}
	settings, err := svc.UserNotificationSettings(withEmail)
	if err != nil || settings.ConsumptionReportEnabled || !settings.EmailAvailable {
		t.Fatalf("default settings = %+v, %v", settings, err)
	}
	if _, err := svc.UpdateUserNotificationSettings(noEmail, true); err == nil {
		t.Fatal("subscribing without email must fail")
	}
	settings, err = svc.UpdateUserNotificationSettings(withEmail, true)
	if err != nil || !settings.ConsumptionReportEnabled {
		t.Fatalf("subscribe = %+v, %v", settings, err)
	}
	settings, err = svc.UpdateUserNotificationSettings(withEmail, false)
	if err != nil || settings.ConsumptionReportEnabled {
		t.Fatalf("unsubscribe = %+v, %v", settings, err)
	}
}
