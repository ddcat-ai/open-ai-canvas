package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// claimNextRow 在事务内选出一条可领取记录并写入租约。PostgreSQL 用 SKIP LOCKED
// 跳过其他实例已锁定的行；其他方言依靠带可用条件的更新，保证同一行只被领取一次。
func claimNextRow[T any](
	r *Repository,
	target *T,
	idOf func(*T) string,
	now time.Time,
	available string,
	availableArgs []any,
	order string,
	updates func(time.Time) map[string]any,
) (*T, error) {
	err := r.db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where(available, availableArgs...).Order(order).Limit(1)
		if r.Dialect() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		result := query.Find(target)
		if result.Error != nil || result.RowsAffected == 0 {
			var zero T
			*target = zero
			return result.Error
		}
		id := idOf(target)
		claim := tx.Model(target).Where("id = ?", id)
		if r.Dialect() != "postgres" {
			claim = claim.Where(available, availableArgs...)
		}
		updated := claim.Updates(updates(now))
		if updated.Error != nil || updated.RowsAffected == 0 {
			var zero T
			*target = zero
			return updated.Error
		}
		if err := tx.First(target, "id = ?", id).Error; err != nil {
			var zero T
			*target = zero
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if idOf(target) == "" {
		return nil, nil
	}
	return target, nil
}
