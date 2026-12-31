package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"gorm.io/gorm"
	"log"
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
	RemoteIP           string `json:"-"`
	Purpose            string `json:"purpose"`
	Method             string `json:"method"`
	Email              string `json:"email"`
	Phone              string `json:"phone"`
	Password           string `json:"password"`
	AutoRegister       bool   `json:"autoRegister"`
	RegistrationTicket string `json:"registrationTicket"`
}
type VerificationTicket struct {
	Ticket     string `json:"ticket"`
	ExpiresIn  int    `json:"expiresIn"`
	RetryAfter int    `json:"retryAfter"`
	LoginOnly  bool   `json:"loginOnly,omitempty"`
}
type VerificationConfirm struct {
	CaptchaProof
	Context      context.Context `json:"-"`
	LoginContext LoginContext    `json:"-"`
	Ticket       string          `json:"ticket"`
	EmailCode    string          `json:"emailCode"`
	SMSCode      string          `json:"smsCode"`
	// AcceptedTerms 只由验证码登录校验；同结构的绑定、找回密码和注册票据不要求该字段。
	AcceptedTerms      bool   `json:"acceptedTerms"`
	ReferralCode       string `json:"referralCode"`
	RegistrationTicket string `json:"registrationTicket"`
	Email              string `json:"email"`
	RegisterPerHour    int    `json:"-"`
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
	if purpose == "register" || purpose == registrationExtra {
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
	if req.Purpose == "login" || req.Purpose == "register" || req.Purpose == registrationExtra || req.Purpose == passwordResetPurpose {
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
	deliveryPurpose := req.Purpose
	if req.Purpose == registrationExtra {
		primary, err := s.pendingRegistration(req.RegistrationTicket, p)
		if err != nil {
			return nil, err
		}
		if primary.Method == req.Method {
			return nil, invalidVerification()
		}
		deliveryPurpose = "register"
	}
	email, phone := "", ""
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
		if deliveryPurpose == "register" {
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
		enabled, err := s.smsAvailable(deliveryPurpose)
		if err != nil {
			return nil, err
		}
		if !enabled {
			return nil, kernel.NewAppError(503, "此场景短信服务未启用")
		}
	}
	userID := ""
	if req.Purpose == "bind" {
		if actor == nil || actor.Status != model.UserStatusActive {
			return nil, kernel.Unauthorized("请先登录")
		}
		if !verifyPassword(req.Password, actor.PasswordHash) {
			return nil, kernel.Unauthorized("当前密码不正确")
		}
		userID = actor.ID
	}
	// 登录与找回密码对外始终返回同形票据。仅真正查无账号时才允许进入注册流程。
	privateDelivery := req.Purpose == "login" || req.Purpose == passwordResetPurpose
	signup, loginOnly := false, false
	var credentialHash string
	if privateDelivery {
		var allowSignup bool
		if req.Purpose == "login" && req.AutoRegister {
			plan, err := s.loginSignupPlan(p, req.Method, email)
			if err != nil {
				return nil, err
			}
			allowSignup = plan.allowed
			loginOnly = !plan.allowed
		}
		var user *model.User
		if email != "" {
			user, err = s.repo.UserByEmail(email)
		} else {
			user, err = s.repo.UserByPhone(phone)
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if allowSignup && errors.Is(err, gorm.ErrRecordNotFound) {
			signup = true
			deliveryPurpose = "register"
		}
		if err == nil && user.Status == model.UserStatusActive && ((email != "" && user.EmailVerifiedAt != nil) || (phone != "" && user.PhoneVerifiedAt != nil)) {
			if req.Purpose != passwordResetPurpose || user.PasswordHash != "" {
				userID = user.ID
				credentialHash = repository.ProfileCredentialHash(user.PasswordHash)
			}
		}
	}
	if !privateDelivery {
		if err := s.contactAvailable(email, phone, userID); err != nil {
			return nil, err
		}
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	now := time.Now()
	v := &model.AuthVerification{ID: kernel.NewID(), TokenHash: HashToken(hex.EncodeToString(secret)), Purpose: req.Purpose, Method: req.Method, UserID: userID, Email: email, Phone: phone, PolicyHash: p.hash(), CreatedAt: now, ExpiresAt: now.Add(10 * time.Minute)}
	var emailCode, smsCode string
	v.CredentialHash = credentialHash
	if req.Purpose == "bind" {
		v.CredentialHash = repository.ProfileCredentialHash(actor.PasswordHash)
	} else if req.Purpose == registrationExtra {
		v.CredentialHash = HashToken(req.RegistrationTicket)
	}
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
	limits := []repository.NotificationLimit{}
	for _, target := range []string{email, phone} {
		if target == "" {
			continue
		}
		hash, err := s.verificationHash("delivery:" + target)
		if err != nil {
			return nil, err
		}
		// Daily shared key also enforces a sliding 60-second cooldown across scenes.
		limits = append(limits, repository.NotificationLimit{Key: "auth-day:" + hash + ":" + now.UTC().Format("2006-01-02"), Limit: 20, Cooldown: 60 * time.Second, ExpiresAt: now.Add(48 * time.Hour)}, repository.NotificationLimit{Key: "auth-hour:" + hash + ":" + now.UTC().Format("2006-01-02T15"), Limit: 5, ExpiresAt: now.Add(2 * time.Hour)})
	}
	if err := s.repo.CreateAuthVerification(v, limits); err != nil {
		if errors.Is(err, repository.ErrNotificationLimit) {
			return nil, kernel.RateLimited("发送过于频繁，请至少等待 60 秒后重试（每小时最多 5 次）")
		}
		return nil, err
	}
	ticket := &VerificationTicket{Ticket: v.ID + "." + hex.EncodeToString(secret), ExpiresIn: 600, RetryAfter: 60, LoginOnly: loginOnly}
	if privateDelivery {
		if userID == "" && !signup {
			return ticket, nil
		}
		// Mark ready before sending so a recipient can submit as soon as the message arrives.
		// Delivery runs off the request path so timing and public errors match unknown accounts.
		if err := s.repo.SetAuthVerificationReady(v.ID); err != nil {
			return nil, err
		}
		s.dispatchAccountVerificationAsync(ctx, userID, deliveryPurpose, email, emailCode, phone, smsCode)
		return ticket, nil
	}
	if phone != "" {
		if err := s.sms.SendCode(ctx, deliveryPurpose, phone, smsCode); err != nil {
			return nil, err
		}
	}
	if email != "" {
		_, setting, err := s.readEmailSetting()
		if err != nil {
			return nil, err
		}
		setting = resolveEmailSender(setting, s.host.BrandName())
		rendered, err := codeMail(emailtpl.CodeEmail{Brand: setting.FromName, Heading: verificationHeading(deliveryPurpose), Intro: "你正在" + setting.FromName + "进行" + verificationHeading(deliveryPurpose) + "。请在页面中输入下方验证码完成身份验证。", Code: emailCode, TTLMinutes: 10, Recipient: email})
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

func (s *Service) dispatchAccountVerificationAsync(ctx context.Context, userID, purpose, email, emailCode, phone, smsCode string) {
	base := context.Background()
	if ctx != nil {
		base = context.WithoutCancel(ctx)
	}
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("account verification delivery panic: purpose=%s panic=%v", purpose, recovered)
			}
		}()
		deliveryCtx, cancel := context.WithTimeout(base, smtpSessionTimeout)
		defer cancel()
		if phone != "" && s.sms != nil {
			if err := s.sms.SendCode(deliveryCtx, purpose, phone, smsCode); err != nil {
				log.Printf("account verification sms delivery failed: purpose=%s error=%v", purpose, err)
			}
		}
		if email != "" {
			_, setting, err := s.readEmailSetting()
			if err != nil {
				log.Printf("account verification email setting read failed: error=%v", err)
				return
			}
			setting = resolveEmailSender(setting, s.host.BrandName())
			rendered, err := codeMail(emailtpl.CodeEmail{Brand: setting.FromName, Heading: verificationHeading(purpose), Intro: "你正在" + setting.FromName + "进行" + verificationHeading(purpose) + "。请在页面中输入下方验证码完成身份验证。", Code: emailCode, TTLMinutes: 10, Recipient: email})
			if err != nil {
				log.Printf("account verification email render failed: error=%v", err)
				return
			}
			_ = s.deliverEmail(setting, EmailDelivery{Purpose: EmailPurposeVerification, UserID: userID, Recipient: email, Mail: rendered})
		}
	}()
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
func (s *Service) loadVerificationTicket(purpose, ticket string) (*model.AuthVerification, error) {
	id, secret, ok := strings.Cut(ticket, ".")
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
	return v, nil
}

func (s *Service) verifyTicket(purpose string, req VerificationConfirm) (*model.AuthVerification, error) {
	v, err := s.loadVerificationTicket(purpose, req.Ticket)
	if err != nil {
		return nil, err
	}
	if purpose == registrationExtra && !hmac.Equal([]byte(v.CredentialHash), []byte(HashToken(req.RegistrationTicket))) {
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
	if err := s.repo.AttemptAuthVerification(v.ID, time.Now()); err != nil {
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
func (s *Service) LoginVerification(req VerificationConfirm) (result *VerificationLoginResult, err error) {
	event := NewLoginLog("verification", "login", req.LoginContext)
	defer func() {
		if err != nil {
			err = s.recordLoginFailure(event, err)
		}
	}()
	if err := s.VerifyCaptcha(req.Context, req.CaptchaProof, req.LoginContext.IP); err != nil {
		return nil, err
	}
	if err := s.requireAcceptedAgreement(req.AcceptedTerms); err != nil {
		return nil, err
	}
	if req.RegistrationTicket != "" {
		return s.registerVerifiedLogin(req, nil, event)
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
	if v.UserID == "" {
		return s.registerVerifiedLogin(req, v, event)
	}
	user, err := s.repo.CompleteAuthVerification(v, false)
	if err != nil {
		if errors.Is(err, repository.ErrVerificationInvalid) {
			return nil, invalidVerification()
		}
		return nil, err
	}
	event.Method = v.Method
	session, err := s.createAuthSession(user, event)
	if err != nil {
		return nil, err
	}
	return &VerificationLoginResult{AuthSessionResult: session}, nil
}
func (s *Service) BindVerification(actor *model.User, req VerificationConfirm) (*AuthUser, error) {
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
	user, err := s.repo.CompleteAuthVerification(v, true)
	if err != nil {
		if errors.Is(err, repository.ErrVerificationInvalid) {
			return nil, invalidVerification()
		}
		return nil, err
	}
	result, err := s.PublicAuthUser(user)
	return &result, err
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
