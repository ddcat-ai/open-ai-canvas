package app

import (
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestMyPaymentOrdersPageReturnsPersistedSnapshot(t *testing.T) {
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.PaymentOrder{}); err != nil {
		t.Fatal(err)
	}
	order := model.PaymentOrder{ID: "order", UserID: "buyer", Currency: "CNY", AmountFen: 950, ChargeCurrency: "USD", ChargeAmountFen: 130, ProductKind: "storage"}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	svc := Service{repo: repository.New(db)}
	for _, want := range []struct {
		currency string
		kind     model.TopupProductKind
	}{{"CNY", "storage"}, {"", ""}} {
		if err := db.Model(&order).Updates(map[string]any{"currency": want.currency, "product_kind": want.kind}).Error; err != nil {
			t.Fatal(err)
		}
		result, err := svc.MyPaymentOrdersPage(&model.User{ID: "buyer"}, "all", 1, 10)
		if err != nil || len(result.Records) != 1 {
			t.Fatalf("page=%+v err=%v", result, err)
		}
		got := result.Records[0]
		if got.Currency != want.currency || got.ProductKind != want.kind || got.AmountFen != 950 {
			t.Fatalf("snapshot=%+v want=%+v", got, want)
		}
	}
}
