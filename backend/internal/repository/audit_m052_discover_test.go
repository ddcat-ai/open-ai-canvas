package repository

import (
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func TestM052UpdateDiscoverCanvasFieldsRejectsNonWhitelistedColumns(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	row := model.DiscoverCanvas{ID: "m052-discover", Title: "模板", Status: model.DiscoverCanvasStatusPublished}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	err := repo.UpdateDiscoverCanvasFields(row.ID, map[string]any{"clone_count": 9, "like_count": 5})
	if err == nil {
		t.Fatal("expected non-whitelisted column update to be rejected")
	}
	var stored model.DiscoverCanvas
	if err := db.First(&stored, "id = ?", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.CloneCount != 0 || stored.LikeCount != 0 {
		t.Fatalf("clone_count=%d like_count=%d, want both 0", stored.CloneCount, stored.LikeCount)
	}
}

func TestM052UpdateDiscoverCanvasCloneFieldsReturnsRecordNotFound(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	err := repo.UpdateDiscoverCanvasCloneFields("m052-missing-clone", map[string]any{"progress": 50})
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("err = %v, want gorm.ErrRecordNotFound", err)
	}
}

func TestM052ToggleLikeSkipsDecrementWhenLikeRowAlreadyDeleted(t *testing.T) {
	db := newM027Repository(t)
	repo := New(db)
	const discoverID = "m052-like-discover"
	const userID = "m052-like-user"
	if err := db.Create(&model.DiscoverCanvas{ID: discoverID, Title: "模板", Status: model.DiscoverCanvasStatusPublished, LikeCount: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DiscoverCanvasLike{ID: "m052-like-row", DiscoverID: discoverID, UserID: userID, CreatedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}

	var once sync.Once
	callbackName := "audit_m052_concurrent_unlike_" + t.Name()
	if err := db.Callback().Delete().Before("gorm:delete").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Table != "discover_canvas_likes" {
			if _, ok := tx.Statement.Dest.(*model.DiscoverCanvasLike); !ok {
				return
			}
		}
		once.Do(func() {
			// Simulate another transaction having deleted the like row first: the
			// conditional DELETE now matches zero rows.
			tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{clause.Eq{Column: clause.Column{Name: "id"}, Value: "m052-like-already-deleted"}}})
		})
	}); err != nil {
		t.Fatal(err)
	}
	defer db.Callback().Delete().Remove(callbackName)

	liked, count, err := repo.ToggleDiscoverCanvasLike(discoverID, userID, "m052-like-new")
	if err != nil {
		t.Fatalf("ToggleDiscoverCanvasLike err = %v", err)
	}
	if liked {
		t.Fatal("liked = true, want false")
	}
	if count != 1 {
		t.Fatalf("like_count = %d, want 1 (decrement must be skipped when 0 rows deleted)", count)
	}
}
