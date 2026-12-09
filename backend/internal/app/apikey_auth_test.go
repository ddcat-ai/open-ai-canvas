package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

// newAPIKeyAuthTestService 构造只迁移本用例所需表的 service。
// 用纯 Go 的 sqlite 驱动（modernc），本机没有 cgo 时同样能真跑。
func newAPIKeyAuthTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: "file:" + newID() + "?mode=memory&cache=shared"}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取测试库连接失败：%v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	if err := db.AutoMigrate(&model.SystemSetting{}, &model.User{}, &model.ModelChannel{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatalf("迁移测试表失败：%v", err)
	}
	return &Service{repo: repository.New(db)}, db
}

func mustNewAPIKey(t *testing.T) string {
	t.Helper()
	rawKey, err := NewAPIKey()
	if err != nil {
		t.Fatalf("生成 Key 失败：%v", err)
	}
	if !strings.HasPrefix(rawKey, APIKeyPrefix) {
		t.Fatalf("Key 缺少 %q 前缀：%q", APIKeyPrefix, rawKey)
	}
	return rawKey
}

// TestAPIKeyAuthStoresOnlyHash 断言编码后的配置只有哈希。
// 反例：若实现把明文写进配置，或用可逆编码代替哈希，本用例会失败。
func TestAPIKeyAuthStoresOnlyHash(t *testing.T) {
	rawKey := mustNewAPIKey(t)
	stored, err := encodeAPIKeyAuthSetting(APIKeyAuthSetting{
		Enabled: true,
		Keys:    []APIKeyAuthGrant{{KeyHash: APIKeyHash(rawKey), UserID: "user-1", Enabled: true}},
	})
	if err != nil {
		t.Fatalf("编码配置失败：%v", err)
	}
	if strings.Contains(stored, rawKey) {
		t.Fatal("存储内容包含明文 Key")
	}
	if stored == rawKey {
		t.Fatal("存储内容等于明文 Key")
	}
	if !strings.Contains(stored, APIKeyHash(rawKey)) {
		t.Fatalf("存储内容缺少哈希形态：%s", stored)
	}
	// 哈希必须与 session token 的先例一致：sha256 + hex。
	sum := sha256.Sum256([]byte(rawKey))
	if want := hex.EncodeToString(sum[:]); APIKeyHash(rawKey) != want {
		t.Fatalf("哈希形态与 sha256+hex 先例不一致：got=%s want=%s", APIKeyHash(rawKey), want)
	}
}

