package database

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func migrateTaskResourceReferences(tx *gorm.DB) error {
	if !tx.Migrator().HasColumn(&model.Task{}, "ResourceReferencesIndexed") {
		if err := tx.Migrator().AddColumn(&model.Task{}, "ResourceReferencesIndexed"); err != nil {
			return err
		}
	}
	if err := tx.AutoMigrate(&model.TaskResourceReference{}); err != nil {
		return err
	}
	if !tx.Migrator().HasConstraint(&model.Task{}, "ResourceReferences") {
		if err := tx.Migrator().CreateConstraint(&model.Task{}, "ResourceReferences"); err != nil {
			return err
		}
	}
	if err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_tasks_pending_resource_index
		ON tasks (id) WHERE resource_references_indexed = false`).Error; err != nil {
		return err
	}
	// Legacy writers leave changed tasks unindexed so lookups still read their live JSON.
	if tx.Dialector.Name() == "postgres" {
		if err := tx.Exec(`CREATE OR REPLACE FUNCTION invalidate_task_resource_index() RETURNS trigger
			LANGUAGE plpgsql AS $$
			BEGIN
				NEW.resource_references_indexed := false;
				RETURN NEW;
			END;
			$$`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DROP TRIGGER IF EXISTS invalidate_task_resource_index ON tasks`).Error; err != nil {
			return err
		}
		return tx.Exec(`CREATE TRIGGER invalidate_task_resource_index
			BEFORE UPDATE OF input_json, result_json ON tasks
			FOR EACH ROW WHEN (OLD.input_json IS DISTINCT FROM NEW.input_json OR OLD.result_json IS DISTINCT FROM NEW.result_json)
			EXECUTE FUNCTION invalidate_task_resource_index()`).Error
	}
	return tx.Exec(`CREATE TRIGGER IF NOT EXISTS invalidate_task_resource_index
		AFTER UPDATE OF input_json, result_json ON tasks
		WHEN OLD.input_json IS NOT NEW.input_json OR OLD.result_json IS NOT NEW.result_json
		BEGIN
			UPDATE tasks SET resource_references_indexed = false WHERE id = NEW.id;
		END`).Error
}
