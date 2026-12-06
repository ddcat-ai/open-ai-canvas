package model

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type User struct {
	ID              string     `json:"id" gorm:"primaryKey;size:36"`
	UUID            string     `json:"uuid" gorm:"size:36;index"`
	Username        string     `json:"username" gorm:"uniqueIndex;size:80"`
	Email           string     `json:"email,omitempty" gorm:"size:160"`
	Phone           string     `json:"phone,omitempty" gorm:"size:24"`
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	PhoneVerifiedAt *time.Time `json:"phoneVerifiedAt,omitempty"`
	DisplayName     string     `json:"displayName" gorm:"size:80"`
	AvatarMode      string     `json:"avatarMode" gorm:"size:16"`
	AvatarPreset    string     `json:"avatarPreset,omitempty" gorm:"size:16"`
	AvatarVersion   string     `json:"-" gorm:"size:36"`
	Role            UserRole   `json:"role" gorm:"index;size:24"`
	Status          UserStatus `json:"status" gorm:"index;size:24"`
	IsPromoter      bool       `json:"isPromoter" gorm:"not null;default:false;index"`
	// UserGroup 是用户分组编码；空串归入 default 分组。
	UserGroup string `json:"userGroup" gorm:"size:40;not null;default:'';index"`
	// 仅会员支付事务更新。普通资料保存不能用旧快照覆盖已购买的期限。
	MembershipUntil *time.Time `json:"-" gorm:"<-:create"`
	PasswordHash    string     `json:"-"`
	InviteCode      string     `json:"inviteCode" gorm:"size:16;default:''"`
	LastLoginAt     *time.Time `json:"lastLoginAt"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

// BeforeCreate 为所有账号创建路径补上标准 UUID，避免管理端、邀请注册和第三方登录漏填。
func (u *User) BeforeCreate(_ *gorm.DB) error {
	if strings.TrimSpace(u.UUID) == "" {
		u.UUID = uuid.NewString()
	}
	return nil
}

type AuthSession struct {
	ReauthenticatedAt *time.Time `json:"-"`
	ID                string     `json:"id" gorm:"primaryKey;size:36"`
	UserID            string     `json:"userId" gorm:"index;size:36"`
	TokenHash         string     `json:"-"`
	ExpiresAt         time.Time  `json:"expiresAt" gorm:"index"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

type UserIdentity struct {
	ID               string    `json:"id" gorm:"primaryKey;size:36"`
	UserID           string    `json:"userId" gorm:"index;size:36"`
	Provider         string    `json:"provider" gorm:"size:32;uniqueIndex:idx_user_identity_provider_subject,priority:1"`
	Subject          string    `json:"subject" gorm:"size:160;uniqueIndex:idx_user_identity_provider_subject,priority:2"`
	ProviderUsername string    `json:"providerUsername" gorm:"size:160"`
	AvatarURL        string    `json:"avatarUrl"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type OAuthState struct {
	Purpose         string     `json:"-" gorm:"size:16"`
	ClientID        string     `json:"-" gorm:"size:80"`
	ProfileJSON     string     `json:"-"`
	ReauthUserID    string     `json:"-" gorm:"size:36"`
	ReauthSessionID string     `json:"-" gorm:"size:36"`
	ID              string     `json:"id" gorm:"primaryKey;size:36"`
	Provider        string     `json:"provider" gorm:"index;size:32"`
	StateHash       string     `json:"-" gorm:"uniqueIndex;size:64"`
	CodeVerifier    string     `json:"-" gorm:"size:160"`
	NextPath        string     `json:"nextPath"`
	AcceptedTerms   bool       `json:"acceptedTerms" gorm:"not null;default:false"`
	AgreeToTerms    bool       `json:"agreeToTerms" gorm:"not null;default:false"`
	InviteCode      string     `json:"inviteCode,omitempty" gorm:"size:16;default:''"`
	ExpiresAt       time.Time  `json:"expiresAt" gorm:"index"`
	UsedAt          *time.Time `json:"usedAt" gorm:"index"`
	CreatedAt       time.Time  `json:"createdAt"`
}

type EmailVerificationCode struct {
	Attempts  int        `json:"-"`
	ID        string     `json:"id" gorm:"primaryKey;size:36"`
	Email     string     `json:"email" gorm:"index;size:160"`
	CodeHash  string     `json:"-" gorm:"size:64"`
	Purpose   string     `json:"purpose" gorm:"index;size:32"`
	ExpiresAt time.Time  `json:"expiresAt" gorm:"index"`
	UsedAt    *time.Time `json:"usedAt" gorm:"index"`
	CreatedAt time.Time  `json:"createdAt" gorm:"index"`
}
