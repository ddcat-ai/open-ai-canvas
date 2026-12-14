package app

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/payment"
	"yingce/backend/internal/protocol"
)

const (
	protocolPluginMaxBytes  = protocol.PluginManifestMaxBytes
	paymentRuntimeReadyFile = ".ready"
)

// PluginView is the backend representation consumed by the single frontend
// plugin center. Protocol-specific runtime data is nested under Protocol so
// the public plugin contract can grow without adding another center API.
type PluginView struct {
	Manifest    PluginManifestView      `json:"manifest"`
	Source      string                  `json:"source"`
	FileName    string                  `json:"fileName"`
	Package     string                  `json:"package"`
	SHA256      string                  `json:"sha256"`
	InstalledAt time.Time               `json:"installedAt"`
	UpdatedAt   time.Time               `json:"updatedAt"`
	Status      string                  `json:"status"`
	Error       string                  `json:"error,omitempty"`
	Management  PluginManagementView    `json:"management"`
	Releases    []requestPackageVersion `json:"releases,omitempty"`
}

type PluginManifestView struct {
	APIVersion    string                         `json:"apiVersion"`
	ID            string                         `json:"id"`
	Name          string                         `json:"name"`
	Version       string                         `json:"version"`
	Entry         string                         `json:"entry,omitempty"`
	Surfaces      []string                       `json:"surfaces,omitempty"`
	Description   string                         `json:"description,omitempty"`
	Documentation string                         `json:"documentation,omitempty"`
	Author        string                         `json:"author,omitempty"`
	Permissions   []string                       `json:"permissions"`
	Trusted       bool                           `json:"trusted"`
	UpstreamKind  string                         `json:"upstreamKind,omitempty"`
	Runtime       protocol.ManifestRuntime       `json:"runtime,omitempty"`
	Configuration protocol.ManifestConfiguration `json:"configuration,omitempty"`
	Contributes   protocol.ManifestContributions `json:"contributes"`
}

type pluginRecord struct {
	Raw           []byte
	Metadata      protocol.Metadata
	Source        string
	FileName      string
	PackagePath   string
	PackageSHA256 string
	SHA256        string
	InstalledAt   time.Time
	UpdatedAt     time.Time
	Status        string
	Error         string
	History       []requestPackageVersion
}

type pluginRuntime struct {
	mu              sync.RWMutex
	mutationMu      sync.Mutex
	registryPath    string
	registryFile    os.FileInfo
	packageDir      string
	plugins         map[string]pluginRecord
	registry        *protocol.Registry
	paymentRegistry *payment.Registry
}

type pluginRegistryRecord struct {
	ID            string                  `json:"id"`
	Raw           json.RawMessage         `json:"manifest"`
	Source        string                  `json:"source"`
	FileName      string                  `json:"fileName,omitempty"`
	PackagePath   string                  `json:"packagePath,omitempty"`
	PackageSHA256 string                  `json:"packageSha256,omitempty"`
	InstalledAt   time.Time               `json:"installedAt"`
	UpdatedAt     time.Time               `json:"updatedAt"`
	History       []requestPackageVersion `json:"requestReleases,omitempty"`
	Withdrawn     bool                    `json:"withdrawn,omitempty"`
}

type requestPackageVersion struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

func retainRequestPackage(record pluginRegistryRecord, next protocol.Manifest, digest string) ([]requestPackageVersion, error) {
	history := append([]requestPackageVersion(nil), record.History...)
	if record.PackageSHA256 == "" || record.PackagePath == "" {
		return history, nil
	}
	var previous protocol.Manifest
	if err := json.Unmarshal(record.Raw, &previous); err != nil {
		return nil, err
	}
	if len(previous.Contributes.Providers) == 0 {
		return history, nil
	}
	if len(next.Contributes.Providers) == 0 {
		return nil, NewAppError(CodeConflict, "已安装请求插件的新版本必须继续提供请求协议。")
	}
	if previous.Metadata.Version != next.Metadata.Version {
		history = append(history, requestPackageVersion{Version: previous.Metadata.Version, SHA256: record.PackageSHA256})
	} else if record.PackageSHA256 != digest {
		return nil, NewAppError(CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
	}
	for index, release := range history {
		if release.Version != next.Metadata.Version {
			continue
		}
		if release.SHA256 != digest {
			return nil, NewAppError(CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
		}
		return append(history[:index], history[index+1:]...), nil
	}
	return history, nil
}

func newPluginRuntime(dataDir string) (*pluginRuntime, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, errors.New("plugin data directory is empty")
	}
	var err error
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("plugin data directory is invalid: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create plugin registry directory: %w", err)
	}
	packageDir := filepath.Join(dataDir, "plugin-packages")
	if err := os.MkdirAll(packageDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin package directory: %w", err)
	}
	center := &pluginRuntime{registryPath: filepath.Join(dataDir, "plugin_registry.json"), packageDir: packageDir, plugins: make(map[string]pluginRecord)}
	if os.Getenv("CANVAS_PLUGIN_REGISTRY_FOLLOWER") == "true" {
		if _, err := os.Stat(center.registryPath); err != nil {
			return nil, fmt.Errorf("共享插件 registry 不可用：%w", err)
		}
	} else if err := center.bootstrapBuiltInPlugins(); err != nil {
		return nil, err
	}
	if err := center.reload(); err != nil {
		return nil, err
	}
	return center, nil
}

