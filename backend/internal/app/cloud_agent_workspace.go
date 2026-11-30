package app

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/repository"
)

//go:embed agent_workspace_pages.json
var agentWorkspacePageData []byte

type agentWorkspacePage struct {
	Path, Title, Guide, Feature string
	Commands                    map[string]string
}

var agentWorkspacePages = func() map[string]agentWorkspacePage {
	var pages map[string]agentWorkspacePage
	if err := json.Unmarshal(agentWorkspacePageData, &pages); err != nil {
		panic(err)
	}
	return pages
}()

func agentWorkspaceActor(repo *repository.Repository, userID string) (*model.User, error) {
	actor, err := repo.User(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Unauthorized("请重新登录")
	}
	if err != nil {
		return nil, err
	}
	if actor.Status != model.UserStatusActive {
		return nil, Forbidden("账号已停用")
	}
	return actor, nil
}

func (s *Service) authorizeAgentWorkspacePage(actor *model.User, id string) error {
	page, exists := agentWorkspacePages[id]
	if !exists {
		return BadAuthRequest("未知工作区页面")
	}
	if strings.HasPrefix(page.Path, "/admin") {
		return s.RequireAdmin(actor)
	}
	if id == "referral" {
		_, err := s.requireReferralAccess(actor)
		return err
	}
	if page.Feature != "" {
		return s.RequireFeature(page.Feature)
	}
	return nil
}

func (s *Service) authorizeAgentPage(userID string, page *CloudAgentPageContext) error {
	if page.Kind == "drama" {
		_, err := cloudAgentDramaPageTarget(s.repo, userID, page, "", "")
		return err
	}
	actor, err := agentWorkspaceActor(s.repo, userID)
	if err != nil {
		return err
	}
	return s.authorizeAgentWorkspacePage(actor, page.PageID)
}

type agentDirectoryQuery struct {
	Search string `json:"search"`
	Page   int    `json:"page"`
	Days   int    `json:"days"`
}

func authorizeAgentWorkspaceSource(repo *repository.Repository, userID string, req CloudAgentRequest) error {
	if req.PageContext != nil {
		return (&Service{repo: repo}).authorizeAgentPage(userID, req.PageContext)
	}
	if _, err := agentWorkspaceActor(repo, userID); err != nil {
		return err
	}
	if req.CanvasID == "" {
		return nil
	}
	_, err := repo.CanvasProjectMetadataForUser(userID, req.CanvasID)
	return err
}

func (query *agentDirectoryQuery) normalize() error {
	if query.Page < 0 || query.Page > 10000 || utf8.RuneCountInString(query.Search) > 100 {
		return BadAuthRequest("页码或搜索关键词无效")
	}
	query.Search = strings.TrimSpace(query.Search)
	query.Page = max(1, query.Page)
	if query.Days == 0 {
		query.Days = 30
	}
	if query.Days < 1 || query.Days > 366 {
		return BadAuthRequest("查询天数应为 1–366 天")
	}
	return nil
}

