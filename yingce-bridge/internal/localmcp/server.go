package localmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"yingce/bridge/internal/cloudapi"
	"yingce/bridge/internal/identity"
)

// ServeStdio runs a bidirectional MCP server over stdio so local Codex / Claude Code / Cursor / Antigravity
// can inspect account/balance, manage canvases & nodes, orchestrate short-drama pipelines, explore models,
// and query resources & tasks using the paired device credential (with automatic 401 Ed25519 token refresh).
func ServeStdio(ctx context.Context, store *identity.Store) error {
	c := cloudapi.New(store)
	if _, err := c.Binding(); err != nil {
		return err
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "yingpix-bridge", Version: "2.1.0"}, nil)

	// === 账号与积分 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_whoami",
		Description: "获取当前已绑定影绘账号信息、设备信息、积分余额摘要与功能开关",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/whoami", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_wallet_balance",
		Description: "查询当前影绘账号的可用积分与冻结积分余额",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/wallet/balance", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 画布与节点 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_list_canvases",
		Description: "列出当前绑定影绘账号下的在线画布摘要（支持搜索与分页）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Search string `json:"search,omitempty" jsonschema:"可选：按标题关键词搜索"`
		Page   int    `json:"page,omitempty" jsonschema:"页码（默认1）"`
		Limit  int    `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if s := strings.TrimSpace(args.Search); s != "" {
			q.Set("search", s)
		}
		if args.Page > 0 {
			q.Set("page", strconv.Itoa(args.Page))
		}
		if args.Limit > 0 {
			q.Set("limit", strconv.Itoa(args.Limit))
		}
		path := "/canvases"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_create_canvas",
		Description: "在当前影绘账号下新建一块在线画布，返回 canvasId 与初始 revision",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Title       string `json:"title" jsonschema:"画布标题"`
		Description string `json:"description,omitempty" jsonschema:"可选：画布描述"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodPost, "/canvases", map[string]any{
			"title":       args.Title,
			"description": args.Description,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_get_canvas",
		Description: "读取指定在线画布的节点、连线与当前 revision；默认 mode=summary 省上下文，传 nodeId 可精准读取单节点完整正文，传 mode=full 返回全量内容",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		CanvasID string `json:"canvasId" jsonschema:"画布 ID"`
		Mode     string `json:"mode,omitempty" jsonschema:"可选：summary（默认）或 full"`
		NodeID   string `json:"nodeId,omitempty" jsonschema:"可选：仅读取该单个节点的完整正文与元数据"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if m := strings.TrimSpace(args.Mode); m != "" {
			q.Set("mode", m)
		}
		if nid := strings.TrimSpace(args.NodeID); nid != "" {
			q.Set("nodeId", nid)
		}
		path := "/canvases/" + url.PathEscape(strings.TrimSpace(args.CanvasID))
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_apply_canvas_ops",
		Description: "批量修改指定在线画布（支持 add_node / update_node / connect_nodes / delete_node），add_node 支持 resourceId / afterNodeId / connectFrom / metadata 与自动无重叠排版，带 revision 乐观锁",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		CanvasID         string           `json:"canvasId" jsonschema:"画布 ID"`
		ExpectedRevision int64            `json:"expectedRevision,omitempty" jsonschema:"读取画布时拿到的 revision"`
		Ops              []map[string]any `json:"ops" jsonschema:"画布操作数组（1-25 项）"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(strings.TrimSpace(args.CanvasID))+"/ops", map[string]any{
			"expectedRevision": args.ExpectedRevision,
			"ops":              args.Ops,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 短剧流水线 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_list_dramas",
		Description: "列出当前影绘账号下的短剧项目列表与制作进度",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Status string `json:"status,omitempty" jsonschema:"可选：按状态过滤"`
		Page   int    `json:"page,omitempty" jsonschema:"页码（默认1）"`
		Limit  int    `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if s := strings.TrimSpace(args.Status); s != "" {
			q.Set("status", s)
		}
		if args.Page > 0 {
			q.Set("page", strconv.Itoa(args.Page))
		}
		if args.Limit > 0 {
			q.Set("limit", strconv.Itoa(args.Limit))
		}
		path := "/dramas"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_get_drama",
		Description: "读取指定短剧项目详情、配置、分集状态汇总与当前流水线阶段",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		DramaID string `json:"dramaId" jsonschema:"短剧项目 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/dramas/"+url.PathEscape(strings.TrimSpace(args.DramaID)), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_get_drama_episode",
		Description: "读取短剧指定单集的剧本、剧情段与全部分镜镜头详情（episodeRef 可传 episodeId 或 1-based 集号如 '1'）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		DramaID    string `json:"dramaId" jsonschema:"短剧项目 ID"`
		EpisodeRef string `json:"episodeRef" jsonschema:"分集 ID 或集号（如 1）"`
	}) (*mcp.CallToolResult, any, error) {
		path := fmt.Sprintf("/dramas/%s/episodes/%s",
			url.PathEscape(strings.TrimSpace(args.DramaID)),
			url.PathEscape(strings.TrimSpace(args.EpisodeRef)))
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_list_drama_casts",
		Description: "列出短剧项目下的角色、场景、道具定妆档案与参考图资源 ID",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		DramaID string `json:"dramaId" jsonschema:"短剧项目 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/dramas/"+url.PathEscape(strings.TrimSpace(args.DramaID))+"/casts", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_create_drama",
		Description: "新建短剧项目草稿（可导入小说、剧本或分镜文本）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Name        string `json:"name" jsonschema:"短剧项目名称"`
		SourceText  string `json:"sourceText" jsonschema:"小说/剧本/分镜正文"`
		InputFormat string `json:"inputFormat,omitempty" jsonschema:"输入格式：novel（默认）| script | storyboard"`
		StylePrompt string `json:"stylePrompt,omitempty" jsonschema:"可选：画面风格提示词"`
		AutoStart   bool   `json:"autoStart,omitempty" jsonschema:"可选：创建后是否立即启动流水线（高消耗操作请先确认）"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodPost, "/dramas", map[string]any{
			"name":        args.Name,
			"sourceText":  args.SourceText,
			"inputFormat": args.InputFormat,
			"stylePrompt": args.StylePrompt,
			"autoStart":   args.AutoStart,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_drama_action",
		Description: "控制短剧项目流水线：start（启动）/ pause（暂停）/ retry（失败重试，scope 可选 all|images|videos）。执行 start/retry 前请先向用户确认余额与范围",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		DramaID string `json:"dramaId" jsonschema:"短剧项目 ID"`
		Action  string `json:"action" jsonschema:"start | pause | retry"`
		Scope   string `json:"scope,omitempty" jsonschema:"retry 时可选：all | images | videos"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodPost, "/dramas/"+url.PathEscape(strings.TrimSpace(args.DramaID))+"/actions", map[string]any{
			"action": args.Action,
			"scope":  args.Scope,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 资源与素材 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_list_resources",
		Description: "列出当前影绘账号下的云端媒体资源（图片/视频/音频/文件）及 resourceId",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Kind  string `json:"kind,omitempty" jsonschema:"可选过滤：image | video | audio | file"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if k := strings.TrimSpace(args.Kind); k != "" {
			q.Set("kind", k)
		}
		if args.Limit > 0 {
			q.Set("limit", strconv.Itoa(args.Limit))
		}
		path := "/resources"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_get_resource",
		Description: "读取指定 resourceId 的详细元数据（尺寸、时长、MIME、状态）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		ResourceID string `json:"resourceId" jsonschema:"资源 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/resources/"+url.PathEscape(strings.TrimSpace(args.ResourceID)), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_list_assets",
		Description: "列出当前绑定影绘账号下的在线素材元数据摘要",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Limit int `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		path := "/assets"
		if args.Limit > 0 {
			path = fmt.Sprintf("/assets?limit=%d", args.Limit)
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 模型能力动态探索与任务查询 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_list_models",
		Description: "动态探索当前账号可用的文本/图片/视频模型清单与基础能力",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Capability string `json:"capability,omitempty" jsonschema:"可选过滤：text | image | video"`
		Search     string `json:"search,omitempty" jsonschema:"可选：按模型名/ID 搜索"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if capName := strings.TrimSpace(args.Capability); capName != "" {
			q.Set("capability", capName)
		}
		if s := strings.TrimSpace(args.Search); s != "" {
			q.Set("search", s)
		}
		path := "/models"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_get_model_schema",
		Description: "查询指定模型实时支持的参数约束（画幅、时长、分辨率、参考图能力等）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		ModelID string `json:"modelId" jsonschema:"模型 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/models/"+url.PathEscape(strings.TrimSpace(args.ModelID))+"/schema", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingpix_get_task",
		Description: "查询指定在线生成任务的状态、进度与结果",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		TaskID string `json:"taskId" jsonschema:"任务 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/tasks/"+url.PathEscape(strings.TrimSpace(args.TaskID)), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	return server.Run(ctx, &mcp.StdioTransport{})
}

func jsonTextResult(raw json.RawMessage) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(raw)},
		},
	}
}