func (c *pluginRuntime) bootstrapBuiltInPlugins() error {
	stored, err := c.readRegistry()
	if err != nil {
		return err
	}
	byID := make(map[string]pluginRegistryRecord, len(stored))
	for _, record := range stored {
		byID[record.ID] = record
	}
	officialDir, err := officialPluginPackageDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(officialDir)
	if err != nil {
		return fmt.Errorf("读取官方插件目录失败：%w", err)
	}
	builtInIDs := make(map[string]struct{}, len(entries)+2)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".yingce-plugin") {
			continue
		}
		official, err := inspectOfficialPluginPackage(filepath.Join(officialDir, entry.Name()))
		if err != nil {
			return fmt.Errorf("校验官方插件包 %s：%w", entry.Name(), err)
		}
		pkg := official.info
		if strings.HasPrefix(strings.TrimSpace(pkg.Manifest.Runtime.Backend), "host:") {
			return fmt.Errorf("官方插件 %q 不能依赖 host 执行器", pkg.Manifest.Metadata.ID)
		}
		if len(pkg.Manifest.Contributes.PaymentProviders) == 0 {
			if _, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil); err != nil {
				return fmt.Errorf("加载官方插件 %q：%w", pkg.Manifest.Metadata.ID, err)
			}
		}
		id := pkg.Manifest.Metadata.ID
		if _, duplicate := builtInIDs[id]; duplicate {
			return fmt.Errorf("官方插件 ID %q 重复", id)
		}
		builtInIDs[id] = struct{}{}
		manifest := pkg.Manifest
		record := byID[id]
		if len(record.Raw) > 0 {
			var previous protocol.Manifest
			if err := json.Unmarshal(record.Raw, &previous); err == nil {
				manifest.Metadata.Enabled = previous.Metadata.Enabled
			}
		}
		manifestData, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("编码官方插件 %q：%w", id, err)
		}
		hash := official.hash
		record.History, err = retainRequestPackage(record, manifest, hash)
		if err != nil {
			return err
		}
		record.Withdrawn = false
		packageName := hash + ".yingce-plugin"
		if err := cachePluginPackage(filepath.Join(c.packageDir, packageName), official); err != nil {
			return fmt.Errorf("缓存官方插件 %q：%w", id, err)
		}
		now := time.Now().UTC()
		if record.InstalledAt.IsZero() {
			record.InstalledAt = now
		}
		source := PluginOriginOfficial
		if _, systemPayment := systemPaymentPolicies[id]; systemPayment {
			source = PluginOriginSystem
		}
		record.ID, record.Raw, record.Source, record.FileName = id, manifestData, source, entry.Name()
		record.PackagePath, record.PackageSHA256, record.UpdatedAt = packageName, hash, now
		byID[id] = record
	}
	bundledManifests := append(bundledWorkflowPluginManifests(), bundledPaymentPluginManifests()...)
	bundledManifests = append(bundledManifests, bundledSMSPluginManifests()...)
	for _, bundled := range bundledManifests {
		builtInIDs[bundled.Metadata.ID] = struct{}{}
		if existing, exists := byID[bundled.Metadata.ID]; exists && existing.PackagePath != "" && isSystemPaymentPluginID(bundled.Metadata.ID) {
			// An official package is the executable source of truth. The bundled
			// manifest remains only as a fallback when the package is unavailable.
			continue
		}
		data, err := json.Marshal(bundled)
		if err != nil {
			return fmt.Errorf("encode built-in plugin %s: %w", bundled.Metadata.ID, err)
		}
		record := byID[bundled.Metadata.ID]
		if len(record.Raw) > 0 {
			var installed protocol.Manifest
			if err := json.Unmarshal(record.Raw, &installed); err != nil {
				return fmt.Errorf("decode built-in plugin %s: %w", bundled.Metadata.ID, err)
			}
			bundled.Metadata.Enabled = installed.Metadata.Enabled
			data, err = json.Marshal(bundled)
			if err != nil {
				return fmt.Errorf("encode built-in plugin %s: %w", bundled.Metadata.ID, err)
			}
		}
		now := time.Now().UTC()
		if record.InstalledAt.IsZero() {
			record.InstalledAt = now
		}
		source := PluginOriginOfficial
		if _, systemPayment := systemPaymentPolicies[bundled.Metadata.ID]; systemPayment {
			source = PluginOriginSystem
		}
		if isSystemSMSPluginID(bundled.Metadata.ID) {
			source = PluginOriginSystem
		}
		record.UpdatedAt = now
		record.ID, record.Raw, record.Source, record.PackagePath = bundled.Metadata.ID, data, source, ""
		byID[bundled.Metadata.ID] = record
	}
	result := make([]pluginRegistryRecord, 0, len(byID))
	for _, record := range byID {
		if isBuiltInPluginSource(record.Source) {
			if _, exists := builtInIDs[record.ID]; !exists {
				// Built-in records are reconciled from repository packages and host
				// manifests on every startup, so removed plugins cannot survive stale.
				var manifest protocol.Manifest
				if err := json.Unmarshal(record.Raw, &manifest); err != nil {
					return err
				}
				if record.PackageSHA256 == "" || len(manifest.Contributes.Providers) == 0 {
					continue
				}
				record.Withdrawn = true
			}
		}
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return c.writeRegistry(result)
}

// 检查结果只携带清单和源文件身份，整包字节在本次校验后即可回收。
type officialPluginPackage struct {
	path   string
	source os.FileInfo
	hash   string
	info   protocol.PluginPackageInfo
}

