package repository

import (
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/model"
)

func newM047Repository(t *testing.T) *Repository {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "m047-drama.db") + "?_busy_timeout=5000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.DramaEpisode{}, &model.DramaShot{}, &model.DramaSegment{}, &model.DramaCast{}); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

// 带 revision 的脚本写入成功后版本必须递增，另一个基于同一基线的写入应被拒绝。
func TestAuditM047ApplyDramaScriptIncrementsRevision(t *testing.T) {
	repo := newM047Repository(t)
	const projectID, episodeID = "m047-project", "m047-episode"
	episode := model.DramaEpisode{ID: episodeID, ProjectID: projectID, Number: 1, Revision: 3, Stage: model.DramaEpisodeScript}
	if err := repo.db.Create(&episode).Error; err != nil {
		t.Fatal(err)
	}
	base := episode.Revision
	first := map[string]any{"stage": model.DramaEpisodePrompts}
	applied, err := repo.ApplyDramaScript(episodeID, &base, first, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !applied {
		t.Fatal("first ApplyDramaScript() applied = false, want true")
	}
	current, err := repo.DramaEpisode(projectID, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != base+1 {
		t.Fatalf("episode revision = %d, want %d", current.Revision, base+1)
	}
	second := map[string]any{"stage": model.DramaEpisodePrompts}
	applied, err = repo.ApplyDramaScript(episodeID, &base, second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if applied {
		t.Fatal("second ApplyDramaScript() with stale baseline applied = true, want false")
	}
}

// 镜头的 look_cast_ids_json 损坏时删除造型应返回错误，不能把引用静默清空。
func TestAuditM047DeleteDramaCastLookRejectsCorruptShotJSON(t *testing.T) {
	repo := newM047Repository(t)
	const projectID, lookID, shotID = "m047-look-project", "m047-look", "m047-shot"
	look := model.DramaCast{ID: lookID, ProjectID: projectID, Kind: "character", ParentID: "m047-character", LookName: "夜行装"}
	if err := repo.db.Create(&look).Error; err != nil {
		t.Fatal(err)
	}
	corrupt := `{"broken":`
	shot := model.DramaShot{ID: shotID, ProjectID: projectID, EpisodeID: "m047-look-episode", LookCastIDsJSON: corrupt}
	if err := repo.db.Create(&shot).Error; err != nil {
		t.Fatal(err)
	}
	// 查询条件按 look id 子串匹配，用同时包含 lookID 的损坏 JSON 命中该镜头。
	if err := repo.db.Model(&model.DramaShot{}).Where("id = ?", shotID).Update("look_cast_ids_json", `["`+lookID+`", broken`).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteDramaCastLook(projectID, lookID); err == nil {
		t.Fatal("DeleteDramaCastLook() error = nil, want JSON parse error")
	}
	current, err := repo.DramaShot(projectID, shotID)
	if err != nil {
		t.Fatal(err)
	}
	if current.LookCastIDsJSON != `["`+lookID+`", broken` {
		t.Fatalf("corrupt shot JSON was rewritten: %q", current.LookCastIDsJSON)
	}
}
