package database

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestDramaEpisodeRewriteMigrationPreservesExistingRelease(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec("CREATE TABLE drama_episodes (id TEXT PRIMARY KEY, media_released BOOLEAN NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO drama_episodes (id, media_released) VALUES ('episode', true)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE drama_jobs (id TEXT PRIMARY KEY, status TEXT NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO drama_jobs (id, status) VALUES ('job', 'queued')").Error; err != nil {
		t.Fatal(err)
	}
	for _, item := range schemaMigrations {
		if item.name == "drama_episode_rewrite_review" {
			if err := item.apply(db); err != nil {
				t.Fatal(err)
			}
		}
	}
	var released int64
	if err := db.Table("drama_episodes").Where("id = ? AND media_released = ? AND rewrite_review_required = ?", "episode", true, false).Count(&released).Error; err != nil || released != 1 {
		t.Fatalf("migrated released episodes = %d, err = %v", released, err)
	}
	var ordinary int64
	if err := db.Table("drama_jobs").Where("id = ? AND status = ? AND run_while_paused = ?", "job", "queued", false).Count(&ordinary).Error; err != nil || ordinary != 1 {
		t.Fatalf("migrated ordinary jobs = %d, err = %v", ordinary, err)
	}
}

func TestDramaEpisodeDialogueAndExcerptMigrationsPreserveLegacySources(t *testing.T) {
	db, err := Open(Config{Driver: "sqlite", DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec("CREATE TABLE drama_episodes (id TEXT PRIMARY KEY, chapter_ids_json TEXT NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	const chapterIDs = `["chapter-1"]`
	if err := db.Exec("INSERT INTO drama_episodes (id, chapter_ids_json) VALUES (?, ?)", "legacy", chapterIDs).Error; err != nil {
		t.Fatal(err)
	}
	for _, migration := range schemaMigrations {
		if migration.name == "drama_episode_novel_dialogue_mode" || migration.name == "drama_episode_source_windows" {
			if err := migration.apply(db); err != nil {
				t.Fatal(err)
			}
		}
	}
	var episode model.DramaEpisode
	err = db.Select("id", "chapter_ids_json", "novel_dialogue_mode", "source_windows_json").First(&episode, "id = ?", "legacy").Error
	if err != nil || episode.ChapterIDsJSON != chapterIDs || episode.NovelDialogueMode != "" || episode.SourceWindowsJSON != "" {
		t.Fatalf("migrated legacy chapter and dialogue = %+v, %v", episode, err)
	}
}
