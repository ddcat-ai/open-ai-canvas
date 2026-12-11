// Command mcp-stdio 是影策工具面 MCP 桥的生产入口：把 stdin / stdout 接到
// ServeCloudAgentMCPStdio，行分隔 JSON 协议（{"op":"list"} / {"op":"call"}）。
//
// 身份边界（不得放宽）：用户与运行身份只从启动参数或环境变量取，请求体里没有
// 身份字段——MCP 客户端不能自报身份。缺身份直接失败，不回落到任何默认值。
//
// 声明通道（不得放宽）：只有带 --declare 启动的桥实例才接受 {"op":"declare"}。
// MCP server 侧拉起的桥实例（profile 的 YINGCE_MCP_BRIDGE_ARGS）不带这个开关，
// 所以 MCP 客户端无法自己声明待执行调用；声明只能来自观察到模型工具调用的那一侧。
//
// 本入口只监听 stdio：不起 HTTP、不注册路由、不启动 worker、不播种业务数据。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/database"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func main() {
	if err := run(context.Background()); err != nil {
		// stdout 是行协议通道，诊断一律走 stderr。
		fmt.Fprintf(os.Stderr, "mcp-stdio: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	var (
		userID      = flag.String("user-id", "", "本次桥实例绑定的用户 ID（缺省读 YINGCE_MCP_USER_ID）")
		runID       = flag.String("run-id", "", "本次桥实例绑定的运行 ID（缺省读 YINGCE_MCP_RUN_ID）")
		declare     = flag.Bool("declare", false, "允许本实例接受 {\"op\":\"declare\"}（仅声明侧桥实例使用）")
		declareWait = flag.String("declare-wait", "", "call 等待声明落库的上限，如 10s（缺省读 YINGCE_MCP_DECLARE_WAIT_MS）")
	)
	flag.Parse()

	identity := strings.TrimSpace(*userID)
	if identity == "" {
		identity = strings.TrimSpace(os.Getenv("YINGCE_MCP_USER_ID"))
	}
	execution := strings.TrimSpace(*runID)
	if execution == "" {
		execution = strings.TrimSpace(os.Getenv("YINGCE_MCP_RUN_ID"))
	}
	if identity == "" || execution == "" {
		return errors.New("缺少用户或运行标识：MCP 桥的身份必须由入口固定（--user-id/--run-id 或 YINGCE_MCP_USER_ID/YINGCE_MCP_RUN_ID）")
	}
	wait, err := declarationWait(*declareWait)
	if err != nil {
		return err
	}

	dataDir := env("CANVAS_BACKEND_DATA_DIR", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	db, err := database.Open(database.Config{
		Driver:  env("CANVAS_DATABASE_DRIVER", "sqlite"),
		DSN:     os.Getenv("DATABASE_URL"),
		DataDir: dataDir,
	})
	if err != nil {
		return err
	}
	if err := database.ConfigurePool(db); err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	autoMigrate, err := envBool("CANVAS_AUTO_MIGRATE", true)
	if err != nil {
		return err
	}
	if autoMigrate {
		err = database.MigrateSchema(db)
	} else {
		err = database.RequireSchemaVersion(db)
	}
	if err != nil {
		return err
	}

	svc := service.New(repository.New(db), dataDir)
	defer svc.Close()
	if *declare {
		// 声明侧实例：只登记模型已声明的待执行调用，不执行任何工具。
		return svc.ServeCloudAgentMCPDeclareStdio(ctx, identity, execution, os.Stdin, os.Stdout)
	}
	// MCP server 侧实例：不开启声明通道（MCP 客户端不能自声明），call 有界等待声明落库。
	return svc.ServeCloudAgentMCPCallStdio(ctx, identity, execution, os.Stdin, os.Stdout, wait)
}

// declarationWait 解析声明等待上限：命令行优先，其次环境变量毫秒值，缺省 10s。
func declarationWait(raw string) (time.Duration, error) {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		parsed, err := time.ParseDuration(trimmed)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf("--declare-wait 必须是正时长，例如 10s")
		}
		return parsed, nil
	}
	if trimmed := strings.TrimSpace(os.Getenv("YINGCE_MCP_DECLARE_WAIT_MS")); trimmed != "" {
		milliseconds, err := strconv.Atoi(trimmed)
		if err != nil || milliseconds < 0 {
			return 0, fmt.Errorf("YINGCE_MCP_DECLARE_WAIT_MS 必须是非负整数毫秒")
		}
		return time.Duration(milliseconds) * time.Millisecond, nil
	}
	return 10 * time.Second, nil
}

func env(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s 必须是 true 或 false", key)
	}
	return parsed, nil
}