type officialPluginPackageMetadata struct {
	source   os.FileInfo
	hash     string
	manifest string
}

// 重复构造 Service 仍复用包校验结果；每个路径只保留最新的小型元数据，
// 不为测试提速在生产中常驻所有平台的支付 ZIP。锁也避免并发冷启动重复读入大包。
var officialPluginPackageCache = struct {
	sync.Mutex
	entries map[string]officialPluginPackageMetadata
}{entries: make(map[string]officialPluginPackageMetadata)}

func inspectOfficialPluginPackage(path string) (officialPluginPackage, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return officialPluginPackage{}, err
	}
	officialPluginPackageCache.Lock()
	defer officialPluginPackageCache.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		delete(officialPluginPackageCache.entries, path)
		return officialPluginPackage{}, err
	}
	cached, ok := officialPluginPackageCache.entries[path]
	if !ok || !sameOfficialPluginFile(cached.source, info) {
		delete(officialPluginPackageCache.entries, path)
		if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > protocol.PluginPackageMaxBytes {
			return officialPluginPackage{}, errors.New("官方插件包不是有效大小的普通文件")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return officialPluginPackage{}, err
		}
		// 只解压清单，保留协议包的完整结构校验；执行时仍校验摘要并解压本机平台。
		pkg, err := protocol.InspectPluginPackage(data)
		if err != nil {
			return officialPluginPackage{}, err
		}
		after, err := os.Stat(path)
		if err != nil {
			return officialPluginPackage{}, err
		}
		if !sameOfficialPluginFile(info, after) || int64(len(data)) != info.Size() {
			return officialPluginPackage{}, errors.New("官方插件包在校验期间发生变化")
		}
		cached = officialPluginPackageMetadata{source: info, hash: pluginHash(data), manifest: string(pkg.ManifestRaw)}
		officialPluginPackageCache.entries[path] = cached
	}
	// 冷、热路径均独立解码，也不把缓存的原始清单切片暴露给调用方。
	raw := []byte(cached.manifest)
	var manifest protocol.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return officialPluginPackage{}, err
	}
	return officialPluginPackage{path: path, source: cached.source, hash: cached.hash, info: protocol.PluginPackageInfo{Manifest: manifest, ManifestRaw: raw}}, nil
}

func sameOfficialPluginFile(left, right os.FileInfo) bool {
	return left != nil && right != nil && os.SameFile(left, right) && left.Size() == right.Size() && left.ModTime().Equal(right.ModTime())
}

func isSystemPaymentPluginID(id string) bool {
	_, ok := systemPaymentPolicies[strings.TrimSpace(id)]
	return ok
}

func isBuiltInPluginSource(source string) bool {
	switch strings.TrimSpace(source) {
	case "bundled", PluginOriginOfficial, PluginOriginSystem:
		return true
	default:
		return false
	}
}

func officialPluginPackageDir() (string, error) {
	if configured := strings.TrimSpace(os.Getenv("CANVAS_OFFICIAL_PLUGIN_DIR")); configured != "" {
		info, err := os.Stat(configured)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("CANVAS_OFFICIAL_PLUGIN_DIR 不是可读目录：%s", configured)
		}
		return configured, nil
	}
	workingDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	candidates := []string{"/app/plugin-packages"}
	current := workingDir
	for range 8 {
		candidates = append(candidates, filepath.Join(current, "plugin-packages"))
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("未找到官方 plugin-packages 目录；请设置 CANVAS_OFFICIAL_PLUGIN_DIR")
}

func (c *pluginRuntime) reload() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reloadLocked()
}

