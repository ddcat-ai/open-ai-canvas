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

	"yingce/bridge/internal/cloudapi"
)

func runDrama(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: yingpix-bridge drama <list|get|use|episodes|episode|casts|create|start|pause|retry>")
	}
	switch args[0] {
	case "list", "ls":
		return runDramaList(ctx, args[1:], opts)
	case "get":
		return runDramaGet(ctx, args[1:], opts)
	case "use":
		return runDramaUse(args[1:], opts)
	case "episodes":
		return runDramaEpisodes(ctx, args[1:], opts)
	case "episode":
		return runDramaEpisode(ctx, args[1:], opts)
	case "casts":
		return runDramaCasts(ctx, args[1:], opts)
	case "create":
		return runDramaCreate(ctx, args[1:], opts)
	case "start":
		return runDramaAction(ctx, "start", args[1:], opts)
	case "pause":
		return runDramaAction(ctx, "pause", args[1:], opts)
	case "retry":
		return runDramaAction(ctx, "retry", args[1:], opts)
	default:
		return badArgs("未知 drama 子命令: %s", args[0])
	}
}

func runDramaList(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("drama list", flag.ContinueOnError)
	status := fs.String("status", "", "状态过滤")
	page := fs.Int("page", 1, "页码")
	limit := fs.Int("limit", 20, "数量上限")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	q := url.Values{}
	if s := strings.TrimSpace(*status); s != "" {
		q.Set("status", s)
	}
	if *page > 0 {
		q.Set("page", strconv.Itoa(*page))
	}
	if *limit > 0 {
		q.Set("limit", strconv.Itoa(*limit))
	}
	path := "/dramas"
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
		Items []map[string]any `json:"items"`
		List  []map[string]any `json:"list"`
	}
	_ = json.Unmarshal(raw, &res)
	rows := res.Items
	if len(rows) == 0 {
		rows = res.List
	}
	if opts.Quiet {
		for _, r := range rows {
			fmt.Println(strFromMap(r, "id"))
		}
		return nil
	}
	if len(rows) == 0 {
		fmt.Println("暂无短剧项目。")
		return nil
	}
	tw := newTabWriter()
	fmt.Fprintln(tw, "DRAMA ID\t项目名称\t状态\t集数\t更新时间")
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			strFromMap(r, "id"),
			truncateDisplay(strFromMap(r, "name"), 30),
			strFromMap(r, "status"),
			strFromMap(r, "episodeCount"),
			strFromMap(r, "updatedAt"),
		)
	}
	_ = tw.Flush()
	return nil
}

func runDramaUse(args []string, opts outputOpts) error {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return badArgs("用法: yingpix-bridge drama use <dramaId>")
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	id := strings.TrimSpace(args[0])
	wc := cloudapi.LoadContext(store.Dir())
	wc.DefaultDramaID = id
	if err := cloudapi.SaveContext(store.Dir(), wc); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(map[string]any{"defaultDramaId": id})
	}
	if opts.Quiet {
		fmt.Println(id)
		return nil
	}
	fmt.Printf("默认短剧项目已切换为: %s\n", id)
	return nil
}

func runDramaGet(ctx context.Context, args []string, opts outputOpts) error {
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	dramaID := cloudapi.ResolveDramaID(store.Dir(), explicit)
	if dramaID == "" {
		return badArgs("未指定短剧项目 ID（可传参或先运行 `yc drama use <dramaId>`）")
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/dramas/"+url.PathEscape(dramaID), nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var summary struct {
		Project  map[string]any   `json:"project"`
		Episodes []map[string]any `json:"episodes"`
	}
	_ = json.Unmarshal(raw, &summary)
	if opts.Quiet {
		fmt.Println(strFromMap(summary.Project, "id"))
		return nil
	}
	fmt.Printf("短剧: %s (%s)\n状态: %s | 集数: %d\n",
		strFromMap(summary.Project, "name"),
		strFromMap(summary.Project, "id"),
		strFromMap(summary.Project, "status"),
		len(summary.Episodes),
	)
	if len(summary.Episodes) > 0 {
		tw := newTabWriter()
		fmt.Fprintln(tw, "集号\tEPISODE ID\t标题\t状态")
		for _, ep := range summary.Episodes {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				strFromMap(ep, "episodeNumber"),
				strFromMap(ep, "id"),
				truncateDisplay(strFromMap(ep, "title"), 30),
				strFromMap(ep, "status"),
			)
		}
		_ = tw.Flush()
	}
	return nil
}

func runDramaEpisodes(ctx context.Context, args []string, opts outputOpts) error {
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	dramaID := cloudapi.ResolveDramaID(store.Dir(), explicit)
	if dramaID == "" {
		return badArgs("未指定短剧项目 ID")
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/dramas/"+url.PathEscape(dramaID), nil)
	if err != nil {
		return err
	}
	var summary struct {
		Episodes []map[string]any `json:"episodes"`
	}
	_ = json.Unmarshal(raw, &summary)
	if opts.JSON {
		return printJSON(map[string]any{"dramaId": dramaID, "episodes": summary.Episodes})
	}
	if opts.Quiet {
		for _, ep := range summary.Episodes {
			fmt.Println(strFromMap(ep, "id"))
		}
		return nil
	}
	tw := newTabWriter()
	fmt.Fprintln(tw, "集号\tEPISODE ID\t标题\t状态")
	for _, ep := range summary.Episodes {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
			strFromMap(ep, "episodeNumber"),
			strFromMap(ep, "id"),
			truncateDisplay(strFromMap(ep, "title"), 32),
			strFromMap(ep, "status"),
		)
	}
	_ = tw.Flush()
	return nil
}

