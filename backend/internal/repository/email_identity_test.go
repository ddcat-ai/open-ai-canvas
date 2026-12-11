package repository

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestEmailBatchPersistenceAndConcurrentClaim(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			var dialector gorm.Dialector
			if driver == "postgres" {
				dsn := os.Getenv("CANVAS_TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("CANVAS_TEST_POSTGRES_DSN is not set")
				}
				dialector = postgres.Open(dsn)
			} else {
				dialector = sqlite.Open(filepath.Join(t.TempDir(), "email.db") + "?_busy_timeout=5000&_journal_mode=WAL")
			}
			db, err := gorm.Open(dialector, &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			t.Cleanup(func() { _ = sqlDB.Close() })
			if driver == "postgres" {
				admin := db
				schemaName := fmt.Sprintf("email_batch_%d", time.Now().UnixNano())
				if err := admin.Exec("CREATE SCHEMA " + schemaName).Error; err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = admin.Exec("DROP SCHEMA " + schemaName + " CASCADE").Error })
				parsed, err := url.Parse(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
				if err != nil {
					t.Fatal(err)
				}
				query := parsed.Query()
				query.Set("search_path", schemaName)
				parsed.RawQuery = query.Encode()
				db, err = gorm.Open(postgres.Open(parsed.String()), &gorm.Config{})
				if err != nil {
					t.Fatal(err)
				}
				connection, _ := db.DB()
				t.Cleanup(func() { _ = connection.Close() })
			}
			if err := db.AutoMigrate(&model.EmailBatch{}, &model.EmailBatchRecipient{}); err != nil {
				t.Fatal(err)
			}
			r := New(db)
			now := time.Now().UTC()
			batch := model.EmailBatch{ID: "batch", ActorID: "admin", IdempotencyKey: "request", RequestHash: "first", Mode: "emails", Subject: "Notice", Content: "Body", CreatedAt: now}
			recipients := []model.EmailBatchRecipient{{ID: "one", Email: "one@example.com"}, {ID: "two", Email: "two@example.com"}}
			stored, created, err := r.CreateEmailBatch(&batch, recipients)
			if err != nil || !created || stored.ID != batch.ID {
				t.Fatalf("create: %+v %v %v", stored, created, err)
			}
			retry := batch
			retry.ID, retry.RequestHash = "retry", "changed"
			stored, created, err = r.CreateEmailBatch(&retry, []model.EmailBatchRecipient{{ID: "three", Email: "three@example.com"}})
			if err != nil || created || stored.ID != batch.ID || stored.RequestHash != "first" {
				t.Fatalf("idempotent create replaced original: %+v %v %v", stored, created, err)
			}
			createStart := make(chan struct{})
			type createResult struct {
				batch   *model.EmailBatch
				created bool
				err     error
			}
			creates := make(chan createResult, 2)
			for i := 0; i < 2; i++ {
				go func(index int) {
					<-createStart
					candidate := batch
					candidate.ID = fmt.Sprintf("concurrent-%d", index)
					candidate.IdempotencyKey = "concurrent-request"
					result, created, err := r.CreateEmailBatch(&candidate, []model.EmailBatchRecipient{{ID: fmt.Sprintf("recipient-%d", index), Email: "concurrent@example.com"}})
					creates <- createResult{result, created, err}
				}(i)
			}
			close(createStart)
			createdCount, concurrentID := 0, ""
			for i := 0; i < 2; i++ {
				result := <-creates
				if result.err != nil {
					t.Fatal(result.err)
				}
				if result.created {
					createdCount++
				}
				if concurrentID != "" && concurrentID != result.batch.ID {
					t.Fatal("concurrent retries returned different batches")
				}
				concurrentID = result.batch.ID
			}
			if createdCount != 1 {
				t.Fatalf("concurrent batch creates=%d, want 1", createdCount)
			}
			concurrentRecipients, concurrentTotal, err := r.EmailBatchRecipients(concurrentID, 20, 0)
			if err != nil || concurrentTotal != 1 || len(concurrentRecipients) != 1 {
				t.Fatalf("concurrent create duplicated recipients: %d %v", concurrentTotal, err)
			}
			if claimed, err := r.ClaimEmailBatchRecipient(concurrentRecipients[0].ID, now); err != nil || !claimed {
				t.Fatalf("concurrent batch claim=%v %v", claimed, err)
			}
			if err := r.FinishEmailBatchRecipient(concurrentRecipients[0].ID, "sent", "", now); err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			claims := make(chan bool, 2)
			errors := make(chan error, 2)
			for i := 0; i < 2; i++ {
				go func() {
					<-start
					claimed, err := r.ClaimEmailBatchRecipient("one", now)
					claims <- claimed
					errors <- err
				}()
			}
			close(start)
			success := 0
			for i := 0; i < 2; i++ {
				if <-claims {
					success++
				}
				if err := <-errors; err != nil {
					t.Fatal(err)
				}
			}
			if success != 1 {
				t.Fatalf("concurrent claims=%d, want 1", success)
			}
			if err := r.FinishEmailBatchRecipient("one", "sent", "", now); err != nil {
				t.Fatal(err)
			}
			if err := r.CompleteFinishedEmailBatches(now); err != nil {
				t.Fatal(err)
			}
			stored, err = r.EmailBatch(batch.ID)
			if err != nil || stored.CompletedAt != nil {
				t.Fatalf("unfinished batch completed: %+v %v", stored, err)
			}
			if claimed, err := r.ClaimEmailBatchRecipient("two", now.Add(-time.Hour)); err != nil || !claimed {
				t.Fatalf("second claim=%v %v", claimed, err)
			}
			if err := r.RecoverEmailBatchRecipients(now.Add(-time.Minute), now); err != nil {
				t.Fatal(err)
			}
			if err := r.FinishEmailBatchRecipient("two", "sent", "", now); err != nil {
				t.Fatal(err)
			}
			if pending, err := r.PendingEmailBatchRecipients(20); err != nil || len(pending) != 0 {
				t.Fatalf("recovery queued possible duplicate mail: %+v %v", pending, err)
			}
			counts, err := r.EmailBatchCounts([]string{batch.ID})
			if err != nil || counts[batch.ID]["sent"] != 1 || counts[batch.ID]["unknown"] != 1 {
				t.Fatalf("counts=%v %v", counts, err)
			}
			if err := r.CompleteFinishedEmailBatches(now); err != nil {
				t.Fatal(err)
			}
			stored, err = r.EmailBatch(batch.ID)
			if err != nil || stored.CompletedAt == nil {
				t.Fatalf("terminal batch not completed: %+v %v", stored, err)
			}
			rows, total, err := r.EmailBatchRecipients(batch.ID, 1, 0)
			if err != nil || total != 2 || len(rows) != 1 {
				t.Fatalf("recipient pagination: %d %d %v", len(rows), total, err)
			}
			other := batch
			other.ID, other.IdempotencyKey = "invalid", "invalid-request"
			if _, _, err := r.CreateEmailBatch(&other, []model.EmailBatchRecipient{{ID: "four", Email: "same@example.com"}, {ID: "five", Email: "same@example.com"}}); err == nil {
				t.Fatal("duplicate recipient constraint did not reject batch")
			}
			_, total, err = r.EmailBatches(20, 0)
			if err != nil || total != 2 {
				t.Fatalf("failed recipient insert left batch behind: %d %v", total, err)
			}
		})
	}
}

