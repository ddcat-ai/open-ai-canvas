package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"time"

	"yingce/backend/internal/mediaparse"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type MediaParseRequest struct {
	Text       string `json:"text"`
	Submission string `json:"submission"`
	Expected   *int64 `json:"priceMicrocredits"`
}

var parseSubmission = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)

// ParseMedia 在访问解析服务前核对报价、登记本次提交并预留个人通用积分。
func (s *Service) ParseMedia(ctx context.Context, userID string, input MediaParseRequest) (mediaparse.Result, error) {
	var zero mediaparse.Result
	if userID == "" {
		return zero, Unauthorized("请先登录")
	}
	cfg, err := s.mediaParseSettings()
	if err != nil {
		return zero, err
	}
	if !cfg.Enabled {
		return zero, Forbidden("素材解析暂未开放")
	}
	if !parseSubmission.MatchString(input.Submission) {
		return zero, BadAuthRequest("请刷新页面后再试")
	}
	p, link, err := mediaparse.Extract(input.Text)
	if err != nil {
		return zero, BadAuthRequest(err.Error())
	}
	if !slices.ContainsFunc(cfg.Rules, func(rule ParsePlatformRule) bool { return rule.ID == p.ID && rule.State == "enabled" }) {
		return zero, Forbidden("该平台暂未开放或正在维护")
	}
	price, err := s.parsePrice(cfg.MediaParseSettings)
	if err != nil {
		return zero, err
	}
	if input.Expected == nil || *input.Expected != price {
		return zero, NewAppError(http.StatusConflict, "价格已变动，请核对新价格后重新提交")
	}
	for _, limit := range []struct {
		key    string
		n      int
		window time.Duration
	}{
		{"media:minute:" + userID, cfg.PerMinute, time.Minute}, {"media:global", cfg.QPS, time.Second},
	} {
		ok, err := s.AllowRequest(ctx, limit.key, limit.n, limit.window)
		if err != nil {
			return zero, err
		}
		if !ok {
			return zero, RateLimited("解析请求过于频繁，请稍后再试")
		}
	}
	if _, err = parseEndpoint(cfg.Endpoint); err != nil {
		return zero, NewAppError(503, "解析服务暂时无法连接，请联系管理员")
	}
	key, err := s.decryptSettingSecret(cfg.Secret)
	if err != nil {
		return zero, NewAppError(503, "解析服务配置错误，请联系管理员")
	}

	log := model.MediaParseLog{ID: newID(), UserID: userID, RequestKey: input.Submission, Platform: p.Name, Status: "pending"}
	var order *model.BillingOrder
	if price > 0 {
		log.OrderID = newID()
		order = &model.BillingOrder{
			ID: log.OrderID, UserID: userID, IdempotencyKey: "media-parse:" + input.Submission,
			Model: "素材解析", Capability: "media_parse", Scene: "media_parse", BillingMode: "fixed_request",
			UnitPriceMicrocredits: price, MultiplierBasisPoints: 10000, Quantity: 1,
			AmountMicrocredits: price, ReservedAmountMicrocredits: price,
			ChargeLimitSet: true, ChargeLimitMicrocredits: price, Status: model.BillingStatusReserved,
		}
	}
	if err = s.repo.WithContext(ctx).BeginMediaParse(&log, order, cfg.Concurrency, cfg.PerDay); err != nil {
		switch {
		case errors.Is(err, repository.ErrParseSubmitted):
			return zero, NewAppError(409, "本次提交已受理，请勿再次提交")
		case errors.Is(err, repository.ErrParseDaily):
			return zero, RateLimited("今天的解析次数已用完，请明天再试")
		case errors.Is(err, repository.ErrParseConcurrency):
			return zero, RateLimited("已有解析正在进行，请稍后再试")
		case errors.Is(err, repository.ErrInsufficientCredits):
			return zero, NewAppError(http.StatusPaymentRequired, "积分不足，请充值后再试")
		default:
			return zero, err
		}
	}
	result, parseErr := fetchParsedMedia(ctx, cfg.MediaParseSettings, p, link, key)
	if ctx.Err() != nil {
		parseErr = errors.New("请求已取消")
	}
	log.ElapsedMs = time.Since(log.CreatedAt).Milliseconds()
	if parseErr != nil {
		log.Status = "failed"
		log.Failure = parseErr.Error()
	} else {
		log.Status = "success"
		log.Media = result.Summary()
		if result.Billable() {
			log.ChargedMicrocredits = price
			result.Charged = price
		}
	}
	// 浏览器断开后仍需完成退款或结算。事务提交后才返回解析结果。
	if err = s.repo.FinishMediaParse(log); err != nil {
		return zero, NewAppError(503, "结算状态待确认，请稍后查看积分记录")
	}
	if parseErr != nil {
		return zero, NewAppError(http.StatusBadGateway, parseErr.Error()+"，未扣积分")
	}
	return result, nil
}

func fetchParsedMedia(ctx context.Context, cfg MediaParseSettings, p mediaparse.Platform, link, key string) (mediaparse.Result, error) {
	var zero mediaparse.Result
	payload, err := json.Marshal(map[string]string{"url": link})
	if err != nil {
		return zero, errors.New("分享内容无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Endpoint+"/api/v1/parse", bytes.NewReader(payload))
	if err != nil {
		return zero, errors.New("解析服务配置错误")
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := mediaParseClient(cfg.Timeout).Do(req)
	if err != nil {
		return zero, errors.New("解析请求超时或服务不可用")
	}
	defer resp.Body.Close()
	const maxSize = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil || len(body) > maxSize || !json.Valid(body) {
		return zero, errors.New("解析服务返回异常")
	}
	var response mediaparse.Response
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err = dec.Decode(&response); err != nil {
		return zero, errors.New("素材信息格式异常")
	}
	if resp.StatusCode != 200 {
		response.Succ = false
	}
	return response.Normalize(p)
}
