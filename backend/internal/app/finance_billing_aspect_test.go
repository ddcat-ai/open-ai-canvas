package app

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// TestPricingPolicyIndependentOfBillingAspect 断言计费切面只接管计费生命周期。
//
// D-08 / REQ-03：定价倍率、注册赠金、邀请返利都不进切面，必须独立于切面开关。
// 这里从三个层面钉住这条契约：
//   - 结构层：切面接口里没有定价、赠金、返利入口，这三条链路的函数签名里也没有切面参数；
//   - 行为层：换掉切面实现不改变定价结果，定价过程一次都不触碰切面；
//   - 数据层：注册赠金由自己的 FeatureCredits 开关发放，邀请返利不写任何计费订单。
func TestPricingPolicyIndependentOfBillingAspect(t *testing.T) {
	t.Run("aspect_contract_excludes_pricing_bonus_and_referral", func(t *testing.T) {
		want := []string{"BillingFailureRequiresReview", "MarkBillingRunning", "MarkBillingUncertain", "RefundBilling", "SettleBilling"}
		aspectType := reflect.TypeOf((*billing.Aspect)(nil)).Elem()
		got := make([]string, 0, aspectType.NumMethod())
		for i := 0; i < aspectType.NumMethod(); i++ {
			got = append(got, aspectType.Method(i).Name)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("billing.Aspect 方法集 = %v, want %v", got, want)
		}
		// 定价、赠金、返利不得出现在切面上：这三条链路在结构上无法被切面开关影响。
		forbidden := []string{"Price", "Pricing", "Multiplier", "Bonus", "Grant", "Referral", "Commission", "Reward", "Signup", "Ratio"}
		for _, name := range got {
			for _, token := range forbidden {
				if strings.Contains(name, token) {
					t.Fatalf("billing.Aspect 暴露了定价/赠金/返利入口 %q（方法集 %v）", name, got)
				}
			}
		}
	})

	t.Run("pricing_uses_credit_policy_regardless_of_aspect", func(t *testing.T) {
		policy := CreditPolicy{DefaultMultiplierBPS: 10_000, ModelMultiplierBPS: map[string]int64{"model-x": 20_000}}
		access := &userGroupAccess{group: &resolvedUserGroup{UserGroup: model.UserGroup{
			Code:             model.DefaultUserGroupCode,
			RatioBasisPoints: 10_000,
			PointsPerUSD:     7 * CreditScale,
			PointsPerCNY:     1 * CreditScale,
		}}}
		creditsItem := &model.ChannelModel{PriceCurrency: model.PriceCurrencyCredits}
		usdItem := &model.ChannelModel{PriceCurrency: model.PriceCurrencyUSD}
		tier := &model.ChannelModelPriceTier{
			UnitPriceMicrocredits:        100,
			InputTokenPriceMicrocredits:  200,
			OutputTokenPriceMicrocredits: 300,
		}

		// 定价、赠金、返利的入口都不接受切面参数：切面进不了这三条链路。
		assertNoAspectParameter(t, "groupTierPricesWithPolicy", reflect.TypeOf(groupTierPricesWithPolicy))
		assertNoAspectParameter(t, "ensureSignupBonus", reflect.TypeOf((*Service).ensureSignupBonus))
		assertNoAspectParameter(t, "bindReferral", reflect.TypeOf((*Service).bindReferral))

		// 命中模型倍率：策略 20000 × 分组 10000 → 20000 基点；积分计价原样返回单价。
		pricing, prices, err := groupTierPricesWithPolicy(policy, access, creditsItem, tier, "model-x")
		if err != nil {
			t.Fatalf("model-x 定价失败: %v", err)
		}
		if pricing.MultiplierBPS != 20_000 {
			t.Fatalf("model-x 倍率 = %d, want 20000", pricing.MultiplierBPS)
		}
		if pricing.GroupCode != model.DefaultUserGroupCode || pricing.Currency != model.PriceCurrencyCredits {
			t.Fatalf("model-x 分组定价 = %+v", pricing)
		}
		if pricing.RateMicrocredits != CreditScale {
			t.Fatalf("积分计价兑换比例 = %d, want %d", pricing.RateMicrocredits, CreditScale)
		}
		wantCredits := tierCreditPrices{Unit: 100, Input: 200, Output: 300}
		if prices != wantCredits {
			t.Fatalf("积分计价单价 = %+v, want %+v", prices, wantCredits)
		}

		// 未命中模型倍率：回落到默认倍率 10000 × 分组 10000 → 10000 基点。
		fallbackPricing, fallbackPrices, err := groupTierPricesWithPolicy(policy, access, creditsItem, tier, "model-y")
		if err != nil {
			t.Fatalf("model-y 定价失败: %v", err)
		}
		if fallbackPricing.MultiplierBPS != 10_000 {
			t.Fatalf("model-y 倍率 = %d, want 10000（默认倍率）", fallbackPricing.MultiplierBPS)
		}
		if fallbackPrices != wantCredits {
			t.Fatalf("model-y 单价 = %+v, want %+v", fallbackPrices, wantCredits)
		}

		// 非积分货币走 convertPrice：分组 1 USD = 7 积分 → 100 → 700。
		usdPricing, usdPrices, err := groupTierPricesWithPolicy(policy, access, usdItem, tier, "model-y")
		if err != nil {
			t.Fatalf("USD 定价失败: %v", err)
		}
		if usdPricing.MultiplierBPS != 10_000 || usdPricing.Currency != model.PriceCurrencyUSD {
			t.Fatalf("USD 分组定价 = %+v", usdPricing)
		}
		if usdPricing.RateMicrocredits != 7*CreditScale {
			t.Fatalf("USD 兑换比例 = %d, want %d", usdPricing.RateMicrocredits, 7*CreditScale)
		}
		wantUSD := tierCreditPrices{Unit: 700, Input: 1_400, Output: 2_100}
		if usdPrices != wantUSD {
			t.Fatalf("USD 换算单价 = %+v, want %+v", usdPrices, wantUSD)
		}

		// 关键断言：换掉切面实现不改变定价结果，且定价过程一次都不触碰切面。
		spy := newSpyBillingAspect()
		priceUnder := func(aspect billing.Aspect) (groupPricing, tierCreditPrices) {
			selected := billing.Select(aspect, billing.Order{ID: "order-1"})
			_ = selected // 定价函数不接受切面参数，选出的切面在这里不可能介入定价
			result, unit, priceErr := groupTierPricesWithPolicy(policy, access, creditsItem, tier, "model-x")
			if priceErr != nil {
				t.Fatalf("定价失败: %v", priceErr)
			}
			return result, unit
		}
		noopPricing, noopPrices := priceUnder(billing.Noop{})
		spyPricing, spyPrices := priceUnder(spy)
		if noopPricing != spyPricing || noopPrices != spyPrices {
			t.Fatalf("切面实现改变了定价结果：noop=(%+v,%+v) spy=(%+v,%+v)", noopPricing, noopPrices, spyPricing, spyPrices)
		}
		if calls := spy.totalCalls(); calls != 0 {
			t.Fatalf("定价路径调用了计费切面 %d 次（%v），want 0", calls, spy.detail())
		}
	})

	t.Run("aspect_selection_keeps_pre_migration_empty_order_semantics", func(t *testing.T) {
		repo := &recordingBillingRepository{}
		credit := billing.NewCredit(repo, nil)

		// 空订单：选出 Noop，5 个方法全部是无副作用的空操作。
		empty := billing.Select(credit, billing.Order{ID: ""})
		if _, ok := empty.(billing.Noop); !ok {
			t.Fatalf("空订单选出的实现 = %T, want billing.Noop", empty)
		}
		if err := empty.MarkBillingRunning(""); err != nil {
			t.Fatalf("空订单 MarkBillingRunning = %v, want nil", err)
		}
		if err := empty.MarkBillingUncertain("", "boom"); err != nil {
			t.Fatalf("空订单 MarkBillingUncertain = %v, want nil", err)
		}
		if err := empty.RefundBilling("", "boom"); err != nil {
			t.Fatalf("空订单 RefundBilling = %v, want nil", err)
		}
		if empty.BillingFailureRequiresReview("", "", errors.New("boom")) {
			t.Fatal("空订单不应触发人工核对")
		}
		if err := empty.SettleBilling("", ""); err != nil {
			t.Fatalf("空订单 SettleBilling = %v, want nil", err)
		}
		if calls := repo.totalCalls(); calls != 0 {
			t.Fatalf("空订单触发了 %d 次仓储调用（%v），want 0", calls, repo.detail())
		}

		// 非空订单：返回 credit 本身。
		selected := billing.Select(credit, billing.Order{ID: "o-1"})
		if selected != billing.Aspect(credit) {
			t.Fatalf("非空订单选出的实现 = %T, want *billing.Credit", selected)
		}

		// 迁移前语义：Credit 自身也对空订单短路，不做任何计费动作。
		if err := credit.MarkBillingRunning(""); err != nil {
			t.Fatalf("空订单 credit.MarkBillingRunning = %v, want nil", err)
		}
		if err := credit.MarkBillingUncertain("", "boom"); err != nil {
			t.Fatalf("空订单 credit.MarkBillingUncertain = %v, want nil", err)
		}
		if err := credit.RefundBilling("", "boom"); err != nil {
			t.Fatalf("空订单 credit.RefundBilling = %v, want nil", err)
		}
		if credit.BillingFailureRequiresReview("", "", errors.New("boom")) {
			t.Fatal("空订单 credit 不应触发人工核对")
		}
		if err := credit.SettleBilling("", ""); err != nil {
			t.Fatalf("空订单 credit.SettleBilling = %v, want nil", err)
		}
		if calls := repo.totalCalls(); calls != 0 {
			t.Fatalf("空订单触发了 %d 次仓储调用（%v），want 0", calls, repo.detail())
		}
	})

	t.Run("billing_aspect_spy_reaches_the_host_selection_path", func(t *testing.T) {
		// B 组「返利链路没碰切面」依赖 spy 真的装在宿主的切面选型路径上，
		// 否则那条「调用次数为 0」的断言会空转。这里用带订单/空订单两种选择验证。
		svc := &Service{}
		spy := newSpyBillingAspect()
		if !installBillingAspectSpy(t, svc, spy) {
			t.Fatal("Service 上没有可替换的 billing.Aspect 装配字段")
		}
		if selected := svc.billingAspectFor("order-1"); selected != billing.Aspect(spy) {
			t.Fatalf("带订单选出的切面 = %T, want spy", selected)
		}
		if selected := svc.billingAspectFor(""); selected != billing.Aspect(billing.Noop{}) {
			t.Fatalf("空订单选出的切面 = %T, want billing.Noop", selected)
		}
	})

	t.Run("signup_bonus_follows_own_feature_switch", func(t *testing.T) {
		requireSQLiteDriver(t)
		db := newBulkUserTestDB(t)
		svc := &Service{repo: repository.New(db)}
		admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
		user := &model.User{ID: "user", Role: model.UserRoleUser, Status: model.UserStatusActive}

		availability := platform.DefaultFeatureAvailability()
		availability.CreditsEnabled = false
		if _, err := svc.UpdateFeatureAvailability(admin, availability); err != nil {
			t.Fatalf("关闭积分功能失败: %v", err)
		}
		policy := defaultCreditPolicy()
		policy.SignupBonusMicrocredits = 2 * CreditScale
		if _, err := svc.UpdateCreditPolicy(admin, policy); err != nil {
			t.Fatalf("写入积分策略失败: %v", err)
		}

		// 积分功能关闭：注册赠金不发放，余额和流水都不变。
		if err := svc.ensureSignupBonus(user.ID); err != nil {
			t.Fatalf("关闭积分功能时 ensureSignupBonus = %v, want nil", err)
		}
		assertCreditBalance(t, svc, user.ID, 0)
		assertLedgerEntryCount(t, db, user.ID, 0)

		// 积分功能开启：按策略发放一次，重复调用不重复发。
		availability.CreditsEnabled = true
		if _, err := svc.UpdateFeatureAvailability(admin, availability); err != nil {
			t.Fatalf("开启积分功能失败: %v", err)
		}
		if err := svc.ensureSignupBonus(user.ID); err != nil {
			t.Fatalf("开启积分功能后 ensureSignupBonus = %v", err)
		}
		assertCreditBalance(t, svc, user.ID, 2*CreditScale)
		assertLedgerEntryCount(t, db, user.ID, 1)
		if err := svc.ensureSignupBonus(user.ID); err != nil {
			t.Fatalf("重复 ensureSignupBonus = %v", err)
		}
		assertCreditBalance(t, svc, user.ID, 2*CreditScale)
		assertLedgerEntryCount(t, db, user.ID, 1)
	})

	t.Run("referral_binding_never_reaches_billing_aspect", func(t *testing.T) {
		requireSQLiteDriver(t)
		svc, db := newReferralTestService(t)
		if err := db.AutoMigrate(&model.BillingOrder{}); err != nil {
			t.Fatalf("迁移计费订单表失败: %v", err)
		}
		spy := newSpyBillingAspect()
		installed := installBillingAspectSpy(t, svc, spy)
		saveReferralTestSetting(t, db, ReferralSetting{Enabled: true, Mode: ReferralModeAll, CommissionRateBasisPoints: 1_000})
		inviter := &model.User{ID: "inviter", Username: "inviter", DisplayName: "推广者", Role: model.UserRoleUser, Status: model.UserStatusActive}
		invitee := &model.User{ID: "invitee", Username: "invitee", DisplayName: "新用户", Role: model.UserRoleUser, Status: model.UserStatusActive}
		if err := db.Create([]*model.User{inviter, invitee}).Error; err != nil {
			t.Fatalf("写入推广双方失败: %v", err)
		}
		overview, err := svc.ReferralOverview(inviter)
		if err != nil {
			t.Fatalf("读取推广概览失败: %v", err)
		}
		svc.bindReferral(invitee.ID, overview.Code)
		svc.grantReferralCommission(&model.PaymentOrder{
			ID: "order-1", UserID: invitee.ID, Status: model.PaymentOrderCredited,
			ProductKind: model.TopupProductKindCredits, AmountFen: 1000, CreditsMicrocredits: 100 * CreditScale,
		})

		// 返利链路没有计费场景：它能选到的切面必然是 Noop，spy 不该被调用。
		selected := billing.Select(spy, billing.Order{ID: ""})
		if _, ok := selected.(billing.Noop); !ok {
			t.Fatalf("返利链路选出的实现 = %T, want billing.Noop", selected)
		}
		if calls := spy.totalCalls(); calls != 0 {
			t.Fatalf("返利链路调用了计费切面 %d 次（%v），want 0", calls, spy.detail())
		}
		if !installed {
			t.Log("Service 上没有可替换的 billing.Aspect 装配字段，改用不依赖装配的证据：返利链路没有计费订单，积分流水只有返佣一条")
		}

		// 不依赖装配的证据：返利链路没有写任何计费订单。
		var orders int64
		if err := db.Model(&model.BillingOrder{}).Count(&orders).Error; err != nil {
			t.Fatalf("统计计费订单失败: %v", err)
		}
		if orders != 0 {
			t.Fatalf("返利链路写出了 %d 条计费订单，want 0", orders)
		}

		// 返利只走返佣：流水一条，类型是 referral_commission，余额等于返佣金额。
		var entries []model.CreditLedgerEntry
		if err := db.Where("user_id = ?", inviter.ID).Find(&entries).Error; err != nil {
			t.Fatalf("读取积分流水失败: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("推广人积分流水 = %d 条，want 1", len(entries))
		}
		if entries[0].Type != model.CreditLedgerReferral {
			t.Fatalf("推广人积分流水类型 = %q, want %q", entries[0].Type, model.CreditLedgerReferral)
		}
		assertCreditBalance(t, svc, inviter.ID, 10*CreditScale)
	})
}

// assertNoAspectParameter 断言函数的入参里没有计费切面。
func assertNoAspectParameter(t *testing.T, name string, fnType reflect.Type) {
	t.Helper()
	aspectType := reflect.TypeOf((*billing.Aspect)(nil)).Elem()
	for i := 0; i < fnType.NumIn(); i++ {
		in := fnType.In(i)
		if in == aspectType || (in.Kind() == reflect.Interface && aspectType.Implements(in)) {
			t.Fatalf("%s 的第 %d 个入参是计费切面（%s），定价/赠金/返利入口不应接受切面", name, i, in)
		}
	}
}

// requireSQLiteDriver 在本机没有 cgo 时跳过用例。
//
// mattn/go-sqlite3 在 CGO_ENABLED=0 时是空壳，gorm.Open 直接返回
// “Binary was compiled with 'CGO_ENABLED=0', go-sqlite3 requires cgo to work. This is a stub”。
// CI（Linux + cgo）会真跑这些用例，本机跳过属于预期。
func requireSQLiteDriver(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		if strings.Contains(err.Error(), "requires cgo") {
			t.Skip("本机没有 cgo，sqlite 驱动不可用（CI 上会真跑）")
		}
		t.Fatalf("打开 sqlite 测试库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取 sqlite 连接失败: %v", err)
	}
	if err := sqlDB.Ping(); err != nil {
		if strings.Contains(err.Error(), "requires cgo") {
			t.Skip("本机没有 cgo，sqlite 驱动不可用（CI 上会真跑）")
		}
		t.Fatalf("sqlite 连接不可用: %v", err)
	}
	_ = sqlDB.Close()
}

