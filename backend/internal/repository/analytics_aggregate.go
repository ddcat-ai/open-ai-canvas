package repository

import (
	"fmt"
	"time"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

const analyticsDaySeconds int64 = 24 * 60 * 60

var analyticsFinanceExcludedRequestKinds = []string{"poll", "download", "upload", "workflow-schema", "cancel-query", "cancel"}

type APICallLogTotals struct {
	Requests        int64
	Succeeded       int64
	Failed          int64
	TotalDurationMs int64
	AvgDurationMs   float64
}

type APICallLogDailyAggregate struct {
	Day       string
	DayEpoch  int64
	Requests  int64
	Succeeded int64
	Failed    int64
}

type APICallLogModelAggregate struct {
	Model               string
	Capability          string
	Requests            int64
	Succeeded           int64
	Failed              int64
	UniqueUsers         int64
	UsageAvailableCount int64
	InputTokens         int64
	OutputTokens        int64
	CachedTokens        int64
	MediaCount          int64
	VideoSeconds        int64
	TotalDurationMs     int64
	AvgDurationMs       float64
}

type APICallLogModelUser struct {
	Model      string
	Capability string
	UserID     string
}

type APICallLogDurationBucket struct {
	Model      string
	Capability string
	DurationMs int64
	Count      int64
}

type APICallLogUserDay struct {
	UserID   string
	Day      string
	DayEpoch int64
}

type APICallLogFailureGroup struct {
	Model      string
	StatusCode int
	ErrorCode  string
	Error      string
	Count      int64
	LastSeenAt time.Time
}

type AnalyticsAPICallLogAggregate struct {
	Totals     APICallLogTotals
	Daily      []APICallLogDailyAggregate
	Models     []APICallLogModelAggregate
	ModelUsers []APICallLogModelUser
	Durations  []APICallLogDurationBucket
	UserDays   []APICallLogUserDay
	Failures   []APICallLogFailureGroup
}

func (r *Repository) analyticsCreateLogQuery(filter AnalyticsFilter) *gorm.DB {
	return r.apiCallLogQuery(filter).Where("api_call_logs.request_kind = ?", "create")
}

// AggregateAnalyticsCreateLogs 用数据库聚合替代全量读取日志明细，避免统计查询随历史数据线性放大内存。
func (r *Repository) AggregateAnalyticsCreateLogs(filter AnalyticsFilter) (AnalyticsAPICallLogAggregate, error) {
	aggregate := AnalyticsAPICallLogAggregate{}
	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select(
			"COUNT(*) AS requests, COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS succeeded, "+
				"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS failed, "+
				"COALESCE(SUM(duration_ms), 0) AS total_duration_ms, COALESCE(AVG(duration_ms), 0) AS avg_duration_ms",
			model.ApiCallStatusSucceeded, model.ApiCallStatusFailed,
		).
		Scan(&aggregate.Totals).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用汇总失败：%w", err)
	}

	dayExpr := fmt.Sprintf("created_at_epoch / %d", analyticsDaySeconds)
	var dailyRows []struct {
		DayEpoch  int64
		Requests  int64
		Succeeded int64
		Failed    int64
	}
	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select(dayExpr+" AS day_epoch, COUNT(*) AS requests, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS succeeded, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS failed",
			model.ApiCallStatusSucceeded, model.ApiCallStatusFailed).
		Group(dayExpr).
		Order("day_epoch asc").
		Scan(&dailyRows).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用日趋势失败：%w", err)
	}
	for _, row := range dailyRows {
		aggregate.Daily = append(aggregate.Daily, APICallLogDailyAggregate{
			Day:       time.Unix(row.DayEpoch*analyticsDaySeconds, 0).UTC().Format("2006-01-02"),
			DayEpoch:  row.DayEpoch,
			Requests:  row.Requests,
			Succeeded: row.Succeeded,
			Failed:    row.Failed,
		})
	}

	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select(
			"model, capability, COUNT(*) AS requests, "+
				"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS succeeded, "+
				"COALESCE(SUM(CASE WHEN status = ? THEN 1 ELSE 0 END), 0) AS failed, "+
				"COUNT(DISTINCT user_id) AS unique_users, "+
				"COALESCE(SUM(CASE WHEN usage_available THEN 1 ELSE 0 END), 0) AS usage_available_count, "+
				"COALESCE(SUM(CASE WHEN usage_available THEN input_tokens ELSE 0 END), 0) AS input_tokens, "+
				"COALESCE(SUM(CASE WHEN usage_available THEN output_tokens ELSE 0 END), 0) AS output_tokens, "+
				"COALESCE(SUM(CASE WHEN usage_available THEN cached_tokens ELSE 0 END), 0) AS cached_tokens, "+
				"COALESCE(SUM(media_count), 0) AS media_count, COALESCE(SUM(video_seconds), 0) AS video_seconds, "+
				"COALESCE(SUM(duration_ms), 0) AS total_duration_ms, COALESCE(AVG(duration_ms), 0) AS avg_duration_ms",
			model.ApiCallStatusSucceeded, model.ApiCallStatusFailed,
		).
		Group("model, capability").
		Order("requests desc").
		Scan(&aggregate.Models).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用模型维度失败：%w", err)
	}

	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select("model, capability, user_id").
		Group("model, capability, user_id").
		Scan(&aggregate.ModelUsers).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用模型用户维度失败：%w", err)
	}

	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select("model, capability, duration_ms, COUNT(*) AS count").
		Group("model, capability, duration_ms").
		Scan(&aggregate.Durations).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用耗时分布失败：%w", err)
	}

	var userDayRows []struct {
		UserID   string
		DayEpoch int64
	}
	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select("user_id, " + dayExpr + " AS day_epoch").
		Group("user_id, " + dayExpr).
		Order("day_epoch asc").
		Scan(&userDayRows).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用日活用户失败：%w", err)
	}
	for _, row := range userDayRows {
		aggregate.UserDays = append(aggregate.UserDays, APICallLogUserDay{
			UserID:   row.UserID,
			Day:      time.Unix(row.DayEpoch*analyticsDaySeconds, 0).UTC().Format("2006-01-02"),
			DayEpoch: row.DayEpoch,
		})
	}

	var failureRows []struct {
		Model         string
		StatusCode    int
		ErrorCode     string
		Error         string
		Count         int64
		LastSeenEpoch int64
	}
	if err := r.analyticsCreateLogQuery(filter).Model(&model.ApiCallLog{}).
		Select("model, status_code, error_code, error, COUNT(*) AS count, MAX(created_at_epoch) AS last_seen_epoch").
		Where("api_call_logs.status = ?", model.ApiCallStatusFailed).
		Group("model, status_code, error_code, error").
		Scan(&failureRows).Error; err != nil {
		return aggregate, fmt.Errorf("聚合 API 调用失败原因失败：%w", err)
	}
	for _, row := range failureRows {
		aggregate.Failures = append(aggregate.Failures, APICallLogFailureGroup{
			Model:      row.Model,
			StatusCode: row.StatusCode,
			ErrorCode:  row.ErrorCode,
			Error:      row.Error,
			Count:      row.Count,
			LastSeenAt: time.Unix(row.LastSeenEpoch, 0).UTC(),
		})
	}
	return aggregate, nil
}