// TestAPIKeyAuthPersistsOnlyHash 断言签发后落库内容只有哈希。
func TestAPIKeyAuthPersistsOnlyHash(t *testing.T) {
	svc, db := newAPIKeyAuthTestService(t)
	actor := &model.User{ID: "admin-1", Username: "admin-1", DisplayName: "管理员", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(actor).Error; err != nil {
		t.Fatalf("写入管理员失败：%v", err)
	}
	if err := db.Create(&model.User{ID: "user-1", Username: "u1", DisplayName: "使用者", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatalf("写入用户失败：%v", err)
	}
	issued, err := svc.AdminIssueAPIKey(actor, "user-1", "回归", nil, 0)
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}
	var record model.SystemSetting
	if err := db.First(&record, "key = ?", apiKeyAuthSettingKey).Error; err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if strings.Contains(record.ValueJSON, issued.Plaintext) {
		t.Fatalf("落库内容包含明文 Key：%s", record.ValueJSON)
	}
	if !strings.Contains(record.ValueJSON, APIKeyHash(issued.Plaintext)) {
		t.Fatalf("落库内容缺少哈希：%s", record.ValueJSON)
	}
}

// TestAPIKeyAuthVerifiesWithConstantTimeCompare 断言正确 Key 通过、错误 Key 失败，
// 且不同失败原因返回同一句错误，不泄漏「哪个字段错」。
// 反例：若实现用 == 提前返回，或为不同失败原因返回不同文案，本用例会失败。
func TestAPIKeyAuthVerifiesWithConstantTimeCompare(t *testing.T) {
	rawKey := mustNewAPIKey(t)
	otherKey := mustNewAPIKey(t)
	disabledKey := mustNewAPIKey(t)
	setting := APIKeyAuthSetting{
		Enabled: true,
		Keys: []APIKeyAuthGrant{
			{KeyHash: APIKeyHash(rawKey), UserID: "user-1", Enabled: true},
			{KeyHash: APIKeyHash(disabledKey), UserID: "user-2", Enabled: false},
		},
	}

	grant, enabled, err := verifyAPIKeyInSetting(setting, rawKey)
	if err != nil || !enabled || grant.UserID != "user-1" {
		t.Fatalf("正确 Key 应通过：userID=%q enabled=%v err=%v", grant.UserID, enabled, err)
	}

	_, enabled, unknownErr := verifyAPIKeyInSetting(setting, otherKey)
	if unknownErr == nil || enabled {
		t.Fatalf("未知 Key 应失败：enabled=%v err=%v", enabled, unknownErr)
	}
	_, enabled, disabledErr := verifyAPIKeyInSetting(setting, disabledKey)
	if disabledErr == nil || enabled {
		t.Fatalf("已停用 Key 应失败：enabled=%v err=%v", enabled, disabledErr)
	}
	if unknownErr.Error() != disabledErr.Error() {
		t.Fatalf("不同失败原因泄漏了差异：unknown=%q disabled=%q", unknownErr, disabledErr)
	}
	if strings.Contains(unknownErr.Error(), rawKey) || strings.Contains(unknownErr.Error(), otherKey) {
		t.Fatalf("错误文案泄漏了 Key：%q", unknownErr)
	}
}

// TestAPIKeyAuthDisabledByDefault 断言未配置启用位时通道关闭：Bearer 头不生效。
func TestAPIKeyAuthDisabledByDefault(t *testing.T) {
	rawKey := mustNewAPIKey(t)
	// 完全未配置。
	setting, err := parseAPIKeyAuthSetting("")
	if err != nil {
		t.Fatalf("解析空配置失败：%v", err)
	}
	if setting.Enabled {
		t.Fatal("空配置不应默认开启")
	}
	if _, enabled, err := verifyAPIKeyInSetting(setting, rawKey); err != nil || enabled {
		t.Fatalf("未配置时必须关闭：enabled=%v err=%v", enabled, err)
	}
	if apiKeyAuthChannelEnabled(setting, "channel-1") {
		t.Fatal("未配置时渠道位必须关闭")
	}
	// 配了 Key 但没开总开关：仍必须关闭，且不校验 Key。
	closed := APIKeyAuthSetting{Keys: []APIKeyAuthGrant{{KeyHash: APIKeyHash(rawKey), UserID: "user-1", Enabled: true}}}
	if _, enabled, err := verifyAPIKeyInSetting(closed, rawKey); err != nil || enabled {
		t.Fatalf("总开关关闭时必须关闭：enabled=%v err=%v", enabled, err)
	}
	if apiKeyAuthChannelEnabled(closed, "channel-1") {
		t.Fatal("总开关关闭时渠道位必须关闭")
	}
}

// TestAPIKeyAuthDisabledByDefaultInStorage 断言库里没有配置时服务层同样关闭。
func TestAPIKeyAuthDisabledByDefaultInStorage(t *testing.T) {
	svc, _ := newAPIKeyAuthTestService(t)
	rawKey := mustNewAPIKey(t)
	if _, enabled, err := svc.VerifyAPIKey(rawKey); err != nil || enabled {
		t.Fatalf("未配置时 VerifyAPIKey 必须返回 enabled=false：enabled=%v err=%v", enabled, err)
	}
	if svc.APIKeyAuthChannelEnabled("channel-1") {
		t.Fatal("未配置时渠道位必须关闭")
	}
}

// TestAPIKeyAuthEnabledAndChannelScoped 断言启用后正确 Key 可用，且按渠道位判定。
func TestAPIKeyAuthEnabledAndChannelScoped(t *testing.T) {
	rawKey := mustNewAPIKey(t)
	setting := APIKeyAuthSetting{
		Enabled:  true,
		Channels: map[string]bool{"channel-1": true},
		Keys:     []APIKeyAuthGrant{{KeyHash: APIKeyHash(rawKey), UserID: "user-1", Enabled: true}},
	}
	grant, enabled, err := verifyAPIKeyInSetting(setting, rawKey)
	if err != nil || !enabled || grant.UserID != "user-1" {
		t.Fatalf("启用后正确 Key 应通过：userID=%q enabled=%v err=%v", grant.UserID, enabled, err)
	}
	if !apiKeyAuthChannelEnabled(setting, "channel-1") {
		t.Fatal("已开启的渠道位应通过")
	}
	if apiKeyAuthChannelEnabled(setting, "channel-2") {
		t.Fatal("未列出的渠道必须失败关闭")
	}
	if apiKeyAuthChannelEnabled(setting, "") {
		t.Fatal("空渠道 ID 必须失败关闭")
	}
}

// TestAPIKeyAuthEnabledInStorage 断言配置落库后服务层按渠道位放行，并拒绝已停用账号。
func TestAPIKeyAuthEnabledInStorage(t *testing.T) {
	svc, db := newAPIKeyAuthTestService(t)
	rawKey := mustNewAPIKey(t)
	if err := db.Create(&model.User{ID: "user-1", Username: "u1", Status: model.UserStatusActive}).Error; err != nil {
		t.Fatalf("写入用户失败：%v", err)
	}
	encoded, err := encodeAPIKeyAuthSetting(APIKeyAuthSetting{
		Enabled:  true,
		Channels: map[string]bool{"channel-1": true},
		Keys:     []APIKeyAuthGrant{{KeyHash: APIKeyHash(rawKey), UserID: "user-1", Enabled: true}},
	})
	if err != nil {
		t.Fatalf("编码配置失败：%v", err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: apiKeyAuthSettingKey, ValueJSON: encoded}); err != nil {
		t.Fatalf("写入配置失败：%v", err)
	}
	if !svc.APIKeyAuthChannelEnabled("channel-1") {
		t.Fatal("已开启的渠道位应通过")
	}
	if svc.APIKeyAuthChannelEnabled("channel-2") {
		t.Fatal("未列出的渠道必须失败关闭")
	}
	user, err := svc.APIKeyAuthUser(context.Background(), rawKey, "channel-1")
	if err != nil || user == nil || user.ID != "user-1" {
		t.Fatalf("启用后应解析出用户：user=%+v err=%v", user, err)
	}
	// 已停用账号不得凭 Key 进入代理。
	if err := db.Model(&model.User{}).Where("id = ?", "user-1").Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatalf("停用账号失败：%v", err)
	}
	if _, err := svc.APIKeyAuthUser(context.Background(), rawKey, "channel-1"); err == nil {
		t.Fatal("已停用账号必须被拒绝")
	}
}