func TestGmailMailboxRegistrationConcurrent(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "users.db") + "?_busy_timeout=5000&_journal_mode=WAL"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.EmailVerificationCode{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, id := range []string{"one", "two"} {
		if err := db.Create(&model.EmailVerificationCode{ID: id, Email: id + "@gmail.com", ExpiresAt: now.Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	start := make(chan struct{})
	for i, email := range []string{"a.b+first@gmail.com", "ab+second@googlemail.com"} {
		id := []string{"one", "two"}[i]
		peer, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, _ := peer.DB()
		t.Cleanup(func() { _ = sqlDB.Close() })
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- New(peer).CreateUserWithEmailVerification(&model.User{ID: id, Username: id, Email: email}, id, now)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else if err.Error() != "邮箱已被注册" {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("successful registrations=%d want 1", success)
	}
	var consumed int64
	if err := db.Model(&model.EmailVerificationCode{}).Where("used_at IS NOT NULL").Count(&consumed).Error; err != nil || consumed != 1 {
		t.Fatalf("consumed=%d err=%v", consumed, err)
	}
}

func TestGmailMailboxLegacyLookupsRemainExact(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	r := New(db)
	for _, user := range []model.User{{ID: "one", Username: "one", Email: "a.b+old@gmail.com"}, {ID: "two", Username: "two", Email: "ab@gmail.com"}} {
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
		got, err := r.UserByEmail(user.Email)
		if err != nil || got.ID != user.ID {
			t.Fatalf("lookup %q=%v err=%v", user.Email, got, err)
		}
	}
	if err := r.CheckEmailAvailable("ab+new@googlemail.com", ""); err == nil {
		t.Fatal("legacy alias collision not detected")
	}
	if err := r.CheckEmailAvailable("a.b+new@example.com", ""); err != nil {
		t.Fatal(err)
	}
}

func TestGmailMailboxVerificationEntryPoints(t *testing.T) {
	for _, mode := range []string{"ticket", "oauth", "bind", "first-user"} {
		t.Run(mode, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			t.Cleanup(func() { _ = sqlDB.Close() })
			if err := db.AutoMigrate(&model.User{}, &model.AuthVerification{}, &model.UserIdentity{}, &model.CreditAccount{}); err != nil {
				t.Fatal(err)
			}
			r := New(db)
			if err := db.Create(&model.User{ID: "owner", Username: "owner", Email: "a.b@gmail.com"}).Error; err != nil {
				t.Fatal(err)
			}
			user := model.User{ID: "new", Username: "new", Email: "ab+tag@googlemail.com", Status: model.UserStatusActive}
			v := model.AuthVerification{ID: "ticket", UserID: "new", Email: user.Email, Ready: true, ExpiresAt: time.Now().Add(time.Hour)}
			if err := db.Create(&v).Error; err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "ticket":
				err = r.CreateUserWithVerification(&user, v.ID)
			case "oauth":
				err = r.CreateOAuthUser(&user, &model.UserIdentity{ID: "identity", UserID: user.ID, Provider: "linuxdo", Subject: "subject"})
			case "first-user":
				err = r.CreateRegisteredUser(&user)
			case "bind":
				user.Email = ""
				if err := db.Create(&user).Error; err != nil {
					t.Fatal(err)
				}
				_, err = r.CompleteAuthVerification(&v, true)
			}
			if err == nil || err.Error() != "邮箱已被注册" {
				t.Fatalf("alias accepted or unexpected error: %v", err)
			}
			stored, err := r.AuthVerification(v.ID)
			if err != nil || stored.UsedAt != nil {
				t.Fatalf("rejected collision consumed ticket: %v err=%v", stored, err)
			}
		})
	}
}
