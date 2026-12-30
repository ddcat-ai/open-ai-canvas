// 运营统计的聚合计算：概览 KPI、趋势、模型与用户排行、失败归类。
//
// 日志侧使用数据库聚合结果，任务与活动仍为按时间范围读取的明细，纯函数便于单测。

package app

import (
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func normalizeAnalyticsFilter(query AnalyticsQuery) repository.AnalyticsFilter {
	now := time.Now().UTC()
	to := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
	from := to.AddDate(0, 0, -30)
	if parsed, ok := parseAnalyticsTime(query.From); ok {
		from = parsed
	}
	if parsed, ok := parseAnalyticsTime(query.To); ok {
		to = parsed
		if len(strings.TrimSpace(query.To)) == len("2006-01-02") {
			to = to.AddDate(0, 0, 1)
		}
	}
	if !to.After(from) {
		to = from.AddDate(0, 0, 1)
	}
	if to.Sub(from) > 366*24*time.Hour {
		from = to.AddDate(-1, 0, 0)
	}
	return repository.AnalyticsFilter{From: from, To: to, UserID: strings.TrimSpace(query.UserID), Model: strings.TrimSpace(query.Model), ChannelID: strings.TrimSpace(query.ChannelID), Capability: normalizeCapability(query.Capability)}
}

func parseAnalyticsTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), true
		}
	}
	return time.Time{}, false
}

func normalizeCapability(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "text", "image", "video", "audio":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func buildAnalyticsOverview(filter repository.AnalyticsFilter, tasks []model.Task, rollingTasks []model.Task, rollingLogs repository.AnalyticsAPICallLogAggregate, logs repository.AnalyticsAPICallLogAggregate, activities []model.UserDailyActivity, users []model.User) *AnalyticsOverview {
	result := &AnalyticsOverview{From: filter.From, To: filter.To, Trend: []AnalyticsTrendPoint{}, Models: []AnalyticsModelRow{}, Users: []AnalyticsUserRow{}, Failures: []AnalyticsFailureRow{}}
	result.KPI.GenerationTasks = len(tasks)
	result.KPI.UpstreamRequests = int(logs.Totals.Requests)
	result.KPI.SuccessRate = ratio(int(logs.Totals.Succeeded), int(logs.Totals.Succeeded+logs.Totals.Failed))
	activeUsers := map[string]bool{}
	if !hasCreationDimensionFilter(filter) {
		for _, activity := range activities {
			if activity.Day.Before(filter.From) || !activity.Day.Before(filter.To) || !meaningfulActivity(activity) {
				continue
			}
			activeUsers[activity.UserID] = true
		}
	}
	for _, task := range tasks {
		activeUsers[task.UserID] = true
	}
	for _, userDay := range logs.UserDays {
		activeUsers[userDay.UserID] = true
	}
	result.KPI.ActiveUsers = len(activeUsers)
	rollingActivities := activities
	if hasCreationDimensionFilter(filter) {
		rollingActivities = nil
	}
	result.KPI.DAU = rollingActiveUsers(rollingActivities, rollingTasks, rollingLogs.UserDays, filter.To.AddDate(0, 0, -1), filter.To)
	result.KPI.WAU = rollingActiveUsers(rollingActivities, rollingTasks, rollingLogs.UserDays, filter.To.AddDate(0, 0, -7), filter.To)
	result.KPI.MAU = rollingActiveUsers(rollingActivities, rollingTasks, rollingLogs.UserDays, filter.To.AddDate(0, 0, -30), filter.To)
	result.KPI.P95DurationMs = weightedPercentile(aggregateDurations(logs), 0.95)
	result.Trend = buildAnalyticsTrend(filter, tasks, logs, activities)
	result.Models = buildAnalyticsModels(tasks, logs)
	result.Users = buildAnalyticsUsers(filter, tasks, logs, activities, users)
	result.Failures = buildAnalyticsFailures(logs.Failures)
	return result
}

func buildAnalyticsTrend(filter repository.AnalyticsFilter, tasks []model.Task, logs repository.AnalyticsAPICallLogAggregate, activities []model.UserDailyActivity) []AnalyticsTrendPoint {
	points := map[string]*AnalyticsTrendPoint{}
	for day := time.Date(filter.From.Year(), filter.From.Month(), filter.From.Day(), 0, 0, 0, 0, time.UTC); day.Before(filter.To); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		points[key] = &AnalyticsTrendPoint{Day: key}
	}
	requestTotals := map[string]int{}
	requestSuccess := map[string]int{}
	activeByDay := map[string]map[string]bool{}
	for _, task := range tasks {
		key := task.CreatedAt.UTC().Format("2006-01-02")
		if point := points[key]; point != nil {
			point.Tasks++
			if activeByDay[key] == nil {
				activeByDay[key] = map[string]bool{}
			}
			activeByDay[key][task.UserID] = true
		}
	}
	for _, daily := range logs.Daily {
		point := points[daily.Day]
		if point == nil {
			continue
		}
		point.Requests += int(daily.Requests)
		requestTotals[daily.Day] += int(daily.Succeeded + daily.Failed)
		requestSuccess[daily.Day] += int(daily.Succeeded)
	}
	for _, userDay := range logs.UserDays {
		if points[userDay.Day] == nil {
			continue
		}
		if activeByDay[userDay.Day] == nil {
			activeByDay[userDay.Day] = map[string]bool{}
		}
		activeByDay[userDay.Day][userDay.UserID] = true
	}
	if !hasCreationDimensionFilter(filter) {
		for _, activity := range activities {
			key := activity.Day.UTC().Format("2006-01-02")
			if points[key] == nil || !meaningfulActivity(activity) {
				continue
			}
			if activeByDay[key] == nil {
				activeByDay[key] = map[string]bool{}
			}
			activeByDay[key][activity.UserID] = true
		}
	}
	keys := make([]string, 0, len(points))
	for key := range points {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]AnalyticsTrendPoint, 0, len(keys))
	for _, key := range keys {
		point := points[key]
		point.ActiveUsers = len(activeByDay[key])
		point.RequestSuccessRate = optionalRatio(requestSuccess[key], requestTotals[key])
		result = append(result, *point)
	}
	return result
}

