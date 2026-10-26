package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/invite"
	"yingce/backend/internal/repository"
)

const (
	FeatureSubscriptions     = app.FeatureSubscriptions
	SubscriptionStatusOpen   = app.SubscriptionStatusOpen
	SubscriptionStatusOff    = app.SubscriptionStatusOff
	SubscriptionStatusHidden = app.SubscriptionStatusHidden
	ErrCodeModelEarlyAccess  = app.ErrCodeModelEarlyAccess
)

type (
	ResolvedSubscriptionBenefits = app.ResolvedSubscriptionBenefits
	BillingCopy                  = app.BillingCopy
	CustomTopupConfig            = app.CustomTopupConfig
	CustomTopupTier              = app.CustomTopupTier
	SubscriptionPlanRequest      = app.SubscriptionPlanRequest
	SubscriptionSpecRequest      = app.SubscriptionSpecRequest
	PlanMigrationRequest         = app.PlanMigrationRequest
	PlanMigrationPayload         = app.PlanMigrationPayload
	AdminSubscriptionPlanPage    = app.AdminSubscriptionPlanPage
	SubscriptionPlanView         = app.SubscriptionPlanView
	SubscriptionSpecView         = app.SubscriptionSpecView
	SubscriptionPlanStats        = app.SubscriptionPlanStats
	AdminSubscriptionSubscriber  = app.AdminSubscriptionSubscriber
	SubscriptionQuotaSummary     = app.SubscriptionQuotaSummary
	SubscriptionView             = app.SubscriptionView
	ResolvedBenefitsView         = app.ResolvedBenefitsView
	PublicSubscriptionPlan       = app.PublicSubscriptionPlan
	PublicSubscriptionPlanSpec   = app.PublicSubscriptionPlanSpec
	PlanAllowedScopeNames        = app.PlanAllowedScopeNames
	SubscriptionQuotaWindowView  = app.SubscriptionQuotaWindowView
	SubscriptionOrderView        = app.SubscriptionOrderView
	RedeemOutcomeView            = app.RedeemOutcomeView
	MyPaymentOrderView           = app.MyPaymentOrderView
	MyPaymentOrdersPageView      = app.MyPaymentOrdersPageView
	AgreementDoc                 = app.AgreementDoc
	AgreementsSetting            = app.AgreementsSetting
	AdminAgreementsSetting       = app.AdminAgreementsSetting
	AgreementsUpdateRequest      = app.AgreementsUpdateRequest
	PublicAgreementDoc           = app.PublicAgreementDoc
	PublicAgreements             = app.PublicAgreements
	LinuxDOLoginOptions          = app.LinuxDOLoginOptions
	InvitePolicy                 = invite.InvitePolicy
	InvitePublicPolicy           = invite.PublicPolicy
	InviteSettingView            = app.InviteSettingView
	InviteOverview               = app.InviteOverview
	InviteRecordsPageView        = app.InviteRecordsPageView
	WithdrawAccountInfo          = app.WithdrawAccountInfo
	WithdrawAccountView          = app.WithdrawAccountView
	WithdrawalCreateRequest      = app.WithdrawalCreateRequest
	WithdrawalsPageView          = app.WithdrawalsPageView
	TransferCreateRequest        = app.TransferCreateRequest
	TransfersPageView            = app.TransfersPageView
	AdminInviteListQuery         = app.AdminInviteListQuery
	AdminInviteRecordsPageView   = app.AdminInviteRecordsPageView
	AdminInviteRecordDetailView  = app.AdminInviteRecordDetailView
	InviteInvitersUpdateRequest  = app.InviteInvitersUpdateRequest
	AdminWithdrawListQuery       = app.AdminWithdrawListQuery
	AdminWithdrawalsPageView     = app.AdminWithdrawalsPageView
	AdminWithdrawalDetailView    = app.AdminWithdrawalDetailView
	AdminInviteRecordView        = repository.AdminInviteRecordView
	UserInviteRecordView         = repository.UserInviteRecordView
)

var ModelEarlyAccess = app.ModelEarlyAccess
