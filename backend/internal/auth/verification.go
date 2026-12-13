package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
	"yingce/backend/internal/emailtpl"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"
)

type VerificationRequest struct {
	CaptchaProof
	RemoteIP      string `json:"-"`
	SessionCookie string `json:"-"`
	Purpose       string `json:"purpose"`
	Method        string `json:"method"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	Password      string `json:"password"`
}
type VerificationTicket struct {
	Ticket     string `json:"ticket"`
	ExpiresIn  int    `json:"expiresIn"`
	RetryAfter int    `json:"retryAfter"`
}
type BindVerificationResult struct {
	User               AuthUser `json:"user"`
	SessionInvalidated bool     `json:"sessionInvalidated,omitempty"`
}

type VerificationConfirm struct {
	CaptchaProof
	SessionCookie string          `json:"-"`
	Context       context.Context `json:"-"`
	LoginContext  LoginContext    `json:"-"`
	Ticket        string          `json:"ticket"`
	EmailCode     string          `json:"emailCode"`
	SMSCode       string          `json:"smsCode"`
	AgreeToTerms  bool            `json:"agreeToTerms"`
}

func (s *Service) verificationHash(value string) (string, error) {
	key, err := s.host.SettingsEncryptionKey()
	if err != nil {
		return "", err
	}
	if len(key) < 16 {
		return "", kernel.NewAppError(503, "验证码加密密钥不可用")
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte(value))
	return hex.EncodeToString(h.Sum(nil)), nil
}
func (s *Service) checkVerificationPolicy(p VerificationPolicy, purpose, method string) error {
	if !p.allows(purpose, method) {
		return kernel.Forbidden("此验证方式未开启，请刷新页面")
	}
	if purpose == "register" {
		enabled, err := s.RegistrationEnabled()
		if err != nil {
			return err
		}
		if !enabled {
			return kernel.Forbidden("管理员未开放新用户注册")
		}
	}
	return nil
}
func (s *Service) StartVerification(ctx context.Context, actor *model.User, req VerificationRequest) (*VerificationTicket, error) {
	if req.Purpose == "login" || req.Purpose == "register" || req.Purpose == passwordResetPurpose {
		if err := s.VerifyCaptcha(ctx, req.CaptchaProof, req.RemoteIP); err != nil {
			return nil, err
		}
	}
	p, err := s.verificationPolicy()
	if err != nil {
		return nil, err
	}
	if err := s.checkVerificationPolicy(p, req.Purpose, req.Method); err != nil {
		return nil, err
	}
	email, phone := "", ""
	smsRisk := sms.DefaultRisk()
	if req.Method == "email" || req.Method == "sms_email" {
		email = NormalizeEmail(req.Email)
		if err := ValidateEmail(email); err != nil {
			return nil, err
		}
		enabled, err := s.EmailEnabled()
		if err != nil {
			return nil, err
		}
		if !enabled {
			return nil, kernel.NewAppError(503, "邮件服务未启用")
		}
		if req.Purpose == "register" {
			if err := s.validateRegistrationEmailDomain(email); err != nil {
				return nil, err
			}
		}
	}
	if req.Method == "sms" || req.Method == "sms_email" {
		phone, err = sms.NormalizePhone(req.Phone)
		if err != nil {
			return nil, err
		}
		enabled, err := s.smsAvailable(req.Purpose)
		if err != nil {
			return nil, err
		}
		if !enabled {
			return nil, kernel.NewAppError(503, "此场景短信服务未启用")
		}
		smsPolicy, err := sms.ReadPolicy(s.repo)
		if err != nil {
			return nil, err
		}
		smsRisk = smsPolicy.Risk
	}
	userID, sessionID, credentialHash := "", "", ""
	if req.Purpose == "bind" && req.Method == "sms" {
		user, session, err := s.profileSession(actor, req.SessionCookie)
		if err != nil {
			return nil, err
		}
		if err := authorizeProfileChange(user, session, req.Password); err != nil {
			return nil, err
		}
		if user.Phone == phone && user.PhoneVerifiedAt != nil {
			return nil, kernel.BadAuthRequest("请输入与当前手机号不同的新手机号")
		}
		userID, sessionID, credentialHash = user.ID, session.ID, repository.PhoneBindingCredentialHash(user)
	} else if req.Purpose == "bind" {
		if actor == nil || actor.Status != model.UserStatusActive {
			return nil, kernel.Unauthorized("请先登录")
		}
		if !verifyPassword(req.Password, actor.PasswordHash) {
			return nil, kernel.Unauthorized("当前密码不正确")
		}
		userID = actor.ID
		credentialHash = repository.ProfileCredentialHash(actor.PasswordHash)
	}
	existingAccount := req.Purpose == "login" || req.Purpose == passwordResetPurpose
	if existingAccount {
		var user *model.User
		accountKind := "phone"
		if email != "" {
			user, err = s.repo.UserByEmail(email)
			accountKind = "email"
		} else {
			user, err = s.repo.UserByPhone(phone)
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		// Only login offers registration guidance. Password recovery always returns
		// an unusable ticket for an unknown or ineligible account.
		if req.Purpose == "login" {
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				enabled, policyErr := s.RegistrationEnabled()
				if policyErr != nil {
					return nil, policyErr
				}
				if enabled {
					return nil, &kernel.AppError{Status: 404, Code: kernel.CodeAccountNotRegistered, Reason: kernel.ReasonAccountNotRegistered,
						Message: "该邮箱或手机号尚未注册，请先完成注册", Details: map[string]any{"accountKind": accountKind}}
				}
			case user.Status != model.UserStatusActive:
				return nil, kernel.Forbidden("该账号已停用，请联系管理员")
			case (email != "" && user.EmailVerifiedAt == nil) || (phone != "" && user.PhoneVerifiedAt == nil):
				return nil, kernel.Forbidden("该邮箱或手机号尚未验证，请使用密码登录后在账号设置中完成验证")
			}
		}
		if err == nil && user.Status == model.UserStatusActive && ((email != "" && user.EmailVerifiedAt != nil) || (phone != "" && user.PhoneVerifiedAt != nil)) {
			if req.Purpose != passwordResetPurpose || user.PasswordHash != "" {
				userID = user.ID
				credentialHash = repository.ProfileCredentialHash(user.PasswordHash)
			}
		}
	}
	if !existingAccount {
		if err := s.contactAvailable(email, phone, userID); err != nil {
			return nil, err
		}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	now := time.Now()
	v := &model.AuthVerification{ID: kernel.NewID(), TokenHash: HashToken(hex.EncodeToString(secret)), Purpose: req.Purpose, Method: req.Method, UserID: userID, SessionID: sessionID, CredentialHash: credentialHash, Email: email, Phone: phone, PolicyHash: p.hash(), CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
	var emailCode, smsCode string
	if email != "" {
		emailCode, err = randomNumericCode(6)
		if err != nil {
			return nil, err
		}
		v.EmailHash, err = s.verificationHash(v.ID + ":email:" + email + ":" + emailCode)
		if err != nil {
			return nil, err
		}
	}
	if phone != "" {
		smsCode, err = randomNumericCode(6)
		if err != nil {
			return nil, err
		}
		v.PhoneHash, err = s.verificationHash(v.ID + ":sms:" + phone + ":" + smsCode)
		if err != nil {
			return nil, err
		}
	}
	retryAfter := smsRisk.SendIntervalSeconds
	if email != "" {
		retryAfter = max(retryAfter, 60)
	}
	limits := []repository.NotificationLimit{}
	for _, target := range []string{email, phone} {
		if target == "" {
			continue
		}
		hash, err := s.verificationHash("delivery:" + target)
		if err != nil {
			return nil, err
		}
		dailyLimit, interval := 20, 60*time.Second
		if target == phone {
			dailyLimit, interval = smsRisk.DailySendLimit, 0
			limits = append(limits, repository.NotificationLimit{Key: "auth-sms-cooldown:" + hash, CooldownOnly: true, Cooldown: time.Duration(smsRisk.SendIntervalSeconds) * time.Second, ExpiresAt: now.Add(48 * time.Hour)})
		}
		limits = append(limits, repository.NotificationLimit{Key: "auth-day:" + hash + ":" + now.UTC().Format("2006-01-02"), Limit: dailyLimit, Cooldown: interval, ExpiresAt: now.Add(48 * time.Hour)}, repository.NotificationLimit{Key: "auth-hour:" + hash + ":" + now.UTC().Format("2006-01-02T15"), Limit: 5, ExpiresAt: now.Add(2 * time.Hour)})
	}
	if err := s.repo.CreateAuthVerification(v, limits); err != nil {
		if errors.Is(err, repository.ErrNotificationLimit) {
			return nil, kernel.RateLimited(fmt.Sprintf("发送过于频繁，请至少等待 %d 秒后重试，并检查每日额度（每小时最多 5 次）", retryAfter))
		}
		return nil, err
	}
	ticket := &VerificationTicket{Ticket: v.ID + "." + hex.EncodeToString(secret), ExpiresIn: 600, RetryAfter: retryAfter}
	if existingAccount && userID == "" {
		return ticket, nil
	}
	if phone != "" {
		if err := s.sms.SendCode(ctx, req.Purpose, phone, smsCode); err != nil {
			if req.Purpose == passwordResetPurpose {
				// Keep the public response identical to an ineligible account. The ticket stays unusable.
				return ticket, nil
			}
			return nil, err
		}
	}
	if email != "" {
		_, setting, err := s.readEmailSetting()
		if err != nil {
			return nil, err
		}
		setting = resolveEmailSender(setting, s.host.BrandName())
		rendered, err := codeMail(emailtpl.CodeEmail{Brand: setting.FromName, Heading: verificationHeading(req.Purpose), Intro: "你正在" + setting.FromName + "进行" + verificationHeading(req.Purpose) + "。请在页面中输入下方验证码完成身份验证。", Code: emailCode, TTLMinutes: 10, Recipient: email})
		if err != nil {
			return nil, err
		}
		if err := s.deliverEmail(setting, EmailDelivery{Purpose: EmailPurposeVerification, UserID: userID, Recipient: email, Mail: rendered}); err != nil {
			return nil, kernel.NewAppError(503, "邮件发送失败，请稍后重试")
		}
	}
	if err := s.repo.SetAuthVerificationReady(v.ID); err != nil {
		return nil, err
	}
	return ticket, nil
}
func (s *Service) contactAvailable(email, phone, ownID string) error {
	for _, kind := range []string{"email", "sms"} {
		var user *model.User
		var err error
		if kind == "email" {
			if email == "" {
				continue
			}
			if err := s.repo.CheckEmailAvailable(email, ownID); err != nil {
				return err
			}
			continue
		} else {
			if phone == "" {
				continue
			}
			user, err = s.repo.UserByPhone(phone)
		}
		if err == nil && user.ID != ownID {
			return kernel.BadAuthRequest("该邮箱或手机号已被使用")
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	return nil
}
func invalidVerification() error {
	return kernel.BadAuthRequest("验证码错误、已失效或验证次数已用尽，请重新获取")
}
func (s *Service) verificationAttemptLimit(v *model.AuthVerification) (int, error) {
	if v.Phone == "" {
		return 5, nil
	}
	policy, err := sms.ReadPolicy(s.repo)
	if err != nil {
		return 0, err
	}
	return policy.Risk.MaxVerifyAttempts, nil
}
func (s *Service) verifyTicket(purpose string, req VerificationConfirm) (*model.AuthVerification, error) {
	id, secret, ok := strings.Cut(req.Ticket, ".")
	if !ok || len(secret) != 64 || len(id) > 36 {
		return nil, invalidVerification()
	}
	v, err := s.repo.AuthVerification(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, invalidVerification()
	}
	if err != nil {
		return nil, err
	}
	if !hmac.Equal([]byte(v.TokenHash), []byte(HashToken(secret))) || v.Purpose != purpose {
		return nil, invalidVerification()
	}
	p, err := s.verificationPolicy()
	if err != nil {
		return nil, err
	}
	if err := s.checkVerificationPolicy(p, v.Purpose, v.Method); err != nil {
		return nil, err
	}
	if v.Purpose == passwordResetPurpose {
		available, err := s.smsAvailable(passwordResetPurpose)
		if err != nil {
			return nil, err
		}
		if !available {
			return nil, kernel.Forbidden("短信找回密码当前不可用")
		}
	}
	if p.hash() != v.PolicyHash {
		return nil, kernel.BadAuthRequest("验证策略已更新，请重新获取验证码")
	}
	attemptLimit, err := s.verificationAttemptLimit(v)
	if err != nil {
		return nil, err
	}
	if err := s.repo.AttemptAuthVerification(v.ID, time.Now(), attemptLimit); err != nil {
		if errors.Is(err, repository.ErrVerificationInvalid) {
			return nil, invalidVerification()
		}
		return nil, err
	}
	if v.Email != "" {
		hash, err := s.verificationHash(v.ID + ":email:" + v.Email + ":" + strings.TrimSpace(req.EmailCode))
		if err != nil {
			return nil, err
		}
		if !hmac.Equal([]byte(hash), []byte(v.EmailHash)) {
			return nil, invalidVerification()
		}
	}
	if v.Phone != "" {
		hash, err := s.verificationHash(v.ID + ":sms:" + v.Phone + ":" + strings.TrimSpace(req.SMSCode))
		if err != nil {
			return nil, err
		}
		if !hmac.Equal([]byte(hash), []byte(v.PhoneHash)) {
			return nil, invalidVerification()
		}
	}
	return v, nil
}
func (s *Service) LoginVerification(req VerificationConfirm) (result *AuthSessionResult, err error) {
	event := NewLoginLog("verification", "login", req.LoginContext)
	defer func() {
		if err != nil {
			err = s.recordLoginFailure(event, err)
		}
	}()
	if err := s.requireAgreementConsent(req.AgreeToTerms); err != nil {
		return nil, err
	}
	if err := s.VerifyCaptcha(req.Context, req.CaptchaProof, req.LoginContext.IP); err != nil {
		return nil, err
	}
	if id, secret, ok := strings.Cut(req.Ticket, "."); ok && len(id) <= 36 && len(secret) == 64 {
		candidate, lookupErr := s.repo.AuthVerification(id)
		if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			return nil, lookupErr
		}
		if lookupErr == nil && candidate.Purpose == "login" && hmac.Equal([]byte(candidate.TokenHash), []byte(HashToken(secret))) {
			event.Method = candidate.Method
			event.Account = MaskLoginAccount(kernel.FirstNonEmpty(candidate.Email, candidate.Phone))
			if candidate.UserID != "" {
				user, lookupErr := s.repo.User(candidate.UserID)
				if lookupErr != nil {
					return nil, lookupErr
				}
				loginLogUser(event, user)
			}
		}
	}
	v, err := s.verifyTicket("login", req)
	if err != nil {
		return nil, err
	}
	attemptLimit, err := s.verificationAttemptLimit(v)
	if err != nil {
		return nil, err
	}
	user, err := s.repo.CompleteAuthVerification(v, false, attemptLimit)
	if err != nil {
		if errors.Is(err, repository.ErrVerificationInvalid) {
			return nil, invalidVerification()
		}
		return nil, err
	}
	event.Method = v.Method
	return s.createAuthSession(user, event)
}
func (s *Service) BindVerification(actor *model.User, req VerificationConfirm) (*BindVerificationResult, error) {
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	v, err := s.verifyTicket("bind", req)
	if err != nil {
		return nil, err
	}
	if v.UserID != actor.ID {
		return nil, invalidVerification()
	}
	if err := s.contactAvailable(v.Email, v.Phone, actor.ID); err != nil {
		return nil, err
	}
	attemptLimit, err := s.verificationAttemptLimit(v)
	if err != nil {
		return nil, err
	}
	if v.Method == "sms" {
		enabled, err := s.smsAvailable("bind")
		if err != nil {
			return nil, err
		}
		if !enabled {
			return nil, kernel.NewAppError(503, "此场景短信服务未启用")
		}
		current, session, err := s.profileSession(actor, req.SessionCookie)
		if err != nil {
			return nil, err
		}
		if v.SessionID != session.ID || v.CredentialHash != repository.PhoneBindingCredentialHash(current) {
			return nil, invalidVerification()
		}
		// Resolve the public profile before committing a change that revokes the session.
		result, err := s.PublicAuthUser(current)
		if err != nil {
			return nil, err
		}
		changedAt, err := s.repo.ChangeProfilePhone(current, session, v, attemptLimit)
		if err != nil {
			return nil, profileWriteError(err)
		}
		result.Phone, result.PhoneVerifiedAt, result.UpdatedAt = v.Phone, &changedAt, changedAt
		return &BindVerificationResult{User: result, SessionInvalidated: true}, nil
	}
	user, err := s.repo.CompleteAuthVerification(v, true, attemptLimit)
	if err != nil {
		return nil, invalidVerification()
	}
	result, err := s.PublicAuthUser(user)
	return &BindVerificationResult{User: result}, err
}

func verificationHeading(purpose string) string {
	switch purpose {
	case "login":
		return "登录"
	case "register":
		return "注册"
	case "bind":
		return "绑定邮箱"
	default:
		return "身份验证"
	}
}