type analyticsDurationBucket struct {
	duration int64
	count    int64
}

func sortDurationBuckets(buckets []analyticsDurationBucket) []analyticsDurationBucket {
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].duration < buckets[j].duration })
	return buckets
}

func aggregateDurations(logs repository.AnalyticsAPICallLogAggregate) []analyticsDurationBucket {
	byDuration := map[int64]int64{}
	for _, bucket := range logs.Durations {
		byDuration[bucket.DurationMs] += bucket.Count
	}
	buckets := make([]analyticsDurationBucket, 0, len(byDuration))
	for duration, count := range byDuration {
		buckets = append(buckets, analyticsDurationBucket{duration: duration, count: count})
	}
	return sortDurationBuckets(buckets)
}

func weightedPercentile(buckets []analyticsDurationBucket, quantile float64) int64 {
	var total int64
	for _, bucket := range buckets {
		total += bucket.count
	}
	if total == 0 {
		return 0
	}
	index := int(float64(total-1)*quantile + 0.5)
	var cumulative int64
	for _, bucket := range buckets {
		cumulative += bucket.count
		if int64(index) < cumulative {
			return bucket.duration
		}
	}
	return buckets[len(buckets)-1].duration
}

func analyticsModelName(value string) string {
	if value == "" {
		return "未识别"
	}
	return value
}

