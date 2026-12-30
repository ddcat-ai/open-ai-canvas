package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type PluginProviderCatalogItem struct {
	ID                string                      `json:"id"`
	Version           string                      `json:"version"`
	Name              string                      `json:"name"`
	Vendor            string                      `json:"vendor"`
	UpstreamKind      string                      `json:"upstreamKind"`
	Categories        []protocol.Capability       `json:"categories"`
	Scopes            []protocol.Surface          `json:"scopes"`
	Kind              protocol.ProviderKind       `json:"kind,omitempty"`
	Create            string                      `json:"create,omitempty"`
	Poll              string                      `json:"poll,omitempty"`
	ContentType       string                      `json:"contentType,omitempty"`
	BaseURL           string                      `json:"baseUrl,omitempty"`
	Enabled           bool                        `json:"enabled"`
	UnavailableReason string                      `json:"unavailableReason,omitempty"`
	Parameters        []protocol.Parameter        `json:"parameters,omitempty"`
	ImageParameters   []protocol.ImageParameter   `json:"imageParameters,omitempty"`
	Workflows         []protocol.ManifestWorkflow `json:"workflows,omitempty"`
	TextWire          string                      `json:"textWire,omitempty"`
	RequiresSecretKey bool                        `json:"requiresSecretKey,omitempty"`
	Releases          []providerReleaseOption     `json:"releases,omitempty"`
}

type providerReleaseOption struct {
	protocol.ProviderRelease
	Create          string                               `json:"create"`
	Poll            string                               `json:"poll,omitempty"`
	Parameters      []protocol.Parameter                 `json:"parameters,omitempty"`
	ImageParameters []protocol.ImageParameter            `json:"imageParameters"`
	Workflows       []protocol.ManifestWorkflow          `json:"workflows,omitempty"`
	VideoModes      protocol.VideoModelModes             `json:"videoModes,omitempty"`
	VideoOutputs    map[string]protocol.VideoOutputLimit `json:"videoOutputs,omitempty"`
}

// PluginProviderCatalog projects provider and workflow contributions from the
// unified plugin registry for channel and creation settings.
func (s *Service) PluginProviderCatalog(scope, capability string, includeUnavailable bool) []PluginProviderCatalogItem {
	wantScope := protocol.Surface(strings.TrimSpace(scope))
	wantCapability := protocol.Capability(strings.TrimSpace(capability))
	items := make([]PluginProviderCatalogItem, 0)
	registry := s.protocolRegistry()
	sourceByPluginID := make(map[string]string)
	for _, plugin := range s.Plugins() {
		sourceByPluginID[plugin.Manifest.ID] = plugin.Source
		for _, provider := range plugin.Manifest.Contributes.Providers {
			if !containsPluginSurface(provider.Scopes, wantScope) || (wantCapability != "" && !containsPluginCapability(provider.Capabilities, wantCapability)) {
				continue
			}
			item := PluginProviderCatalogItem{ID: provider.ID, Version: plugin.Manifest.Version, Name: provider.Label, Vendor: plugin.Manifest.Author, Categories: provider.Capabilities, Scopes: provider.Scopes, BaseURL: provider.BaseURL, Enabled: plugin.Status == "enabled", UnavailableReason: plugin.Error, Parameters: provider.Parameters, Workflows: workflowsForProvider(plugin.Manifest.Contributes.Workflows, provider.ID)}
			item.Create, item.Poll, item.ContentType = operationSummary(provider.Create), operationSummaryPtr(provider.Poll), provider.Create.ContentType
			item.UpstreamKind = plugin.Manifest.UpstreamKind
			item.ImageParameters = provider.ImageParameters
			item.Kind = provider.Kind
			// The registry metadata is the canonical provider projection. This keeps
			// host-backed dispatch paths out of every user-facing catalog consumer.
			if adapter, ok := canonicalProviderAdapter(registry, provider.ID); ok {
				metadata := adapter.Metadata()
				item.Create, item.Poll, item.ContentType = metadata.Create, metadata.Poll, metadata.ContentType
				item.TextWire = metadata.TextWire
			}
			// 是否需要第二把密钥只看插件 auth 声明（只下发布尔值，不下发字段名或密钥）。
			item.RequiresSecretKey = protocolAuthUsesSecretKey(provider.Auth)
			if includeUnavailable || item.Enabled {
				items = append(items, item)
			}
		}
	}
	if wantScope == protocol.SurfaceAdminSystemChannel {
		byID := make(map[string]int, len(items))
		for index, item := range items {
			byID[item.ID] = index
		}
		for _, id := range registry.ReleaseProviderIDs() {
			for _, release := range registry.Releases(id) {
				adapter, _ := release.Registry.Get(id)
				info := adapter.Metadata()
				if !release.Selectable || !containsPluginSurface(info.Scopes, wantScope) || wantCapability != "" && !containsPluginCapability(info.Categories, wantCapability) {
					continue
				}
				index, exists := byID[id]
				if !exists {
					index = len(items)
					byID[id] = index
					items = append(items, PluginProviderCatalogItem{ID: id, Version: release.Version, Name: info.Name, Vendor: info.Vendor, Categories: info.Categories, Scopes: info.Scopes, Create: info.Create, Poll: info.Poll, ContentType: info.ContentType, Enabled: true, UpstreamKind: protocolUpstreamKind(release.PluginID, sourceByPluginID[release.PluginID])})
				}
				option := providerReleaseOption{ProviderRelease: release, Create: info.Create, Poll: info.Poll, Parameters: info.Parameters, ImageParameters: info.ImageParameters, Workflows: workflowsForProvider(release.Workflows, id), VideoModes: info.VideoModes, VideoOutputs: info.VideoOutputs}
				items[index].Releases = append(items[index].Releases, option)
			}
		}
	}
	return items
}