func runDramaEpisode(ctx context.Context, args []string, opts outputOpts) error {
	rest := args
	if len(rest) > 0 && rest[0] == "get" {
		rest = rest[1:]
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	var dramaID, epRef string
	switch len(rest) {
	case 1:
		dramaID = cloudapi.ResolveDramaID(store.Dir(), "")
		epRef = strings.TrimSpace(rest[0])
	case 2:
		dramaID = strings.TrimSpace(rest[0])
		epRef = strings.TrimSpace(rest[1])
	default:
		return badArgs("用法: yingpix-bridge drama episode get [dramaId] <episodeId|episodeNumber>")
	}
	if dramaID == "" || epRef == "" {
		return badArgs("未指定短剧 ID 或分集 ID/集号")
	}
	path := fmt.Sprintf("/dramas/%s/episodes/%s", url.PathEscape(dramaID), url.PathEscape(epRef))
	raw, err := client.DoRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var detail struct {
		Episode map[string]any   `json:"episode"`
		Shots   []map[string]any `json:"shots"`
	}
	_ = json.Unmarshal(raw, &detail)
	if opts.Quiet {
		fmt.Println(strFromMap(detail.Episode, "id"))
		return nil
	}
	fmt.Printf("第 %s 集: %s (%s) | 状态=%s | 镜头数=%d\n",
		strFromMap(detail.Episode, "episodeNumber"),
		strFromMap(detail.Episode, "title"),
		strFromMap(detail.Episode, "id"),
		strFromMap(detail.Episode, "status"),
		len(detail.Shots),
	)
	if len(detail.Shots) > 0 {
		tw := newTabWriter()
		fmt.Fprintln(tw, "镜号\tSHOT ID\t状态\t画面摘要")
		for _, sh := range detail.Shots {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
				strFromMap(sh, "shotNumber"),
				strFromMap(sh, "id"),
				strFromMap(sh, "status"),
				truncateDisplay(strFromMap(sh, "visualPrompt"), 44),
			)
		}
		_ = tw.Flush()
	}
	return nil
}

func runDramaCasts(ctx context.Context, args []string, opts outputOpts) error {
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if len(args) > 0 {
		explicit = args[0]
	}
	dramaID := cloudapi.ResolveDramaID(store.Dir(), explicit)
	if dramaID == "" {
		return badArgs("未指定短剧项目 ID")
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/dramas/"+url.PathEscape(dramaID)+"/casts", nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		for _, c := range res.Items {
			fmt.Println(strFromMap(c, "id"))
		}
		return nil
	}
	if len(res.Items) == 0 {
		fmt.Println("暂无定妆角色或场景。")
		return nil
	}
	tw := newTabWriter()
	fmt.Fprintln(tw, "ID\t类型\t名称\t状态\t定妆图资源")
	for _, c := range res.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			strFromMap(c, "id"),
			strFromMap(c, "kind"),
			truncateDisplay(strFromMap(c, "name"), 24),
			strFromMap(c, "status"),
			strFromMap(c, "imageResourceId"),
		)
	}
	_ = tw.Flush()
	return nil
}

func runDramaCreate(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("drama create", flag.ContinueOnError)
	name := fs.String("name", "", "短剧项目名称")
	filePath := fs.String("file", "", "正文文件路径（传 - 从 stdin 读取）")
	text := fs.String("text", "", "直接传入小说/剧本/分镜正文")
	format := fs.String("format", "novel", "格式：novel | script | storyboard")
	style := fs.String("style", "", "可选：画面风格提示词")
	start := fs.Bool("start", false, "创建后立即启动流水线")
	use := fs.Bool("use", false, "创建后设为默认短剧项目")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	if strings.TrimSpace(*name) == "" {
		return badArgs("请指定 --name <短剧项目名称>")
	}
	sourceText, err := readContentSource(*text, *filePath)
	if err != nil {
		return err
	}
	if strings.TrimSpace(sourceText) == "" {
		return badArgs("请通过 --file 或 --text 提供正文内容")
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/dramas", map[string]any{
		"name":        strings.TrimSpace(*name),
		"sourceText":  sourceText,
		"inputFormat": strings.TrimSpace(*format),
		"stylePrompt": strings.TrimSpace(*style),
		"autoStart":   *start,
	})
	if err != nil {
		return err
	}
	var res struct {
		Project map[string]any `json:"project"`
	}
	_ = json.Unmarshal(raw, &res)
	id := strFromMap(res.Project, "id")
	if *use && id != "" {
		wc := cloudapi.LoadContext(store.Dir())
		wc.DefaultDramaID = id
		_ = cloudapi.SaveContext(store.Dir(), wc)
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	if opts.Quiet {
		fmt.Println(id)
		return nil
	}
	fmt.Printf("已创建短剧项目: %s (%s)\n", strFromMap(res.Project, "name"), id)
	return nil
}

func runDramaAction(ctx context.Context, action string, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("drama "+action, flag.ContinueOnError)
	scope := fs.String("scope", "all", "重试范围（仅 retry）：all | images | videos")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	explicit := ""
	if fs.NArg() > 0 {
		explicit = fs.Arg(0)
	}
	dramaID := cloudapi.ResolveDramaID(store.Dir(), explicit)
	if dramaID == "" {
		return badArgs("未指定短剧项目 ID")
	}
	raw, err := client.DoRaw(ctx, http.MethodPost, "/dramas/"+url.PathEscape(dramaID)+"/actions", map[string]any{
		"action": action,
		"scope":  strings.TrimSpace(*scope),
	})
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	if opts.Quiet {
		fmt.Println(dramaID)
		return nil
	}
	fmt.Printf("短剧 %s 已执行操作: %s\n", dramaID, action)
	return nil
}
