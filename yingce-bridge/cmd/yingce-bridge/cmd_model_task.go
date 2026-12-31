package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func runModel(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: yingpix-bridge model <list|schema>")
	}
	switch args[0] {
	case "list", "ls":
		return runModelList(ctx, args[1:], opts)
	case "schema", "get":
		return runModelSchema(ctx, args[1:], opts)
	default:
		return badArgs("未知 model 子命令: %s（可选：list | schema）", args[0])
	}
}

func runModelList(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("model list", flag.ContinueOnError)
	capability := fs.String("capability", "", "按能力过滤：text | image | video")
	search := fs.String("search", "", "按模型 ID 或名称搜索")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if c := strings.TrimSpace(*capability); c != "" {
		q.Set("capability", c)
	}
	if s := strings.TrimSpace(*search); s != "" {
		q.Set("search", s)
	}
	path := "/models"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res struct {
		Models []map[string]any `json:"models"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		for _, m := range res.Models {
			fmt.Println(strFromMap(m, "id"))
		}
		return nil
	}
	if len(res.Models) == 0 {
		fmt.Println("未找到可用模型。")
		return nil
	}
	tw := newTabWriter()
	fmt.Fprintln(tw, "MODEL ID\t能力\t名称\t供应商")
	for _, m := range res.Models {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
			strFromMap(m, "id"),
			strFromMap(m, "capability"),
			truncateDisplay(strFromMap(m, "name"), 30),
			strFromMap(m, "provider"),
		)
	}
	_ = tw.Flush()
	return nil
}

func runModelSchema(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return badArgs("用法: yingpix-bridge model schema <modelId>")
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/models/"+url.PathEscape(strings.TrimSpace(args[0]))+"/schema", nil)
	if err != nil {
		return err
	}
	return printRawJSON(raw)
}

func runTask(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: yingpix-bridge task get <taskId> [--wait] [--interval 3s] [--timeout 10m]")
	}
	sub := args[0]
	rest := args[1:]
	if sub != "get" {
		// Convenience: allow `yc task <taskId>`
		rest = args
	}
	fs := flag.NewFlagSet("task get", flag.ContinueOnError)
	wait := fs.Bool("wait", false, "持续轮询直到任务进入终态")
	interval := fs.Duration("interval", 3*time.Second, "轮询间隔")
	timeout := fs.Duration("timeout", 10*time.Minute, "等待超时上限")
	if err := parseCommandArgs(fs, rest, 1); err != nil {
		return badArgs("%v", err)
	}
	if fs.NArg() < 1 {
		return badArgs("请提供 <taskId>")
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}

	deadline := time.Now().Add(*timeout)
	for {
		raw, err := client.DoRaw(ctx, http.MethodGet, "/tasks/"+url.PathEscape(taskID), nil)
		if err != nil {
			return err
		}
		var task map[string]any
		_ = json.Unmarshal(raw, &task)
		status := strings.ToLower(strFromMap(task, "status"))
		terminal := status == "completed" || status == "succeeded" || status == "failed" || status == "cancelled" || status == "error"
		if !*wait || terminal {
			if opts.JSON {
				return printRawJSON(raw)
			}
			if opts.Quiet {
				fmt.Println(status)
				return nil
			}
			fmt.Printf("任务: %s | 类型=%s | 状态=%s | 阶段=%s | 进度=%s%%\n",
				strFromMap(task, "id"),
				strFromMap(task, "type"),
				status,
				strFromMap(task, "stage"),
				strFromMap(task, "progress"),
			)
			if errMsg := strFromMap(task, "error"); errMsg != "" {
				fmt.Printf("错误: %s\n", errMsg)
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待任务 %s 超时（当前状态：%s）", taskID, status)
		}
		if !opts.JSON && !opts.Quiet {
			fmt.Fprintf(os.Stderr, "[task %s] status=%s stage=%s progress=%s%%\n", taskID, status, strFromMap(task, "stage"), strFromMap(task, "progress"))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(*interval, time.Second)):
		}
	}
}
