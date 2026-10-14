package model

import (
	"encoding/json"
	"strconv"
	"time"
)

type SubscriptionStatus string
type SubscriptionSource string
type QuotaPeriodType string
type PurchaseLimitType string
type RedeemPrizeType string
type PaymentOrderKind string

const (
	SubscriptionStatusActive   SubscriptionStatus = "active"
	SubscriptionStatusReplaced SubscriptionStatus = "replaced"
	SubscriptionStatusExpired  SubscriptionStatus = "expired"
	SubscriptionStatusMigrated SubscriptionStatus = "migrated"

	SubscriptionSourcePurchase SubscriptionSource = "purchase"
	SubscriptionSourceRedeem   SubscriptionSource = "redeem"
	SubscriptionSourceAdmin    SubscriptionSource = "admin"
	SubscriptionSourceMigrate  SubscriptionSource = "migrate"

	QuotaPeriodTypeDaily   QuotaPeriodType = "daily"
	QuotaPeriodTypeWeekly  QuotaPeriodType = "weekly"
	QuotaPeriodTypeMonthly QuotaPeriodType = "monthly"
	QuotaPeriodTypeOneTime QuotaPeriodType = "one_time"

	PurchaseLimitNone    PurchaseLimitType = "none"
	PurchaseLimitDaily   PurchaseLimitType = "daily"
	PurchaseLimitMonthly PurchaseLimitType = "monthly"
	PurchaseLimitYearly  PurchaseLimitType = "yearly"
	PurchaseLimitTotal   PurchaseLimitType = "total"

	RedeemPrizeTypeCredits RedeemPrizeType = "credits"
	RedeemPrizeTypePlan    RedeemPrizeType = "plan"

	PaymentOrderKindCredits PaymentOrderKind = "credits"
	PaymentOrderKindPlan    PaymentOrderKind = "plan"

	CreditLedgerPlanCompensation CreditLedgerType = "plan_compensation"
	CreditLedgerInviteTransfer   CreditLedgerType = "invite_transfer"
)

