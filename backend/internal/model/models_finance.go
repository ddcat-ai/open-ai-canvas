package model

import "time"

type CreditAccount struct {
	ID                    string `json:"id" gorm:"primaryKey;size:80"`
	Kind                  string `json:"kind" gorm:"size:24;index"`
	UserID                string `json:"userId,omitempty" gorm:"size:36;uniqueIndex:idx_credit_account_personal_user,where:user_id <> ''"`
	TeamID                string `json:"teamId,omitempty" gorm:"size:36;index"`
	MembershipID          string `json:"membershipId,omitempty" gorm:"size:36;index"`
	AvailableMicrocredits int64  `json:"availableMicrocredits"`
	ReservedMicrocredits  int64  `json:"reservedMicrocredits"`
	// 个人通用余额按来源拆分为赠送、实付充值和来源未明的历史余额（legacy）。
	// 三者分别求和后必须等于上面的通用可用/冻结总额；团队账户的通用余额全部记入 legacy。
	GiftAvailableMicrocredits   int64     `json:"giftAvailableMicrocredits" gorm:"not null;default:0"`
	GiftReservedMicrocredits    int64     `json:"giftReservedMicrocredits" gorm:"not null;default:0"`
	TopupAvailableMicrocredits  int64     `json:"topupAvailableMicrocredits" gorm:"not null;default:0"`
	TopupReservedMicrocredits   int64     `json:"topupReservedMicrocredits" gorm:"not null;default:0"`
	LegacyAvailableMicrocredits int64     `json:"legacyAvailableMicrocredits" gorm:"not null;default:0"`
	LegacyReservedMicrocredits  int64     `json:"legacyReservedMicrocredits" gorm:"not null;default:0"`
	ImageAvailableMicrocredits  int64     `json:"imageAvailableMicrocredits" gorm:"not null;default:0"`
	ImageReservedMicrocredits   int64     `json:"imageReservedMicrocredits" gorm:"not null;default:0"`
	VideoAvailableMicrocredits  int64     `json:"videoAvailableMicrocredits" gorm:"not null;default:0"`
	VideoReservedMicrocredits   int64     `json:"videoReservedMicrocredits" gorm:"not null;default:0"`
	Version                     int64     `json:"version"`
	CreatedAt                   time.Time `json:"createdAt"`
	UpdatedAt                   time.Time `json:"updatedAt"`
}

type CreditLedgerEntry struct {
	ID                         string           `json:"id" gorm:"primaryKey;size:36"`
	AccountID                  string           `json:"accountId" gorm:"size:80;index"`
	TeamID                     string           `json:"teamId,omitempty" gorm:"size:36;index"`
	MembershipID               string           `json:"membershipId,omitempty" gorm:"size:36;index"`
	TransferID                 string           `json:"transferId,omitempty" gorm:"size:36;index"`
	UserID                     string           `json:"userId" gorm:"size:36;index;index:idx_credit_ledger_user_created,priority:1;index:idx_credit_ledger_user_type,priority:1"`
	Type                       CreditLedgerType `json:"type" gorm:"size:32;index;index:idx_credit_ledger_user_type,priority:2"`
	AmountMicrocredits         int64            `json:"amountMicrocredits"`
	AvailableDeltaMicrocredits int64            `json:"availableDeltaMicrocredits"`
	ReservedDeltaMicrocredits  int64            `json:"reservedDeltaMicrocredits"`
	AvailableAfterMicrocredits int64            `json:"availableAfterMicrocredits"`
	ReservedAfterMicrocredits  int64            `json:"reservedAfterMicrocredits"`
	BillingOrderID             string           `json:"billingOrderId,omitempty" gorm:"index;size:36"`
	PaymentOrderID             string           `json:"paymentOrderId,omitempty" gorm:"index;size:36"`
	RedeemCodeID               string           `json:"redeemCodeId,omitempty" gorm:"index;size:36"`
	ActorUserID                string           `json:"actorUserId,omitempty" gorm:"index;size:36"`
	Model                      string           `json:"model,omitempty" gorm:"size:120;index"`
	ChannelID                  string           `json:"channelId,omitempty" gorm:"size:36;index"`
	Scene                      string           `json:"scene,omitempty" gorm:"size:80;index"`
	Note                       string           `json:"note,omitempty" gorm:"size:500"`
	ReferenceKey               *string          `json:"referenceKey,omitempty" gorm:"size:180;uniqueIndex"`
	CreatedAt                  time.Time        `json:"createdAt" gorm:"index:idx_credit_ledger_user_created,priority:2"`
}

