package auth

import (
	"errors"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const registrationExtra = "register_extra"

type VerificationLoginResult struct {
	*AuthSessionResult
	Registered         bool
	RegistrationStep   string
	RegistrationTicket string
}

type loginSignupPlan struct {
	allowed bool
	step    string
}

// 只根据站点设置和邮箱域名判断，发码时不能借此泄露账号是否存在。
func (s *Service) loginSignupPlan(p VerificationPolicy, method, email string) (loginSignupPlan, error) {
	var plan loginSignupPlan
	if !p.allows("login", method) || (!p.SMSAndEmailRegistration && !p.allows("register", method)) {
		return plan, nil
	}
	_, settings, err := s.readRegistrationSetting()
	if err != nil || !settings.Enabled {
		return plan, err
	}
	count, err := s.repo.UserCount()
	if err != nil || count == 0 {
		return plan, err
	}
	if method == "sms" || p.SMSAndEmailRegistration {
		available, err := s.smsAvailable("register")
		if err != nil || !available {
			return plan, err
		}
	}
	if method == "email" || p.SMSAndEmailRegistration {
		enabled, err := s.EmailEnabled()
		if err != nil || !enabled {
			return plan, err
		}
	}
	if email != "" {
		_, mail, err := s.readEmailSetting()
		if err != nil {
			return plan, err
		}
		if validateRegistrationEmailDomain(email, mail.RegistrationAllowedDomains) != nil {
			return plan, nil
		}
	}
	plan.allowed = true
	switch {
	case p.SMSAndEmailRegistration && method == "sms":
		plan.step = "email"
	case p.SMSAndEmailRegistration:
		plan.step = "sms"
	case settings.emailRequired() && method == "sms":
		plan.step = "email_address"
	}
	return plan, nil
}

func (s *Service) pendingRegistration(ticket string, p VerificationPolicy) (*model.AuthVerification, error) {
	v, err := s.loadVerificationTicket("pending_signup", ticket)
	if err != nil {
		return nil, err
	}
	if !v.Ready || v.UsedAt != nil || v.UserID != "" || !v.ExpiresAt.After(time.Now()) || v.PolicyHash != p.hash() {
		return nil, invalidVerification()
	}
	return v, nil
}

// 新账号仅使用票据中的已验证联系方式。单独要求填写的邮箱不标记为已验证。
func (s *Service) registerVerifiedLogin(req VerificationConfirm, primary *model.AuthVerification, event *model.LoginLog) (*VerificationLoginResult, error) {
	s.registrationMu.Lock()
	defer s.registrationMu.Unlock()
	p, err := s.verificationPolicy()
	if err != nil {
		return nil, err
	}
	if primary == nil {
		primary, err = s.pendingRegistration(req.RegistrationTicket, p)
		if err != nil {
			return nil, err
		}
	}
	event.Method, event.Source = primary.Method, "registration"
	event.Account = MaskLoginAccount(kernel.FirstNonEmpty(primary.Email, primary.Phone))
	plan, err := s.loginSignupPlan(p, primary.Method, primary.Email)
	if err != nil {
		return nil, err
	}
	if !plan.allowed || primary.PolicyHash != p.hash() {
		return nil, kernel.Forbidden("当前注册方式不可用，请刷新页面")
	}
	if plan.step != "" && req.RegistrationTicket == "" {
		secret := RandomToken()
		if err := s.repo.AdvanceLoginRegistration(primary, HashToken(secret)); err != nil {
			if errors.Is(err, repository.ErrVerificationInvalid) {
				return nil, invalidVerification()
			}
			return nil, err
		}
		return &VerificationLoginResult{RegistrationStep: plan.step, RegistrationTicket: primary.ID + "." + secret}, nil
	}

	email, phone := primary.Email, primary.Phone
	var extraID string
	switch plan.step {
	case "email_address":
		email = NormalizeEmail(req.Email)
		if err := ValidateEmail(email); err != nil {
			return nil, err
		}
	case "sms", "email":
		extra, err := s.verifyTicket(registrationExtra, req)
		if err != nil {
			return nil, err
		}
		if extra.Method != plan.step {
			return nil, invalidVerification()
		}
		extraID = extra.ID
		if extra.Method == "email" {
			email = extra.Email
			primary.Email = email
		} else {
			phone = extra.Phone
		}
	}
	if email != "" {
		if err := s.validateRegistrationEmailDomain(email); err != nil {
			return nil, err
		}
	}
	if err := s.contactAvailable(email, phone, ""); err != nil {
		return nil, err
	}
	if req.RegisterPerHour > 0 {
		allowed, err := s.host.AllowRequest(req.Context, "register:"+req.LoginContext.IP, req.RegisterPerHour, time.Hour)
		if err != nil {
			return nil, kernel.NewAppError(503, "请求协调服务暂时不可用")
		}
		if !allowed {
			return nil, kernel.RateLimited("注册次数已达上限，请稍后再试")
		}
	}
	// 不在用户名或默认昵称中暴露手机号和完整邮箱。
	username := "user_" + RandomToken()[:12]
	user, err := s.createRegistration(RegisterRequest{ReferralCode: req.ReferralCode}, username, email, phone, primary, nil, false, extraID)
	if err != nil {
		return nil, err
	}
	session, err := s.createAuthSession(user, event)
	if err != nil {
		return nil, err
	}
	return &VerificationLoginResult{AuthSessionResult: session, Registered: true}, nil
}
