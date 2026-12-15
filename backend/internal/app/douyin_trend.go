package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

type dyLike struct {
	At    int64 `json:"at"`
	Likes int64 `json:"likes"`
}

func fetchLikeHistory(ctx context.Context, id, key string) ([]dyLike, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.sandbase.ai/v1/api/douyin/billboard/hot-item-trends-list", strings.NewReader(fmt.Sprintf(`{"aweme_id":%q,"option":7,"date_window":1}`, id)))
	if err != nil {
		return nil, errors.New("趋势请求异常")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := sandHTTP.Do(req)
	if err != nil {
		return nil, errors.New("读取趋势超时")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("趋势 HTTP %d", res.StatusCode)
	}
	var data struct {
		Outputs []struct {
			Data struct {
				Code *int
				Data []struct {
					Date  string
					Value json.Number
				}
			}
		}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&data) != nil || len(data.Outputs) != 1 || data.Outputs[0].Data.Code == nil || *data.Outputs[0].Data.Code != 0 {
		return nil, errors.New("趋势数据格式异常")
	}
	zone := time.FixedZone("CST", 28800)
	seen := map[int64]bool{}
	var list []dyLike
	for _, p := range data.Outputs[0].Data.Data {
		t, e := time.ParseInLocation("2006-01-02 15:04:05", p.Date, zone)
		n, bad := strconv.ParseInt(p.Value.String(), 10, 64)
		if e == nil && bad == nil && n >= 0 && !seen[t.Unix()] {
			seen[t.Unix()] = true
			list = append(list, dyLike{t.Unix(), n})
		}
	}
	if len(list) == 0 {
		return nil, errors.New("未返回小时点赞数据")
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At < list[j].At })
	return list, nil
}
func (s *Service) DouyinLikeHistory(ctx context.Context, board int, id string) (any, error) {
	if _, e := s.DouyinDetail(board, id); e != nil {
		return nil, e
	}
	key, _, err := s.ecommerceServiceKey(sandbaseService)
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, douyinError(503, "趋势服务未配置")
	}
	now := time.Now().Unix()
	old, claimed, e := s.repo.ClaimTrend(id, now)
	if e != nil {
		return nil, e
	}
	if claimed {
		call := model.DouyinCall{ID: newID(), Board: board, Page: 0, Status: "started"}
		if err := s.repo.DouyinStart(&call); err != nil {
			return nil, err
		}
		list, err := fetchLikeHistory(ctx, id, key)
		if err == nil {
			raw, _ := json.Marshal(list)
			if err = s.repo.SaveTrend(id, string(raw), call.ID, now+86400); err != nil {
				return nil, err
			}
			return list, nil
		}
		if err = s.repo.DouyinFinish(call.ID, err.Error(), 0); err != nil {
			return nil, err
		}
	}
	if old != "" {
		return json.RawMessage(old), nil
	}
	return nil, douyinError(503, "暂未取得小时趋势，已显示本地采集数据")
}
