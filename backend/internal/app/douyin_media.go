package app

import (
	"context"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

var dyByteRange = regexp.MustCompile("^bytes=([0-9]+-[0-9]*|-[0-9]+)$")
var dyVideoClient = &http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	u := req.URL
	cdn := u.Scheme == "https" && u.User == nil && u.Port() == "" && strings.HasSuffix(u.Hostname(), ".idouyinvod.com")
	if len(via) > 3 || (!cdn && douyinMedia(req.URL.String(), true) == "") {
		return http.ErrUseLastResponse
	}
	return nil
}}

func (s *Service) OpenDouyin(ctx context.Context, board int, id, part string) (*http.Response, error) {
	v, e := s.DouyinDetail(board, id)
	if e != nil {
		return nil, e
	}
	if part != "" && (!dyByteRange.MatchString(part) || len(part) > 60) {
		return nil, NewAppError(416, "不支持该播放范围")
	}
	if url := douyinMedia(v.VideoURL, true); url != "" && time.Since(time.Unix(v.Collected, 0)) < time.Hour {
		if res, err := openDouyinMP4(ctx, url, part, nil); err == nil {
			return res, nil
		}
	}
	parser := s.videoLinkParser()
	link, e := parser.Identify("https://www.douyin.com/video/" + v.ID)
	if e != nil {
		return nil, videoLinkAppError(e)
	}
	parsed, e := parser.Parse(ctx, link, nil)
	if e != nil {
		return nil, videoLinkAppError(e)
	}
	tried := 0
	for _, media := range parsed.Media {
		if media.VideoCodec == "h265" {
			continue
		}
		for _, raw := range append([]string{media.URL}, media.Backups...) {
			url := douyinMedia(strings.Replace(raw, "http://", "https://", 1), true)
			if url == "" || tried >= 5 {
				continue
			}
			tried++
			if res, err := openDouyinMP4(ctx, url, part, media.Headers); err == nil {
				return res, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
	}
	return nil, NewAppError(502, "暂时无法读取原片，请重试或上传已获授权的视频")
}
func openDouyinMP4(ctx context.Context, url, part string, headers map[string]string) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return nil, BadAuthRequest("视频地址无效")
	}
	for _, key := range []string{"User-Agent", "Referer"} {
		if val := headers[key]; val != "" {
			req.Header.Set(key, val)
		}
	}
	if part != "" {
		req.Header.Set("Range", part)
	}
	res, e := dyVideoClient.Do(req)
	if e != nil {
		return nil, NewAppError(502, "暂时无法读取视频")
	}
	ct := strings.Split(res.Header.Get("Content-Type"), ";")[0]
	if (res.StatusCode != 200 && res.StatusCode != 206) || (part == "" && res.StatusCode != 200) || (ct != "video/mp4" && ct != "application/octet-stream") || res.ContentLength > videoReplicationMaxVideoBytes {
		res.Body.Close()
		return nil, NewAppError(502, "播放地址不可用，请打开原作品或重新同步榜单")
	}
	return res, nil
}
func (s *Service) RemixDouyin(ctx context.Context, user string, board int, id string) (any, error) {
	saved, err := s.importHotVideo(ctx, user, board, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"resourceId": saved.ID, "name": "抖音参考-" + id + ".mp4", "category": "reference_video", "width": saved.Width, "height": saved.Height, "durationMs": saved.DurationMs}, nil
}
func (s *Service) importHotVideo(ctx context.Context, user string, board int, id string) (*model.Resource, error) {
	if _, err := s.DouyinDetail(board, id); err != nil {
		return nil, err
	}
	if existing, e := s.resourceForUploadKey(user, normalizedResourceUploadKey([]string{"douyin-remix:" + id})); e == nil && existing != nil && existing.Kind == "video" && existing.Status == model.ResourceStatusReady && existing.DurationMs > 0 {
		return existing, nil
	}
	res, err := s.OpenDouyin(ctx, board, id, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	f, err := os.CreateTemp("", "douyin-*.mp4")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(res.Body, videoReplicationMaxVideoBytes+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n == 0 || n > videoReplicationMaxVideoBytes {
		return nil, BadAuthRequest("参考视频过大或读取不完整")
	}
	probe, err := probeVideoReplicationFile(ctx, f.Name())
	if err != nil || probe.Width <= 0 || probe.Height <= 0 {
		return nil, BadAuthRequest("无法识别参考视频")
	}
	if probe.DurationMs <= 0 || probe.DurationMs > videoReplicationMaxSourceMs {
		return nil, BadAuthRequest("参考视频需在 10 分钟以内")
	}
	name := "抖音参考-" + id + ".mp4"
	saved, err := s.saveVideoReplicationFile(user, f.Name(), name, "video", probe.Width, probe.Height, probe.DurationMs, "douyin-remix:"+id)
	if err != nil {
		return nil, err
	}
	return saved, nil
}
func (s *Service) DouyinHistory(id string) (any, error) { return s.repo.DouyinHistory(id) }
