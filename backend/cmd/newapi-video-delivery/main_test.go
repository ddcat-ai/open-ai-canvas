package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	taskID      = "task_12345678901234567890123456789012"
	contentPath = "/v1/videos/" + taskID + "/content"
	editor      = "https://v5-octo-download.jianying.com/one/two/video/a/b/c/?mime_type=video_mp4&download=1"
	ticket      = "https://yuxibox.xyz/video/private-job?ticket=private"
	taskJSON    = `{"task_id":"` + taskID + `","platform":"yingce-video","status":"SUCCESS"}`
)

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func signedURL(now time.Time) string {
	return "https://cn-nb2.rains3.com/objects/movie.mp4?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=fixture&X-Amz-Date=" +
		now.UTC().Format("20060102T150405Z") + "&X-Amz-Expires=900&X-Amz-Signature=fixture&X-Amz-SignedHeaders=host"
}

func TestDeliveryOriginalURL(t *testing.T) {
	signed := signedURL(time.Now())
	for _, tc := range []struct{ name, source, location, want string }{
		{"editor", editor, "", editor},
		{"storage", ticket, signed, signed},
		{"lookalike", strings.Replace(editor, ".com/", ".com.invalid/", 1), "", ""},
		{"encoded secret", editor + "&%74icket=private", "", ""},
		{"ticket with extra field", ticket + "&key=secret", "", ""},
		{"unexpected storage", ticket, strings.Replace(signed, "rains3.com", "rains3.com.invalid", 1), ""},
		{"expired", ticket, signedURL(time.Now().Add(-time.Hour)), ""},
		{"long lived", ticket, strings.Replace(signed, "=900", "=901", 1), ""},
		{"extra credentials", ticket, signed + "&ticket=private", ""},
		{"unexpected redirect", ticket, "https://127.0.0.1/private", ""},
		{"no object", ticket, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := delivery{
				api: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					if r.Method != "GET" || r.URL.String() != "http://app:3000/v1/tasks/"+taskID || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("X-Forwarded-For") != "192.0.2.1" || r.Header.Get("Cookie") != "" {
						t.Fatal("task verification request")
					}
					return response(200, taskJSON), nil
				})},
				lookup: func(_ context.Context, id string) (string, error) {
					if id != taskID {
						t.Fatal("wrong task")
					}
					return tc.source, nil
				},
				storage: &http.Client{CheckRedirect: stopRedirect, Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					if r.Method != "GET" || r.URL.String() != ticket || len(r.Header) != 0 {
						t.Fatal("unexpected request or credential forwarded")
					}
					resp := response(307, "")
					resp.Header.Set("Location", tc.location)
					return resp, nil
				})},
			}
			r := httptest.NewRequest("GET", contentPath, nil)
			r.Header.Set("Authorization", "Bearer fixture")
			r.Header.Set("X-Forwarded-For", "192.0.2.1")
			r.Header.Set("Cookie", "fixture=private")
			w := httptest.NewRecorder()
			d.ServeHTTP(w, r)
			if tc.want == "" {
				if w.Code != 204 || w.Header().Get("X-Video-Delivery") != "proxy" {
					t.Fatal("expected original proxy")
				}
			} else if w.Code != 307 || w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("expected private redirect")
			}
			if w.Header().Get("Location") != tc.want || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("unexpected response")
			}
		})
	}
}

func TestDeliveryRequiresOwnerAndCompletedTask(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{401, taskJSON}, {404, taskJSON}, {200, "{}"}, {200, "not JSON"},
		{200, strings.Replace(taskJSON, taskID, "another-task", 1)},
		{200, strings.Replace(taskJSON, "SUCCESS", "IN_PROGRESS", 1)},
		{200, strings.Replace(taskJSON, "yingce-video", "other", 1)},
	} {
		d := delivery{
			api: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return response(tc.status, tc.body), nil })},
			lookup: func(context.Context, string) (string, error) {
				t.Fatal("read without confirmed ownership")
				return "", nil
			},
		}
		r := httptest.NewRequest("GET", contentPath, nil)
		r.Header.Set("Authorization", "Bearer fixture")
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		if w.Code != 204 || w.Header().Get("Location") != "" {
			t.Fatal("must delegate to New API")
		}
	}
}

func TestDeliveryLeavesOtherRequestsAlone(t *testing.T) {
	for _, tc := range []struct{ method, path, header, value string }{
		{"HEAD", contentPath, "", ""},
		{"GET", contentPath + "?access=fixture", "", ""},
		{"GET", contentPath, "Range", "bytes=0-127"},
		{"GET", contentPath, "Origin", "https://example.org"},
		{"GET", contentPath, "Authorization", ""},
		{"GET", contentPath + "/extra", "", ""},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", "Bearer fixture")
		if tc.header != "" {
			r.Header.Set(tc.header, tc.value)
		}
		w := httptest.NewRecorder()
		delivery{}.ServeHTTP(w, r)
		if w.Code != 204 || w.Header().Get("Location") != "" {
			t.Fatal("unexpected redirect")
		}
	}
}
