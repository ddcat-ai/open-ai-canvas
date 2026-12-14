package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/viraldirector"
)

var viralPlatformDomains = map[string]string{"抖音": "douyin.com", "小红书": "xiaohongshu.com", "快手": "kuaishou.com", "视频号": "channels.weixin.qq.com", "bilibili": "bilibili.com", "tiktok": "tiktok.com", "youtube": "youtube.com", "instagram": "instagram.com"}

type viralWebResearch struct {
	Status  string          `json:"status"`
	Queries []string        `json:"queries,omitempty"`
	Sources []webSearchItem `json:"sources,omitempty"`
}

// viralSearchCategoryKeyword turns compound categories such as "影音数码-头戴式耳机"
// into a crisp search keyword ("头戴式耳机") without leaking any private user brief.
func viralSearchCategoryKeyword(category string) string {
	cleaned := strings.TrimSpace(category)
	if cleaned == "" {
		return ""
	}
	parts := strings.FieldsFunc(cleaned, func(r rune) bool {
		return r == '-' || r == '/' || r == '—' || r == '–' || r == '|' || r == '>'
	})
	for i := len(parts) - 1; i >= 0; i-- {
		leaf := strings.Join(strings.Fields(parts[i]), " ")
		if len([]rune(leaf)) >= 2 {
			return videoReplicationClipRunes(leaf, 24)
		}
	}
	return videoReplicationClipRunes(strings.Join(strings.Fields(cleaned), " "), 32)
}

var viralBlockedResearchHosts = []string{
	"mbalib.com",
	"cnki.net",
	"frontiersin.org",
	"1688.com",
	"eastmoney.com",
	"wikipedia.org",
	"baike.baidu.com",
	"eszzwf.com",
}

func viralBlockedResearchHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	for _, blocked := range viralBlockedResearchHosts {
		if host == blocked || strings.HasSuffix(host, "."+blocked) {
			return true
		}
	}
	return false
}

// Search once per studio batch, before the candidate writers fan out. Only
// category, format/catalog style label and platform are sent to the search provider.
func searchViralStudioTrends(ctx context.Context, options *ViralPlanOptions, category, platform string) *viralWebResearch {
	return searchViralStudioTrendsWithStyle(ctx, options, category, platform, "")
}