func (c *pluginRuntime) reloadLocked() error {
	info, err := os.Stat(c.registryPath)
	if err != nil {
		return err
	}
	stored, err := c.readRegistry()
	if err != nil {
		return err
	}
	plugins := make(map[string]pluginRecord)
	registry, err := protocol.NewRegistry()
	if err != nil {
		return err
	}
	for _, storedRecord := range stored {
		data := storedRecord.Raw
		if len(data) > protocolPluginMaxBytes {
			return fmt.Errorf("plugin %s exceeds %d bytes", storedRecord.ID, protocolPluginMaxBytes)
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return fmt.Errorf("decode plugin %s: %w", storedRecord.ID, err)
		}
		metadata := manifest.Metadata
		if strings.TrimSpace(metadata.ID) == "" {
			return fmt.Errorf("plugin %s has no metadata id", storedRecord.ID)
		}
		if _, exists := plugins[metadata.ID]; exists {
			return fmt.Errorf("duplicate installed protocol %q", metadata.ID)
		}
		packageSHA256 := storedRecord.PackageSHA256
		if packageSHA256 == "" && strings.TrimSpace(storedRecord.PackagePath) == "" {
			packageSHA256 = pluginHash(data)
		}
		if storedRecord.PackagePath != "" && len(manifest.Contributes.Providers) > 0 {
			current := requestPackageVersion{Version: metadata.Version, SHA256: packageSHA256}
			for _, release := range append([]requestPackageVersion{current}, storedRecord.History...) {
				verified, err := c.verifiedRequestManifest(metadata.ID, release, metadata.Enabled)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(verified)
				if err != nil {
					return err
				}
				if release == current {
					data = raw
				}
				adapters, err := protocol.LoadInstalledProviders(raw, nil)
				if err != nil {
					return err
				}
				if err := registry.RegisterRelease(metadata.ID, release.Version, release.SHA256, release == current, metadata.Enabled && !storedRecord.Withdrawn, adapters, verified.Contributes.Workflows); err != nil {
					return err
				}
			}
		}
		if !storedRecord.Withdrawn {
			plugins[metadata.ID] = pluginRecord{Raw: data, Metadata: metadata, Source: storedRecord.Source, FileName: storedRecord.FileName, PackagePath: storedRecord.PackagePath, PackageSHA256: packageSHA256, SHA256: packageSHA256, InstalledAt: storedRecord.InstalledAt, UpdatedAt: storedRecord.UpdatedAt, Status: "invalid", History: storedRecord.History}
		}
	}
	for id, record := range plugins {
		var manifest protocol.Manifest
		if err := json.Unmarshal(record.Raw, &manifest); err != nil {
			record.Error = err.Error()
			plugins[id] = record
			continue
		}
		if len(manifest.Contributes.PaymentProviders) > 0 && record.Source == PluginOriginUploaded {
			backend := strings.TrimSpace(manifest.Runtime.Backend)
			if strings.HasPrefix(backend, "host:") {
				record.Metadata.Enabled = false
				record.Status = "invalid"
				record.Error = "首期支付插件只能使用系统宿主适配器"
				plugins[id] = record
				continue
			}
			if backend != "rpc" && backend != "wasm" {
				record.Metadata.Enabled = false
				record.Status = "invalid"
				record.Error = "上传支付插件必须声明 rpc 或 wasm 后端"
				plugins[id] = record
				continue
			}
		}
		if len(manifest.Contributes.SMSProviders) > 0 && (record.Source == PluginOriginUploaded || !isSystemSMSPluginID(id)) {
			record.Metadata.Enabled, record.Status, record.Error = false, "invalid", "短信插件仅支持系统宿主适配器"
			plugins[id] = record
			continue
		}
		if (len(manifest.Contributes.PaymentProviders) > 0 || len(manifest.Contributes.SMSProviders) > 0) && len(manifest.Contributes.Providers) == 0 {
			if record.Metadata.Enabled {
				record.Status = "enabled"
			} else {
				record.Status = "disabled"
			}
			plugins[id] = record
			continue
		}
		adapters, loadErr := protocol.LoadInstalledProviders(record.Raw, nil)
		if loadErr != nil {
			record.Metadata.Enabled = false
			record.Metadata.UnavailableReason = loadErr.Error()
			record.Error = loadErr.Error()
			_ = registry.Register(protocol.UnavailableAdapter{Info: record.Metadata})
			plugins[id] = record
			continue
		}
		if !record.Metadata.Enabled {
			record.Status = "disabled"
			for _, adapter := range adapters {
				info := adapter.Metadata()
				info.Enabled = false
				_ = registry.Register(protocol.UnavailableAdapter{Info: info})
			}
			plugins[id] = record
			continue
		}
		registrationFailed := false
		for _, adapter := range adapters {
			if err := registry.Register(adapter); err != nil {
				record.Error = err.Error()
				registrationFailed = true
			}
		}
		if registrationFailed {
			plugins[id] = record
			continue
		}
		record.Status = "enabled"
		plugins[id] = record
	}
	// Payment adapters are loaded exclusively from validated plugin packages.
	// An empty registry is intentional when the official package is unavailable;
	// payment writes must fail closed instead of silently using host code.
	basePayment, registryErr := payment.NewRegistry()
	if registryErr != nil {
		return registryErr
	}
	dynamicPayments := make([]payment.Provider, 0)
	for id, record := range plugins {
		if (record.Source != PluginOriginUploaded && record.Source != PluginOriginOfficial && record.Source != PluginOriginSystem) || !record.Metadata.Enabled || record.Status != "enabled" {
			continue
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(record.Raw, &manifest); err != nil || len(manifest.Contributes.PaymentProviders) == 0 {
			continue
		}
		if strings.TrimSpace(manifest.Runtime.Backend) != "rpc" {
			record.Status = "invalid"
			record.Error = "wasm 支付运行时尚未启用"
			plugins[id] = record
			continue
		}
		packageData, readErr := os.ReadFile(filepath.Join(c.packageDir, filepath.Base(record.PackagePath)))
		if readErr != nil {
			record.Status = "invalid"
			record.Error = "支付插件包文件不存在"
			plugins[id] = record
			continue
		}
		packageSHA256 := pluginHash(packageData)
		if expected := strings.TrimSpace(record.PackageSHA256); expected != "" && !strings.EqualFold(expected, packageSHA256) {
			record.Status = "invalid"
			record.Error = "支付插件包完整性校验失败"
			plugins[id] = record
			continue
		}
		record.PackageSHA256 = packageSHA256
		record.SHA256 = packageSHA256
		plugins[id] = record
		runtimeDir, materializeErr := materializePaymentBackendFromPackage(c.packageDir, packageSHA256, manifest.Runtime.BackendEntry, packageData)
		if materializeErr != nil {
			record.Status = "invalid"
			record.Error = materializeErr.Error()
			plugins[id] = record
			continue
		}
		for _, contribution := range manifest.Contributes.PaymentProviders {
			provider, providerErr := payment.NewRPCProvider(payment.DescriptorFromManifest(manifest, contribution), runtimeDir, manifest.Runtime.BackendEntry)
			if providerErr != nil {
				record.Status = "invalid"
				record.Error = providerErr.Error()
				continue
			}
			dynamicPayments = append(dynamicPayments, provider)
		}
	}
	dynamicIDs := make(map[string]struct{}, len(dynamicPayments))
	for _, provider := range dynamicPayments {
		dynamicIDs[provider.Descriptor().ID] = struct{}{}
	}
	baseProviders := make([]payment.Provider, 0)
	for _, provider := range basePayment.Providers() {
		if _, replaced := dynamicIDs[provider.Descriptor().ID]; !replaced {
			baseProviders = append(baseProviders, provider)
		}
	}
	providers := append(baseProviders, dynamicPayments...)
	c.paymentRegistry, err = payment.NewRegistry(providers...)
	if err != nil {
		return err
	}
	c.plugins = plugins
	c.registry = registry
	c.registryFile = info
	return nil
}

// materializePaymentBackendFromPackage 先按摘要检查运行目录是否已就绪，只有需要落盘时
// 才完整解析插件包。摘要已由调用方对原始字节校验，就绪标记与摘要一一对应，
// 因此跳过解析不会放过被篡改的包。
func materializePaymentBackendFromPackage(packageDir, hash, backendEntry string, packageData []byte) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(hash))
	root := filepath.Join(packageDir, "runtime", digest)
	if len(digest) == sha256.Size*2 && paymentRuntimeReady(root, digest, strings.TrimSpace(backendEntry)) {
		return root, nil
	}
	if len(digest) == sha256.Size*2 && linkReadyPaymentRuntime(packageDir, digest, strings.TrimSpace(backendEntry)) {
		return root, nil
	}
	defer func() { rememberPaymentRuntime(digest, root, strings.TrimSpace(backendEntry)) }()
	// 只解压本机平台能执行的文件：官方包内含 7 个平台的可执行文件，
	// 其余平台的产物永远不会被 ResolveRPCBackendPath 选中，解压只是浪费 IO。
	entry := strings.TrimSpace(backendEntry)
	hostCandidates := make(map[string]struct{})
	for _, candidate := range protocol.PaymentRPCBackendCandidates(entry, runtime.GOOS, runtime.GOARCH) {
		hostCandidates[candidate] = struct{}{}
	}
	pkg, err := protocol.ParsePluginPackageFiles(packageData, func(name string) bool {
		if !strings.HasPrefix(name, "backend/") {
			return false
		}
		if _, host := hostCandidates[name]; host {
			return true
		}
		return !protocol.IsPaymentRPCBackendArtifact(entry, name)
	})
	if err != nil {
		return "", err
	}
	return materializePaymentBackend(packageDir, hash, pkg)
}

