package model

import (
	"testing"
	"time"
)

func subForWindow(startAt time.Time, expireAt time.Time) *UserSubscription {
	return &UserSubscription{StartAt: startAt, ExpireAt: expireAt}
}

// 日额度按服务器本地时区自然日 0 点切片；23:59:59 与次日 00:00 属于不同窗口。
func TestPeriodWindowDailyMidnightBoundary(t *testing.T) {
	start := time.Date(2026, 9, 20, 15, 0, 0, 0, time.Local)
	expire := start.AddDate(0, 1, 0)
	sub := subForWindow(start, expire)

	at2359 := time.Date(2026, 9, 22, 23, 59, 59, 0, time.Local)
	key, _, end, ok := sub.PeriodWindow(QuotaPeriodTypeDaily, at2359)
	if !ok || key != "d20260922" {
		t.Fatalf("unexpected window: key=%q ok=%v", key, ok)
	}
	if want := time.Date(2026, 9, 23, 0, 0, 0, 0, time.Local); !end.Equal(want) {
		t.Fatalf("daily window end = %v, want %v", end, want)
	}
	at0000 := at2359.Add(time.Second)
	key2, _, _, ok2 := sub.PeriodWindow(QuotaPeriodTypeDaily, at0000)
	if !ok2 || key2 != "d20260923" {
		t.Fatalf("next-day window: key=%q ok=%v", key2, ok2)
	}
}

// 周/月窗口自 StartAt 每 7/30 天滚动，key 为窗口序号。
func TestPeriodWindowWeeklyMonthlyAnchors(t *testing.T) {
	start := time.Date(2026, 9, 10, 8, 0, 0, 0, time.Local)
	expire := start.AddDate(0, 2, 0)
	sub := subForWindow(start, expire)

	at := start.AddDate(0, 0, 9) // 第 10 天，处于第 2 个周窗口（w1）
	key, windowStart, windowEnd, ok := sub.PeriodWindow(QuotaPeriodTypeWeekly, at)
	if !ok || key != "w1" {
		t.Fatalf("weekly: key=%q ok=%v", key, ok)
	}
	if !windowStart.Equal(start.AddDate(0, 0, 7)) || !windowEnd.Equal(start.AddDate(0, 0, 14)) {
		t.Fatalf("weekly window = %v..%v", windowStart, windowEnd)
	}

	atMonth := start.AddDate(0, 0, 35) // 第 36 天，处于第 2 个月窗口（m1，30 天滚动）
	keyM, _, _, okM := sub.PeriodWindow(QuotaPeriodTypeMonthly, atMonth)
	if !okM || keyM != "m1" {
		t.Fatalf("monthly: key=%q ok=%v", keyM, okM)
	}
}

// 到期日不足一个完整窗口时，窗口结尾裁剪到 expireAt，但仍发放全额。
func TestPeriodWindowCroppedToExpire(t *testing.T) {
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
	expire := time.Date(2026, 9, 3, 12, 0, 0, 0, time.Local) // 第二个日窗口只到中午
	sub := subForWindow(start, expire)

	at := time.Date(2026, 9, 3, 6, 0, 0, 0, time.Local)
	key, windowStart, windowEnd, ok := sub.PeriodWindow(QuotaPeriodTypeDaily, at)
	if !ok || key != "d20260903" {
		t.Fatalf("daily: key=%q ok=%v", key, ok)
	}
	if !windowStart.Equal(time.Date(2026, 9, 3, 0, 0, 0, 0, time.Local)) || !windowEnd.Equal(expire) {
		t.Fatalf("cropped window = %v..%v, want start 09-03 00:00 end %v", windowStart, windowEnd, expire)
	}
}

// 一次性额度覆盖整个有效期；now 越界（未开始/已到期）不发放。
func TestPeriodWindowOneTimeAndBoundaries(t *testing.T) {
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.Local)
	expire := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	sub := subForWindow(start, expire)

	key, windowStart, windowEnd, ok := sub.PeriodWindow(QuotaPeriodTypeOneTime, start.Add(time.Hour))
	if !ok || key != "one" || !windowStart.Equal(start) || !windowEnd.Equal(expire) {
		t.Fatalf("one_time: key=%q ok=%v %v..%v", key, ok, windowStart, windowEnd)
	}
	if _, _, _, ok := sub.PeriodWindow(QuotaPeriodTypeOneTime, expire); ok {
		t.Fatal("expire_at exactly should not grant")
	}
	if _, _, _, ok := sub.PeriodWindow(QuotaPeriodTypeOneTime, start.Add(-time.Second)); ok {
		t.Fatal("before start_at should not grant")
	}
	if _, _, _, ok := sub.PeriodWindow(QuotaPeriodType("unknown"), start.Add(time.Hour)); ok {
		t.Fatal("unknown period type should not grant")
	}
}
