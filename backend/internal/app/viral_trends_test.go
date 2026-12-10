package app

import (
	"context"
	"io"
	"net/http"
	"strings"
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
	s := &Service{}
	got, err := s.viralTrendContext(context.Background(), ViralInsight{Name: "杯子"}, &ViralPlanOptions{}, "抖音")
	if err != nil || !strings.Contains(got, "近期视觉创意") || !strings.Contains(got, "未核验热度") || strings.Contains(got, "旧案例") || strings.Contains(got, "其他平台") || strings.Contains(got, "假域名") {
		t.Fatalf("unverified source leaked: %s %v", got, err)
	}
}

func TestViralTrendsMissingCredentialsNeverInventHotVideos(t *testing.T) {
	t.Setenv("BRAVE_SEARCH_API_KEY", "")
	s := &Service{}
	got, err := s.viralTrendContext(context.Background(), ViralInsight{}, &ViralPlanOptions{}, "抖音")
	if err != nil || !strings.Contains(got, "本次未联网") || !strings.Contains(got, "不能虚构") {
		t.Fatal("missing search credentials must disclose unavailable research without blocking original creation")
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
