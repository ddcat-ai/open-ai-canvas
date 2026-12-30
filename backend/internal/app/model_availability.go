package app

import (
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	publicModelAvailabilityMinimumSamples = 10
	publicModelAvailabilityRecentLimit    = 10
	publicModelAvailabilityCacheTTL       = 30 * time.Second
)

type publicModelAvailabilityKey struct {
	channelID string
	modelKey  string
}

type publicModelAvailabilityAccumulator struct {
	total   int
	success int
	latest  time.Time
}

// publicModelAvailabilitySnapshot is a cached catalog response slice. scopeKey
// includes the exact channel/model pairs and the UTC window start, so a cache
// entry is never reused for a different group or after the 7-day window moves.
// computedAt is the snapshot clock used to assign RecentRuns seq values; it is
// also the catalog response computedAt, keeping seq comparable across members.
type publicModelAvailabilitySnapshot struct {
	scopeKey   string
	computedAt time.Time
	results    map[publicModelAvailabilityKey]*PublicModelAvailability
}

// publicModelAvailability builds a deliberately small public read model. The
// current binary Available field remains owned by the catalog/route-health
// logic; these values describe only recorded user-facing create outcomes.
func (s *Service) publicModelAvailability(channels []PublicChannelCatalog, now time.Time) (map[publicModelAvailabilityKey]*PublicModelAvailability, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	trendFrom := dayStart.AddDate(0, 0, -6)
	channelIDs := make([]string, 0, len(channels))
	known := make(map[publicModelAvailabilityKey]struct{})
	for _, channel := range channels {
		if channel.ID == "" {
			continue
		}
		channelIDs = append(channelIDs, channel.ID)
		for _, item := range channel.Models {
			known[publicModelAvailabilityKey{channelID: channel.ID, modelKey: item.ModelKey}] = struct{}{}
		}
	}
	result := make(map[publicModelAvailabilityKey]*PublicModelAvailability, len(known))
	if len(channelIDs) == 0 || len(known) == 0 {
		return result, nil
	}
	scopeKey := publicModelAvailabilityScopeKey(known, trendFrom)

	// 30 秒 TTL 缓存，避免每次模型目录请求都全量扫描 api_call_logs。
	// 缓存必须按渠道/模型集合和 UTC 时间窗隔离，否则不同分组的目录会互相串用。
	s.modelAvailabilityMu.RLock()
	if cached := s.modelAvailabilityCache; cached != nil && cached.scopeKey == scopeKey && publicModelAvailabilityCacheFresh(cached.computedAt, now) {
		copied := make(map[publicModelAvailabilityKey]*PublicModelAvailability, len(cached.results))
		for k, v := range cached.results {
			copied[k] = v
		}
		s.modelAvailabilityMu.RUnlock()
		return copied, nil
	}
	s.modelAvailabilityMu.RUnlock()

	from := trendFrom
	logs, err := s.repo.PublicModelAvailabilityLogs(repository.PublicModelAvailabilityFilter{From: from, To: now, ChannelIDs: channelIDs})
	if err != nil {
		return nil, err
	}
	// 查询只保证 created_at 升序；同一毫秒内的记录顺序交给稳定的 ID 决定，
	// 这样快照内的 Seq 排列在 SQLite/PostgreSQL 上都可复现。
	sort.SliceStable(logs, func(i, j int) bool {
		if !logs[i].CreatedAt.Equal(logs[j].CreatedAt) {
			return logs[i].CreatedAt.Before(logs[j].CreatedAt)
		}
		return logs[i].ID < logs[j].ID
	})

	// 从趋势数据逆序遍历导出最近结果，避免第二次全表扫描（最新在前，稍后反转）。
	recentRuns := make(map[publicModelAvailabilityKey][]PublicModelAvailabilityRun)
	for index := len(logs) - 1; index >= 0; index-- {
		log := logs[index]
		if isDeterministicClientReferenceRejection(log) {
			continue
		}
		key := publicModelAvailabilityKey{channelID: log.ChannelID, modelKey: log.Model}
		if _, ok := known[key]; !ok {
			continue
		}
		if len(recentRuns[key]) >= publicModelAvailabilityRecentLimit {
			continue
		}
		recentRuns[key] = append(recentRuns[key], PublicModelAvailabilityRun{
			Success: log.Status == model.ApiCallStatusSucceeded,
			Seq:     int64(index),
		})
	}

	last24 := make(map[publicModelAvailabilityKey]*publicModelAvailabilityAccumulator)
	trend := make([]map[publicModelAvailabilityKey]*publicModelAvailabilityAccumulator, 7)
	for index := range trend {
		trend[index] = make(map[publicModelAvailabilityKey]*publicModelAvailabilityAccumulator)
	}
	for _, log := range logs {
		if isDeterministicClientReferenceRejection(log) {
			continue
		}
		key := publicModelAvailabilityKey{channelID: log.ChannelID, modelKey: log.Model}
		if _, ok := known[key]; !ok {
			continue
		}
		if !log.CreatedAt.Before(now.Add(-24 * time.Hour)) {
			addAvailabilityLog(last24, key, log)
		}
		segment := int(log.CreatedAt.Sub(from) / (24 * time.Hour))
		if segment >= 0 && segment < len(trend) {
			addAvailabilityLog(trend[segment], key, log)
		}
	}

	for key := range known {
		primary := last24[key]
		runs := make([]PublicModelAvailabilityRun, len(recentRuns[key]))
		copy(runs, recentRuns[key])
		// 将倒序取出的切片反转，使得从左到右表示时间演进（最右侧为最新一次调用）
		for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
			runs[i], runs[j] = runs[j], runs[i]
		}
		results := make([]bool, len(runs))
		for index, run := range runs {
			results[index] = run.Success
		}
		item := &PublicModelAvailability{
			Trend7d:       make([]PublicModelAvailabilityDay, 0, 7),
			RecentResults: results,
			RecentRuns:    runs,
			DataState:     publicAvailabilityState(sampleCount(primary), publicModelAvailabilityMinimumSamples),
			ComputedAt:    now,
		}
		if primary != nil {
			item.SampleCount = primary.total
			if primary.total >= publicModelAvailabilityMinimumSamples {
				item.Rate24h = publicAvailabilityRate(primary)
			}
			if !primary.latest.IsZero() {
				latest := primary.latest.UTC()
				item.DataThrough = &latest
			}
		}
		for index := range trend {
			bucket := trend[index][key]
			bucketStart := from.Add(time.Duration(index) * 24 * time.Hour)
			day := PublicModelAvailabilityDay{
				Day:         bucketStart.UTC().Format("2006-01-02"),
				SampleCount: sampleCount(bucket),
				DataState:   publicAvailabilityState(sampleCount(bucket), publicModelAvailabilityMinimumSamples),
			}
			if bucket != nil {
				if bucket.total >= publicModelAvailabilityMinimumSamples {
					day.Rate = publicAvailabilityRate(bucket)
				}
				if item.DataThrough == nil || bucket.latest.After(*item.DataThrough) {
					latest := bucket.latest.UTC()
					item.DataThrough = &latest
				}
			}
			item.Trend7d = append(item.Trend7d, day)
		}
		result[key] = item
	}
	s.modelAvailabilityMu.Lock()
	s.modelAvailabilityCache = &publicModelAvailabilitySnapshot{scopeKey: scopeKey, computedAt: now, results: result}
	s.modelAvailabilityMu.Unlock()
	return result, nil
}