// readyPaymentRuntimes 记录本进程内已就绪的支付插件运行目录（摘要 -> 目录）。
// 同一摘要的运行目录内容完全相同，新的数据目录可以直接硬链接复用，
// 避免每次重新解压约 6MB 的可执行文件。生产环境只有一个数据目录，这里不会命中。
var readyPaymentRuntimes sync.Map // digest -> root

func rememberPaymentRuntime(digest, root, backendEntry string) {
	if paymentRuntimeReady(root, digest, backendEntry) {
		readyPaymentRuntimes.Store(digest, root)
	}
}

// linkReadyPaymentRuntime 把本进程已就绪的同摘要运行目录硬链接到 packageDir。
// 源目录必须仍然通过就绪校验；任何一步失败都返回 false，由调用方走完整解压。
func linkReadyPaymentRuntime(packageDir, digest, backendEntry string) bool {
	cached, ok := readyPaymentRuntimes.Load(digest)
	if !ok {
		return false
	}
	source := cached.(string)
	root := filepath.Join(packageDir, "runtime", digest)
	if source == root || !paymentRuntimeReady(source, digest, backendEntry) {
		return false
	}
	runtimeRoot := filepath.Join(packageDir, "runtime")
	if err := os.MkdirAll(runtimeRoot, 0o700); err != nil {
		return false
	}
	temporaryRoot, err := os.MkdirTemp(runtimeRoot, ".payment-runtime-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(temporaryRoot)
	linkErr := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(temporaryRoot, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected runtime entry %q", rel)
		}
		return os.Link(path, target)
	})
	if linkErr != nil || os.Rename(temporaryRoot, root) != nil {
		return false
	}
	return paymentRuntimeReady(root, digest, backendEntry)
}

