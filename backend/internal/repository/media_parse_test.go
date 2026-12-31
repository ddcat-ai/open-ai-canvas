package repository

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestMediaParseAdmissionAndRollback(t *testing.T) {
	repo := setupBillingPoolTestRepo(t)
	if err := repo.db.AutoMigrate(&model.MediaParseLog{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "parser-user", Username: "parser"}
	if err := repo.db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Create(&model.CreditAccount{UserID: user.ID, ImageAvailableMicrocredits: 500, VideoAvailableMicrocredits: 500}).Error; err != nil {
		t.Fatal(err)
	}
	makeLog := func() model.MediaParseLog {
		return model.MediaParseLog{ID: newRepositoryID(), UserID: user.ID, RequestKey: newRepositoryID(), Platform: "小红书", Status: "pending"}
	}
	first := makeLog()
	order := &model.BillingOrder{ID: newRepositoryID(), UserID: user.ID, IdempotencyKey: newRepositoryID(), AmountMicrocredits: 100, Capability: "media_parse", Status: model.BillingStatusReserved}
	first.OrderID = order.ID
	if err := repo.BeginMediaParse(&first, order, 1, 1); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatal("dedicated credits must not pay for parsing", err)
	}
	first.OrderID = ""
	if err := repo.BeginMediaParse(&first, nil, 1, 1); err != nil {
		t.Fatal("failed reservation must leave the quota intact", err)
	}
	next := makeLog()
	if err := repo.BeginMediaParse(&next, nil, 1, 5); !errors.Is(err, ErrParseConcurrency) {
		t.Fatal("concurrency", err)
	}
	first.Status = "success"
	if err := repo.FinishMediaParse(first); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishMediaParse(first); !errors.Is(err, ErrBillingStateConflict) {
		t.Fatal("settlement must be final", err)
	}
	if err := repo.BeginMediaParse(&next, nil, 1, 1); !errors.Is(err, ErrParseDaily) {
		t.Fatal("daily", err)
	}
	history, err := repo.MediaParseHistory(1, "parser", "小红书", "success")
	if err != nil || history.Today != 1 || history.Total != 1 || history.Succeeded != 1 || len(history.Items) != 1 || history.Items[0].Username != "parser" {
		t.Fatal(history, err)
	}
}
