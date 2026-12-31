package auth

import (
	"crypto/hmac"
	"errors"
	"log"
	"strings"
	"time"
	"yingce/backend/internal/emailtpl"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/sms"

	"gorm.io/gorm"
)

const passwordResetPurpose = "password_reset"
const passwordResetCodeTTL = 10 * time.Minute

type PasswordResetRequest struct {
	Phone     string `json:"phone"`
	Ticket    string `json:"ticket"`
	SMSCode   string `json:"smsCode"`
	Email     string `json:"email"`
	EmailCode string `json:"emailCode"`
	Password  string `json:"password"`
}

func (s *Service) SendPasswordResetEmailCode(req EmailCodeRequest) error {
	if err := s.VerifyCaptcha(req.Context, req.CaptchaProof, req.RemoteIP); err != nil {
		return err
	}
	email := NormalizeEmail(req.Email)
	if err := ValidateEmail(email); err != nil {
		return err
	}
	_, setting, err := s.readEmailSetting()
	if err != nil {
		return err
	}
	if !setting.Enabled || setting.Host == "" || setting.Port < 1 || setting.FromEmail == "" {
		return kernel.Forbidden("管理员尚未启用密码找回，请联系管理员")
	}
	slots := s.passwordResetTaskSlots()
	select {
	case slots <- struct{}{}:
	default:
		log.Printf("password reset email queue full: recipient=%s", maskedEmail(email))
		return nil
	}
	if err := s.host.EnqueueEmail(func() {
		defer func() { <-slots }()
		s.deliverPasswordResetEmailCode(email)
	}); err != nil {
		<-slots
		log.Printf("password reset email enqueue failed: recipient=%s error_type=%T", maskedEmail(email), err)
	}
	return nil
}

func (s *Service) passwordResetTaskSlots() chan struct{} {
	s.emailTaskSlotsOnce.Do(func() {
		s.emailTaskSlots = make(chan struct{}, 64)
	})
	return s.emailTaskSlots
}

// deliverPasswordResetEmailCode 在后台 worker 内完成账号查询、验证码落库和 SMTP 投递。
// 请求线程只做与账号是否存在无关的校验并立即返回，避免通过响应耗时枚举账号。
func (s *Service) deliverPasswordResetEmailCode(email string) {
	s.emailTaskMu.Lock()
	defer s.emailTaskMu.Unlock()
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("password reset email task panic: recipient=%s error_type=%T", maskedEmail(email), recovered)
		}
	}()
	_, setting, err := s.readEmailSetting()
	if err != nil {
		log.Printf("password reset email setting read failed: error_type=%T", err)
		return
	}
	if !setting.Enabled || setting.Host == "" || setting.Port < 1 || setting.FromEmail == "" {
		s.recordSkippedEmail(EmailPurposePasswordReset, "", email, "管理员已关闭密码找回")
		return
	}
	// 以下不发信的分支对外仍返回成功，避免枚举账号；原因写入发送记录，管理员可在后台排查“收不到邮件”。
	user, err := s.repo.UserByEmail(email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		s.recordSkippedEmail(EmailPurposePasswordReset, "", email, "该邮箱未绑定任何账号")
		return
	}
	if err != nil {
		log.Printf("password reset email user lookup failed: recipient=%s error_type=%T", maskedEmail(email), err)
		return
	}
	if user.Status != model.UserStatusActive {
		s.recordSkippedEmail(EmailPurposePasswordReset, user.ID, email, "账号已停用")
		return
	}
	if strings.TrimSpace(user.PasswordHash) == "" {
		s.recordSkippedEmail(EmailPurposePasswordReset, user.ID, email, "账号未设置密码（第三方登录或验证码注册），请用原方式登录后在账号设置中设置密码")
		return
	}
	code, err := randomNumericCode(6)
	if err != nil {
		log.Printf("password reset email code generation failed: error_type=%T", err)
		return
	}
	codeHash, err := s.emailVerificationCodeHash(passwordResetPurpose, email, code)
	if err != nil {
		log.Printf("password reset email code hash failed: error_type=%T", err)
		return
	}
	now := time.Now()
	record := model.EmailVerificationCode{
		ID:        kernel.NewID(),
		Email:     email,
		CodeHash:  codeHash,
		Purpose:   passwordResetPurpose,
		ExpiresAt: now.Add(passwordResetCodeTTL),
		CreatedAt: now,
	}
	cooldown, err := func() (bool, error) {
		s.emailCodeMu.Lock()
		defer s.emailCodeMu.Unlock()
		latest, latestErr := s.repo.LatestEmailVerificationCode(email, passwordResetPurpose)
		if latestErr == nil && time.Since(latest.CreatedAt) < time.Minute {
			return true, nil
		} else if latestErr != nil && !errors.Is(latestErr, gorm.ErrRecordNotFound) {
			return false, latestErr
		}
		return false, s.repo.Create(&record)
	}()
	if err != nil {
		log.Printf("password reset email code persist failed: recipient=%s error_type=%T", maskedEmail(email), err)
		return
	}
	if cooldown {
		s.recordSkippedEmail(EmailPurposePasswordReset, user.ID, email, "60 秒内已发送过验证码，本次未重复发送")
		return
	}
	setting = resolveEmailSender(setting, s.host.BrandName())
	rendered, err := passwordResetEmail(setting.FromName, email, code)
	if err != nil {
		log.Printf("password reset email render failed: error_type=%T", err)
		return
	}
	if err := s.deliverEmail(setting, EmailDelivery{Purpose: EmailPurposePasswordReset, UserID: user.ID, Recipient: email, Mail: rendered}); err != nil {
		if cleanupErr := s.repo.DeleteEmailVerificationCode(record.ID); cleanupErr != nil {
			log.Printf("password reset email cleanup failed: recipient=%s error=%v", maskedEmail(email), cleanupErr)
		}
		return
	}
	if cleanupErr := s.repo.DeleteExpiredEmailVerificationCodes(now.Add(-24 * time.Hour)); cleanupErr != nil {
		log.Printf("expired password reset code cleanup failed: error=%v", cleanupErr)
	}
}

