package repository

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestCreationConversationMessageStatsAndByIDs(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:creation-history-stats?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CreationConversationMessage{}); err != nil {
		t.Fatal(err)
	}
	messages := []model.CreationConversationMessage{
		{UserID: "user", ConversationID: "conv", ID: "m1", Revision: 1, Sequence: 2, PayloadJSON: "abc"},
		{UserID: "user", ConversationID: "conv", ID: "m2", Revision: 1, Sequence: 5, PayloadJSON: "hello"},
		{UserID: "other", ConversationID: "conv", ID: "m3", Revision: 1, Sequence: 9, PayloadJSON: "zzzz"},
	}
	if err := db.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	stats, err := repo.CreationConversationMessageStats("user", "conv")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Count != 2 || stats.PayloadBytes != 8 || stats.MaxSequence != 5 {
		t.Fatalf("stats = %+v", stats)
	}
	rows, err := repo.CreationConversationMessagesByIDs("user", "conv", []string{"m1", "m3"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "m1" {
		t.Fatalf("rows = %+v", rows)
	}
}
