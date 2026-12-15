package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// 火山引擎「豆包搜索 · Web 搜索」接口。
const (
	volcWebSearchDefaultURL = "https://open.feedcoopapi.com/search_api/web_search"
	volcWebSearchTimeout    = 20 * time.Second
	webSearchSummaryLimit   = 600
)

var ecommerceSearchHTTP = &http.Client{Timeout: volcWebSearchTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

// A rotated credential must not reuse prior results or join a request still in flight.
func volcSearchCacheKey(key, query string) string {
	return fmt.Sprintf("%x:%s", sha256.Sum256([]byte(key)), query)
}

func volcWebSearchURL() (string, error) {
	raw := strings.TrimSpace(os.Getenv("VOLC_WEB_SEARCH_URL"))
	if raw == "" {
		return volcWebSearchDefaultURL, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", fmt.Errorf("VOLC_WEB_SEARCH_URL 必须是 https 地址")
	}
	return parsed.String(), nil
}

type webSearchArgs struct {
	Query     string `json:"query"`
	Count     int    `json:"count"`
	TimeRange string `json:"timeRange"`
}

type webSearchItem struct {
	Title       string `json:"title"`
	Site        string `json:"site,omitempty"`
	URL         string `json:"url,omitempty"`
	PublishTime string `json:"publishTime,omitempty"`
	Summary     string `json:"summary,omitempty"`
}

type volcWebSearchResponse struct {
	ResponseMetadata struct {
		Error *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"ResponseMetadata"`
	Result struct {
		ResultCount *int `json:"ResultCount"`
		WebResults  []struct {
			Title       string `json:"Title"`
			SiteName    string `json:"SiteName"`
			URL         string `json:"Url"`
			Snippet     string `json:"Snippet"`
			Summary     string `json:"Summary"`
			PublishTime string `json:"PublishTime"`
		} `json:"WebResults"`
	} `json:"Result"`
}

func webSearchTruncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit]) + "…"
}

// volcWebSearch 调用一次火山联网搜索；错误信息不包含密钥。
func volcWebSearch(ctx context.Context, client *http.Client, key string, args webSearchArgs) ([]webSearchItem, error) {
	if key == "" {
		return nil, BadAuthRequest("联网搜索未配置，请管理员在电商服务中配置火山搜索密钥")
	}
	endpoint, err := volcWebSearchURL()
	if err != nil {
		return nil, err
	}
	body := map[string]any{"Query": args.Query, "SearchType": "web", "Count": args.Count, "NeedSummary": true}
	if args.TimeRange != "" {
		body["TimeRange"] = args.TimeRange
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, BadAuthRequest("联网搜索请求配置异常")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return nil, BadAuthRequest("联网搜索暂时不可用，请稍后重试")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, BadAuthRequest("联网搜索结果读取失败")
	}
	var decoded volcWebSearchResponse
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, BadAuthRequest(fmt.Sprintf("联网搜索返回异常（HTTP %d）", resp.StatusCode))
	}
	if decoded.ResponseMetadata.Error != nil {
		return nil, BadAuthRequest(volcWebSearchErrorText(decoded.ResponseMetadata.Error.Code))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, BadAuthRequest(fmt.Sprintf("联网搜索失败（HTTP %d）", resp.StatusCode))
	}
	if decoded.Result.WebResults == nil && (decoded.Result.ResultCount == nil || *decoded.Result.ResultCount != 0) {
		return nil, BadAuthRequest("联网搜索未返回有效结果列表，请检查服务配置")
	}
	items := make([]webSearchItem, 0, len(decoded.Result.WebResults))
	for _, item := range decoded.Result.WebResults {
		summary := item.Summary
		if strings.TrimSpace(summary) == "" {
			summary = item.Snippet
		}
		title := webSearchTruncate(item.Title, 120)
		if title == "" {
			continue
		}
		items = append(items, webSearchItem{Title: title, Site: webSearchTruncate(item.SiteName, 40), URL: item.URL, PublishTime: item.PublishTime, Summary: webSearchTruncate(summary, webSearchSummaryLimit)})
	}
	return items, nil
}

func volcWebSearchErrorText(code string) string {
	switch code {
	case "10403":
		return "联网搜索免费额度已用完，请管理员在火山引擎控制台续费"
	case "10400":
		return "联网搜索参数无效，请换个关键词再试"
	case "10406", "10407":
		return "联网搜索请求太频繁，请稍后重试"
	case "10500":
		return "联网搜索服务异常，请稍后重试"
	default:
		return "联网搜索失败，请检查密钥、权限和剩余额度"
	}
}
