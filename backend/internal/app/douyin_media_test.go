package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestDouyinMedia(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	now := time.Now().Unix()
	row := model.DouyinVideo{ID: "123", Board: 1001, Collected: now - 3600, VideoURL: "https://v.douyinvod.com/abc"}
	if err := db.Create(&model.DouyinSetting{ID: 1, Board: 1001, MaxPages: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if ok, e := s.repo.ClaimDouyin(model.DouyinSetting{Board: 1001, MaxPages: 1}, "test", false); !ok || e != nil {
		t.Fatal(e)
	}
	for _, at := range []int64{now - 3600, now, now} {
		row.Collected = at
		if err := s.repo.PublishDouyin("test", 1001, []model.DouyinVideo{row}, []string{"qa"}); err != nil {
			t.Fatal(err)
		}
	}
	pts, e := s.repo.DouyinHistory("123")
	if e != nil || len(pts) != 2 || pts[1].Collected != now {
		t.Fatal(pts, e)
	}
	old := dyVideoClient
	defer func() { dyVideoClient = old }()
	dyVideoClient = &http.Client{Transport: douyinTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Range") != "bytes=1-4" || req.Header.Get("Authorization") != "" {
			t.Fatal("headers")
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Type": {"video/mp4"}}, Body: io.NopCloser(strings.NewReader("test"))}, nil
	})}
	ctx := context.Background()
	if _, e = s.OpenDouyin(ctx, 1001, row.ID, "bytes=1-2,3-4"); e == nil {
		t.Fatal("invalid range")
	}
	resp, e := s.OpenDouyin(ctx, 1001, row.ID, "bytes=1-4")
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if _, e = s.OpenDouyin(ctx, 1001, "other", ""); e == nil {
		t.Fatal("unexpected media")
	}
	if _, e = s.ConfigureDouyin(1002, 1, false, 2); e == nil {
		t.Fatal("invalid interval")
	}
}
func TestDouyinRedirect(t *testing.T) {
	for url, ok := range map[string]bool{"https://a.free-lbv6.idouyinvod.com/v": true, "https://badidouyinvod.com/v": false, "http://a.idouyinvod.com/v": false, "https://a.idouyinvod.com:9000/v": false} {
		req, _ := http.NewRequest("GET", url, nil)
		if (dyVideoClient.CheckRedirect(req, nil) == nil) != ok {
			t.Error(url)
		}
	}
}
func TestDouyinTrendCache(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	if e := db.Create(&model.DouyinVideo{ID: "42", Board: 1001}).Error; e != nil {
		t.Fatal(e)
	}
	t.Setenv("SANDBASE_API_KEY", "test")
	old := sandHTTP
	defer func() { sandHTTP = old }()
	calls := 0
	sandHTTP = &http.Client{Transport: douyinTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"outputs":[{"data":{"code":0,"data":[{"date":"2026-11-01 03:00:00","value":"7"},{"date":"2026-11-01 04:00:00","value":"9"}]}}]}`))}, nil
	})}
	for range 2 {
		if _, e := s.DouyinLikeHistory(context.Background(), 1001, "42"); e != nil {
			t.Fatal(e)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