func materializePaymentBackend(packageDir, hash string, pkg protocol.PluginPackage) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(hash))
	if len(digest) != sha256.Size*2 {
		return "", errors.New("支付插件包摘要无效")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", errors.New("支付插件包摘要无效")
	}

	runtimeRoot := filepath.Join(packageDir, "runtime")
	root := filepath.Join(runtimeRoot, digest)
	backendEntry := strings.TrimSpace(pkg.Manifest.Runtime.BackendEntry)
	if paymentRuntimeReady(root, digest, backendEntry) {
		return root, nil
	}
	if err := os.MkdirAll(runtimeRoot, 0o700); err != nil {
		return "", fmt.Errorf("创建支付插件运行目录失败：%w", err)
	}
	temporaryRoot, err := os.MkdirTemp(runtimeRoot, ".payment-runtime-")
	if err != nil {
		return "", fmt.Errorf("创建支付插件临时运行目录失败：%w", err)
	}
	defer os.RemoveAll(temporaryRoot)

	for name, content := range pkg.Files {
		// content 为 nil 表示该条目按需未解压（见 ParsePluginPackageFiles），不能写成空文件。
		if content == nil || !strings.HasPrefix(name, "backend/") || strings.HasSuffix(name, "/") {
			continue
		}
		target := filepath.Join(temporaryRoot, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, content, 0o700); err != nil {
			return "", fmt.Errorf("写入支付插件运行文件失败：%w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(temporaryRoot, paymentRuntimeReadyFile), []byte(digest+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("写入支付插件运行状态失败：%w", err)
	}
	if err := os.Rename(temporaryRoot, root); err != nil {
		if paymentRuntimeReady(root, digest, backendEntry) {
			return root, nil
		}
		// Digest directories are immutable once ready. An unmarked directory can
		// only be residue from an interrupted extraction and is safe to replace.
		if removeErr := os.RemoveAll(root); removeErr != nil {
			return "", fmt.Errorf("清理未完成的支付插件运行目录失败：%w", removeErr)
		}
		if renameErr := os.Rename(temporaryRoot, root); renameErr != nil {
			return "", fmt.Errorf("发布支付插件运行目录失败：%w", renameErr)
		}
	}
	return root, nil
}

func paymentRuntimeReady(root, digest, backendEntry string) bool {
	ready, err := os.ReadFile(filepath.Join(root, paymentRuntimeReadyFile))
	if err != nil || strings.TrimSpace(string(ready)) != digest {
		return false
	}
	return protocol.HasAnyPaymentRPCBackend(backendEntry, paymentRuntimeBackendFiles(root))
}

func paymentRuntimeBackendFiles(root string) map[string][]byte {
	files := map[string][]byte{}
	backendRoot := filepath.Join(root, "backend")
	_ = filepath.WalkDir(backendRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		files[filepath.ToSlash(rel)] = []byte{1}
		return nil
	})
	return files
}

func (c *pluginRuntime) list() []PluginView {
	c.mu.RLock()
	defer c.mu.RUnlock()
	items := make([]PluginView, 0, len(c.plugins))
	for _, item := range c.plugins {
		items = append(items, item.view())
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Manifest.ID < items[j].Manifest.ID })
	return items
}

func (item pluginRecord) view() PluginView {
	view := PluginView{Manifest: pluginManifestView(item.Raw, item.Metadata, item.Source), Source: item.Source, FileName: item.FileName, Package: protocol.PluginPackageFormat, SHA256: item.SHA256, InstalledAt: item.InstalledAt, UpdatedAt: item.UpdatedAt, Status: item.Status, Error: item.Error}
	if item.PackagePath != "" && len(view.Manifest.Contributes.Providers) > 0 {
		view.Releases = append([]requestPackageVersion{{Version: item.Metadata.Version, SHA256: item.SHA256}}, item.History...)
	}
	return view
}

func (c *pluginRuntime) registrySnapshot() *protocol.Registry {
	// The admin API atomically replaces this file. Other processes sharing the
	// data directory must see the new release before selecting or binding it.
	c.mu.RLock()
	info, err := os.Stat(c.registryPath)
	if c.registryPath == "" || (err == nil && c.registryFile != nil && sameOfficialPluginFile(c.registryFile, info)) {
		registry := c.registry
		c.mu.RUnlock()
		return registry
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	info, err = os.Stat(c.registryPath)
	if err != nil {
		return emptyProtocolRegistry
	}
	if c.registryFile == nil || !sameOfficialPluginFile(c.registryFile, info) {
		if err := c.reloadLocked(); err != nil {
			return emptyProtocolRegistry
		}
	}
	return c.registry
}

func (c *pluginRuntime) verifiedRequestManifest(id string, release requestPackageVersion, enabled bool) (*protocol.Manifest, error) {
	digest, err := hex.DecodeString(release.SHA256)
	if err != nil || len(digest) != sha256.Size {
		return nil, fmt.Errorf("请求插件 %s@%s 包摘要无效", id, release.Version)
	}
	data, err := os.ReadFile(filepath.Join(c.packageDir, release.SHA256+".yingce-plugin"))
	if err != nil {
		return nil, fmt.Errorf("读取请求插件 %s@%s：%w", id, release.Version, err)
	}
	if pluginHash(data) != release.SHA256 {
		return nil, fmt.Errorf("请求插件 %s@%s 包摘要校验失败", id, release.Version)
	}
	pkg, err := protocol.InspectPluginPackage(data)
	if err != nil {
		return nil, err
	}
	if pkg.Manifest.Metadata.ID != id || pkg.Manifest.Metadata.Version != release.Version {
		return nil, fmt.Errorf("请求插件 %s@%s 与原包清单不符", id, release.Version)
	}
	pkg.Manifest.Metadata.Enabled = enabled
	return &pkg.Manifest, nil
}

func (c *pluginRuntime) paymentRegistrySnapshot() *payment.Registry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.paymentRegistry
}

type pluginInstallResult struct {
	PluginView
	changed bool
}

func (c *pluginRuntime) install(data []byte, fileName string, checks ...func(protocol.Manifest) error) (pluginInstallResult, error) {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	return c.installLocked(data, fileName, checks...)
}

