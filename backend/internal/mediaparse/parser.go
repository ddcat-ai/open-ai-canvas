// Package mediaparse 负责工作台分享链接识别和外部解析 API 的结果转换，不代理媒体文件。
package mediaparse

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type Platform struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Category  string   `json:"category"`
	Domains   []string `json:"domains"`
	Kinds     []string `json:"kinds"`
	Watermark bool     `json:"watermark,omitempty"`
}

//go:embed platforms.json
var catalogJSON []byte
var Catalog []Platform

func init() {
	if err := json.Unmarshal(catalogJSON, &Catalog); err != nil {
		panic(err)
	}
}

var shareLink = regexp.MustCompile(`(?i)https?://[^\s<>"'，。！？、【】「」]+`)

// Extract 只接受一个匹配目录中完整域名的链接。分享文案不发给解析服务。
func Extract(text string) (Platform, string, error) {
	if utf8.RuneCountInString(text) > 2048 {
		return Platform{}, "", errors.New("分享内容不能超过 2048 个字符")
	}
	matches := shareLink.FindAllString(text, 2)
	if len(matches) != 1 {
		return Platform{}, "", errors.New("请粘贴一条作品分享链接")
	}
	raw := strings.TrimRight(matches[0], "）)]}.,;；！!…")
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Host != u.Hostname() || strings.ContainsAny(raw, "\\\r\n") {
		return Platform{}, "", errors.New("分享链接格式有误")
	}
	host := strings.ToLower(u.Hostname())
	for _, p := range Catalog {
		if slices.Contains(p.Domains, host) {
			return p, raw, nil
		}
	}
	return Platform{}, "", errors.New("暂不支持该平台，请查看支持平台列表")
}

type Media struct {
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	LiveURL string `json:"liveUrl,omitempty"`
}
type Subtitle struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}
type Result struct {
	Platform    string     `json:"platform"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Author      string     `json:"author"`
	AuthorID    string     `json:"authorId"`
	Items       []Media    `json:"items"`
	Subtitles   []Subtitle `json:"subtitles,omitempty"`
	Preview     bool       `json:"preview"`
	Charged     int64      `json:"chargedMicrocredits"`
}
type Response struct {
	Retcode int    `json:"retcode"`
	Succ    bool   `json:"succ"`
	Code    string `json:"error_code"`
	Data    struct {
		Platform  string            `json:"platform"`
		Title     string            `json:"title"`
		Desc      string            `json:"desc"`
		Cover     string            `json:"cover_url"`
		Video     string            `json:"video_url"`
		Videos    []string          `json:"video_list"`
		Images    []json.RawMessage `json:"image_list"`
		Audio     string            `json:"audio_url"`
		Preview   bool              `json:"is_preview"`
		Subtitles []Subtitle        `json:"subtitles"`
		Author    struct {
			Nickname string `json:"nickname"`
			ID       any    `json:"author_id"`
		} `json:"author"`
	} `json:"data"`
}

func SafeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.Host == "" || u.Hostname() != u.Host || strings.ContainsAny(raw, "\\\r\n\t") {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	_, suffix, ok := strings.Cut(host, ".")
	if !ok || net.ParseIP(host) != nil || strings.HasSuffix(suffix, "local") || strings.HasSuffix(suffix, "localhost") || strings.HasSuffix(suffix, "internal") {
		return false
	}
	last := host[strings.LastIndex(host, ".")+1:]
	return len(last) >= 2 && last[0] >= 'a' && last[0] <= 'z' && !strings.HasPrefix(last, "0x")
}

func (r Response) Normalize(p Platform) (Result, error) {
	d := r.Data
	if !r.Succ || r.Retcode != 200 {
		switch r.Code {
		case "MEDIA_DELETED_OR_PRIVATE", "ITEM_NOT_FOUND":
			return Result{}, errors.New("作品已删除或无法公开访问")
		case "MEDIA_UNDER_REVIEW":
			return Result{}, errors.New("作品还在审核中，请稍后再试")
		case "NO_MEDIA_IN_CONTENT", "MEDIA_NOT_FOUND":
			return Result{}, errors.New("没有找到可以下载的素材")
		case "PLATFORM_NOT_SUPPORTED", "PLATFORM_DISABLED":
			return Result{}, errors.New("该平台暂时无法解析")
		case "RATE_LIMITED", "PLATFORM_RATE_LIMITED":
			return Result{}, errors.New("解析服务繁忙，请稍后再试")
		default:
			return Result{}, errors.New("解析服务暂时不可用，请稍后再试")
		}
	}
	if d.Platform != p.Name {
		return Result{}, errors.New("作品平台与分享链接不符，请复制原平台链接")
	}
	out := Result{Platform: p.Name, Title: d.Title, Description: d.Desc, Author: d.Author.Nickname, Preview: d.Preview, Items: []Media{}}
	switch v := d.Author.ID.(type) {
	case string:
		out.AuthorID = v
	case json.Number:
		out.AuthorID = v.String()
	}
	seen := map[string]bool{}
	add := func(kind, raw, live string) {
		if seen[raw] || !SafeURL(raw) {
			return
		}
		if !SafeURL(live) {
			live = ""
		}
		seen[raw] = true
		out.Items = append(out.Items, Media{Kind: kind, URL: raw, LiveURL: live})
	}
	add("video", d.Video, "")
	for _, raw := range d.Videos {
		add("video", raw, "")
	}
	for _, raw := range d.Images {
		var img struct {
			URL  string `json:"url"`
			Live string `json:"live_photo_url"`
		}
		if json.Unmarshal(raw, &img.URL) != nil && json.Unmarshal(raw, &img) != nil {
			continue
		}
		add("image", img.URL, img.Live)
	}
	add("audio", d.Audio, "")
	if len(out.Items) == 0 {
		return Result{}, errors.New("没有找到可以下载的素材")
	}
	add("cover", d.Cover, "")
	for _, sub := range d.Subtitles {
		if sub.Start >= 0 && sub.End >= sub.Start && strings.TrimSpace(sub.Text) != "" {
			out.Subtitles = append(out.Subtitles, sub)
		}
	}
	return out, nil
}

func (r Result) Billable() bool {
	for _, m := range r.Items {
		if m.Kind != "cover" && !(m.Kind == "audio" && r.Preview) {
			return true
		}
	}
	return false
}
func (r Result) Summary() string {
	var types []string
	for _, m := range r.Items {
		kind := map[string]string{"video": "视频", "audio": "音频", "image": "图片", "cover": "封面"}[m.Kind]
		if m.LiveURL != "" {
			kind = "实况"
		}
		if !slices.Contains(types, kind) {
			types = append(types, kind)
		}
	}
	if len(r.Subtitles) > 0 {
		types = append(types, "字幕")
	}
	return strings.Join(types, "、")
}