// TestAPIKeyAdminManageIssueAndRevoke 覆盖管理面三件事：签发、列出、吊销。
// 断言：签发响应带明文而落库只有哈希；列表响应既没有明文也没有哈希；
// 吊销后这把 Key 不再能通过鉴权；绑定渠道与频次上限在 app 层判定；审计载荷同样不带明文与哈希。
func TestAPIKeyAdminManageIssueAndRevoke(t *testing.T) {
	svc, db := newAPIKeyAuthTestService(t)
	actor := &model.User{ID: "admin-1", Username: "admin-1", DisplayName: "管理员", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(actor).Error; err != nil {
		t.Fatalf("写入管理员失败：%v", err)
	}
	if err := db.Create(&model.User{ID: "user-1", Username: "u1", DisplayName: "使用者", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatalf("写入用户失败：%v", err)
	}
	if err := db.Create(&model.ModelChannel{ID: "channel-1", Name: "系统渠道", Scope: model.ChannelScopeSystem, Enabled: true}).Error; err != nil {
		t.Fatalf("写入系统渠道失败：%v", err)
	}

	issued, err := svc.AdminIssueAPIKey(actor, "user-1", "回归用 Key", []string{"channel-1"}, 0)
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}
	if !strings.HasPrefix(issued.Plaintext, APIKeyPrefix) {
		t.Fatalf("签发响应必须带明文：%+v", issued)
	}
	if issued.Item.ID == "" || issued.Item.UserID != "user-1" {
		t.Fatalf("签发响应缺少元数据：%+v", issued.Item)
	}
	if len(issued.Item.Channels) != 1 || issued.Item.Channels[0] != "channel-1" {
		t.Fatalf("签发响应缺少绑定渠道：%+v", issued.Item)
	}

	// 落库只有哈希。
	var record model.SystemSetting
	if err := db.First(&record, "key = ?", apiKeyAuthSettingKey).Error; err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if strings.Contains(record.ValueJSON, issued.Plaintext) {
		t.Fatalf("落库内容包含明文 Key：%s", record.ValueJSON)
	}
	if !strings.Contains(record.ValueJSON, APIKeyHash(issued.Plaintext)) {
		t.Fatalf("落库内容缺少哈希：%s", record.ValueJSON)
	}

	// 列表响应既没有明文也没有哈希。
	list, err := svc.AdminListAPIKeys(actor)
	if err != nil {
		t.Fatalf("列出 Key 失败：%v", err)
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		t.Fatalf("编码列表失败：%v", err)
	}
	if strings.Contains(string(encoded), issued.Plaintext) {
		t.Fatalf("列表响应包含明文 Key：%s", encoded)
	}
	if strings.Contains(string(encoded), APIKeyHash(issued.Plaintext)) {
		t.Fatalf("列表响应包含哈希：%s", encoded)
	}
	if len(list.Keys) != 1 || list.Keys[0].ID != issued.Item.ID || !list.Keys[0].Enabled {
		t.Fatalf("列表内容不符合预期：%+v", list.Keys)
	}

	// 鉴权放行，且绑定之外的渠道失败关闭。
	// 通道默认关闭：只有显式打开总开关与渠道位之后，Bearer 头才生效。
	if err := svc.AdminSetAPIKeyAuthEnabled(actor, true); err != nil {
		t.Fatalf("打开通道总开关失败：%v", err)
	}
	if err := svc.AdminSetAPIKeyChannelEnabled(actor, "channel-1", true); err != nil {
		t.Fatalf("打开渠道开关失败：%v", err)
	}
	user, err := svc.APIKeyAuthUser(context.Background(), issued.Plaintext, "channel-1")
	if err != nil || user == nil || user.ID != "user-1" {
		t.Fatalf("绑定渠道内应解析出用户：user=%+v err=%v", user, err)
	}
	if _, err := svc.APIKeyAuthUser(context.Background(), issued.Plaintext, "channel-2"); err == nil {
		t.Fatal("未绑定的渠道必须被拒绝")
	}

	// 吊销后这把 Key 不再能通过鉴权。
	if err := svc.AdminRevokeAPIKey(actor, issued.Item.ID); err != nil {
		t.Fatalf("吊销失败：%v", err)
	}
	if _, err := svc.APIKeyAuthUser(context.Background(), issued.Plaintext, "channel-1"); err == nil {
		t.Fatal("已吊销的 Key 必须被拒绝")
	}
	list, err = svc.AdminListAPIKeys(actor)
	if err != nil {
		t.Fatalf("吊销后列出 Key 失败：%v", err)
	}
	if len(list.Keys) != 1 || list.Keys[0].Enabled {
		t.Fatalf("已吊销的 Key 必须显示为不可用：%+v", list.Keys)
	}
	if err := svc.AdminRevokeAPIKey(actor, "key_not_exist"); err == nil {
		t.Fatal("吊销不存在的 Key 必须报错")
	}

	// 审计载荷不带明文与哈希。
	var audits []model.AdminAuditEvent
	if err := db.Find(&audits).Error; err != nil {
		t.Fatalf("读取审计失败：%v", err)
	}
	if len(audits) < 2 {
		t.Fatalf("签发与吊销必须写审计：%+v", audits)
	}
	for _, audit := range audits {
		if strings.Contains(audit.MetadataJSON, issued.Plaintext) || strings.Contains(audit.Summary, issued.Plaintext) {
			t.Fatalf("审计泄漏了明文：%+v", audit)
		}
		if strings.Contains(audit.MetadataJSON, APIKeyHash(issued.Plaintext)) {
			t.Fatalf("审计泄漏了哈希：%+v", audit)
		}
	}
}

// TestAPIKeyAdminManageEnforcesPerKeyRateLimit 断言每把 Key 的频次上限在 app 层判定，
// 且沿用既有协调面，不另立限流器。
func TestAPIKeyAdminManageEnforcesPerKeyRateLimit(t *testing.T) {
	svc, db := newAPIKeyAuthTestService(t)
	actor := &model.User{ID: "admin-1", Username: "admin-1", DisplayName: "管理员", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	if err := db.Create(actor).Error; err != nil {
		t.Fatalf("写入管理员失败：%v", err)
	}
	if err := db.Create(&model.User{ID: "user-1", Username: "u1", DisplayName: "使用者", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatalf("写入用户失败：%v", err)
	}
	issued, err := svc.AdminIssueAPIKey(actor, "user-1", "限频 Key", nil, 1)
	if err != nil {
		t.Fatalf("签发失败：%v", err)
	}
	if err := svc.AdminSetAPIKeyAuthEnabled(actor, true); err != nil {
		t.Fatalf("打开通道总开关失败：%v", err)
	}
	aspect := &countingRateLimitAspect{}
	svc.SetRateLimitAspect(aspect)
	if _, err := svc.APIKeyAuthUser(context.Background(), issued.Plaintext, "channel-1"); err != nil {
		t.Fatalf("首次调用应放行：%v", err)
	}
	if _, err := svc.APIKeyAuthUser(context.Background(), issued.Plaintext, "channel-1"); err == nil {
		t.Fatal("超过频次上限必须被拒绝")
	}
	if aspect.calls() != 2 {
		t.Fatalf("频次判定必须走既有协调面：calls=%d", aspect.calls())
	}
}

// countingRateLimitAspect 是测试用的限流切面：按 key 计数，放行到上限为止。
type countingRateLimitAspect struct {
	mu     sync.Mutex
	counts map[string]int
}

func (a *countingRateLimitAspect) AllowRequest(_ context.Context, key string, limit int, _ time.Duration) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.counts == nil {
		a.counts = map[string]int{}
	}
	a.counts[key]++
	return a.counts[key] <= limit, nil
}

func (a *countingRateLimitAspect) RequestRetryAfter(context.Context, string, time.Duration) time.Duration {
	return 0
}

func (a *countingRateLimitAspect) calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	total := 0
	for _, count := range a.counts {
		total += count
	}
	return total
}

// TestAPIKeyAuthUsesConstantTimeCompare 用语法树守住「常量时间比较」这条实现约束。
// 行为断言无法区分 subtle.ConstantTimeCompare 与 ==，因此这里直接检查实现：
// 校验路径必须调用 subtle.ConstantTimeCompare，且不得用 == / != 直接比较哈希。
// 反例：若实现改成 `grant.KeyHash == candidate` 提前返回，本用例会失败。
func TestAPIKeyAuthUsesConstantTimeCompare(t *testing.T) {
	parsed, err := parser.ParseFile(token.NewFileSet(), "apikey_auth.go", nil, 0)
	if err != nil {
		t.Fatalf("解析 apikey_auth.go 失败：%v", err)
	}
	var verify *ast.FuncDecl
	for _, decl := range parsed.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "verifyAPIKeyInSetting" {
			verify = fn
			break
		}
	}
	if verify == nil || verify.Body == nil {
		t.Fatal("找不到 verifyAPIKeyInSetting")
	}
	constantTime := false
	directHashCompare := false
	ast.Inspect(verify.Body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CallExpr:
			if selector, ok := typed.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "subtle" && selector.Sel.Name == "ConstantTimeCompare" {
					constantTime = true
				}
			}
		case *ast.BinaryExpr:
			if typed.Op != token.EQL && typed.Op != token.NEQ {
				return true
			}
			// 只看直接操作数：`subtle.ConstantTimeCompare([]byte(grant.KeyHash), ...) != 1`
			// 里的 KeyHash 在调用实参内，不算直接比较。
			if isKeyHashRef(typed.X) || isKeyHashRef(typed.Y) {
				directHashCompare = true
			}
		}
		return true
	})
	if !constantTime {
		t.Fatal("verifyAPIKeyInSetting 必须使用 subtle.ConstantTimeCompare 比较哈希")
	}
	if directHashCompare {
		t.Fatal("verifyAPIKeyInSetting 不得用 == / != 直接比较 KeyHash")
	}
	// 落库字段必须来自 APIKeyHash(...)。
	assignsHash := false
	ast.Inspect(parsed, func(node ast.Node) bool {
		composite, ok := node.(*ast.CompositeLit)
		if !ok || composite.Type == nil {
			return true
		}
		ident, ok := composite.Type.(*ast.Ident)
		if !ok || ident.Name != "APIKeyAuthGrant" {
			return true
		}
		for _, element := range composite.Elts {
			kv, ok := element.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok || key.Name != "KeyHash" {
				continue
			}
			if call, ok := kv.Value.(*ast.CallExpr); ok {
				if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "APIKeyHash" {
					assignsHash = true
				}
			}
		}
		return true
	})
	if !assignsHash {
		t.Fatal("APIKeyAuthGrant.KeyHash 必须由 APIKeyHash(...) 赋值")
	}
}