func canonicalProviderAdapter(registry *protocol.Registry, id string) (protocol.Adapter, bool) {
	return registry.Resolve(id)
}

func containsPluginSurface(items []protocol.Surface, want protocol.Surface) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
func containsPluginCapability(items []protocol.Capability, want protocol.Capability) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
func workflowsForProvider(items []protocol.ManifestWorkflow, providerID string) []protocol.ManifestWorkflow {
	result := make([]protocol.ManifestWorkflow, 0)
	for _, item := range items {
		if item.ProviderID == providerID {
			result = append(result, item)
		}
	}
	return result
}
func operationSummary(operation protocol.ManifestOperation) string {
	path := strings.ReplaceAll(operation.Path, "{{model}}", "{model}")
	path = strings.ReplaceAll(path, "{{taskId}}", "{task_id}")
	return strings.ToUpper(operation.Method) + " " + path
}

func operationSummaryPtr(operation *protocol.ManifestOperation) string {
	if operation == nil {
		return ""
	}
	return operationSummary(*operation)
}

func (s *Service) protocolRegistry() *protocol.Registry {
	if s.pluginRuntimeErr != nil {
		return emptyProtocolRegistry
	}
	if s.pluginRuntime != nil {
		if registry := s.pluginRuntime.registrySnapshot(); registry != nil {
			return registry
		}
	}
	return loadOfficialFallbackRegistry()
}

func modelProtocolReleases(registry *protocol.Registry, id string) []protocol.ProviderRelease {
	if adapter, installed := registry.Resolve(id); installed {
		id = adapter.Metadata().ID
	}
	return registry.Releases(id)
}

func selectModelRelease(registry *protocol.Registry, id, digest string) (protocol.ProviderRelease, error) {
	if registry == emptyProtocolRegistry {
		return protocol.ProviderRelease{}, BadAuthRequest("请求插件运行时不可用")
	}
	releases := modelProtocolReleases(registry, id)
	if len(releases) == 0 && digest == "" {
		return protocol.ProviderRelease{Registry: registry}, nil
	}
	for _, release := range releases {
		if !release.Selectable {
			continue
		}
		if digest == "" && release.Current || digest != "" && release.SHA256 == digest {
			return release, nil
		}
	}
	return protocol.ProviderRelease{}, BadAuthRequest("请为协议 " + id + " 选择可用的插件发行版本")
}

func selectEditedModelRelease(registry *protocol.Registry, current *model.ChannelModel, id, digest string) (protocol.ProviderRelease, error) {
	if digest == "" && string(current.Protocol) == id {
		digest = current.ProtocolRelease
	}
	return selectModelRelease(registry, id, digest)
}

func (s *Service) protocolMetadata(id string) (protocol.Metadata, bool) {
	adapter, ok := s.protocolRegistry().Resolve(strings.TrimSpace(id))
	if !ok {
		return protocol.Metadata{}, false
	}
	return adapter.Metadata(), true
}

func (s *Service) channelProtocolMetadata(id string) (protocol.Metadata, bool) {
	return s.protocolMetadata(id)
}

func (s *Service) Plugins() []PluginView {
	if s.pluginRuntime == nil {
		return []PluginView{}
	}
	items := s.pluginRuntime.list()
	for index := range items {
		items[index].Management = pluginManagementFromView(items[index])
	}
	return items
}