func buildAnalyticsModels(tasks []model.Task, logs repository.AnalyticsAPICallLogAggregate) []AnalyticsModelRow {
	type modelKey struct {
		model      string
		capability string
	}
	rows := map[modelKey]*AnalyticsModelRow{}
	users := map[modelKey]map[string]bool{}
	taskSuccess := map[modelKey]int{}
	taskTotal := map[modelKey]int{}
	requestSuccess := map[modelKey]int{}
	requestTotal := map[modelKey]int{}
	durations := map[modelKey][]analyticsDurationBucket{}
	get := func(modelName string, capability string) (*AnalyticsModelRow, modelKey) {
		key := modelKey{model: analyticsModelName(modelName), capability: capability}
		if rows[key] == nil {
			rows[key] = &AnalyticsModelRow{Model: key.model, Capability: capability}
			users[key] = map[string]bool{}
		}
		return rows[key], key
	}
	for _, task := range tasks {
		item, key := get(task.Model, capabilityFromTaskType(task.Type))
		item.Tasks++
		users[key][task.UserID] = true
		if task.Status != model.TaskStatusCancelled {
			taskTotal[key]++
			if task.Status == model.TaskStatusSucceeded {
				taskSuccess[key]++
			}
		}
	}
	for _, summary := range logs.Models {
		item, key := get(summary.Model, summary.Capability)
		item.Requests += int(summary.Requests)
		requestSuccess[key] += int(summary.Succeeded)
		requestTotal[key] += int(summary.Succeeded + summary.Failed)
		if summary.UsageAvailableCount > 0 {
			item.UsageAvailable = true
			item.InputTokens += summary.InputTokens
			item.OutputTokens += summary.OutputTokens
			item.CachedTokens += summary.CachedTokens
		}
		item.MediaCount += int(summary.MediaCount)
		item.VideoSeconds += int(summary.VideoSeconds)
	}
	for _, user := range logs.ModelUsers {
		_, key := get(user.Model, user.Capability)
		users[key][user.UserID] = true
	}
	for _, bucket := range logs.Durations {
		_, key := get(bucket.Model, bucket.Capability)
		durations[key] = append(durations[key], analyticsDurationBucket{duration: bucket.DurationMs, count: bucket.Count})
	}
	result := make([]AnalyticsModelRow, 0, len(rows))
	for key, item := range rows {
		item.UniqueUsers = len(users[key])
		item.TaskSuccessRate = optionalRatio(taskSuccess[key], taskTotal[key])
		item.RequestSuccessRate = optionalRatio(requestSuccess[key], requestTotal[key])
		buckets := sortDurationBuckets(durations[key])
		item.P50DurationMs = weightedPercentile(buckets, 0.5)
		item.P95DurationMs = weightedPercentile(buckets, 0.95)
		result = append(result, *item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Tasks == result[j].Tasks {
			return result[i].Requests > result[j].Requests
		}
		return result[i].Tasks > result[j].Tasks
	})
	return result
}

func buildAnalyticsUsers(filter repository.AnalyticsFilter, tasks []model.Task, logs repository.AnalyticsAPICallLogAggregate, activities []model.UserDailyActivity, users []model.User) []AnalyticsUserRow {
	names := map[string]string{}
	for _, user := range users {
		names[user.ID] = firstNonEmpty(user.DisplayName, user.Username)
	}
	rows := map[string]*AnalyticsUserRow{}
	models := map[string]map[string]int{}
	get := func(userID string) *AnalyticsUserRow {
		if rows[userID] == nil {
			rows[userID] = &AnalyticsUserRow{UserID: userID, Name: firstNonEmpty(names[userID], userID)}
		}
		return rows[userID]
	}
	if !hasCreationDimensionFilter(filter) {
		for _, activity := range activities {
			if activity.Day.Before(filter.From) || !activity.Day.Before(filter.To) || !meaningfulActivity(activity) {
				continue
			}
			row := get(activity.UserID)
			row.ActiveDays++
			row.AgentMessages += activity.AgentMessageCount
			if activity.CanvasActive {
				row.CanvasDays++
			}
			row.Assets += activity.AssetCount
			row.Resources += activity.ResourceCount
		}
	}
	for _, task := range tasks {
		if models[task.UserID] == nil {
			models[task.UserID] = map[string]int{}
		}
		models[task.UserID][task.Model]++
		get(task.UserID).Tasks++
	}
	if hasCreationDimensionFilter(filter) {
		activeDays := map[string]map[string]bool{}
		for _, userDay := range logs.UserDays {
			get(userDay.UserID)
			if activeDays[userDay.UserID] == nil {
				activeDays[userDay.UserID] = map[string]bool{}
			}
			activeDays[userDay.UserID][userDay.Day] = true
		}
		for userID, days := range activeDays {
			get(userID).ActiveDays = len(days)
		}
	}
	result := make([]AnalyticsUserRow, 0, len(rows))
	for userID, row := range rows {
		bestCount := 0
		for modelName, count := range models[userID] {
			if modelName != "" && count > bestCount {
				row.CommonModel, bestCount = modelName, count
			}
		}
		result = append(result, *row)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Tasks == result[j].Tasks {
			return result[i].ActiveDays > result[j].ActiveDays
		}
		return result[i].Tasks > result[j].Tasks
	})
	return result
}

