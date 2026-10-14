package repository

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresConcurrentSubscriptionPurchasesRespectLimit(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CANVAS_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	base, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	baseSQL, err := base.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer baseSQL.Close()
	schema := fmt.Sprintf("subscription_purchase_%d", time.Now().UnixNano())
	if err := base.Exec(`CREATE SCHEMA "` + schema + `"`).Error; err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := base.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error; err != nil {
			t.Errorf("drop schema: %v", err)
		}
	}()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	db, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := db.AutoMigrate(
		&model.User{}, &model.CreditAccount{}, &model.PaymentOrder{}, &model.SubscriptionPlan{},
		&model.SubscriptionPlanSpec{}, &model.UserSubscription{},
	); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "buyer", Username: "buyer"}).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	for _, price := range []int64{3000, 0} {
		t.Run(fmt.Sprintf("price-%d", price), func(t *testing.T) {
			plan, spec := seedPurchasePlan(t, db, fmt.Sprintf("price-%d", price), price)
			start := make(chan struct{})
			results := make(chan error, 2)
			var group sync.WaitGroup
			for _, key := range []string{"one", "two"} {
				group.Add(1)
				go func(key string) {
					defer group.Done()
					<-start
					key = fmt.Sprintf("%d-%s", price, key)
					var err error
					if price > 0 {
						_, _, err = repo.CreatePaymentOrder(purchasePlanOrder(spec, key))
					} else {
						_, _, err = repo.GrantFreeSubscription("buyer", SubscriptionGrantRequest{
							PlanID: plan.ID, SpecID: spec.ID, ValidityDays: 30, Source: model.SubscriptionSourcePurchase,
						}, key, "Free plan")
					}
					results <- err
				}(key)
			}
			close(start)
			group.Wait()
			close(results)
			granted := 0
			for err := range results {
				if err == nil {
					granted++
				} else if !errors.Is(err, ErrPlanPurchaseLimitReached) {
					t.Fatalf("unexpected purchase error: %v", err)
				}
			}
			if granted != 1 {
				t.Fatalf("concurrent purchases=%d, want 1", granted)
			}
		})
	}
}
