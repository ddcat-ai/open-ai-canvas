package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/database"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func main() {
	command := "up"
	if len(os.Args) > 1 {
		command = strings.ToLower(strings.TrimSpace(os.Args[1]))
	}
	apply := false
	if command == "repair-asset-bytes" || command == "repair-canvas-resources" || command == "convert-legacy-ledger" {
		if len(os.Args) == 3 && os.Args[2] == "--apply" {
			apply = true
		} else if len(os.Args) > 2 {
			log.Fatalf("用法：migrate-schema %s [--apply]；默认只检查", command)
		}
	}
	if command == "repair-canvas-resources" && strings.TrimSpace(os.Getenv("CANVAS_BACKEND_DATA_DIR")) == "" && strings.TrimSpace(os.Getenv("DATABASE_URL")) == "" {
		log.Fatal("资源修复必须显式设置 CANVAS_BACKEND_DATA_DIR 或 DATABASE_URL；拒绝使用默认数据库")
	}
	db, err := database.Open(database.Config{
		Driver:  env("CANVAS_DATABASE_DRIVER", "sqlite"),
		DSN:     os.Getenv("DATABASE_URL"),
		DataDir: env("CANVAS_BACKEND_DATA_DIR", "data"),
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := database.ConfigurePool(db); err != nil {
		log.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()

	switch command {
	case "convert-legacy-ledger":
		if strings.TrimSpace(os.Getenv("DATABASE_URL")) == "" && strings.TrimSpace(os.Getenv("CANVAS_BACKEND_DATA_DIR")) == "" {
			log.Fatal("旧站迁移转换必须显式设置 DATABASE_URL 或 CANVAS_BACKEND_DATA_DIR")
		}
		report, convertErr := database.ConvertLegacyLedger(db, apply)
		encoded, err := json.Marshal(report)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(encoded))
		if convertErr != nil {
			log.Fatal(convertErr)
		}
		return
	case "migrate-sms-settings":
		if strings.TrimSpace(os.Getenv("CANVAS_BACKEND_DATA_DIR")) == "" {
			log.Fatal("短信配置转换必须显式设置 CANVAS_BACKEND_DATA_DIR 并保留原 .settings-key")
		}
		if err := database.RequireSchemaVersion(db); err != nil {
			log.Fatal(err)
		}
		svc := service.New(repository.New(db), os.Getenv("CANVAS_BACKEND_DATA_DIR"))
		report, migrationErr := svc.MigrateLegacySMSSetting(false)
		encoded, err := json.Marshal(report)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(encoded))
		if migrationErr != nil {
			log.Fatal(migrationErr)
		}
		return
	case "repair-canvas-resources":
		if err := database.RequireSchemaVersion(db); err != nil {
			log.Fatal(err)
		}
		report, repairErr := canvas.RepairCanvasResources(db, apply)
		encoded, err := json.Marshal(report)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(encoded))
		if repairErr != nil {
			log.Fatal(repairErr)
		}
		if report.Unresolved > 0 {
			log.Fatal("存在需人工处理的画布，请按报告恢复历史或重新上传；未删除主媒体")
		}
		return
	case "repair-asset-bytes":
		report, repairErr := canvas.RepairAssetBytes(db, apply)
		encoded, err := json.Marshal(report)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(encoded))
		if repairErr != nil {
			log.Fatal(repairErr)
		}
		if len(report.Unresolved) > 0 {
			log.Fatal("存在未修复素材，请按报告核查；未删除或填零")
		}
		return
	case "up":
		if err := database.MigrateSchema(db); err != nil {
			log.Fatal(err)
		}
	case "status":
	case "verify":
		if err := database.RequireSchemaVersion(db); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatalf("未知命令 %q；可用命令：up、status、verify、convert-legacy-ledger、migrate-sms-settings、repair-asset-bytes、repair-canvas-resources", command)
	}
	status, err := database.ReadSchemaStatus(db)
	if err != nil {
		log.Fatal(err)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(encoded))
}

func env(key string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
