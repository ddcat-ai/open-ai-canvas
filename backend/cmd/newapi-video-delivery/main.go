// Command newapi-video-delivery handles full video downloads behind the New API
// reverse proxy. The proxy sends unhandled requests to the original endpoint.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"yingce/backend/internal/outbound"
)

var (
	videoPath  = regexp.MustCompile("^/v1/videos/(task_[a-zA-Z0-9_-]{12,80})/content$")
	editorPath = regexp.MustCompile("^/[a-zA-Z0-9_-]+/[a-zA-Z0-9_-]+/video/[a-zA-Z0-9_/-]+/$")
	ticketURL  = regexp.MustCompile("^https://yuxibox[.]xyz/video/[a-zA-Z0-9_-]+[?]ticket=[a-zA-Z0-9_.=-]+$")
	r2Host     = regexp.MustCompile("^[0-9a-f]{32}[.]r2[.]cloudflarestorage[.]com$")
)

type delivery struct {
	api     *http.Client
	storage *http.Client
	lookup  func(context.Context, string) (string, error)
}

func stopRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func main() {
	db, err := sql.Open("pgx", "connect_timeout=3")
	if err != nil {
		log.Fatal("invalid delivery database configuration")
	}
	db.SetMaxOpenConns(4)
	defer db.Close()
	if err := db.Ping(); err != nil {
		log.Fatal("delivery database unavailable")
	}
	storage := outbound.OutboundHTTPClient(12 * time.Second)
	storage.CheckRedirect = stopRedirect
	handler := delivery{
		api:     &http.Client{Transport: &http.Transport{}, Timeout: 4 * time.Second, CheckRedirect: stopRedirect},
		storage: storage,
		lookup: func(ctx context.Context, id string) (string, error) {
			var address sql.NullString
			err := db.QueryRowContext(ctx, "SELECT yingce_delivery.video_address($1)", id).Scan(&address)
			return address.String, err
		},
	}
	server := http.Server{
		Addr: ":8080", Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second, WriteTimeout: 25 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}

func (d delivery) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	match := videoPath.FindStringSubmatch(r.URL.EscapedPath())
	if r.Method == http.MethodGet && match != nil && r.URL.RawQuery == "" &&
		r.Header.Get("Origin") == "" && r.Header.Get("Range") == "" &&
		len(r.Header.Values("Authorization")) == 1 && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		if target, kind := d.resolve(r, match[1]); target != "" {
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Location", target)
			w.WriteHeader(http.StatusTemporaryRedirect)
			log.Printf("download outcome=redirect source=%s", kind)
			return
		} else {
			log.Printf("download outcome=proxy reason=%s", kind)
		}
	}
	w.Header().Set("X-Video-Delivery", "proxy")
	w.WriteHeader(http.StatusNoContent)
}

func (d delivery) resolve(r *http.Request, id string) (string, string) {
	// This owner-scoped endpoint uses the same TokenAuth and GetByTaskId
	// as /content. It never submits, polls or bills a generation.
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://app:3000/v1/tasks/"+id, nil)
	if err != nil {
		return "", "request"
	}
	for _, key := range []string{"Authorization", "X-Forwarded-For", "X-Real-IP"} {
		if v := r.Header.Get(key); v != "" {
			req.Header.Set(key, v)
		}
	}
	resp, err := d.api.Do(req)
	if err != nil {
		return "", "api"
	}
	defer resp.Body.Close()
	var task struct {
		ID       string `json:"task_id"`
		Status   string `json:"status"`
		Platform string `json:"platform"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&task) != nil ||
		task.ID != id || task.Status != "SUCCESS" || task.Platform != "yingce-video" {
		return "", "ineligible"
	}
	address, err := d.lookup(r.Context(), id)
	if err != nil {
		return "", "lookup"
	}
	if validEditorURL(address) {
		return address, "jianying"
	}
	if !ticketURL.MatchString(address) {
		return "", "unsupported"
	}
	// Never pass the provider ticket or the client's credentials to the
	// storage service. The signed Location is valid for a single GET.
	pickup, err := http.NewRequestWithContext(r.Context(), http.MethodGet, address, nil)
	if err != nil {
		return "", "pickup"
	}
	result, err := d.storage.Do(pickup)
	if err != nil {
		return "", "pickup"
	}
	defer result.Body.Close()
	target := result.Header.Get("Location")
	if result.StatusCode != http.StatusTemporaryRedirect || !validStorageURL(target, time.Now()) {
		return "", "storage"
	}
	return target, "storage"
}

func parseMediaURL(raw string) (*url.URL, url.Values) {
	if len(raw) > 4096 || strings.ContainsAny(raw, "#\\ \t\r\n") {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawPath != "" || u.RawQuery == "" {
		return nil, nil
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) == 0 {
		return nil, nil
	}
	return u, q
}

func validEditorURL(raw string) bool {
	u, q := parseMediaURL(raw)
	if u == nil || (u.Host != "v5-octo-download.jianying.com" && u.Host != "v26-octo-download.jianying.com") || !editorPath.MatchString(u.Path) {
		return false
	}
	for name := range q {
		switch name {
		case "ch", "mime_type", "rc", "ds", "ft", "l", "bt", "filename", "cs", "cr", "a", "cd", "dy_q", "dr", "btag", "qs", "br", "download":
		default:
			return false
		}
	}
	return true
}

func validStorageURL(raw string, now time.Time) bool {
	u, q := parseMediaURL(raw)
	if u == nil || (u.Host != "cn-nb2.rains3.com" && !r2Host.MatchString(u.Host)) ||
		!strings.HasSuffix(u.Path, ".mp4") || len(q) != 6 {
		return false
	}
	for _, name := range []string{"X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-Date", "X-Amz-Expires", "X-Amz-Signature", "X-Amz-SignedHeaders"} {
		if len(q[name]) != 1 || q.Get(name) == "" {
			return false
		}
	}
	issued, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
	if err != nil || issued.After(now.Add(time.Minute)) {
		return false
	}
	ttl, err := strconv.Atoi(q.Get("X-Amz-Expires"))
	return err == nil && ttl > 0 && ttl <= 900 && issued.Add(time.Duration(ttl)*time.Second).After(now) &&
		q.Get("X-Amz-Algorithm") == "AWS4-HMAC-SHA256" && q.Get("X-Amz-SignedHeaders") == "host"
}
