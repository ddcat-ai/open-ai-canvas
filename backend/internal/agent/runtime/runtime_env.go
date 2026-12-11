package runtime

import (
	"os"
	"path/filepath"
	"strings"
)

// runtimeEnv 组装子进程环境。白名单是硬边界：宿主环境整体不进子进程，数据库连接
// 与其它密钥都拿不到。DSH 形态额外注入本次 run 的运行期事实——系统渠道 ID、模型
// SKU、后端 origin、MCP 桥坐标、用户与运行 ID；API Key 也只在这里出现（进程环境，
// 不进请求 JSON、不落盘、不写日志、不进 URL）。
//
// 非 DSH 形态的环境与今天逐字不变。
func runtimeEnv(request ProcessRequest, secrets RunSecrets, runDir string, runtimeDir string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"NODE_ENV=production",
		"YINGCE_AGENT_RUN_DIR=" + runDir,
		"HOME=" + runDir,
		"TMPDIR=" + runDir,
	}
	facts := request.DSH
	if facts == nil {
		return env
	}
	// 密钥优先取宿主显式传入的；独立 agent 容器形态下宿主进程是 agent 服务，
	// 那里由容器环境提供同一把密钥（请求 JSON 里两种形态都不带密钥）。
	apiKey := strings.TrimSpace(secrets.APIKey)
	if apiKey == "" {
		apiKey = strings.TrimSpace(os.Getenv("YINGCE_API_KEY"))
	}
	return append(env,
		"YINGCE_BACKEND_ORIGIN="+facts.BackendOrigin,
		"YINGCE_SYSTEM_CHANNEL_ID="+facts.SystemChannelID,
		"YINGCE_SYSTEM_MODEL_ID="+facts.SystemModelID,
		"YINGCE_API_KEY="+apiKey,
		"YINGCE_MCP_BRIDGE_CMD="+facts.MCPBridgeCmd,
		"YINGCE_MCP_BRIDGE_ARGS="+facts.MCPBridgeArgs,
		"YINGCE_MCP_USER_ID="+facts.UserID,
		"YINGCE_MCP_RUN_ID="+facts.RunID,
		// 声明通道：模型自己声明的待执行调用由观察到它的那一侧登记（MCP 客户端不能自报）。
		"YINGCE_MCP_DECLARE_CMD="+facts.MCPBridgeCmd,
		"YINGCE_MCP_DECLARE_ARGS=[\"--declare\"]",
		// MCP server 的绝对路径：profile 的缺省值是仓库相对路径，容器里解析不到。
		"YINGCE_MCP_SERVER_PATH="+filepath.Join(runtimeDir, "mcp-server.mjs"),
		// DSH CLI 的配置目录（非敏感路径）：影策 profile 就在 $DSH_HOME/profiles/<name> 下，
		// 不传它的话 DSH 会退回 HOME（= 本轮临时目录），找不到影策的 profile。
		dshHomeEnv(),
		// MCP 执行桥是 Go 进程：它必须打开与后端同一个数据目录，否则工具闸会落到空库上。
		// 变量名沿用后端自己的约定（cmd/mcp-stdio 读的就是这两个）。
		"CANVAS_BACKEND_DATA_DIR="+os.Getenv("CANVAS_BACKEND_DATA_DIR"),
		"CANVAS_AUTO_MIGRATE="+os.Getenv("CANVAS_AUTO_MIGRATE"),
	)
}

// dshHomeEnv 透传 DSH CLI 的 home 目录；宿主没配就为空（DSH 按自己的缺省找）。
func dshHomeEnv() string {
	home := strings.TrimSpace(os.Getenv("DSH_HOME"))
	if home == "" {
		return "DSH_HOME="
	}
	return "DSH_HOME=" + home
}