// SubscriptionPlan 是一份商业化套餐定义：额度、权益与可用模型范围的组合。
// 规格（Spec）是它的可购买单元；用户持有的是 UserSubscription。
// Tags/Quota/Benefits/AllowedScope 以 JSON 存储并在模型方法内解析，服务端始终重新校验。
type SubscriptionPlan struct {
	ID          string `json:"id" gorm:"primaryKey;size:36"`
	Name        string `json:"name" gorm:"size:64"`
	Description string `json:"description" gorm:"size:256"`
	// Status：0 开启（可购可兑）、1 下架（不可购不可兑、公开列表不返回）、2 隐藏（公开与管理端默认列表均不返回）。
	Status int `json:"status" gorm:"index;default:0"`
	// SortOrder 升序，越小越靠前；同序按创建时间。
	SortOrder int    `json:"sortOrder" gorm:"default:0"`
	TagsJSON  string `json:"-" gorm:"type:text"`
	QuotaJSON string `json:"-" gorm:"type:text"`
	// BenefitsJSON 记录权益多选项配置；0/false 表示未配置，继承与系统值兜底在服务层解析。
	BenefitsJSON string `json:"-" gorm:"type:text"`
	// AllowedScopeJSON 限定套餐额度可用的系统渠道与渠道模型；两者皆空 = 不限制。
	AllowedScopeJSON string `json:"-" gorm:"type:text"`
	// InheritsPlanId 单层继承其他套餐的权益（不含额度与模型范围）；防环校验在服务层。
	InheritsPlanID string `json:"inheritsPlanId,omitempty" gorm:"index;size:36"`
	CreatedBy      string `json:"createdBy" gorm:"index;size:36"`
	// DeletedAt 软删除；历史订阅保留引用并以 PlanSnapshotJSON 展示快照。
	DeletedAt *time.Time `json:"deletedAt,omitempty" gorm:"index"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// SubscriptionPlanSpec 是套餐的可购买单元：价格、划线价、有效天数与限购。
// 规格随套餐整体保存（替换式），不单独软删除。
type SubscriptionPlanSpec struct {
	ID string `json:"id" gorm:"primaryKey;size:36"`
	// PlanID 级联校验存在；套餐删除前必须先迁移或清空生效订阅。
	PlanID string `json:"planId" gorm:"index;size:36"`
	Name   string `json:"name" gorm:"size:64"`
	// PriceFen 单位为分，0 表示免费规格（可直接开通）。
	PriceFen int64 `json:"priceFen" gorm:"default:0"`
	// OriginalPriceFen 划线价，0 视为未配置；必须 >= PriceFen。
	OriginalPriceFen int64 `json:"originalPriceFen" gorm:"default:0"`
	ValidityDays     int   `json:"validityDays" gorm:"default:30"`
	Status           int   `json:"status" gorm:"index;default:0"`
	// PurchaseLimitType：none|daily|monthly|yearly|total 四选一；阈值按该用户对该规格的成功购买次数计。
	PurchaseLimitType  string    `json:"purchaseLimitType" gorm:"size:16;default:none"`
	PurchaseLimitCount int       `json:"purchaseLimitCount" gorm:"default:0"`
	SortOrder          int       `json:"sortOrder" gorm:"default:0"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// UserSubscription 是用户持有的一份套餐实例。
// "每用户至多一条 active" 由事务内条件更新保证（先把旧行置 replaced，再插入新行），兼容 SQLite。
type UserSubscription struct {
	ID     string `json:"id" gorm:"primaryKey;size:36"`
	UserID string `json:"userId" gorm:"index;size:36;index:idx_user_subscriptions_user_status,priority:1"`
	PlanID string `json:"planId" gorm:"index;size:36"`
	SpecID string `json:"specId,omitempty" gorm:"size:36"`
	// Status：active|replaced|expired|migrated；到期判定始终实时比较 ExpireAt。
	Status SubscriptionStatus `json:"status" gorm:"index;size:24;index:idx_user_subscriptions_user_status,priority:2"`
	// Source：purchase|redeem|admin|migrate。
	Source SubscriptionSource `json:"source" gorm:"size:24"`
	// StartAt 是周期锚点：周/月窗口自该时刻滚动；迁移后的新订阅锚点自迁移时刻起算。
	StartAt  time.Time `json:"startAt"`
	ExpireAt time.Time `json:"expireAt" gorm:"index"`
	// PlanSnapshotJSON 固化开通时的套餐展示快照（名称/标签/介绍），套餐编辑或删除后历史订阅仍可展示。
	PlanSnapshotJSON string    `json:"-" gorm:"type:text"`
	PaymentOrderID   string    `json:"paymentOrderId,omitempty" gorm:"index;size:36"`
	RedeemCodeID     string    `json:"redeemCodeId,omitempty" gorm:"size:36"`
	ActorUserID      string    `json:"actorUserId,omitempty" gorm:"size:36"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// SubscriptionQuotaGrant 是某订阅在某周期窗口内的一次额度发放记录。
// 唯一索引 (subscription_id, period_type, period_key) 保证惰性发放幂等；
// 历史窗口行保留作审计，不做物理清理。
type SubscriptionQuotaGrant struct {
	ID             string          `json:"id" gorm:"primaryKey;size:36"`
	SubscriptionID string          `json:"subscriptionId" gorm:"uniqueIndex:idx_subscription_quota_period,priority:1;size:36"`
	UserID         string          `json:"userId" gorm:"index;size:36"`
	PeriodType     QuotaPeriodType `json:"periodType" gorm:"uniqueIndex:idx_subscription_quota_period,priority:2;size:16"`
	PeriodKey      string          `json:"periodKey" gorm:"uniqueIndex:idx_subscription_quota_period,priority:3;size:32"`
	PeriodStartAt  time.Time       `json:"periodStartAt"`
	// PeriodEndAt 已裁剪到订阅有效期；到期日不足一个完整窗口仍按全额发放。
	PeriodEndAt         time.Time `json:"periodEndAt"`
	GrantedMicrocredits int64     `json:"grantedMicrocredits"`
	UsedMicrocredits    int64     `json:"usedMicrocredits" gorm:"default:0"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

// SubscriptionQuotaAllocation pins one billing order to every quota window it occupied.
// AppliedMicrocredits is the amount still reserved or finally consumed in that window.
type SubscriptionQuotaAllocation struct {
	BillingOrderID       string `gorm:"primaryKey;size:36"`
	GrantID              string `gorm:"primaryKey;index;size:36"`
	ReservedMicrocredits int64  `gorm:"not null;default:0"`
	AppliedMicrocredits  int64  `gorm:"not null;default:0"`
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// PlanQuotaPeriodConfig 描述一类周期额度的启用状态与金额（微积分）。
type PlanQuotaPeriodConfig struct {
	Enabled            bool  `json:"enabled"`
	AmountMicrocredits int64 `json:"amountMicrocredits"`
}

// PlanQuotaConfig 是套餐额度配置合同（quota_json）。
// 约束：至少启用一类；启用 oneTime 时 daily/weekly/monthly 必须全关。
type PlanQuotaConfig struct {
	Daily   PlanQuotaPeriodConfig `json:"daily"`
	Weekly  PlanQuotaPeriodConfig `json:"weekly"`
	Monthly PlanQuotaPeriodConfig `json:"monthly"`
	OneTime PlanQuotaPeriodConfig `json:"oneTime"`
}

// EnabledPeriods 按固定顺序（日→周→月→一次性）返回启用的额度上限。
func (c PlanQuotaConfig) EnabledPeriods() []QuotaPeriodConfigEntry {
	entries := make([]QuotaPeriodConfigEntry, 0, 4)
	if c.Daily.Enabled {
		entries = append(entries, QuotaPeriodConfigEntry{Type: QuotaPeriodTypeDaily, AmountMicrocredits: c.Daily.AmountMicrocredits})
	}
	if c.Weekly.Enabled {
		entries = append(entries, QuotaPeriodConfigEntry{Type: QuotaPeriodTypeWeekly, AmountMicrocredits: c.Weekly.AmountMicrocredits})
	}
	if c.Monthly.Enabled {
		entries = append(entries, QuotaPeriodConfigEntry{Type: QuotaPeriodTypeMonthly, AmountMicrocredits: c.Monthly.AmountMicrocredits})
	}
	if c.OneTime.Enabled {
		entries = append(entries, QuotaPeriodConfigEntry{Type: QuotaPeriodTypeOneTime, AmountMicrocredits: c.OneTime.AmountMicrocredits})
	}
	return entries
}

// QuotaPeriodConfigEntry 是启用额度周期的有序投影。
type QuotaPeriodConfigEntry struct {
	Type               QuotaPeriodType
	AmountMicrocredits int64
}

// PlanBenefitsConfig 是套餐权益配置合同（benefits_json）；0/false = 未配置。
type PlanBenefitsConfig struct {
	PriorityLevel       int   `json:"priorityLevel"`
	MaxConcurrentTasks  int   `json:"maxConcurrentTasks"`
	RequestsPerMinute   int   `json:"requestsPerMinute"`
	StorageBytes        int64 `json:"storageBytes"`
	NewModelEarlyAccess bool  `json:"newModelEarlyAccess"`
}

// PlanAllowedScope 是套餐可用模型范围合同（allowed_scope_json）；两组皆空 = 不限制。
type PlanAllowedScope struct {
	ChannelIDs      []string `json:"channelIds"`
	ChannelModelIDs []string `json:"channelModelIds"`
}

// Allows 判定解析出的任务渠道模型是否在套餐可用范围内；空集合 = 不限制。
func (s PlanAllowedScope) Allows(channelID string, channelModelID string) bool {
	if len(s.ChannelIDs) == 0 && len(s.ChannelModelIDs) == 0 {
		return true
	}
	for _, id := range s.ChannelIDs {
		if id != "" && id == channelID {
			return true
		}
	}
	for _, id := range s.ChannelModelIDs {
		if id != "" && id == channelModelID {
			return true
		}
	}
	return false
}

// PlanTag 是套餐展示标签：7 种内置配色预设（Preset 非空）或自定义字色/背景色（hex）。
type PlanTag struct {
	Text    string `json:"text"`
	Preset  string `json:"preset,omitempty"`
	ColorFg string `json:"colorFg,omitempty"`
	ColorBg string `json:"colorBg,omitempty"`
}

func (p *SubscriptionPlan) Tags() []PlanTag {
	return decodePlanJSON[[]PlanTag](p.TagsJSON)
}

func (p *SubscriptionPlan) QuotaConfig() PlanQuotaConfig {
	return decodePlanJSON[PlanQuotaConfig](p.QuotaJSON)
}

func (p *SubscriptionPlan) BenefitsConfig() PlanBenefitsConfig {
	return decodePlanJSON[PlanBenefitsConfig](p.BenefitsJSON)
}

func (p *SubscriptionPlan) AllowedScope() PlanAllowedScope {
	return decodePlanJSON[PlanAllowedScope](p.AllowedScopeJSON)
}

func decodePlanJSON[T any](raw string) T {
	var value T
	if raw == "" {
		return value
	}
	_ = json.Unmarshal([]byte(raw), &value)
	return value
}

// PeriodWindow 计算某额度类型在 now 时刻的周期窗口。
// daily 按服务器本地时区自然日 0 点切片；weekly/monthly 自订阅 StartAt 每 7/30 天滚动；
// one_time 覆盖整个订阅有效期。窗口结尾裁剪到 ExpireAt；now 越界时 ok=false，不发放。
func (sub *UserSubscription) PeriodWindow(periodType QuotaPeriodType, now time.Time) (periodKey string, start time.Time, end time.Time, ok bool) {
	if now.Before(sub.StartAt) || !now.Before(sub.ExpireAt) {
		return "", time.Time{}, time.Time{}, false
	}
	switch periodType {
	case QuotaPeriodTypeDaily:
		y, m, d := now.Date()
		start = time.Date(y, m, d, 0, 0, 0, 0, now.Location())
		end = start.AddDate(0, 0, 1)
		periodKey = "d" + start.Format("20060102")
	case QuotaPeriodTypeWeekly:
		const week = 7 * 24 * time.Hour
		k := int64(now.Sub(sub.StartAt) / week)
		start = sub.StartAt.Add(time.Duration(k) * week)
		end = start.Add(week)
		periodKey = "w" + strconv.FormatInt(k, 10)
	case QuotaPeriodTypeMonthly:
		const month = 30 * 24 * time.Hour
		k := int64(now.Sub(sub.StartAt) / month)
		start = sub.StartAt.Add(time.Duration(k) * month)
		end = start.Add(month)
		periodKey = "m" + strconv.FormatInt(k, 10)
	case QuotaPeriodTypeOneTime:
		start = sub.StartAt
		end = sub.ExpireAt
		periodKey = "one"
	default:
		return "", time.Time{}, time.Time{}, false
	}
	if end.After(sub.ExpireAt) {
		end = sub.ExpireAt
	}
	return periodKey, start, end, true
}

// SnapshotJSON 固化开通时刻的套餐展示快照（名称、标签、介绍与规格摘要），
// 供历史订阅在套餐编辑或删除后仍可展示。
func (p *SubscriptionPlan) SnapshotJSON(spec *SubscriptionPlanSpec) (string, error) {
	snapshot := map[string]any{
		"planName": p.Name, "description": p.Description, "tags": p.Tags(),
	}
	if spec != nil {
		snapshot["specName"] = spec.Name
		snapshot["priceFen"] = spec.PriceFen
		snapshot["validityDays"] = spec.ValidityDays
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
