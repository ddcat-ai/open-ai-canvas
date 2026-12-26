package repository

import (
	"fmt"

	"yingce/backend/internal/model"
)

// Canvas 数据访问层扩展

// Canvas 获取画布
func (r *Repository) Canvas(userID, canvasID string) (model.Canvas, error) {
	var canvas model.Canvas
	err := r.db.Where("user_id = ? AND id = ?", userID, canvasID).First(&canvas).Error
	if err != nil {
		return canvas, fmt.Errorf("get canvas: %w", err)
	}
	return canvas, nil
}