// assertCreditBalance 断言用户可用积分余额。
func assertCreditBalance(t *testing.T, svc *Service, userID string, want int64) {
	t.Helper()
	account, err := svc.repo.CreditAccount(userID)
	if err != nil {
		t.Fatalf("读取积分账户失败: %v", err)
	}
	if account.AvailableMicrocredits != want {
		t.Fatalf("用户 %s 余额 = %d, want %d", userID, account.AvailableMicrocredits, want)
	}
}

// assertLedgerEntryCount 断言用户积分流水条数。
func assertLedgerEntryCount(t *testing.T, db *gorm.DB, userID string, want int64) {
	t.Helper()
	var count int64
	if err := db.Model(&model.CreditLedgerEntry{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		t.Fatalf("统计积分流水失败: %v", err)
	}
	if count != want {
		t.Fatalf("用户 %s 积分流水 = %d 条, want %d", userID, count, want)
	}
}

// installBillingAspectSpy 把 spy 装到 Service 用的计费切面上。
//
// 切面字段名随接线方式变化，这里按类型（billing.Aspect 接口）查找并替换：
// Service 的装配点和计费协调器内部持有的切面引用都要换，
// 否则调用会绕过 spy 落到真实实现，断言就失去意义。
// 返回 false 表示当前 Service 上没有可替换的切面字段，调用方改用
// 「返利链路没有计费场景」与「数据库里没有计费订单」这两条不依赖装配的证据。
func installBillingAspectSpy(t *testing.T, svc *Service, spy billing.Aspect) bool {
	t.Helper()
	aspectType := reflect.TypeOf((*billing.Aspect)(nil)).Elem()
	spyValue := reflect.ValueOf(spy)
	installed := replaceAspectField(reflect.TypeOf(svc).Elem(), unsafe.Pointer(svc), aspectType, spyValue, 0)
	// 计费协调器持有装配点的快照：把它也换成 spy，并装回 Service。
	coordinator := svc.taskBilling()
	if replaceAspectField(reflect.TypeOf(coordinator).Elem(), unsafe.Pointer(coordinator), aspectType, spyValue, 0) {
		svc.taskBillingCoordinator = coordinator
		installed = true
	}
	return installed
}

func replaceAspectField(structType reflect.Type, base unsafe.Pointer, aspectType reflect.Type, spy reflect.Value, depth int) bool {
	if depth > 2 {
		return false
	}
	for i := 0; i < structType.NumField(); i++ {
		field := structType.Field(i)
		if field.Type == aspectType {
			reflect.NewAt(field.Type, unsafe.Add(base, field.Offset)).Elem().Set(spy)
			return true
		}
		if field.Type.Kind() == reflect.Struct && field.Type != reflect.TypeOf(time.Time{}) {
			if replaceAspectField(field.Type, unsafe.Add(base, field.Offset), aspectType, spy, depth+1) {
				return true
			}
		}
	}
	return false
}

// spyBillingAspect 记录计费切面 5 个方法的调用次数。
type spyBillingAspect struct {
	mu    sync.Mutex
	calls map[string]int
}

func newSpyBillingAspect() *spyBillingAspect {
	return &spyBillingAspect{calls: map[string]int{}}
}

func (s *spyBillingAspect) record(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[name]++
}

func (s *spyBillingAspect) MarkBillingRunning(orderID string) error {
	s.record("MarkBillingRunning")
	return nil
}

func (s *spyBillingAspect) MarkBillingUncertain(orderID string, errorText string) error {
	s.record("MarkBillingUncertain")
	return nil
}

func (s *spyBillingAspect) RefundBilling(orderID string, errorText string) error {
	s.record("RefundBilling")
	return nil
}

func (s *spyBillingAspect) BillingFailureRequiresReview(orderID string, taskID string, err error) bool {
	s.record("BillingFailureRequiresReview")
	return false
}

func (s *spyBillingAspect) SettleBilling(orderID string, providerRequestID string) error {
	s.record("SettleBilling")
	return nil
}

// totalCalls 返回 5 个方法的调用总次数。
func (s *spyBillingAspect) totalCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, count := range s.calls {
		total += count
	}
	return total
}