func isKeyHashRef(expr ast.Expr) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	return ok && selector.Sel.Name == "KeyHash"
}

// TestAPIKeyAuthRejectsMalformedKeys 断言空、缺前缀、过短、超长与含空格的 Key 都失败且不 panic。
func TestAPIKeyAuthRejectsMalformedKeys(t *testing.T) {
	rawKey := mustNewAPIKey(t)
	setting := APIKeyAuthSetting{
		Enabled: true,
		Keys:    []APIKeyAuthGrant{{KeyHash: APIKeyHash(rawKey), UserID: "user-1", Enabled: true}},
	}
	cases := map[string]string{
		"空串":         "",
		"只有前缀":       APIKeyPrefix,
		"过短":         APIKeyPrefix + strings.Repeat("a", apiKeyMinSecretLength-1),
		"超长":         APIKeyPrefix + strings.Repeat("a", apiKeyMaxLength),
		"含空格":        APIKeyPrefix + strings.Repeat("a", apiKeyMinSecretLength) + " tail",
		"含换行":        APIKeyPrefix + strings.Repeat("a", apiKeyMinSecretLength) + "\n",
		"缺前缀":        strings.TrimPrefix(rawKey, APIKeyPrefix),
		"非 ASCII 字符": APIKeyPrefix + strings.Repeat("a", apiKeyMinSecretLength-1) + "密",
	}
	for name, candidate := range cases {
		if _, enabled, err := verifyAPIKeyInSetting(setting, candidate); err == nil || enabled {
			t.Fatalf("%s 应被拒绝：candidate=%q enabled=%v err=%v", name, candidate, enabled, err)
		}
		if validAPIKeyFormat(candidate) {
			t.Fatalf("%s 的形状校验应失败：candidate=%q", name, candidate)
		}
	}
	if !validAPIKeyFormat(rawKey) {
		t.Fatalf("生成的 Key 形状应合法：%q", rawKey)
	}
}
