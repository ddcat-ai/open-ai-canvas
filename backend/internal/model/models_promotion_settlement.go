package model

import "time"

const (
	PromotionDraft    = "draft"
	PromotionApproved = "approved"
	PromotionPaid     = "paid"
	PromotionCarried  = "carried"
)

const (
	PromotionSummaryRoleDirect        = "direct"
	PromotionSummaryRoleDownlineShare = "downline_share"
)

// Numerators are exact integers: 100,000,000,000 units = one yuan.
type PromotionStatement struct {
	PayoutAccountID       string `json:"payoutAccountId" gorm:"size:36"`
	NominalNumerator      string `json:"-" gorm:"size:100;not null;default:'0'"`
	CapReductionNumerator string `json:"-" gorm:"size:100;not null;default:'0'"`
	PendingNumerator      string `json:"-" gorm:"size:100;not null;default:'0'"`
	CappedOrderCount      int64  `json:"cappedOrderCount" gorm:"not null;default:0"`
	PendingOrderCount     int64  `json:"pendingOrderCount" gorm:"not null;default:0"`
	// Level 1 only: total handed to level 2 partners (downline_share rows,
	// zero or negative), and whether any L2 share is still waiting for cost.
	DownlineNumerator       string     `json:"-" gorm:"size:100;not null;default:'0'"`
	DownlinePending         bool       `json:"-" gorm:"not null;default:false"`
	ID                      string     `json:"id" gorm:"primaryKey;size:36"`
	PartnerID               string     `json:"-" gorm:"size:36;uniqueIndex:idx_promotion_statement_month,priority:1"`
	Month                   string     `json:"month" gorm:"size:7;uniqueIndex:idx_promotion_statement_month,priority:2"`
	Status                  string     `json:"status" gorm:"size:20;index"`
	Version                 int64      `json:"version"`
	Digest                  string     `json:"-" gorm:"size:64"`
	ConsumptionMicrocredits int64      `json:"consumptionMicrocredits,string"`
	OrderCount              int64      `json:"orderCount"`
	CommissionNumerator     string     `json:"-" gorm:"size:100"`
	AdjustmentNumerator     string     `json:"-" gorm:"size:100"`
	CarryInNumerator        string     `json:"-" gorm:"size:100"`
	CarryOutNumerator       string     `json:"-" gorm:"size:100"`
	PayableCents            int64      `json:"payableCents,string"`
	CutoffAt                time.Time  `json:"cutoffAt"`
	CalculatedAt            time.Time  `json:"calculatedAt"`
	ApprovedAt              *time.Time `json:"approvedAt"`
	ApprovedBy              string     `json:"-" gorm:"size:36"`
	PaidAt                  *time.Time `json:"paidAt"`
	PaidBy                  string     `json:"-" gorm:"size:36"`
	PaidCents               int64      `json:"paidCents,string"`
	PaymentMethod           string     `json:"paymentMethod" gorm:"size:40"`
	PaymentReference        string     `json:"paymentReference" gorm:"size:120"`
	PaymentNote             string     `json:"paymentNote" gorm:"size:500"`
	HasPaymentProof         bool       `json:"hasPaymentProof" gorm:"->;-:migration"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
}

type PromotionSummary struct {
	// Role distinguishes a partner's own customer rows (direct) from the level 1
	// deduction rows that hand a share to a level 2 partner (downline_share).
	Role                    string `json:"-" gorm:"size:20;not null;default:'direct'"`
	NominalNumerator        string `json:"-" gorm:"size:100;not null;default:'0'"`
	CapReductionNumerator   string `json:"-" gorm:"size:100;not null;default:'0'"`
	CapLimitNumerator       string `json:"-" gorm:"size:100;not null;default:'0'"`
	CapState                string `json:"capState" gorm:"size:24;not null;default:'uncapped'"`
	CapPolicyVersion        int64  `json:"capPolicyVersion" gorm:"not null;default:0"`
	ProfitBasisPoints       int64  `json:"profitBasisPoints" gorm:"not null;default:0"`
	GrossProfitMicrocredits int64  `json:"-" gorm:"not null;default:0"`
	ID                      string `json:"id" gorm:"primaryKey;size:36"`
	StatementID             string `json:"-" gorm:"size:36;index"`
	CustomerID              string `json:"-" gorm:"size:36"`
	CustomerLabel           string `json:"customerLabel" gorm:"size:120"`
	Model                   string `json:"model" gorm:"size:120"`
	Capability              string `json:"capability" gorm:"size:32"`
	UsageSpecJSON           string `json:"usageSpecJson" gorm:"type:text"`
	BillingMode             string `json:"billingMode" gorm:"size:32"`
	UnitPriceMicrocredits   int64  `json:"unitPriceMicrocredits,string"`
	InputPriceMicrocredits  int64  `json:"inputPriceMicrocredits,string"`
	OutputPriceMicrocredits int64  `json:"outputPriceMicrocredits,string"`
	CachedPriceMicrocredits int64  `json:"cachedPriceMicrocredits,string"`
	MultiplierBasisPoints   int64  `json:"multiplierBasisPoints"`
	RateBasisPoints         int64  `json:"rateBasisPoints"`
	FixedAmountMicrocredits int64  `json:"fixedAmountMicrocredits,string"`
	OrderCount              int64  `json:"orderCount"`
	Quantity                int64  `json:"quantity,string"`
	InputTokens             int64  `json:"inputTokens,string"`
	OutputTokens            int64  `json:"outputTokens,string"`
	CachedTokens            int64  `json:"cachedTokens,string"`
	Microcredits            int64  `json:"microcredits,string"`
	CommissionNumerator     string `json:"-" gorm:"size:100"`
}

// Proofs are small private receipts, never public Resource/CDN objects.
type PromotionProof struct {
	StatementID string `json:"-" gorm:"primaryKey;size:36"`
	MimeType    string `json:"-" gorm:"size:40"`
	SHA256      string `json:"-" gorm:"size:64"`
	Data        []byte `json:"-"`
	CreatedAt   time.Time
}

type PromotionRefund struct {
	CalculationPending  bool      `json:"calculationPending" gorm:"not null;default:false"`
	ID                  string    `json:"id" gorm:"primaryKey;size:36"`
	RequestID           string    `json:"-" gorm:"size:80;uniqueIndex"`
	BillingOrderID      string    `json:"-" gorm:"size:36;index"`
	PartnerID           string    `json:"-" gorm:"size:36;index:idx_promotion_refund_month,priority:1"`
	Month               string    `json:"month" gorm:"size:7;index:idx_promotion_refund_month,priority:2"`
	OriginalMonth       string    `json:"originalMonth" gorm:"size:7"`
	EffectiveAt         time.Time `json:"-"`
	CustomerLabel       string    `json:"customerLabel" gorm:"size:120"`
	Microcredits        int64     `json:"microcredits,string"`
	CommissionNumerator string    `json:"-" gorm:"size:100"`
	Reason              string    `json:"reason" gorm:"size:500"`
	ActorID             string    `json:"-" gorm:"size:36"`
	CreatedAt           time.Time `json:"createdAt"`
}

type PromotionJob struct {
	ID           string `gorm:"primaryKey;size:36"`
	CompletedDay string `gorm:"size:10"`
	UpdatedAt    time.Time
}
