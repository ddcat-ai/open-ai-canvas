package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"

	"yingce/bridge/internal/cloudapi"
)

func runAccount(ctx context.Context, args []string, opts outputOpts) error {
	if len(args) == 0 {
		return badArgs("用法: yingpix-bridge account <whoami|balance>")
	}
	switch args[0] {
	case "whoami":
		return runWhoAmI(ctx, opts)
	case "balance":
		return runBalance(ctx, opts)
	default:
		return badArgs("未知 account 子命令: %s（可选：whoami | balance）", args[0])
	}
}

func runWhoAmI(ctx context.Context, opts outputOpts) error {
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/whoami", nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var res struct {
		UserID          string `json:"userId"`
		Username        string `json:"username"`
		UserDisplayName string `json:"userDisplayName"`
		UserEmail       string `json:"userEmail"`
		Role            string `json:"role"`
		DeviceID        string `json:"deviceId"`
		DeviceName      string `json:"deviceName"`
		GrantRevision   int64  `json:"grantRevision"`
		Wallet          *struct {
			BalanceCredits float64 `json:"balanceCredits"`
			FrozenCredits  float64 `json:"frozenCredits"`
			CreditsEnabled bool    `json:"creditsEnabled"`
		} `json:"wallet"`
		Features map[string]bool `json:"features"`
	}
	_ = json.Unmarshal(raw, &res)
	if opts.Quiet {
		fmt.Println(res.UserID)
		return nil
	}
	b, _ := client.Binding()
	display := res.UserDisplayName
	if display == "" {
		display = res.Username
	}
	fmt.Printf("账号: %s (@%s)\n", display, res.Username)
	if res.UserEmail != "" {
		fmt.Printf("邮箱: %s\n", res.UserEmail)
	}
	fmt.Printf("角色: %s\n", res.Role)
	fmt.Printf("用户 ID: %s\n", res.UserID)
	if b != nil {
		fmt.Printf("站点: %s\n", b.ServerOrigin)
	}
	fmt.Printf("设备: %s (%s)\n", res.DeviceName, res.DeviceID)
	if res.Wallet != nil {
		if res.Wallet.CreditsEnabled {
			fmt.Printf("积分余额: %.2f（冻结 %.2f）\n", res.Wallet.BalanceCredits, res.Wallet.FrozenCredits)
		} else {
			fmt.Println("积分余额: 计费未开启")
		}
	}
	return nil
}

func runBalance(ctx context.Context, opts outputOpts) error {
	_, client, err := newCloudClient()
	if err != nil {
		return err
	}
	raw, err := client.DoRaw(ctx, http.MethodGet, "/wallet/balance", nil)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printRawJSON(raw)
	}
	var bal struct {
		BalanceCredits      float64 `json:"balanceCredits"`
		FrozenCredits       float64 `json:"frozenCredits"`
		BalanceMicrocredits int64   `json:"balanceMicrocredits"`
		FrozenMicrocredits  int64   `json:"frozenMicrocredits"`
		CreditsEnabled      bool    `json:"creditsEnabled"`
	}
	_ = json.Unmarshal(raw, &bal)
	if opts.Quiet {
		fmt.Printf("%.2f\n", bal.BalanceCredits)
		return nil
	}
	if !bal.CreditsEnabled {
		fmt.Println("当前站点未开启积分计费。")
		return nil
	}
	fmt.Printf("可用积分: %.2f\n冻结积分: %.2f\n", bal.BalanceCredits, bal.FrozenCredits)
	return nil
}

func runLogout(ctx context.Context, args []string, opts outputOpts) error {
	fs := flag.NewFlagSet("logout", flag.ContinueOnError)
	remote := fs.Bool("remote", false, "同时吊销云端设备授权")
	if err := fs.Parse(args); err != nil {
		return badArgs("%v", err)
	}
	store, client, err := newCloudClient()
	if err != nil {
		return err
	}
	remoteRevoked := false
	if *remote {
		if _, err := client.DoRaw(ctx, http.MethodPost, "/unpair", nil); err == nil {
			remoteRevoked = true
		}
	}
	if err := store.ClearBinding(); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(map[string]any{"ok": true, "remoteRevoked": remoteRevoked})
	}
	if !opts.Quiet {
		if *remote {
			fmt.Printf("已清除本地凭证（云端吊销：%v）。\n", remoteRevoked)
		} else {
			fmt.Println("已清除本地绑定凭证。")
		}
	}
	return nil
}

func runContext(args []string, opts outputOpts) error {
	if len(args) > 0 && args[0] != "show" {
		return badArgs("用法: yingpix-bridge context show")
	}
	store, err := openStore()
	if err != nil {
		return err
	}
	ctxData := cloudapi.LoadContext(store.Dir())
	effectiveCanvas := cloudapi.ResolveCanvasID(store.Dir(), "")
	effectiveDrama := cloudapi.ResolveDramaID(store.Dir(), "")
	if opts.JSON {
		return printJSON(map[string]any{
			"defaultCanvasId": effectiveCanvas,
			"defaultDramaId":  effectiveDrama,
			"stored":          ctxData,
		})
	}
	if opts.Quiet {
		fmt.Printf("%s\n%s\n", effectiveCanvas, effectiveDrama)
		return nil
	}
	if effectiveCanvas == "" {
		effectiveCanvas = "（未设置，可用 `yc canvas use <canvasId>` 指定）"
	}
	if effectiveDrama == "" {
		effectiveDrama = "（未设置，可用 `yc drama use <dramaId>` 指定）"
	}
	fmt.Printf("默认画布: %s\n默认短剧: %s\n", effectiveCanvas, effectiveDrama)
	return nil
}
