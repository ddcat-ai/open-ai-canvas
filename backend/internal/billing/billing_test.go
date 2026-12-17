package billing

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// stubRepo 记录计费仓储的调用，供切面行为断言使用。
type stubRepo struct {
	order     *model.BillingOrder
	orderErr  error
	hasCall   bool
	callErr   error
	refunded  string
	uncertain string
	calls     []string
}

func (r *stubRepo) record(name string) { r.calls = append(r.calls, name) }

func (r *stubRepo) MarkBillingRunning(string) error {
	r.record("MarkBillingRunning")
	return nil
}

func (r *stubRepo) SettleBillingOrder(string, string) error {
	r.record("SettleBillingOrder")
	return nil
}

func (r *stubRepo) RestoreRefundedBillingOrder(string, string) error {
	r.record("RestoreRefundedBillingOrder")
	return nil
}

func (r *stubRepo) RefundBillingOrder(_ string, errorText string) error {
	r.record("RefundBillingOrder")
	r.refunded = errorText
	return nil
}

func (r *stubRepo) MarkBillingUncertain(_ string, errorText string) error {
	r.record("MarkBillingUncertain")
	r.uncertain = errorText
	return nil
}

func (r *stubRepo) BillingOrder(string) (*model.BillingOrder, error) {
	r.record("BillingOrder")
	return r.order, r.orderErr
}

func (r *stubRepo) TaskHasSuccessfulBillableCall(string) (bool, error) {
	r.record("TaskHasSuccessfulBillableCall")
	return r.hasCall, r.callErr
}

// stubJudge 是宿主的错误判定替身。
type stubJudge struct {
	terminal bool
	http     bool
	route    bool
}

func (j stubJudge) IsTerminalProviderError(error) bool  { return j.terminal }
func (j stubJudge) IsProviderHTTPError(error) bool      { return j.http }
func (j stubJudge) IsRouteDispatchUncertain(error) bool { return j.route }

// TestSelectChoosesImplementationByOrderPresence 钉住切面选型口径：
// 没有计费订单走 Noop，有计费订单走真实实现。
func TestSelectChoosesImplementationByOrderPresence(t *testing.T) {
	repo := &stubRepo{}
	credit := NewCredit(repo, stubJudge{})

	selected := Select(credit, Order{ID: ""})
	if _, ok := selected.(Noop); !ok {
		t.Fatalf("空订单选出的实现 = %T, want Noop", selected)
	}
	selected = Select(credit, Order{ID: "order-1"})
	if selected != Aspect(credit) {
		t.Fatalf("非空订单选出的实现 = %T, want *Credit", selected)
	}
}

// TestNoopIsSideEffectFree 断言 Noop 的 5 个动作都不产生任何计费副作用。
func TestNoopIsSideEffectFree(t *testing.T) {
	var noop Noop
	if err := noop.MarkBillingRunning("order-1"); err != nil {
		t.Fatalf("MarkBillingRunning = %v, want nil", err)
	}
	if err := noop.MarkBillingUncertain("order-1", "boom"); err != nil {
		t.Fatalf("MarkBillingUncertain = %v, want nil", err)
	}
	if err := noop.RefundBilling("order-1", "boom"); err != nil {
		t.Fatalf("RefundBilling = %v, want nil", err)
	}
	if noop.BillingFailureRequiresReview("order-1", "task-1", errors.New("boom")) {
		t.Fatal("Noop 不应触发人工核对")
	}
	if err := noop.SettleBilling("order-1", "req-1"); err != nil {
		t.Fatalf("SettleBilling = %v, want nil", err)
	}
}

// TestCreditShortCircuitsEmptyOrderID 断言真实实现对空订单短路：
// 与迁移前 app 侧的 orderID == "" 短路逐字一致，且不触碰仓储。
func TestCreditShortCircuitsEmptyOrderID(t *testing.T) {
	repo := &stubRepo{}
	credit := NewCredit(repo, stubJudge{})

	if err := credit.MarkBillingRunning(""); err != nil {
		t.Fatalf("MarkBillingRunning = %v, want nil", err)
	}
	if err := credit.MarkBillingUncertain("", "boom"); err != nil {
		t.Fatalf("MarkBillingUncertain = %v, want nil", err)
	}
	if err := credit.RefundBilling("", "boom"); err != nil {
		t.Fatalf("RefundBilling = %v, want nil", err)
	}
	if credit.BillingFailureRequiresReview("", "task-1", errors.New("boom")) {
		t.Fatal("空订单不应触发人工核对")
	}
	if err := credit.SettleBilling("", "req-1"); err != nil {
		t.Fatalf("SettleBilling = %v, want nil", err)
	}
	if len(repo.calls) != 0 {
		t.Fatalf("空订单触发了仓储调用 %v, want 无", repo.calls)
	}
}