type BillingOrder struct {
	ImagePricing         *ImagePricing      `json:"imagePricing,omitempty" gorm:"serializer:json;type:text"`
	ImageUsage           *ImageBillingUsage `json:"imageUsage,omitempty" gorm:"serializer:json;type:text"`
	ImageInputImages     int64              `json:"imageInputImages" gorm:"not null;default:0"`
	ImageMaxOutputImages int64              `json:"imageMaxOutputImages" gorm:"not null;default:0"`
	BillingCostSnapshot  `json:"-" gorm:"embedded"`
	ID                   string `json:"id" gorm:"primaryKey;size:36"`
	UserID               string `json:"userId" gorm:"size:36;index;uniqueIndex:idx_billing_user_idempotency,priority:1"`
	// PromotionSubjectKey freezes the payer (personal user or company) at reservation. No member lookup at reporting time.
	PromotionSubjectKey       string `json:"-" gorm:"size:36;not null;default:''"`
	PromotionPartnerID        string `json:"-" gorm:"size:36;not null;default:''"`
	PromotionAttributionState string `json:"-" gorm:"size:12;not null;default:''"`
	BillingAccountID          string `json:"billingAccountId" gorm:"size:80;index"`
	TeamID                    string `json:"teamId,omitempty" gorm:"size:36;index"`
	MembershipID              string `json:"membershipId,omitempty" gorm:"size:36;index"`
	// 仅管理端列表填充，不入库。
	UserDisplayName string `json:"userDisplayName,omitempty" gorm:"-"`
	UserAccount     string `json:"userAccount,omitempty" gorm:"-"`
	IdempotencyKey  string `json:"idempotencyKey" gorm:"size:160;uniqueIndex:idx_billing_user_idempotency,priority:2"`
	TaskID          string `json:"taskId,omitempty" gorm:"index;size:36"`
	ChannelID       string `json:"channelId" gorm:"index;size:36"`
	ChannelModelID  string `json:"channelModelId" gorm:"index;size:36"`
	// PriceTierID/Version 记录任务实际命中的规格档；金额字段仍是不可变结算快照。
	PriceTierID           string `json:"priceTierId,omitempty" gorm:"index;size:36"`
	PriceTierVersion      int64  `json:"priceTierVersion"`
	PriceSelectorJSON     string `json:"-" gorm:"type:text"`
	Model                 string `json:"model" gorm:"index;size:120"`
	Capability            string `json:"capability" gorm:"index;size:32"`
	Scene                 string `json:"scene" gorm:"index;size:80"`
	BillingMode           string `json:"billingMode" gorm:"size:32"`
	PriceVersion          int64  `json:"priceVersion"`
	UnitPriceMicrocredits int64  `json:"unitPriceMicrocredits"`
	MultiplierBasisPoints int64  `json:"multiplierBasisPoints"`
	// UserGroup/PriceCurrency/CurrencyRateMicrocredits 固化下单时的分组和货币换算；
	// 单价字段已是换算后的微积分，结算只读取快照。
	UserGroup                  string `json:"userGroup,omitempty" gorm:"size:40;not null;default:''"`
	PriceCurrency              string `json:"priceCurrency,omitempty" gorm:"size:16;not null;default:''"`
	CurrencyRateMicrocredits   int64  `json:"currencyRateMicrocredits,omitempty" gorm:"not null;default:0"`
	Quantity                   int64  `json:"quantity"`
	AmountMicrocredits         int64  `json:"amountMicrocredits"`
	ReservedAmountMicrocredits int64  `json:"reservedAmountMicrocredits"`
	// ChargeLimitSet distinguishes an authorized zero price from an uncapped order.
	// All Agent prices remain capped across route changes and settlement.
	ChargeLimitSet             bool  `json:"chargeLimitSet,omitempty" gorm:"not null;default:false"`
	ChargeLimitMicrocredits    int64 `json:"chargeLimitMicrocredits,omitempty"`
	UncappedAmountMicrocredits int64 `json:"uncappedAmountMicrocredits" gorm:"not null;default:0"`
	ActualAmountMicrocredits   int64 `json:"actualAmountMicrocredits"`
	RefundedAmountMicrocredits int64 `json:"refundedAmountMicrocredits"`
	ImageReservedMicrocredits  int64 `json:"imageReservedMicrocredits" gorm:"not null;default:0"`
	VideoReservedMicrocredits  int64 `json:"videoReservedMicrocredits" gorm:"not null;default:0"`
	// 在途订单的通用池预留按来源拆分，结算和退款据此把未消费部分退回原来源；三者之和等于该订单的通用预留金额。
	GiftReservedMicrocredits         int64 `json:"giftReservedMicrocredits" gorm:"not null;default:0"`
	TopupReservedMicrocredits        int64 `json:"topupReservedMicrocredits" gorm:"not null;default:0"`
	LegacyReservedMicrocredits       int64 `json:"legacyReservedMicrocredits" gorm:"not null;default:0"`
	ImageActualMicrocredits          int64 `json:"imageActualMicrocredits" gorm:"not null;default:0"`
	VideoActualMicrocredits          int64 `json:"videoActualMicrocredits" gorm:"not null;default:0"`
	InputTokenPriceMicrocredits      int64 `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64 `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64 `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64 `json:"cacheWriteTokenPriceMicrocredits" gorm:"not null;default:0"`
	// TokenPriceRulesJSON 固化下单时所在时段（东八区）启用的分时与上下文规则（[]BillingTokenPriceRule），
	// 单价已换算为微积分；结算按真实输入 Token 取首条命中的规则，未命中时用上面的基础 Token 单价。
	TokenPriceRulesJSON string `json:"-" gorm:"type:text;not null;default:''"`
	// TokenPriceRule 是结算命中的规则序号（从 1 起），0 表示按基础 Token 单价结算。
	TokenPriceRule int `json:"tokenPriceRule" gorm:"not null;default:0"`
	// InputTokens 含缓存命中与缓存写入；结算时普通输入 = InputTokens - CachedTokens - CacheWriteTokens。
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CachedTokens     int64 `json:"cachedTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens" gorm:"not null;default:0"`
	// VideoFormulaTokens 固化提交时的视频公式用量，不含预授权余量；旧订单保持 0，不反推历史用量。
	VideoFormulaTokens int64 `json:"videoFormulaTokens" gorm:"not null;default:0"`
	// ReferenceVideo* 固化提交时挂载的参考视频：数量、计入或记录的总毫秒数，以及是否按带参考视频价格计费。
	ReferenceVideoCount  int           `json:"referenceVideoCount" gorm:"not null;default:0"`
	ReferenceVideoMillis int64         `json:"referenceVideoMillis" gorm:"not null;default:0"`
	ReferenceVideoBilled bool          `json:"referenceVideoBilled" gorm:"not null;default:false"`
	UsageSource          string        `json:"usageSource,omitempty" gorm:"size:32;not null;default:''"`
	UsageAvailable       bool          `json:"usageAvailable"`
	Status               BillingStatus `json:"status" gorm:"index;size:24"`
	ProviderRequestID    string        `json:"providerRequestId,omitempty" gorm:"index;size:160"`
	Error                string        `json:"error,omitempty" gorm:"size:1000"`
	ResolvedBy           string        `json:"resolvedBy,omitempty" gorm:"index;size:36"`
	ResolutionNote       string        `json:"resolutionNote,omitempty" gorm:"size:500"`
	StartedAt            *time.Time    `json:"startedAt"`
	SettledAt            *time.Time    `json:"settledAt"`
	// SettledAtNS 是结算时刻的纳秒时间戳，推广日汇总用整数比较，避免时区混用。
	SettledAtNS int64 `json:"-" gorm:"not null;default:0"`
	// SettledRefundMicrocredits 是推广侧已退回客户的金额，与官方 RefundedAmountMicrocredits 分开记账。
	SettledRefundMicrocredits int64 `json:"settledRefundMicrocredits" gorm:"not null;default:0"`
	// UsageSpecJSON 是价格选择器的白名单摘要，推广账单按它归并同规格消费，不含提示词与资源地址。
	UsageSpecJSON string `json:"-" gorm:"type:text;not null;default:'{}'"`
	// SettledCostMicrocredits 是结算时固化的成本快照，推广佣金按它算毛利；未配置成本时为空。
	SettledCostMicrocredits *int64     `json:"-"`
	RefundedAt              *time.Time `json:"refundedAt"`
	CreatedAt               time.Time  `json:"createdAt" gorm:"index"`
	UpdatedAt               time.Time  `json:"updatedAt"`
}

const (
	RedeemCapabilityAll   = ""
	RedeemCapabilityImage = "image"
	RedeemCapabilityVideo = "video"
)

type RedeemBatch struct {
	ID                 string     `json:"id" gorm:"primaryKey;size:36"`
	AmountMicrocredits int64      `json:"amountMicrocredits"`
	Count              int        `json:"count"`
	Note               string     `json:"note" gorm:"size:500"`
	OnePerUser         bool       `json:"onePerUser" gorm:"not null;default:false"`
	AllowedCapability  string     `json:"allowedCapability" gorm:"size:24;not null;default:''"`
	CreatedBy          string     `json:"createdBy" gorm:"index;size:36"`
	CodesCipher        string     `json:"-" gorm:"type:text"`
	ExpiresAt          *time.Time `json:"expiresAt" gorm:"index"`
	CreatedAt          time.Time  `json:"createdAt" gorm:"index"`
	AvailableCount     int64      `json:"availableCount" gorm:"->;-:migration"`
	RedeemedCount      int64      `json:"redeemedCount" gorm:"->;-:migration"`
	DisabledCount      int64      `json:"disabledCount" gorm:"->;-:migration"`
	ExpiredCount       int64      `json:"expiredCount" gorm:"->;-:migration"`
}

type RedeemCode struct {
	ID                 string           `json:"id" gorm:"primaryKey;size:36"`
	BatchID            string           `json:"batchId" gorm:"index;size:36;index:idx_redeem_codes_batch_status,priority:1;index:idx_redeem_codes_batch_created,priority:1;index:idx_redeem_codes_batch_status_user,priority:1"`
	CodeHash           string           `json:"-" gorm:"uniqueIndex;size:64"`
	CodeSuffix         string           `json:"codeSuffix" gorm:"size:4"`
	AmountMicrocredits int64            `json:"amountMicrocredits"`
	Status             RedeemCodeStatus `json:"status" gorm:"index;size:24;index:idx_redeem_codes_batch_status,priority:2;index:idx_redeem_codes_batch_status_user,priority:2"`
	RedeemedBy         string           `json:"redeemedBy,omitempty" gorm:"index;size:36;index:idx_redeem_codes_batch_status_user,priority:3"`
	RedeemedAt         *time.Time       `json:"redeemedAt"`
	RedeemedIP         string           `json:"redeemedIp,omitempty" gorm:"size:64"`
	ExpiresAt          *time.Time       `json:"expiresAt" gorm:"index"`
	CreatedAt          time.Time        `json:"createdAt" gorm:"index:idx_redeem_codes_batch_created,priority:2"`
	UpdatedAt          time.Time        `json:"updatedAt"`
}

type ModelPricing struct {
	ID                     string    `json:"id" gorm:"primaryKey;size:36"`
	ChannelID              string    `json:"channelId" gorm:"size:36;uniqueIndex:idx_model_pricing_scope,priority:1"`
	Model                  string    `json:"model" gorm:"size:120;uniqueIndex:idx_model_pricing_scope,priority:2"`
	Capability             string    `json:"capability" gorm:"size:32;uniqueIndex:idx_model_pricing_scope,priority:3"`
	Currency               string    `json:"currency" gorm:"size:12"`
	InputPerMillionMicros  int64     `json:"inputPerMillionMicros"`
	OutputPerMillionMicros int64     `json:"outputPerMillionMicros"`
	CachedPerMillionMicros int64     `json:"cachedPerMillionMicros"`
	PerRequestMicros       int64     `json:"perRequestMicros"`
	PerMediaMicros         int64     `json:"perMediaMicros"`
	PerVideoSecondMicros   int64     `json:"perVideoSecondMicros"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}