func (r *Repository) AnalyticsAPICallLogTaskIDs(filter AnalyticsFilter) ([]string, error) {
	var ids []string
	err := r.apiCallLogQuery(filter).
		Model(&model.ApiCallLog{}).
		Where("api_call_logs.task_id <> ''").
		Distinct("api_call_logs.task_id").
		Pluck("api_call_logs.task_id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("读取有调用日志的任务 ID 失败：%w", err)
	}
	return ids, nil
}

// AnalyticsBillableAPICallLogs 只读取财务汇总需要的可计费调用，不加载整段请求正文。
func (r *Repository) AnalyticsBillableAPICallLogs(filter AnalyticsFilter) ([]model.ApiCallLog, error) {
	logs := []model.ApiCallLog{}
	err := r.apiCallLogQuery(filter).
		Select("id", "user_id", "channel_id", "model", "capability", "billing_order_id", "request_kind", "billable", "created_at").
		Where("api_call_logs.billable = ? AND api_call_logs.billing_order_id <> ''", true).
		Where("COALESCE(api_call_logs.request_kind, '') NOT IN ?", analyticsFinanceExcludedRequestKinds).
		Find(&logs).Error
	if err != nil {
		return nil, fmt.Errorf("读取可计费 API 调用失败：%w", err)
	}
	return logs, nil
}

// AnalyticsAPICallLogsForExport 为明细 CSV 保留有限行数的读取；统计接口不走这里。
func (r *Repository) AnalyticsAPICallLogsForExport(filter AnalyticsFilter, limit int) ([]model.ApiCallLog, error) {
	logs := []model.ApiCallLog{}
	err := r.apiCallLogQuery(filter).
		Omit("RequestBody", "ResponseBody", "GenerationContentJSON").
		Order("api_call_logs.created_at asc").
		Limit(limit).
		Find(&logs).Error
	if err != nil {
		return nil, fmt.Errorf("读取 API 调用明细失败：%w", err)
	}
	return logs, nil
}
