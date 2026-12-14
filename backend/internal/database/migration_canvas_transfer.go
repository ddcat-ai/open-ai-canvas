package database

import (
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func migrateCanvasTransfer(tx *gorm.DB) error {
	return tx.AutoMigrate(&model.CanvasTransferExport{}, &model.CanvasTransferImport{})
}