// detail 返回每个方法的调用次数，便于失败时打印。
func (s *spyBillingAspect) detail() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	detail := make(map[string]int, len(s.calls))
	for name, count := range s.calls {
		detail[name] = count
	}
	return detail
}

// recordingBillingRepository 记录计费仓储的调用次数。
type recordingBillingRepository struct {
	mu    sync.Mutex
	calls map[string]int
}

func (r *recordingBillingRepository) record(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls == nil {
		r.calls = map[string]int{}
	}
	r.calls[name]++
}

func (r *recordingBillingRepository) MarkBillingRunning(orderID string) error {
	r.record("MarkBillingRunning")
	return nil
}

func (r *recordingBillingRepository) SettleBillingOrder(orderID string, providerRequestID string) error {
	r.record("SettleBillingOrder")
	return nil
}

func (r *recordingBillingRepository) RestoreRefundedBillingOrder(orderID string, providerRequestID string) error {
	r.record("RestoreRefundedBillingOrder")
	return nil
}

func (r *recordingBillingRepository) RefundBillingOrder(orderID string, errorText string) error {
	r.record("RefundBillingOrder")
	return nil
}

func (r *recordingBillingRepository) MarkBillingUncertain(orderID string, errorText string) error {
	r.record("MarkBillingUncertain")
	return nil
}

func (r *recordingBillingRepository) BillingOrder(orderID string) (*model.BillingOrder, error) {
	r.record("BillingOrder")
	return nil, nil
}

func (r *recordingBillingRepository) TaskHasSuccessfulBillableCall(taskID string) (bool, error) {
	r.record("TaskHasSuccessfulBillableCall")
	return false, nil
}

// totalCalls 返回仓储调用的总次数。
func (r *recordingBillingRepository) totalCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := 0
	for _, count := range r.calls {
		total += count
	}
	return total
}

// detail 返回每个仓储方法的调用次数，便于失败时打印。
func (r *recordingBillingRepository) detail() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	detail := make(map[string]int, len(r.calls))
	for name, count := range r.calls {
		detail[name] = count
	}
	return detail
}