func buildAnalyticsFailures(groups []repository.APICallLogFailureGroup) []AnalyticsFailureRow {
	items := map[string]*AnalyticsFailureRow{}
	for _, group := range groups {
		typeName := classifyAPICallErrorFields(group.StatusCode, group.ErrorCode, group.Error)
		modelName := analyticsModelName(group.Model)
		key := typeName + "\x00" + modelName
		if items[key] == nil {
			items[key] = &AnalyticsFailureRow{Type: typeName, Model: modelName}
		}
		item := items[key]
		item.Count += int(group.Count)
		if group.LastSeenAt.After(item.LastSeenAt) {
			item.LastSeenAt = group.LastSeenAt
			item.LastError = truncateRunes(group.Error, 180)
		}
	}
	result := make([]AnalyticsFailureRow, 0, len(items))
	for _, item := range items {
		result = append(result, *item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Count > result[j].Count })
	return result
}

func classifyAPICallError(log model.ApiCallLog) string {
	return classifyAPICallErrorFields(log.StatusCode, log.ErrorCode, log.Error)
}

func classifyAPICallErrorFields(statusCode int, errorCode string, message string) string {
	value := strings.ToLower(message)
	switch {
	case errorCode == contentModerationErrorCode:
		return "内容审核"
	case strings.Contains(value, "timeout"), strings.Contains(value, "超时"), statusCode == 408, statusCode == 504, statusCode == 524:
		return "超时"
	case statusCode == 401 || statusCode == 403 || strings.Contains(value, "unauthorized"):
		return "鉴权失败"
	case statusCode == 429 || strings.Contains(value, "rate limit"):
		return "限流"
	case statusCode >= 400 && statusCode < 500:
		return "请求参数"
	case statusCode >= 500:
		return "上游服务"
	case value != "":
		return "网络或客户端"
	default:
		return "未知错误"
	}
}

func meaningfulActivity(activity model.UserDailyActivity) bool {
	return activity.TaskCount > 0 || activity.AgentMessageCount > 0 || activity.CanvasActive || activity.AssetCount > 0 || activity.ResourceCount > 0
}

func rollingActiveUsers(activities []model.UserDailyActivity, tasks []model.Task, userDays []repository.APICallLogUserDay, from time.Time, to time.Time) int {
	users := map[string]bool{}
	for _, activity := range activities {
		if !activity.Day.Before(from) && activity.Day.Before(to) && meaningfulActivity(activity) {
			users[activity.UserID] = true
		}
	}
	for _, task := range tasks {
		if !task.CreatedAt.Before(from) && task.CreatedAt.Before(to) {
			users[task.UserID] = true
		}
	}
	fromDay := from.UTC().Unix() / int64((24 * time.Hour).Seconds())
	toDay := to.UTC().Unix() / int64((24 * time.Hour).Seconds())
	for _, userDay := range userDays {
		if userDay.DayEpoch >= fromDay && userDay.DayEpoch < toDay {
			users[userDay.UserID] = true
		}
	}
	return len(users)
}

func ratio(value int, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(value) * 100 / float64(total)
}

// optionalRatio 区分“没有样本”和“成功率为 0”，前者返回 nil。
func optionalRatio(value int, total int) *float64 {
	if total == 0 {
		return nil
	}
	result := ratio(value, total)
	return &result
}

func percentile(values []int64, quantile float64) int64 {
	if len(values) == 0 {
		return 0
	}
	items := append([]int64(nil), values...)
	sort.Slice(items, func(i, j int) bool { return items[i] < items[j] })
	index := int(float64(len(items)-1)*quantile + 0.5)
	return items[index]
}

func capabilityFromTaskType(taskType string) string {
	value := strings.ToLower(taskType)
	for _, capability := range []string{"video", "image", "audio", "text"} {
		if strings.Contains(value, capability) {
			return capability
		}
	}
	if strings.Contains(value, "storyboard") || strings.Contains(value, "agent") {
		return "text"
	}
	return ""
}

func hasCreationDimensionFilter(filter repository.AnalyticsFilter) bool {
	return filter.Model != "" || filter.ChannelID != "" || filter.Capability != ""
}

func tasksWithLoggedRequests(tasks []model.Task, taskIDs []string) []model.Task {
	ids := make(map[string]bool, len(taskIDs))
	for _, id := range taskIDs {
		if id != "" {
			ids[id] = true
		}
	}
	result := make([]model.Task, 0, len(tasks))
	for _, task := range tasks {
		if ids[task.ID] {
			result = append(result, task)
		}
	}
	return result
}