// PluginsForUser keeps the plugin center response aligned with the public
// feature switch. Administrators must still be able to inspect and recover
// bundled plugins even when ordinary users cannot see them.
func (s *Service) PluginsForUser(actor *model.User) ([]PluginView, error) {
	items := s.Plugins()
	if actor != nil && actor.Role == model.UserRoleAdmin {
		return items, nil
	}
	visible, err := s.FeatureEnabled(FeatureSystemPlugins)
	if err != nil {
		return nil, err
	}
	if visible {
		return items, nil
	}
	filtered := make([]PluginView, 0, len(items))
	for _, item := range items {
		if item.Management.ActivationScope == PluginScopeUser {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *Service) installPlugin(data []byte, fileName string, checks ...func(protocol.Manifest) error) (pluginInstallResult, error) {
	if s.pluginRuntime == nil {
		return pluginInstallResult{}, fmt.Errorf("插件运行时未初始化")
	}
	result, err := s.pluginRuntime.install(data, fileName, append(checks, s.ensurePaymentPluginLifecycle)...)
	if err == nil && result.changed {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return result, err
}

func (s *Service) InstallPluginForAdmin(actor *model.User, data []byte, fileName string) (PluginView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return PluginView{}, err
	}
	result, err := s.installPlugin(data, fileName, func(manifest protocol.Manifest) error {
		if _, reserved := officialApplicationPolicies[manifest.Metadata.ID]; reserved {
			return NewAppError(CodeConflict, "该插件 ID 由官方应用保留。")
		}
		if _, reserved := systemPaymentPolicies[manifest.Metadata.ID]; reserved && !isPaymentPluginManifest(manifest) {
			return NewAppError(CodeConflict, "该插件 ID 由系统支付插件保留。")
		}
		return nil
	})
	if err != nil {
		return PluginView{}, err
	}
	plugin := result.PluginView
	plugin.Management = pluginManagementFromView(plugin)
	if !result.changed {
		// 同版本同摘要的重复上传不改动注册表。只有上传来源的插件缺少平台状态时
		// 才补写状态与审计：上一次安装可能已写入注册表，却在后续步骤失败。
		// 内置插件和已有状态的插件保持原样，不覆盖管理员调整过的可用状态。
		if plugin.Source != "uploaded" {
			return plugin, nil
		}
		existing, err := s.repo.PluginPlatformState(plugin.Manifest.ID)
		if err != nil {
			return PluginView{}, fmt.Errorf("读取插件平台状态：%w", err)
		}
		if existing != nil {
			return plugin, nil
		}
	}
	now := time.Now()
	state := &model.PluginPlatformState{PluginID: plugin.Manifest.ID, Available: plugin.Status == "enabled", UpdatedBy: actor.ID, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.SavePluginPlatformState(state); err != nil {
		return PluginView{}, fmt.Errorf("保存插件平台状态：%w", err)
	}
	if !result.changed {
		events, _, auditErr := s.repo.AdminAuditEvents("plugin", plugin.Manifest.ID, 50, 0)
		if auditErr != nil {
			return PluginView{}, fmt.Errorf("检查插件安装审计：%w", auditErr)
		}
		for _, event := range events {
			if event.Action == "plugin.install" {
				return plugin, nil
			}
		}
	}
	if err := s.appendAdminAudit(actor, "plugin.install", "plugin", plugin.Manifest.ID, "安装自定义插件", map[string]any{"fileName": fileName, "sha256": plugin.SHA256}); err != nil {
		return PluginView{}, err
	}
	return plugin, nil
}

func (s *Service) PluginPackage(id string) ([]byte, string, error) {
	if s.pluginRuntime == nil {
		return nil, "", fmt.Errorf("插件运行时未初始化")
	}
	s.pluginRuntime.mu.RLock()
	record, ok := s.pluginRuntime.plugins[strings.TrimSpace(id)]
	s.pluginRuntime.mu.RUnlock()
	if !ok {
		return nil, "", fmt.Errorf("插件 %q 不存在", id)
	}
	if record.PackagePath == "" {
		return nil, "", fmt.Errorf("插件 %q 没有可下载的包文件", id)
	}
	data, err := os.ReadFile(filepath.Join(s.pluginRuntime.packageDir, filepath.Base(record.PackagePath)))
	if err != nil {
		return nil, "", fmt.Errorf("读取插件包失败：%w", err)
	}
	return data, record.FileName, nil
}

func (s *Service) SetPluginEnabled(id string, enabled bool) (PluginView, error) {
	if s.pluginRuntime == nil {
		return PluginView{}, fmt.Errorf("插件运行时未初始化")
	}
	plugin, err := s.pluginRuntime.setEnabled(id, enabled)
	if err == nil {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return plugin, err
}

func (s *Service) UninstallPlugin(id string) error {
	if s.pluginRuntime == nil {
		return fmt.Errorf("插件运行时未初始化")
	}
	if err := s.ensurePaymentPluginCanBeRemoved(id); err != nil {
		return err
	}
	err := s.pluginRuntime.uninstall(id)
	if err == nil {
		s.invalidateRouteCatalog()
		s.refreshPaymentRegistry()
	}
	return err
}

func (s *Service) ensurePaymentPluginLifecycle(next protocol.Manifest) error {
	if s.repo == nil || s.pluginRuntime == nil || len(next.Contributes.PaymentProviders) == 0 {
		return nil
	}
	s.pluginRuntime.mu.RLock()
	current, exists := s.pluginRuntime.plugins[next.Metadata.ID]
	s.pluginRuntime.mu.RUnlock()
	if !exists {
		return nil
	}
	var currentManifest protocol.Manifest
	if err := json.Unmarshal(current.Raw, &currentManifest); err != nil {
		return fmt.Errorf("读取现有插件 %q：%w", next.Metadata.ID, err)
	}
	if len(currentManifest.Contributes.PaymentProviders) == 0 || strings.TrimSpace(currentManifest.Metadata.Version) == strings.TrimSpace(next.Metadata.Version) {
		return nil
	}
	count, err := s.repo.ActivePaymentOrderCountForPlugin(currentManifest.Metadata.ID, currentManifest.Metadata.Version)
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", current.Metadata.ID, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能升级", current.Metadata.ID, count)
	}
	return nil
}

func (s *Service) ensurePaymentPluginCanBeRemoved(id string) error {
	if s.repo == nil || s.pluginRuntime == nil {
		return nil
	}
	s.pluginRuntime.mu.RLock()
	record, exists := s.pluginRuntime.plugins[strings.TrimSpace(id)]
	s.pluginRuntime.mu.RUnlock()
	if !exists {
		return nil
	}
	var manifest protocol.Manifest
	if err := json.Unmarshal(record.Raw, &manifest); err != nil {
		return fmt.Errorf("读取插件 %q：%w", id, err)
	}
	if len(manifest.Contributes.PaymentProviders) == 0 {
		return nil
	}
	count, err := s.repo.ActivePaymentOrderCountForPlugin(manifest.Metadata.ID, "")
	if err != nil {
		return fmt.Errorf("检查插件 %q 未完成订单：%w", id, err)
	}
	if count > 0 {
		return fmt.Errorf("支付插件 %q 仍有 %d 个未完成订单，暂不能卸载", id, count)
	}
	return nil
}

func (s *Service) refreshPaymentRegistry() {
	if s.pluginRuntime == nil {
		return
	}
	if registry := s.pluginRuntime.paymentRegistrySnapshot(); registry != nil {
		s.registrationMu.Lock()
		s.paymentRegistry = registry
		s.registrationMu.Unlock()
	}
}

func (s *Service) UninstallPluginForAdmin(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	if s.pluginRuntime == nil {
		return fmt.Errorf("插件运行时未初始化")
	}
	s.pluginRuntime.mu.RLock()
	_, exists := s.pluginRuntime.plugins[strings.TrimSpace(id)]
	s.pluginRuntime.mu.RUnlock()
	// 注册表卸载成功但状态清理失败时，重试会看到插件已不存在；此时跳过卸载，
	// 继续幂等清理状态行并补写审计，否则孤儿状态永远无法清理。插件和平台状态
	// 都不存在时仍按“插件不存在”拒绝，不为任意 ID 写卸载审计。
	if exists {
		if err := s.UninstallPlugin(id); err != nil {
			return err
		}
	} else {
		orphan, err := s.repo.PluginPlatformState(strings.TrimSpace(id))
		if err != nil {
			return fmt.Errorf("读取插件平台状态：%w", err)
		}
		if orphan == nil {
			return s.UninstallPlugin(id)
		}
	}
	if err := s.repo.DeleteUserPluginStates(id); err != nil {
		return fmt.Errorf("清理用户插件状态：%w", err)
	}
	if err := s.repo.DeletePluginPlatformState(id); err != nil {
		return fmt.Errorf("清理插件平台状态：%w", err)
	}
	return s.appendAdminAudit(actor, "plugin.uninstall", "plugin", id, "卸载自定义插件", nil)
}