// TestCreditBillingFailureRequiresReview 钉住 5 步判定的顺序与短路条件。
func TestCreditBillingFailureRequiresReview(t *testing.T) {
	cases := []struct {
		name     string
		order    *model.BillingOrder
		orderErr error
		hasCall  bool
		callErr  error
		judge    stubJudge
		err      error
		want     bool
	}{
		{name: "uncertain transport error", order: &model.BillingOrder{Status: model.BillingStatusRunning}, err: errors.New("upstream timeout"), want: true},
		{name: "order lookup error", orderErr: errors.New("database unavailable"), err: errors.New("provider unavailable"), want: true},
		{name: "uncertain order", order: &model.BillingOrder{Status: model.BillingStatusUncertain}, err: errors.New("provider rejected"), want: true},
		{name: "successful billable call", order: &model.BillingOrder{Status: model.BillingStatusRunning}, hasCall: true, err: errors.New("provider rejected"), want: true},
		{name: "normal failed call", order: &model.BillingOrder{Status: model.BillingStatusRunning}, err: errors.New("provider rejected"), want: false},
		{name: "billable call lookup error", order: &model.BillingOrder{Status: model.BillingStatusRunning}, callErr: errors.New("database unavailable"), err: errors.New("provider rejected"), want: true},
		{name: "terminal upstream failure", order: &model.BillingOrder{Status: model.BillingStatusRunning}, judge: stubJudge{terminal: true}, err: errors.New("upstream generation timeout"), want: false},
		{name: "terminal upstream failure with successful call", order: &model.BillingOrder{Status: model.BillingStatusRunning}, judge: stubJudge{terminal: true}, hasCall: true, err: errors.New("upstream generation timeout"), want: true},
		{name: "image usage upstream http error", order: &model.BillingOrder{Status: model.BillingStatusRunning, BillingMode: "image_usage"}, judge: stubJudge{http: true}, err: errors.New("provider rejected"), want: true},
		{name: "image usage without upstream http error", order: &model.BillingOrder{Status: model.BillingStatusRunning, BillingMode: "image_usage"}, err: errors.New("provider rejected"), want: false},
		{name: "route dispatch uncertain", order: &model.BillingOrder{Status: model.BillingStatusRunning}, judge: stubJudge{route: true}, err: errors.New("provider rejected"), want: true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			repo := &stubRepo{order: tt.order, orderErr: tt.orderErr, hasCall: tt.hasCall, callErr: tt.callErr}
			credit := NewCredit(repo, tt.judge)
			if got := credit.BillingFailureRequiresReview("order-1", "task-1", tt.err); got != tt.want {
				t.Fatalf("BillingFailureRequiresReview = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestFailureUncertainTextMarkers 钉住「费用状态不确定」的文本标记表。
func TestFailureUncertainTextMarkers(t *testing.T) {
	markers := []string{
		"524",
		"timeout",
		"超时",
		"deadline exceeded",
		"context canceled",
		"connection reset",
		"unexpected eof",
		"broken pipe",
	}
	for _, marker := range markers {
		if !FailureUncertainText(errors.New("upstream " + marker + " happened")) {
			t.Fatalf("标记 %q 未命中", marker)
		}
		if !FailureUncertainText(errors.New(strings.ToUpper(marker))) {
			t.Fatalf("标记 %q 大写未命中", marker)
		}
	}
	if FailureUncertainText(errors.New("provider rejected the request")) {
		t.Fatal("普通失败文本不应命中")
	}
	if FailureUncertainText(nil) {
		t.Fatal("nil 错误不应命中")
	}
}

// TestBillingErrorTextRedactsUpstreamAddress 断言失败原因先脱敏再截断。
func TestBillingErrorTextRedactsUpstreamAddress(t *testing.T) {
	repo := &stubRepo{}
	credit := NewCredit(repo, stubJudge{})

	if err := credit.RefundBilling("order-1", "failed at https://provider.example.com/v1/chat"); err != nil {
		t.Fatalf("RefundBilling = %v, want nil", err)
	}
	if strings.Contains(repo.refunded, "provider.example.com") {
		t.Fatalf("失败原因未隐藏上游链接: %q", repo.refunded)
	}
	if !strings.Contains(repo.refunded, upstreamAddressLinkPlaceholder) {
		t.Fatalf("失败原因缺少链接占位符: %q", repo.refunded)
	}

	if err := credit.MarkBillingUncertain("order-1", "dial tcp 10.0.0.5:443 failed"); err != nil {
		t.Fatalf("MarkBillingUncertain = %v, want nil", err)
	}
	if strings.Contains(repo.uncertain, "10.0.0.5") {
		t.Fatalf("失败原因未隐藏上游地址: %q", repo.uncertain)
	}
	if !strings.Contains(repo.uncertain, upstreamAddressHostPlaceholder) {
		t.Fatalf("失败原因缺少地址占位符: %q", repo.uncertain)
	}

	long := strings.Repeat("错", billingErrorTextLimit+50)
	if err := credit.MarkBillingUncertain("order-1", long); err != nil {
		t.Fatalf("MarkBillingUncertain = %v, want nil", err)
	}
	if got := len([]rune(repo.uncertain)); got != billingErrorTextLimit+3 {
		t.Fatalf("失败原因长度 = %d, want %d", got, billingErrorTextLimit+3)
	}
}
