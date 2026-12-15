package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type viralSearchTransport func(*http.Request) (*http.Response, error)

func (f viralSearchTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestViralTrendsRequireRealRecentPlatformEvidence(t *testing.T) {
	t.Setenv("BRAVE_SEARCH_API_KEY", "test-only")
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	date := time.Now().UTC().Format(time.RFC3339)
	http.DefaultTransport = viralSearchTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.search.brave.com" || r.URL.Query().Get("freshness") != "pm" || !strings.Contains(r.URL.Query().Get("q"), "site:douyin.com") {
			t.Fatalf("unexpected search request: %s", r.URL)
		}
		body := `{"web":{"results":[{"title":"近期视觉创意","url":"https://www.douyin.com/video/123","description":"尺度反差","page_age":"` + date + `"},{"title":"旧案例","url":"https://www.douyin.com/video/456","page_age":"2020-01-01"},{"title":"其他平台","url":"https://www.youtube.com/watch?v=1","page_age":"` + date + `"},{"title":"假域名","url":"https://douyin.com.evil.example/video/1","page_age":"` + date + `"}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	s, _ := mockEcommerceAgentService(t)
	got, err := s.viralTrendContext(context.Background(), ViralInsight{Name: "杯子"}, &ViralPlanOptions{}, "抖音")
	if err != nil || !strings.Contains(got, "近期视觉创意") || !strings.Contains(got, "未核验热度") || strings.Contains(got, "旧案例") || strings.Contains(got, "其他平台") || strings.Contains(got, "假域名") {
		t.Fatalf("unverified source leaked: %s %v", got, err)
	}
}

func TestViralTrendsMissingCredentialsNeverInventHotVideos(t *testing.T) {
	t.Setenv("BRAVE_SEARCH_API_KEY", "")
	s, _ := mockEcommerceAgentService(t)
	got, err := s.viralTrendContext(context.Background(), ViralInsight{}, &ViralPlanOptions{}, "抖音")
	if err != nil || !strings.Contains(got, "本次未联网") || !strings.Contains(got, "不能虚构") {
		t.Fatal("missing search credentials must disclose unavailable research without blocking original creation")
	}
}

func TestViralStudioWebResearchExplicitOptInAndVerifiedSources(t *testing.T) {
	s, _ := mockEcommerceAgentService(t)
	t.Setenv("BRAVE_SEARCH_API_KEY", "old-provider")
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "test-only")
	t.Setenv("VOLC_WEB_SEARCH_URL", "")
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	var calls atomic.Int32
	queriesCh := make(chan string, 16)
	date := time.Now().UTC().Format(time.RFC3339)
	http.DefaultTransport = viralSearchTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		var request struct {
			Query, TimeRange string
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			return nil, err
		}
		queriesCh <- request.Query
		if r.URL.Host != "open.feedcoopapi.com" || request.TimeRange != "OneMonth" ||
			!strings.HasPrefix(request.Query, "抖音 ") || strings.Contains(request.Query, "私有稿件") {
			t.Errorf("unexpected search request: %s %+v", r.URL, request)
		}
		body := `{"Result":{"WebResults":[{"Title":"近期脚本案例","Url":"https://www.douyin.com/video/1","Summary":"先拍可见的使用动作","PublishTime":"` + date + `"},{"Title":"学术噪声","Url":"https://wiki.mbalib.com/doc/1","Summary":"植入式营销定义","PublishTime":"` + date + `"},{"Title":"SEO内容农场","Url":"https://eszzwf.com/post/1","Summary":"短剧是什么","PublishTime":"` + date + `"},{"Title":"过期资料","Url":"https://www.douyin.com/video/2","PublishTime":"2020-01-01"},{"Title":"无日期资料","Url":"https://www.douyin.com/video/3"},{"Title":"无效链接","Url":"javascript:example","PublishTime":"` + date + `"}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	options := &ViralPlanOptions{Mode: "studio", Format: "drama-commerce", Supplement: "私有稿件"}
	if got := s.searchViralStudioTrendsWithStyle(context.Background(), options, "饮品", "抖音", ""); got != nil || calls.Load() != 0 {
		t.Fatalf("disabled search ran: %+v", got)
	}
	options.WebSearch = true
	got := s.searchViralStudioTrendsWithStyle(context.Background(), options, "饮品", "抖音", "")
	if got == nil || got.Status != "found" || len(got.Sources) != 1 || got.Sources[0].Summary != "先拍可见的使用动作" || calls.Load() != 3 {
		t.Fatalf("wrong research result after %d calls: %+v", calls.Load(), got)
	}
	joined := strings.Join(got.Queries, " | ")
	for _, want := range []string{"抖音 饮品 爆款 短视频 黄金三秒 剧情 带货", "抖音 饮品 抽象 反转 脑洞 短剧 分镜 爆款视频", "抖音 短剧带货 抽象 短剧 反转 黄金三秒 分镜 开头"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("studio trend queries missing %q: %s", want, joined)
		}
	}
	// Compound category + catalog style hint + default Douyin platform when unspecified.
	gotStyled := s.searchViralStudioTrendsWithStyle(context.Background(), &ViralPlanOptions{Mode: "studio", WebSearch: true, Supplement: "私有稿件"}, "影音数码-头戴式耳机", "", "邵氏武侠片")
	if gotStyled == nil || gotStyled.Status != "found" || !strings.Contains(strings.Join(gotStyled.Queries, " | "), "抖音 头戴式耳机 爆款 短视频 黄金三秒") || !strings.Contains(strings.Join(gotStyled.Queries, " | "), "抖音 邵氏武侠片 抽象 短剧 反转 黄金三秒 分镜 开头") {
		t.Fatalf("styled trend search failed: %+v", gotStyled)
	}
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "")
	if got := s.searchViralStudioTrendsWithStyle(context.Background(), options, "饮品", "抖音", ""); got.Status != "unavailable" || calls.Load() != 6 {
		t.Fatalf("unconfigured search ran: %+v", got)
	}
}

func TestStudioNoSubtitlesAlsoDisablesOverlays(t *testing.T) {
	p := VideoReplicationParameters{Viral: &ViralPlanOptions{Stage: "script", Mode: "studio", Subtitles: false, TextOverlays: true}}
	if err := validateViralPlanOptions(&p); err != nil {
		t.Fatal(err)
	}
	if p.Viral.TextOverlays {
		t.Fatal("no-text studio request retained overlays")
	}
}
func TestStudioParallelSearchReusesOnlyGeneralQueries(t *testing.T) {
	t.Setenv("VOLC_WEB_SEARCH_API_KEY", "local-test")
	t.Setenv("VOLC_WEB_SEARCH_URL", "")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	var calls atomic.Int32
	started := make(chan bool, 12)
	http.DefaultTransport = viralSearchTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		started <- true
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"Result":{"WebResults":[]}}`))}, nil
	})
	p := VideoReplicationParameters{Workspace: "script", Viral: &ViralPlanOptions{Mode: "studio", StudioFlow: true, Platform: "快手"}}
	a, b := studioGeneralQueries(p.Viral, "快手", "")
	clearWarm := func() {
		studioGeneralCache.Lock()
		defer studioGeneralCache.Unlock()
		delete(studioGeneralCache.entries, volcSearchCacheKey("local-test", a))
		delete(studioGeneralCache.entries, volcSearchCacheKey("local-test", b))
	}
	clearWarm()
	defer clearWarm()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, _ := mockEcommerceAgentService(t)
	s.warmStudioTrends(ctx, p)
	if calls.Load() != 0 {
		t.Fatal("offline")
	}
	p.Viral.WebSearch = true
	s.warmStudioTrends(ctx, p)
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("prefetch")
		}
	}
	for _, cat := range []string{"耳机", "篮球"} {
		s.searchViralStudioTrendsWithStyle(ctx, p.Viral, cat, "快手", "", "学生")
	}
	if calls.Load() != 8 {
		t.Fatal("expected 2 shared and 6 specific calls", calls.Load())
	}
}
