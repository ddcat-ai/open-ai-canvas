// 通知切面：邮件与短信投递收敛成同一形态（接口 + Noop 默认实现 + 宿主装配点）。
//
// 宿主把实现装进 auth 既有的两个投递 seam（SetMailSender / SetSMSDelivery），
// 因此 auth 与 handler 的调用面零改动；关掉通知切面时注册与找回密码主流程照常跑通，只是不发信。
package app

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"

	"yingce/backend/internal/auth"
)

// ErrNotifyDisabled 是通知切面关闭时短信投递返回的明确错误。
var ErrNotifyDisabled = errors.New("通知切面未装配：本次部署不投递短信")

// notifySkippedDeliveries 记录因切面关闭而明确跳过的邮件投递次数。
//
// 跳过是可观测的显式决策，不是把投递失败吞成成功：关掉切面后主流程继续，
// 但每一次被跳过的投递都留痕，管理员与测试都能看到。
var notifySkippedDeliveries atomic.Int64

// NotifySkippedDeliveries 返回因通知切面关闭而跳过的邮件投递次数。
func NotifySkippedDeliveries() int64 { return notifySkippedDeliveries.Load() }

// NotifyAspect 是通知切面的稳定面：邮件与短信各一个装配入口。
type NotifyAspect interface {
	// MailSender 返回装进 auth.SetMailSender 的邮件投递函数；
	// 返回 nil 表示不接管，邮件继续走 auth 内置 SMTP（现状行为）。
	MailSender() func(auth.EmailSettingValue, string, string, string) error
	// SMSDelivery 返回装进 auth.SetSMSDelivery 的短信投递实现。
	SMSDelivery() auth.SMSDelivery
	// Enabled 报告通知切面是否开启；关闭时宿主不投递任何通知。
	Enabled() bool
}

// liveNotify 是真实实现：邮件沿用 auth 内置 SMTP，短信走短信域，行为与接入切面前一致。
type liveNotify struct{ svc *Service }

func (n liveNotify) MailSender() func(auth.EmailSettingValue, string, string, string) error {
	// nil = 不接管：auth 的 deliverEmail 继续用内置 SMTP 发送（保留 HTML 正文等现状行为）。
	return nil
}

func (n liveNotify) SMSDelivery() auth.SMSDelivery {
	if n.svc == nil {
		return noopSMSDelivery{}
	}
	return n.svc.smsDomain()
}

func (liveNotify) Enabled() bool { return true }

// noopNotify 是通知切面的默认实现（关闭态）：邮件明确跳过、短信明确不可用。
type noopNotify struct{}

func (noopNotify) MailSender() func(auth.EmailSettingValue, string, string, string) error {
	return func(auth.EmailSettingValue, string, string, string) error {
		notifySkippedDeliveries.Add(1)
		slog.Warn("notification aspect off: email delivery skipped")
		return nil
	}
}

func (noopNotify) SMSDelivery() auth.SMSDelivery { return noopSMSDelivery{} }

func (noopNotify) Enabled() bool { return false }

// noopSMSDelivery 是短信投递的关闭态：可用性恒为 false，直接投递明确报错。
type noopSMSDelivery struct{}

func (noopSMSDelivery) Available(string) (bool, error) { return false, nil }

func (noopSMSDelivery) SendCode(context.Context, string, string, string) error {
	return ErrNotifyDisabled
}

// notifyAspectFor 是通知切面的宿主装配点：显式注入优先，其次看切面开关，默认走真实实现。
func (s *Service) notifyAspectFor() NotifyAspect {
	if s != nil && s.notifyAspect != nil {
		return s.notifyAspect
	}
	if !aspectEnabled("notify") {
		return noopNotify{}
	}
	return liveNotify{svc: s}
}

// applyNotifyAspect 把通知切面装进 auth 既有的两个投递 seam。
func (s *Service) applyNotifyAspect(domain *auth.Service) {
	if domain == nil {
		return
	}
	aspect := s.notifyAspectFor()
	domain.SetMailSender(aspect.MailSender())
	domain.SetSMSDelivery(aspect.SMSDelivery())
}

// SetNotifyAspect 供测试与受控嵌入方整体替换通知实现。
func (s *Service) SetNotifyAspect(aspect NotifyAspect) { s.notifyAspect = aspect }