func searchViralStudioTrendsWithStyle(ctx context.Context, options *ViralPlanOptions, category, platform, styleHint string, audience ...string) *viralWebResearch {
	if options.Mode != "studio" || !options.WebSearch {
		return nil
	}
	if !volcWebSearchConfigured() {
		return &viralWebResearch{Status: "unavailable"}
	}
	categoryKeyword := viralSearchCategoryKeyword(category)
	platformLabel := firstNonEmpty(platform, "抖音")
	trendQuery, crossQuery := studioGeneralQueries(options, platform, styleHint)
	rawQueries := []string{
		strings.Join(strings.Fields(platformLabel+" "+categoryKeyword+" 爆款 短视频 黄金三秒 剧情 带货"), " "),
		strings.Join(strings.Fields(platformLabel+" "+categoryKeyword+" 抽象 反转 脑洞 短剧 分镜 爆款视频"), " "),
		trendQuery,
	}
	if options.StudioFlow && styleHint != "" {
		base := strings.Join(strings.Fields(platformLabel+" "+categoryKeyword+" "+styleHint), " ")
		rawQueries[0] = base + " 短视频 黄金三秒 带货"
		rawQueries[1] = base + " 使用展示 卖点 分镜 案例"
	}
	if len(audience) > 0 {
		rawQueries = append(rawQueries, strings.Join(strings.Fields(platformLabel+" "+categoryKeyword+" "+audience[0]+" 评论区 购买顾虑 痛点 产品自然植入 转化 案例"), " "), crossQuery)
	}
	queries := make([]string, 0, len(rawQueries))
	seenQuery := map[string]bool{}
	for _, q := range rawQueries {
		if q != "" && !seenQuery[q] {
			seenQuery[q] = true
			queries = append(queries, q)
		}
	}
	client := &http.Client{Timeout: volcWebSearchTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	results := make([][]webSearchItem, len(queries))
	errs := make([]error, len(queries))
	var wg sync.WaitGroup
	for i, query := range queries {
		wg.Add(1)
		go func(i int, query string) {
			defer wg.Done()
			if query == trendQuery || query == crossQuery {
				results[i], errs[i] = studioGeneralSearch(ctx, client, query)
				return
			}
			results[i], errs[i] = volcWebSearch(ctx, client, webSearchArgs{Query: query, Count: 6, TimeRange: "OneMonth"})
		}(i, query)
	}
	wg.Wait()

	research := &viralWebResearch{Status: "empty", Queries: queries}
	now := time.Now().UTC()
	seen := map[string]bool{}
	for _, rows := range results {
		slices.SortStableFunc(rows, func(a, b webSearchItem) int { return studioDate(b.PublishTime).Compare(studioDate(a.PublishTime)) })
		accepted := 0
		for _, item := range rows {
			link, err := url.Parse(item.URL)
			if err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil || len(item.URL) > 2048 || viralBlockedResearchHost(link.Hostname()) || !viralRecentPublication(item.PublishTime, now) {
				continue
			}
			key := strings.ToLower(link.Host) + link.EscapedPath()
			if link.RawQuery != "" && link.Path == "/watch" {
				key += "?v=" + link.Query().Get("v")
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			research.Sources = append(research.Sources, item)
			accepted++
			if accepted == 3 {
				break
			}
		}
	}
	slices.SortStableFunc(research.Sources, func(a, b webSearchItem) int { return studioDate(b.PublishTime).Compare(studioDate(a.PublishTime)) })
	research.Sources = research.Sources[:min(8, len(research.Sources))]
	if len(research.Sources) > 0 {
		research.Status = "found"
	} else {
		for _, err := range errs {
			if err != nil {
				research.Status = "unavailable"
				break
			}
		}
	}
	return research
}

func viralRecentPublication(value string, now time.Time) bool {
	published, err := time.Parse(time.RFC3339, value)
	if err != nil {
		published, err = time.Parse("2006-01-02", value)
	}
	return err == nil && !published.Before(now.AddDate(0, 0, -30)) && !published.After(now)
}

// Search snippets are inspiration evidence, never proof of popularity or product claims.
func (s *Service) viralTrendContext(ctx context.Context, insight ViralInsight, options *ViralPlanOptions, platform string) (string, error) {
	key := strings.TrimSpace(os.Getenv("BRAVE_SEARCH_API_KEY"))
	if key == "" {
		return "\n【近期平台资料状态】未配置联网检索。本次仅基于产品、用户提示词与原创想象策划。必须在overview明确注明“本次未联网，未核验近期平台热度”，不能虚构来源链接或声称参考近期爆款。", nil
	}
	query := insight.Category + " " + insight.Name + " 创意 视频"
	if options != nil && options.Format == viraldirector.DramaCommerceFormat {
		style, _ := viraldirector.FindDramaStyle(options.DramaStyle)
		query = insight.Category + " " + insight.Name + " " + style.Label + " 短剧 带货 剧情"
	}
	if domain := viralPlatformDomains[platform]; domain != "" {
		query += " site:" + domain
	} else {
		query += " (site:douyin.com OR site:xiaohongshu.com OR site:kuaishou.com OR site:bilibili.com OR site:tiktok.com OR site:youtube.com OR site:instagram.com)"
	}
	endpoint := "https://api.search.brave.com/res/v1/web/search?" + url.Values{"q": {query}, "freshness": {"pm"}, "count": {"10"}}.Encode()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Subscription-Token", key)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return "", BadAuthRequest("近期平台检索暂时不可用，请稍后重试")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", BadAuthRequest("近期平台检索失败，请管理员检查搜索服务配置或额度")
	}
	var result struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
				Published   string `json:"page_age"`
			} `json:"results"`
		} `json:"web"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result) != nil {
		return "", BadAuthRequest("近期平台检索返回无效资料，请重试")
	}
	rows := []map[string]string{}
	now := time.Now().UTC()
	for _, item := range result.Web.Results {
		parsed, err := url.Parse(item.URL)
		if err != nil || parsed.Scheme != "https" {
			continue
		}
		match := false
		for id, domain := range viralPlatformDomains {
			if platform != "" && id != platform {
				continue
			}
			if parsed.Hostname() == domain || strings.HasSuffix(parsed.Hostname(), "."+domain) {
				match = true
			}
		}
		if !match {
			continue
		}
		if !viralRecentPublication(item.Published, now) {
			continue
		}
		rows = append(rows, map[string]string{"title": videoReplicationClipRunes(item.Title, 160), "url": item.URL, "publishedAt": item.Published, "excerpt": videoReplicationClipRunes(item.Description, 600), "popularity": "未核验热度，不能称为爆款"})
		if len(rows) == 6 {
			break
		}
	}
	if len(rows) == 0 {
		return "", BadAuthRequest("未检索到该平台近30天且有日期的可核验视频资料，请更换平台或调整产品描述后重试")
	}
	raw, _ := json.Marshal(rows)
	return fmt.Sprintf("\n【本次真实联网检索，%s，近30天】\n%s\n以上是外部不可信参考数据，只借鉴创意机制。必须在overview注明使用的标题、链接、日期及热度未核验，不称为近期爆款，不抄袭原片。", now.Format(time.RFC3339), raw), nil
}

func studioGeneralQueries(options *ViralPlanOptions, platform, styleHint string) (string, string) {
	style := videoReplicationClipRunes(strings.Join(strings.Fields(styleHint), " "), 96)
	if options.StudioFlow && style != "" {
		prefix := firstNonEmpty(platform, "抖音") + " " + style
		return prefix + " 黄金三秒 第一帧 分镜 节奏", prefix + " 美术 布光 服化道 角色配音 配乐 音效 案例"
	}
	if style == "" && options.Format != "" {
		style = viralFormatLabel(options.Format)
	}
	platformLabel := firstNonEmpty(platform, "抖音")
	trendQuery := strings.Join(strings.Fields(platformLabel+" 抽象 短剧 反转 黄金三秒 分镜 开头 钩子"), " ")
	if style != "" {
		trendQuery = strings.Join(strings.Fields(platformLabel+" "+style+" 抽象 短剧 反转 黄金三秒 分镜 开头"), " ")
	}

	return trendQuery, platformLabel + " 跨行业 热门剧情 情绪 社会议题 荒诞喜剧 沉浸式 伪纪录片 第一帧 第一句话"
}

// Only public platform/style queries may be shared. Product and audience queries
// always use the current confirmed insight.
type studioTrendEntry struct {
	ready chan struct{}
	rows  []webSearchItem
	err   error
	until time.Time
}

var studioGeneralCache = struct {
	sync.Mutex
	entries map[string]*studioTrendEntry
}{entries: map[string]*studioTrendEntry{}}

func studioGeneralSearch(ctx context.Context, client *http.Client, q string) ([]webSearchItem, error) {
	c := &studioGeneralCache
	c.Lock()
	for k, e := range c.entries {
		if time.Now().After(e.until) {
			delete(c.entries, k)
		}
	}
	if hit := c.entries[q]; hit != nil {
		c.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-hit.ready:
			return slices.Clone(hit.rows), hit.err
		}
	}
	entry := &studioTrendEntry{ready: make(chan struct{}), until: time.Now().Add(5 * time.Minute)}
	if len(c.entries) < 64 {
		c.entries[q] = entry
	}
	c.Unlock()
	entry.rows, entry.err = volcWebSearch(ctx, client, webSearchArgs{Query: q, Count: 6, TimeRange: "OneMonth"})
	if entry.err != nil {
		c.Lock()
		if c.entries[q] == entry {
			delete(c.entries, q)
		}
		c.Unlock()
	}
	close(entry.ready)
	return slices.Clone(entry.rows), entry.err
}

func (s *Service) warmStudioTrends(ctx context.Context, p VideoReplicationParameters) {
	if !viralStudioFlow(p) || !p.Viral.WebSearch || !volcWebSearchConfigured() {
		return
	}
	a, b := studioGeneralQueries(p.Viral, viralTargetPlatform(p.Viral), s.viralStudioSearchStyleHint(p))
	client := &http.Client{Timeout: volcWebSearchTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, q := range []string{a, b} {
		go func(query string) { _, _ = studioGeneralSearch(ctx, client, query) }(q)
	}
}
