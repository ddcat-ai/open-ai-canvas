package localmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"yingce/bridge/internal/identity"
)

// ServeStdio runs a bidirectional MCP server over stdio so local Codex / Claude Code / Cursor
// can read and modify Online Yingce canvases using the exact same paired device credential.
func ServeStdio(ctx context.Context, store *identity.Store) error {
	binding, err := store.LoadBinding()
	if err != nil || binding.DeviceID == "" {
		return fmt.Errorf("尚未绑定影策账号，请先运行 yingce-bridge login 或在桌面客户端完成绑定")
	}
	bundle, _, err := store.LoadSecrets(binding.ServerOrigin)
	if err != nil || bundle.AccessToken == "" {
		return fmt.Errorf("设备访问凭证不可用，请重新绑定账号: %w", err)
	}
	c := &apiClient{
		baseURL: strings.TrimRight(binding.ServerOrigin, "/") + "/api/bridge/v1/mcp",
		token:   bundle.AccessToken,
		http:    &http.Client{Timeout: 30 * time.Second},
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "yingce-bridge", Version: "2.0.0-alpha.1"}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingce_list_canvases",
		Description: "列出当前绑定影策账号下的在线画布摘要",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Limit int `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		path := "/canvases"
		if args.Limit > 0 {
			path = fmt.Sprintf("/canvases?limit=%d", args.Limit)
		}
		raw, err := c.do(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingce_get_canvas",
		Description: "读取指定在线画布的节点、连线摘要与当前 revision",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		CanvasID string `json:"canvasId" jsonschema:"画布 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.do(ctx, http.MethodGet, "/canvases/"+url.PathEscape(args.CanvasID), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingce_apply_canvas_ops",
		Description: "批量修改指定在线画布（支持 add_node / update_node / connect_nodes / delete_node），带 revision 乐观锁",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		CanvasID         string           `json:"canvasId" jsonschema:"画布 ID"`
		ExpectedRevision int64            `json:"expectedRevision,omitempty" jsonschema:"读取画布时拿到的 revision"`
		Ops              []map[string]any `json:"ops" jsonschema:"画布操作数组（1-25 项）"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.do(ctx, http.MethodPost, "/canvases/"+url.PathEscape(args.CanvasID)+"/ops", map[string]any{
			"expectedRevision": args.ExpectedRevision,
			"ops":              args.Ops,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingce_list_assets",
		Description: "列出当前绑定影策账号下的在线素材元数据摘要",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Limit int `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		path := "/assets"
		if args.Limit > 0 {
			path = fmt.Sprintf("/assets?limit=%d", args.Limit)
		}
		raw, err := c.do(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "yingce_get_task",
		Description: "查询指定在线生成任务的状态与进度",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		TaskID string `json:"taskId" jsonschema:"任务 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.do(ctx, http.MethodGet, "/tasks/"+url.PathEscape(args.TaskID), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	return server.Run(ctx, &mcp.StdioTransport{})
}

type apiClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func (c *apiClient) do(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var env struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("响应解析失败 (HTTP %d): %s", resp.StatusCode, string(raw))
	}
	if env.Code != 0 {
		return nil, fmt.Errorf("%s", env.Msg)
	}
	return env.Data, nil
}

func jsonTextResult(raw json.RawMessage) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(raw)},
		},
	}
}