func publicModelAvailabilityCacheFresh(computedAt time.Time, now time.Time) bool {
	age := now.Sub(computedAt)
	return age >= 0 && age < publicModelAvailabilityCacheTTL
}

func publicModelAvailabilityScopeKey(known map[publicModelAvailabilityKey]struct{}, windowStart time.Time) string {
	keys := make([]string, 0, len(known))
	for key := range known {
		keys = append(keys, key.channelID+"\x1f"+key.modelKey)
	}
	sort.Strings(keys)
	return windowStart.UTC().Format(time.RFC3339) + "\x1e" + strings.Join(keys, "\x1e")
}

func addAvailabilityLog(target map[publicModelAvailabilityKey]*publicModelAvailabilityAccumulator, key publicModelAvailabilityKey, log model.ApiCallLog) {
	item := target[key]
	if item == nil {
		item = &publicModelAvailabilityAccumulator{}
		target[key] = item
	}
	item.total++
	if log.Status == model.ApiCallStatusSucceeded {
		item.success++
	}
	if log.CreatedAt.After(item.latest) {
		item.latest = log.CreatedAt
	}
}

func sampleCount(item *publicModelAvailabilityAccumulator) int {
	if item == nil {
		return 0
	}
	return item.total
}

func publicAvailabilityRate(item *publicModelAvailabilityAccumulator) *float64 {
	if item == nil || item.total == 0 {
		return nil
	}
	rate := float64(item.success) / float64(item.total)
	return &rate
}

func publicAvailabilityState(samples int, minimum int) PublicModelAvailabilityDataState {
	switch {
	case samples == 0:
		return PublicModelAvailabilityNoData
	case samples < minimum:
		return PublicModelAvailabilityInsufficient
	default:
		return PublicModelAvailabilityReady
	}
}

func attachPublicModelAvailability(channels []PublicChannelCatalog, availability map[publicModelAvailabilityKey]*PublicModelAvailability) {
	for channelIndex := range channels {
		for modelIndex := range channels[channelIndex].Models {
			item := channels[channelIndex].Models[modelIndex]
			if value := availability[publicModelAvailabilityKey{channelID: channels[channelIndex].ID, modelKey: item.ModelKey}]; value != nil {
				channels[channelIndex].Models[modelIndex].Availability = value
			}
		}
	}
}
