package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func runResource(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: yingpix-bridge resource <list|get|download|upload>")
	}
	switch args[0] {
	case "list", "ls":
		return runResourceList(ctx, args[1:], opts)
	case "get":
		return runResourceGet(ctx, args[1:], opts)
	case "download", "dl":
		return runResourceDownload(ctx, args[1:], opts)
	case "upload", "up":
		return runResourceUpload(ctx, args[1:], opts)
	default:
		return badArgs("未知 resource 子命令: %s", args[0])
	}
}

func runResourceList(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("resource list", flag.ContinueOnError)
	kind := fs.String("kind", "", "资源类型过滤：image | video | audio | file")
	limit := fs.Int("limit", 20, "数量上限")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if k := strings.TrimSpace(*kind); k != "" {
		q.Set("kind", k)
	}
	if *limit > 0 {
		q.Set("limit", strconv.Itoa(*limit))
	}
	path := "/resources"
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
		Resources []map[string]any `json:"resources"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		for _, r := range res.Resources {
			fmt.Println(strFromMap(r, "id"))
		}
		return nil
	}
	if len(res.Resources) == 0 {
		fmt.Println("暂无资源。")
		return nil
	}
	tw := newTabWriter()
	fmt.Fprintln(tw, "RESOURCE ID\t类型\t文件名\tMIME\t大小(B)\t创建时间")
	for _, r := range res.Resources {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			strFromMap(r, "id"),
			strFromMap(r, "kind"),
			truncateDisplay(strFromMap(r, "filename"), 28),
			strFromMap(r, "mimeType"),
			strFromMap(r, "sizeBytes"),
			strFromMap(r, "createdAt"),
		)
	}
	_ = tw.Flush()
	return nil
}

func runResourceGet(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return badArgs("用法: yingpix-bridge resource get <resourceId>")
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/resources/"+url.PathEscape(strings.TrimSpace(args[0])), nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var r map[string]any
	_ = json.Unmarshal(raw, &r)
	if opts.Quiet {
		fmt.Println(strFromMap(r, "id"))
		return nil
	}
	fmt.Printf("资源 ID: %s\n类型: %s | MIME: %s\n文件名: %s\n大小: %s 字节 | 尺寸: %sx%s | 时长: %s ms\n状态: %s\n",
		strFromMap(r, "id"),
		strFromMap(r, "kind"),
		strFromMap(r, "mimeType"),
		strFromMap(r, "filename"),
		strFromMap(r, "sizeBytes"),
		strFromMap(r, "width"),
		strFromMap(r, "height"),
		strFromMap(r, "durationMs"),
		strFromMap(r, "status"),
	)
	return nil
}

func runResourceDownload(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("resource download", flag.ContinueOnError)
	outPath := fs.String("o", ".", "输出目录或文件路径")
	outLong := fs.String("out", "", "输出目录或文件路径")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	if fs.NArg() < 1 {
		return badArgs("用法: yingpix-bridge resource download <resourceId> [-o <dir|file>]")
	}
	dest := strings.TrimSpace(*outLong)
	if dest == "" {
		dest = strings.TrimSpace(*outPath)
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	resID := strings.TrimSpace(fs.Arg(0))
	saved, n, err := client.Download(ctx, "/resources/"+url.PathEscape(resID)+"/download", dest)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(map[string]any{"resourceId": resID, "path": saved, "sizeBytes": n})
	}
	if opts.Quiet {
		fmt.Println(saved)
		return nil
	}
	fmt.Printf("已下载资源 %s -> %s (%d 字节)\n", resID, saved, n)
	return nil
}

func runResourceUpload(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("resource upload", flag.ContinueOnError)
	kind := fs.String("kind", "", "可选资源类型：image | video | audio | file")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	if fs.NArg() < 1 {
		return badArgs("用法: yingpix-bridge resource upload <localFile> [--kind image|video|audio|file]")
	}
	filePath := strings.TrimSpace(fs.Arg(0))
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	var out map[string]any
	if err := client.UploadMultipart(ctx, "/resources/upload", "file", filePath, map[string]string{"kind": strings.TrimSpace(*kind)}, &out); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(out)
	}
	if opts.Quiet {
		fmt.Println(strFromMap(out, "id"))
		return nil
	}
	fmt.Printf("上传成功: %s (%s, %s 字节)\n", strFromMap(out, "id"), strFromMap(out, "kind"), strFromMap(out, "sizeBytes"))
	return nil
}

func runAsset(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 || args[0] == "list" || args[0] == "ls" {
		subArgs := args
		if len(subArgs) > 0 && (subArgs[0] == "list" || subArgs[0] == "ls") {
			subArgs = subArgs[1:]
		}
		fs := flag.NewFlagSet("asset list", flag.ContinueOnError)
		limit := fs.Int("limit", 20, "数量上限")
		if err := fs.Parse(subArgs); err != nil {
			return badArgs("%v", err)
		}
		_, client, err := newCloudClient()
		if err != nil {
			return err
		}
		raw, err := client.DoRaw(ctx, http.MethodGet, fmt.Sprintf("/assets?limit=%d", *limit), nil)
		if err != nil {
			return err
		}
		if opts.JSON {
			return printRawJSON(raw)
		}
		var res struct {
			Assets []map[string]any `json:"assets"`
		}
		_ = json.Unmarshal(raw, &res)
		if opts.Quiet {
			for _, a := range res.Assets {
				fmt.Println(strFromMap(a, "id"))
			}
			return nil
		}
		if len(res.Assets) == 0 {
			fmt.Println("暂无素材。")
			return nil
		}
		tw := newTabWriter()
		fmt.Fprintln(tw, "ASSET ID\t类型\t分类\t标题\t状态")
		for _, a := range res.Assets {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
				strFromMap(a, "id"),
				strFromMap(a, "kind"),
				strFromMap(a, "category"),
				truncateDisplay(strFromMap(a, "title"), 28),
				strFromMap(a, "status"),
			)
		}
		_ = tw.Flush()
		return nil
	}
	return badArgs("用法: yingpix-bridge asset list [--limit 20]")
}