func (s *Service) ResetPassword(req PasswordResetRequest) error {
	if req.Ticket != "" || req.SMSCode != "" || req.Phone != "" {
		if req.Email != "" || req.EmailCode != "" {
			return invalidPasswordResetCode()
		}
		phone, err := sms.NormalizePhone(req.Phone)
		if err != nil {
			return err
		}
		if err := ValidatePassword(req.Password); err != nil {
			return err
		}
		v, err := s.verifyTicket(passwordResetPurpose, VerificationConfirm{Ticket: req.Ticket, SMSCode: req.SMSCode})
		if err != nil {
			return err
		}
		if v.Method != "sms" || v.Phone != phone || v.UserID == "" {
			return invalidPasswordResetCode()
		}
		hash, err := HashPassword(req.Password)
		if err != nil {
			return err
		}
		err = s.repo.ResetUserPasswordWithSMSVerification(v, hash)
		if errors.Is(err, repository.ErrVerificationInvalid) {
			return invalidPasswordResetCode()
		}
		return err
	}
	email := NormalizeEmail(req.Email)
	if err := ValidateEmail(email); err != nil {
		return err
	}
	if err := ValidatePassword(req.Password); err != nil {
		return err
	}
	code := strings.TrimSpace(req.EmailCode)
	if len(code) != 6 {
		return invalidPasswordResetCode()
	}

	user, err := s.repo.UserByEmail(email)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalidPasswordResetCode()
		}
		return err
	}
	if user.Status != model.UserStatusActive || strings.TrimSpace(user.PasswordHash) == "" {
		return invalidPasswordResetCode()
	}
	record, err := s.repo.LatestEmailVerificationCode(email, passwordResetPurpose)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalidPasswordResetCode()
		}
		return err
	}
	if time.Now().After(record.ExpiresAt) {
		return invalidPasswordResetCode()
	}
	if err := s.repo.AttemptLegacyEmailVerification(record.ID); err != nil {
		if errors.Is(err, repository.ErrVerificationInvalid) {
			return invalidPasswordResetCode()
		}
		return err
	}
	expectedHash, err := s.emailVerificationCodeHash(passwordResetPurpose, email, code)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expectedHash), []byte(record.CodeHash)) {
		return invalidPasswordResetCode()
	}
	passwordHash, err := HashPassword(req.Password)
	if err != nil {
		return err
	}
	if err := s.repo.ResetUserPasswordWithEmailVerification(user.ID, email, passwordResetPurpose, record.ID, passwordHash, time.Now()); err != nil {
		if errors.Is(err, repository.ErrEmailVerificationCodeInvalid) {
			return invalidPasswordResetCode()
		}
		return err
	}
	return nil
}

func invalidPasswordResetCode() *AuthError {
	return kernel.BadAuthRequest("验证码无效或已过期")
}

func passwordResetEmail(brandName, recipient, code string) (OutgoingMail, error) {
	return codeMail(emailtpl.CodeEmail{Brand: brandName, Heading: "重置密码", SubjectLabel: "密码重置验证码", Intro: "你正在重置" + brandName + "账号密码。请在找回密码页面输入下方验证码，然后设置新密码。", Code: code, TTLMinutes: 10, Recipient: recipient,
		SecurityTip: "如果这不是你本人的操作，请忽略本邮件，密码不会被修改；同时建议检查邮箱账号的安全。重置成功后，所有设备上的登录会话都会退出。"})
}

func maskedEmail(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "***"
	}
	return string([]rune(parts[0])[0]) + "***@" + parts[1]
}