func (c *pluginRuntime) installLocked(data []byte, fileName string, checks ...func(protocol.Manifest) error) (pluginInstallResult, error) {
	if len(data) == 0 {
		return pluginInstallResult{}, BadAuthRequest("上传的插件包为空，请选择完整的 .yingce-plugin 文件。")
	}
	if len(data) > protocol.PluginPackageMaxBytes {
		return pluginInstallResult{}, BadAuthRequest("上传的插件包超过大小限制。")
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) {
			return pluginInstallResult{}, WrapAppError(CodeInvalidArgument, "无法读取插件 ZIP 包，请重新选择完整的 .yingce-plugin 文件。", err)
		}
		return pluginInstallResult{}, WrapAppError(CodeInvalidArgument, "插件包校验失败，请检查根目录的 manifest.json 和所需文件。若使用 videoReferences，请确认当前影策后端支持该参考图布局。", err)
	}
	manifest := pkg.Manifest
	if strings.HasPrefix(strings.TrimSpace(manifest.Runtime.Backend), "host:") {
		return pluginInstallResult{}, BadAuthRequest("上传插件不能使用宿主内置执行器")
	}
	if len(manifest.Contributes.PaymentProviders) == 0 {
		if _, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil); err != nil {
			return pluginInstallResult{}, WrapAppError(CodeInvalidArgument, "插件声明的请求协议无法加载，请检查 manifest.json 与后端版本。", err)
		}
	}
	c.mu.RLock()
	existing, exists := c.plugins[manifest.Metadata.ID]
	c.mu.RUnlock()
	hash := pluginHash(data)
	if exists && len(manifest.Contributes.Providers) != 0 && existing.Metadata.Version == manifest.Metadata.Version {
		if existing.PackageSHA256 != hash {
			return pluginInstallResult{}, NewAppError(CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
		}
		return pluginInstallResult{PluginView: existing.view()}, nil
	}
	if exists {
		if err := checkBuiltInPluginReplacement(existing.Source, existing.Raw, manifest); err != nil {
			return pluginInstallResult{}, err
		}
	}
	for _, check := range checks {
		if err := check(manifest); err != nil {
			return pluginInstallResult{}, err
		}
	}
	manifest.Metadata.Enabled = !exists || existing.Metadata.Enabled
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		return pluginInstallResult{}, err
	}
	packageName := filepath.Base(strings.TrimSpace(fileName))
	if packageName == "." || packageName == "" || packageName == string(filepath.Separator) {
		packageName = manifest.Metadata.ID + ".yingce-plugin"
	}
	packagePath := filepath.Join(c.packageDir, hash+".yingce-plugin")
	stored, err := c.readRegistry()
	if err != nil {
		return pluginInstallResult{}, err
	}
	previousStored := append([]pluginRegistryRecord(nil), stored...)
	now := time.Now().UTC()
	newRecord := pluginRegistryRecord{ID: manifest.Metadata.ID, Raw: manifestData, Source: "uploaded", FileName: packageName, PackagePath: filepath.Base(packagePath), PackageSHA256: hash, InstalledAt: now, UpdatedAt: now}
	replaced := false
	for index, old := range stored {
		if old.ID != newRecord.ID {
			continue
		}
		if err := checkBuiltInPluginReplacement(old.Source, old.Raw, manifest); err != nil {
			return pluginInstallResult{}, err
		}
		if !old.Withdrawn && exists {
			for _, release := range existing.History {
				if release.Version == manifest.Metadata.Version && release.SHA256 == hash {
					return pluginInstallResult{PluginView: existing.view()}, nil
				}
			}
		}
		newRecord.History, err = retainRequestPackage(old, manifest, hash)
		if err != nil {
			return pluginInstallResult{}, err
		}
		newRecord.InstalledAt = old.InstalledAt
		stored[index], replaced = newRecord, true
		break
	}
	if !replaced {
		stored = append(stored, newRecord)
	}
	if err := writePluginFile(packagePath, data); err != nil {
		return pluginInstallResult{}, fmt.Errorf("保存插件包失败：%w", err)
	}
	if err := c.writeRegistry(stored); err != nil {
		return pluginInstallResult{}, fmt.Errorf("保存插件失败：%w", err)
	}
	if err := c.reload(); err != nil {
		_ = c.writeRegistry(previousStored)
		_ = c.reload()
		return pluginInstallResult{}, err
	}
	if len(newRecord.History) == 0 && exists && existing.PackagePath != "" && existing.PackagePath != filepath.Base(packagePath) {
		_ = os.Remove(filepath.Join(c.packageDir, filepath.Base(existing.PackagePath)))
	}
	for _, item := range c.list() {
		if item.Manifest.ID == manifest.Metadata.ID {
			return pluginInstallResult{PluginView: item, changed: true}, nil
		}
	}
	return pluginInstallResult{}, errors.New("插件保存后未加载")
}

func isPaymentPluginManifest(manifest protocol.Manifest) bool {
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	return len(manifest.Contributes.PaymentProviders) > 0 && (backend == "rpc" || backend == "wasm")
}

func checkBuiltInPluginReplacement(source string, previousRaw []byte, next protocol.Manifest) error {
	if !isBuiltInPluginSource(source) {
		return nil
	}
	if isPaymentPluginManifest(next) {
		var previous protocol.Manifest
		if err := json.Unmarshal(previousRaw, &previous); err != nil {
			return err
		}
		if len(previous.Contributes.PaymentProviders) > 0 {
			return nil
		}
	}
	return NewAppError(CodeConflict, "内置插件不能通过上传覆盖，请随影策版本更新。")
}