func cloudAgentWorkspaceRead(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	var args struct {
		agentDirectoryQuery
		Section string `json:"section"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if err := args.normalize(); err != nil {
		return nil, err
	}
	actor, err := agentWorkspaceActor(repo, userID)
	if err != nil {
		return nil, err
	}
	service := &Service{repo: repo}
	switch args.Section {
	case "pages":
		features, err := service.FeatureAvailability()
		if err != nil {
			return nil, err
		}
		pages := map[string]string{}
		for id, page := range agentWorkspacePages {
			if id == "referral" {
				available, err := service.ReferralAvailable(actor)
				if err != nil {
					return nil, err
				}
				if !available {
					continue
				}
			}
			if strings.HasPrefix(page.Path, "/admin") && actor.Role != model.UserRoleAdmin {
				continue
			}
			if page.Feature != "" {
				enabled, err := features.Enabled(page.Feature)
				if err != nil {
					return nil, err
				}
				if !enabled {
					continue
				}
			}
			pages[id] = page.Title
		}
		result := map[string]any{"pages": pages, "pageContext": state.Request.PageContext, "canvasId": state.Request.CanvasID}
		if page := state.Request.PageContext; page != nil && page.Kind == "workspace" && pages[page.PageID] != "" {
			result["commands"] = agentWorkspacePages[page.PageID].Commands
		}
		return result, nil
	case "canvases":
		rows, total, err := repo.AgentCanvasDirectory(userID, args.Search, (args.Page-1)*20, 20)
		if err != nil {
			return nil, err
		}
		return map[string]any{"canvases": rows, "total": total, "page": args.Page}, nil
	case "storage":
		return agentStorageDiagnosis(repo, actor.Role == model.UserRoleAdmin)
	case "consumption":
		return agentConsumptionLedger(repo, actor.ID, args.Days)
	default:
		return nil, BadAuthRequest("请选择页面、画布、消费流水或素材地址诊断")
	}
}

func agentConsumptionLedger(repo *repository.Repository, userID string, days int) (any, error) {
	to := time.Now()
	from := to.AddDate(0, 0, -days)
	rows, err := repo.ConsumptionLedger(userID, from, to)
	if err != nil {
		return nil, err
	}
	const maxEntries = 200
	start := 0
	truncated := false
	if len(rows) > maxEntries {
		start = len(rows) - maxEntries
		truncated = true
	}
	entries := make([]map[string]any, 0, len(rows)-start)
	var consumed, refunded int64
	for _, row := range rows {
		switch row.Type {
		case model.CreditLedgerConsume:
			consumed += -min(0, row.AmountMicrocredits)
		case model.CreditLedgerRefund:
			refunded += max(0, row.AmountMicrocredits)
		}
	}
	for _, row := range rows[start:] {
		amount := row.AmountMicrocredits
		if row.Type == model.CreditLedgerConsume && amount < 0 {
			amount = -amount
		}
		entries = append(entries, map[string]any{
			"type":               string(row.Type),
			"amountMicrocredits": amount,
			"model":              row.Model,
			"scene":              row.Scene,
			"capability":         row.Capability,
			"createdAt":          row.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	return map[string]any{
		"from":                    from.UTC().Format(time.RFC3339),
		"to":                      to.UTC().Format(time.RFC3339),
		"days":                    days,
		"entries":                 entries,
		"total":                   len(rows),
		"truncated":               truncated,
		"consumedMicrocredits":    consumed,
		"refundedMicrocredits":    refunded,
		"netConsumedMicrocredits": consumed - refunded,
	}, nil
}

func agentStorageDiagnosis(repo *repository.Repository, admin bool) (any, error) {
	var config struct {
		Enabled       bool   `json:"enabled"`
		PublicBaseURL string `json:"publicBaseUrl"`
	}
	setting, err := repo.SystemSetting(ossSettingKey)
	if err == nil {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &config); err != nil {
			return nil, errors.New("存储配置无法解析，请联系管理员检查存储设置")
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	raw, source := resourceBaseAddress(config.PublicBaseURL)
	status := "missing"
	if raw != "" {
		if _, err := validatePublicResourceBaseURL(raw); err != nil {
			status = "invalid_format"
		} else if !outbound.IsPublicHTTPSMediaURL(raw) {
			status = "not_public_https_format"
		} else {
			status = "public_https_format"
		}
	}
	hint := map[string]string{
		"missing":                 "本地资源缺少服务器访问地址，请管理员在存储设置填写站点公网根地址。",
		"invalid_format":          "本地资源访问地址格式无效，请管理员检查根地址、协议和路径。",
		"not_public_https_format": "本地资源地址格式有效，但未满足公网 HTTPS 形式，请管理员核对模型上游的访问要求。",
		"public_https_format":     "本地资源地址格式有效。若仍失败，请核对该素材实际存储位置、签名有效期与上游访问结果。",
	}[status]
	if config.Enabled {
		hint += " 平台已启用对象存储，当前配置不能证明某个历史素材的位置或对象是否可读。"
	}
	result := map[string]any{"summary": hint, "reachability": "not_tested", "canManage": admin}
	if admin {
		result["objectStorageEnabled"], result["localAddressStatus"], result["addressSource"], result["settingsPageId"] = config.Enabled, status, source, "storage"
	}
	return result, nil
}

func cloudAgentWorkspaceOpen(repo *repository.Repository, userID string, _ *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	var args struct {
		PageID   string `json:"pageId"`
		CanvasID string `json:"canvasId"`
		Setup    bool   `json:"setup"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	if (args.PageID == "") == (args.CanvasID == "") || (args.Setup && args.PageID != "channels") {
		return nil, BadAuthRequest("请选择单一页面或画布，接入向导只适用于模型渠道")
	}
	actor, err := agentWorkspaceActor(repo, userID)
	if err != nil {
		return nil, err
	}
	if args.CanvasID != "" {
		row, err := repo.CanvasProjectMetadataForUser(userID, args.CanvasID)
		if err != nil {
			return nil, dramaLookupError(err)
		}
		return map[string]any{"status": "requested", "title": row.Title, "destination": map[string]any{"canvasId": row.ID}}, nil
	}
	if err := (&Service{repo: repo}).authorizeAgentWorkspacePage(actor, args.PageID); err != nil {
		return nil, err
	}
	title := agentWorkspacePages[args.PageID].Title
	if args.Setup {
		title = "新增渠道向导"
	}
	return map[string]any{"status": "requested", "title": title, "destination": map[string]any{"pageId": args.PageID, "setup": args.Setup}}, nil
}

type agentCanvasCreateArgs struct {
	Title string `json:"title"`
	Open  bool   `json:"open"`
}

type agentFormAction struct {
	Action string   `json:"action"`
	Label  string   `json:"label"`
	Number *float64 `json:"number,omitempty"`
}

func prepareAgentFormAction(repo *repository.Repository, userID string, page *CloudAgentPageContext, call cloudAgentCall) (agentFormAction, cloudAgentApprovalPreview, error) {
	var action agentFormAction
	var preview cloudAgentApprovalPreview
	if _, err := agentWorkspaceActor(repo, userID); err != nil {
		return action, preview, err
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &action); err != nil {
		return action, preview, cloudAgentJSONArgumentError(err)
	}
	action.Label = strings.TrimSpace(action.Label)
	if action.Label == "" || utf8.RuneCountInString(action.Label) > 100 {
		return action, preview, BadAuthRequest("请指定界面上的完整控件名")
	}
	title := "点击「" + action.Label + "」"
	switch action.Action {
	case "press":
		if action.Number != nil {
			return action, preview, BadAuthRequest("点击操作无需数值")
		}
	case "setNumber":
		if action.Number == nil {
			return action, preview, BadAuthRequest("请输入目标数值")
		}
		title = fmt.Sprintf("将「%s」设为 %v", action.Label, *action.Number)
	default:
		return action, preview, BadAuthRequest("不支持的表单动作")
	}
	pageTitle := "当前个人画布"
	if page != nil {
		if err := (&Service{repo: repo}).authorizeAgentPage(userID, page); err != nil {
			return action, preview, err
		}
		if page.Kind == "workspace" {
			pageTitle = agentWorkspacePages[page.PageID].Title
		} else {
			pageTitle = "短剧制作台"
		}
	}
	preview = cloudAgentApprovalPreview{Kind: "workspace_form", Title: title, Description: "在「" + pageTitle + "」定位控件。已接入的按钮或草稿字段可直接操作，其余控件由你在页面上确认。", Items: []cloudAgentApprovalPreviewItem{{Operation: "page_control", NodeTitle: pageTitle, Summary: title}}}
	return action, preview, nil
}

func previewAgentFormAction(repo *repository.Repository, userID string, page *CloudAgentPageContext, call cloudAgentCall, _ *Service) (cloudAgentApprovalPreview, error) {
	_, preview, err := prepareAgentFormAction(repo, userID, page, call)
	return preview, err
}

func applyAgentFormAction(repo *repository.Repository, userID string, page *CloudAgentPageContext, call cloudAgentCall, _ *Service) (any, error) {
	action, preview, err := prepareAgentFormAction(repo, userID, page, call)
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": "requested", "callId": call.ID, "formAction": action, "title": preview.Title}, nil
}

func cloudAgentWorkspaceControl(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, _ ...*Service) (any, error) {
	var args struct {
		Action string  `json:"action"`
		Label  string  `json:"label"`
		Query  *string `json:"query,omitempty"`
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return nil, cloudAgentJSONArgumentError(err)
	}
	args.Label = strings.TrimSpace(args.Label)
	if utf8.RuneCountInString(args.Label) > 100 {
		return nil, BadAuthRequest("控件名最多 100 个字")
	}
	switch args.Action {
	case "inspect":
		if args.Label != "" || args.Query != nil {
			return nil, BadAuthRequest("控件检查不接受控件名或搜索词")
		}
	case "locate":
		if args.Label == "" || args.Query != nil {
			return nil, BadAuthRequest("请指定单个页面控件的名称")
		}
	case "search":
		if args.Query == nil || utf8.RuneCountInString(*args.Query) > 100 {
			return nil, BadAuthRequest("请提供不超过 100 字的搜索词")
		}
	case "invoke":
		page := state.Request.PageContext
		if page == nil || page.Kind != "workspace" || agentWorkspacePages[page.PageID].Commands[args.Label] == "" || args.Query != nil {
			return nil, BadAuthRequest("请从当前页面的 commands 选择可用动作")
		}
		if args.Label == "storageOrigin" && state.Request.PermissionMode == "read_only" {
			return nil, Forbidden("只读模式不能填写存储设置")
		}
	default:
		return nil, BadAuthRequest("未知页面动作")
	}
	if err := authorizeAgentWorkspaceSource(repo, userID, state.Request); err != nil {
		return nil, err
	}
	if (args.Action == "inspect" || args.Action == "search") && cloudAgentPreviousWorkspaceControl(state, call) {
		return map[string]any{"status": "requested", "cacheReplay": true, "message": "相同页面请求已发出，浏览器不再重复触发", "control": args}, nil
	}
	return map[string]any{"status": "requested", "control": args}, nil
}

func cloudAgentPreviousWorkspaceControl(state *cloudAgentRuntime, current cloudAgentCall) bool {
	if state == nil {
		return false
	}
	calls := make(map[string]cloudAgentCall)
	for _, message := range state.Canonical.Messages {
		if stringValue(message["role"]) != "assistant" {
			continue
		}
		for _, rawCall := range canonicalAgentToolCalls(message["tool_calls"]) {
			encoded, err := json.Marshal(rawCall)
			if err != nil {
				continue
			}
			var call cloudAgentCall
			if json.Unmarshal(encoded, &call) == nil && call.ID != "" {
				calls[call.ID] = call
			}
		}
	}
	for _, message := range state.Canonical.Messages {
		if stringValue(message["role"]) != "tool" {
			continue
		}
		prior, exists := calls[stringValue(message["tool_call_id"])]
		if !exists || prior.Function.Name != current.Function.Name || cloudAgentReadCacheKey(prior) != cloudAgentReadCacheKey(current) {
			continue
		}
		var result map[string]any
		if json.Unmarshal([]byte(stringValue(message["content"])), &result) == nil && stringValue(result["status"]) == "requested" {
			return true
		}
	}
	return false
}

func prepareAgentCanvasCreate(repo *repository.Repository, userID string, call cloudAgentCall) (agentCanvasCreateArgs, cloudAgentApprovalPreview, error) {
	var args agentCanvasCreateArgs
	var preview cloudAgentApprovalPreview
	if _, err := agentWorkspaceActor(repo, userID); err != nil {
		return args, preview, err
	}
	if err := decodeCloudAgentJSONObject(call.Function.Arguments, &args); err != nil {
		return args, preview, cloudAgentJSONArgumentError(err)
	}
	args.Title = strings.TrimSpace(args.Title)
	if args.Title == "" || utf8.RuneCountInString(args.Title) > 100 {
		return args, preview, BadAuthRequest("画布名称应为 1–100 个字")
	}
	summary := "在我的画布中创建「" + args.Title + "」"
	if args.Open {
		summary += "并进入编辑器"
	}
	preview = cloudAgentApprovalPreview{Kind: "workspace_canvas", Title: "新建个人画布", Description: summary, Items: []cloudAgentApprovalPreviewItem{{Operation: "create_canvas", NodeTitle: args.Title, Summary: summary}}}
	return args, preview, nil
}

func previewAgentCanvasCreate(repo *repository.Repository, userID string, _ *CloudAgentPageContext, call cloudAgentCall, _ *Service) (cloudAgentApprovalPreview, error) {
	_, preview, err := prepareAgentCanvasCreate(repo, userID, call)
	return preview, err
}

func applyAgentCanvasCreate(repo *repository.Repository, userID string, _ *CloudAgentPageContext, call cloudAgentCall, _ *Service) (any, error) {
	args, preview, err := prepareAgentCanvasCreate(repo, userID, call)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(map[string]any{"id": newID(), "title": args.Title, "revision": 0, "nodes": []any{}, "connections": []any{}})
	if err != nil {
		return nil, err
	}
	created, err := (&Service{repo: repo}).UpsertUserCanvasProject(userID, raw)
	if err != nil {
		return nil, err
	}
	preview.Status = "applied"
	result := map[string]any{"canvasId": created.ID, "title": created.Title, "preview": preview}
	if args.Open {
		result["destination"] = map[string]any{"canvasId": created.ID}
	}
	return result, nil
}