func (c *pluginRuntime) setEnabled(id string, enabled bool) (PluginView, error) {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	c.mu.RLock()
	record, ok := c.plugins[strings.TrimSpace(id)]
	c.mu.RUnlock()
	if !ok {
		return PluginView{}, fmt.Errorf("插件 %q 不存在", id)
	}
	var manifest protocol.Manifest
	if err := json.Unmarshal(record.Raw, &manifest); err != nil {
		return PluginView{}, err
	}
	manifest.Metadata.Enabled = enabled
	data, err := json.Marshal(manifest)
	if err != nil {
		return PluginView{}, err
	}
	stored, err := c.readRegistry()
	if err != nil {
		return PluginView{}, err
	}
	for index := range stored {
		if stored[index].ID == record.Metadata.ID {
			stored[index].Raw = data
			stored[index].UpdatedAt = time.Now().UTC()
		}
	}
	if err := c.writeRegistry(stored); err != nil {
		return PluginView{}, err
	}
	if err := c.reload(); err != nil {
		return PluginView{}, err
	}
	for _, item := range c.list() {
		if item.Manifest.ID == manifest.Metadata.ID {
			return item, nil
		}
	}
	return PluginView{}, errors.New("插件状态更新后未加载")
}

func pluginManifestView(raw []byte, metadata protocol.Metadata, source string) PluginManifestView {
	var manifest protocol.Manifest
	_ = json.Unmarshal(raw, &manifest)
	if manifest.Metadata.ID == "" {
		manifest.Metadata = metadata
	}
	permissions := manifest.Permissions
	if permissions == nil {
		permissions = []string{}
	}
	for index := range manifest.Contributes.Providers {
		if manifest.Contributes.Providers[index].Capabilities == nil {
			manifest.Contributes.Providers[index].Capabilities = []protocol.Capability{}
		}
		if manifest.Contributes.Providers[index].Scopes == nil {
			manifest.Contributes.Providers[index].Scopes = []protocol.Surface{}
		}
	}
	var upstreamKind string
	if len(manifest.Contributes.Providers) > 0 {
		upstreamKind = protocolUpstreamKind(metadata.ID, source)
	}
	return PluginManifestView{
		ID: metadata.ID, Name: metadata.Name, Version: metadata.Version, APIVersion: manifest.APIVersion, Entry: manifest.Entry, Surfaces: manifest.Surfaces,
		Description: metadata.Description, Documentation: metadata.Documentation, Author: metadata.Vendor,
		Permissions: permissions, Trusted: isBuiltInPluginSource(source), Runtime: manifest.Runtime,
		Configuration: manifest.Configuration, Contributes: manifest.Contributes, UpstreamKind: upstreamKind,
	}
}

func (c *pluginRuntime) uninstall(id string) error {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	c.mu.RLock()
	record, ok := c.plugins[strings.TrimSpace(id)]
	c.mu.RUnlock()
	if !ok {
		return fmt.Errorf("插件 %q 不存在", id)
	}
	if isBuiltInPluginSource(record.Source) {
		return fmt.Errorf("内置插件 %q 不能卸载，可停用该插件", id)
	}
	stored, err := c.readRegistry()
	if err != nil {
		return err
	}
	filtered := stored[:0]
	retained := false
	for _, item := range stored {
		if item.ID == record.Metadata.ID {
			var manifest protocol.Manifest
			if err := json.Unmarshal(item.Raw, &manifest); err != nil {
				return err
			}
			if len(manifest.Contributes.Providers) > 0 && item.PackagePath != "" {
				item.Withdrawn, retained = true, true
				filtered = append(filtered, item)
			}
		} else {
			filtered = append(filtered, item)
		}
	}
	if err := c.writeRegistry(filtered); err != nil {
		return err
	}
	if err := c.reload(); err != nil {
		return err
	}
	if !retained && record.PackagePath != "" {
		_ = os.Remove(filepath.Join(c.packageDir, filepath.Base(record.PackagePath)))
	}
	return nil
}

func (c *pluginRuntime) readRegistry() ([]pluginRegistryRecord, error) {
	data, err := os.ReadFile(c.registryPath)
	if errors.Is(err, os.ErrNotExist) {
		return []pluginRegistryRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > protocolPluginMaxBytes*64 {
		return nil, fmt.Errorf("插件 registry 超过大小限制")
	}
	var records []pluginRegistryRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("读取插件 registry 失败：%w", err)
	}
	return records, nil
}

func (c *pluginRuntime) writeRegistry(records []pluginRegistryRecord) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	return writePluginFile(c.registryPath, data)
}

// 官方包随镜像不可变发布。已存在的摘要文件和同文件系统硬链接继续复用，
// 跨文件系统则流式复制并校验摘要后原子发布，不需要把整包再次读入内存。
func cachePluginPackage(path string, official officialPluginPackage) error {
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == official.source.Size() {
		return nil
	}
	source, err := os.Open(official.path)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	if !sameOfficialPluginFile(official.source, info) {
		return errors.New("官方插件包在缓存落盘前发生变化")
	}
	if os.Link(official.path, path) == nil {
		linked, err := os.Stat(path)
		if err == nil && sameOfficialPluginFile(official.source, linked) {
			return nil
		}
		if removeErr := os.Remove(path); removeErr != nil {
			return fmt.Errorf("清理变化的官方插件包缓存失败：%w", removeErr)
		}
		return errors.New("官方插件包在缓存链接期间发生变化")
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".plugin-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	defer temporary.Close()
	if err := temporary.Chmod(0o600); err != nil {
		return err
	}
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(temporary, digest), io.LimitReader(source, official.source.Size()+1))
	if err != nil {
		return err
	}
	if written != official.source.Size() || hex.EncodeToString(digest.Sum(nil)) != official.hash {
		return errors.New("官方插件包缓存完整性校验失败")
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func writePluginFile(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".plugin-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func pluginSource(metadata protocol.Metadata) string {
	return "uploaded"
}

func pluginHash(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
