package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/protocol"
)

func TestPluginViewIncludesDocumentationForEveryOfficialProtocol(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plugins := center.list()
	pluginsByID := make(map[string]PluginView, len(plugins))
	for _, plugin := range plugins {
		pluginsByID[plugin.Manifest.ID] = plugin
	}
	if manifest := pluginsByID["kling-v4-official"].Manifest; manifest.APIVersion != "yingce.plugin/v2" || manifest.Version != "1.2.1" {
		t.Fatalf("Kling manifest schema=%q release=%q", manifest.APIVersion, manifest.Version)
	}
	packages, err := filepath.Glob(filepath.Join("..", "..", "..", "plugin-packages", "*.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	bundledCount := len(bundledWorkflowPluginManifests())
	packageIDs := make(map[string]bool, len(packages))
	for _, packagePath := range packages {
		data, err := os.ReadFile(packagePath)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := protocol.ParsePluginPackage(data)
		if err != nil {
			t.Fatal(err)
		}
		packageIDs[pkg.Manifest.Metadata.ID] = true
	}
	for _, manifest := range append(bundledPaymentPluginManifests(), bundledSMSPluginManifests()...) {
		if !packageIDs[manifest.Metadata.ID] {
			bundledCount++
		}
	}
	if len(plugins) != len(packages)+bundledCount {
		t.Fatalf("plugin views = %d, official packages plus bundled plugins = %d", len(plugins), len(packages)+bundledCount)
	}
	for _, packagePath := range packages {
		data, err := os.ReadFile(packagePath)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := protocol.ParsePluginPackage(data)
		if err != nil {
			t.Fatalf("parse %s: %v", filepath.Base(packagePath), err)
		}
		plugin, ok := pluginsByID[pkg.Manifest.Metadata.ID]
		if !ok {
			t.Errorf("fresh runtime did not install official plugin %q", pkg.Manifest.Metadata.ID)
			continue
		}
		expectedSource := PluginOriginOfficial
		if isSystemPaymentPluginID(plugin.Manifest.ID) {
			expectedSource = PluginOriginSystem
		}
		if plugin.Source != expectedSource {
			t.Errorf("plugin %q source = %q, want %s", plugin.Manifest.ID, plugin.Source, expectedSource)
		}
		expected := strings.TrimSpace(string(pkg.Files["README.md"])) + "\n\n---\n\n" + strings.TrimSpace(string(pkg.Files["docs/interface.md"]))
		if strings.TrimSpace(plugin.Manifest.Documentation) != expected {
			t.Errorf("freshly installed plugin %q did not expose its complete packaged documentation", plugin.Manifest.ID)
		}
		if !strings.Contains(plugin.Manifest.Documentation, "## Manifest 完整接口定义") {
			t.Errorf("freshly installed plugin %q has no embedded full manifest contract", plugin.Manifest.ID)
		}
	}
}

func TestPluginRuntimeRefreshesExistingOfficialPackageDocumentation(t *testing.T) {
	packagePath := filepath.Join("..", "..", "..", "plugin-packages", "openai-images.yingce-plugin")
	packageData, err := os.ReadFile(packagePath)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(packageData)
	if err != nil {
		t.Fatal(err)
	}
	stale := pkg.Manifest
	stale.Metadata.Documentation = "# OpenAI Images\n\n旧版本摘要。"
	stale.Metadata.Enabled = false
	staleRaw, err := json.Marshal(stale)
	if err != nil {
		t.Fatal(err)
	}
	registryData, err := json.Marshal([]pluginRegistryRecord{{
		ID: pkg.Manifest.Metadata.ID, Raw: staleRaw, Source: PluginOriginOfficial,
		FileName: filepath.Base(packagePath), PackageSHA256: "stale-package-hash",
	}})
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "plugin_registry.json"), registryData, 0o600); err != nil {
		t.Fatal(err)
	}

	center, err := newPluginRuntime(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, plugin := range center.list() {
		if plugin.Manifest.ID != pkg.Manifest.Metadata.ID {
			continue
		}
		expected := strings.TrimSpace(string(pkg.Files["README.md"])) + "\n\n---\n\n" + strings.TrimSpace(string(pkg.Files["docs/interface.md"]))
		if strings.TrimSpace(plugin.Manifest.Documentation) != expected {
			t.Fatal("existing official plugin kept stale documentation instead of importing the rebuilt package")
		}
		if plugin.Status != "disabled" {
			t.Fatalf("official plugin enabled state was not preserved during refresh: %s", plugin.Status)
		}
		if plugin.SHA256 == "" || plugin.SHA256 == "stale-package-hash" {
			t.Fatalf("official plugin package hash was not refreshed: %q", plugin.SHA256)
		}
		return
	}
	t.Fatal("refreshed OpenAI Images plugin is missing")
}

func TestSeedanceUpgradeRetainsInstalledRelease(t *testing.T) {
	const id = "seedance-videos-compatible"
	const deployedDigest = "8d61bc8635c3becf7fdd59e38dd763e2ee160a2287f0bded4494135aeb626e4d"
	for _, test := range []struct{ fixture, digest, status string }{
		{"seedance-2.0.1", "1d875310d9ccffdbe7272a452761d3f5e268c3719cdff643298cc24146c5ac91", "disabled"},
		{"seedance-2.0.1-v1.8.7.2", "a95060565059b023c3d0d413bb746bc777f2056b4cc3b7b2a14e953bdcc8baa3", "enabled"},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			dataDir := t.TempDir()
			t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", filepath.Join("testdata", test.fixture))
			previous, err := newPluginRuntime(dataDir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := previous.setEnabled(id, test.status == "enabled"); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", filepath.Join("..", "..", "..", "plugin-packages"))
			for range 2 {
				current, err := newPluginRuntime(dataDir)
				if err != nil {
					t.Fatal(err)
				}
				installed := current.plugins[id]
				if installed.Status != test.status || installed.Metadata.Version != "2.0.2" || installed.SHA256 != deployedDigest {
					t.Fatalf("installed %s@%s (%s), status %q", id, installed.Metadata.Version, installed.SHA256, installed.Status)
				}
				if _, err := current.verifiedRequestManifest(id, requestPackageVersion{Version: "2.0.1", SHA256: test.digest}, test.status == "enabled"); err != nil {
					t.Fatalf("resolve original release: %v", err)
				}
			}
		})
	}
}

func TestBundledWorkflowPluginsControlAvailability(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{pluginRuntime: center}
	if err := svc.RequireWorkflowPluginForInterface("runninghub-workflow-image"); err == nil {
		t.Fatal("bundled RunningHub plugin was enabled by default")
	}
	if _, err := center.setEnabled(WorkflowPluginRunningHub, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.RequireWorkflowPluginForInterface("runninghub-workflow-image"); err != nil {
		t.Fatalf("enabled RunningHub plugin rejected: %v", err)
	}
	if _, err := center.setEnabled(WorkflowPluginRunningHub, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.RequireWorkflowPluginForInterface("runninghub-workflow-video"); err == nil {
		t.Fatal("disabled RunningHub plugin remained available")
	}
	if got := svc.WorkflowPluginStatuses()[WorkflowPluginRunningHub]; got != "disabled" {
		t.Fatalf("RunningHub status = %q, want disabled", got)
	}
}

func TestBundledProviderCatalogExposesUpstreamOperation(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	catalog := (&Service{pluginRuntime: center}).PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityVideo), false)
	for _, item := range catalog {
		if item.ID != "xai-video" {
			continue
		}
		if item.Create != "POST /v1/videos/generations" || strings.Contains(item.Create, "__host__") {
			t.Fatalf("xAI catalog create operation = %q", item.Create)
		}
		return
	}
	t.Fatal("xAI bundled provider missing from administrator catalog")
}

func TestLecVideoIsSelectableAndExecutableFromPluginRuntime(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{pluginRuntime: center}
	for _, item := range svc.PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityVideo), false) {
		if item.ID != "lec-video" {
			continue
		}
		if !item.Enabled || item.Create != "POST /v1/videos" || item.Poll != "GET /v1/videos/{task_id}" {
			t.Fatalf("Lec catalog entry = %#v", item)
		}
		adapter, ok := svc.protocolRegistry().Resolve("lec-video")
		if !ok || adapter.Metadata().Execution != "declarative" {
			t.Fatalf("Lec adapter unavailable from plugin runtime: %#v", adapter)
		}
		return
	}
	t.Fatal("lec-video missing from administrator protocol catalog")
}

func TestYingceWan3VideoIsSelectableFromPluginRuntime(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{pluginRuntime: center}
	for _, item := range svc.PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityVideo), false) {
		if item.ID != "yingce-wan3-video" {
			continue
		}
		if !item.Enabled || item.Create != "POST /v1/videos" || item.Poll != "GET /v1/videos/{task_id}" {
			t.Fatalf("Yingce Wan 3.0 catalog entry = %#v", item)
		}
		adapter, ok := svc.protocolRegistry().Resolve("yingce-wan3-video")
		if !ok || adapter.Metadata().Execution != "declarative" {
			t.Fatalf("Yingce Wan 3.0 adapter unavailable: %#v", adapter)
		}
		return
	}
	t.Fatal("yingce-wan3-video missing from administrator protocol catalog")
}

func TestMidjourneyProviderCatalogExposesDeclaredParameters(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	catalog := (&Service{pluginRuntime: center}).PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityImage), false)
	want := map[string]string{
		"apimart-midjourney":      "providerOptions",
		"cangyuan-midjourney-v82": "providerOptions",
		"kacang-midjourney":       "providerOptions",
	}
	for providerID, parameterName := range want {
		var item *PluginProviderCatalogItem
		for index := range catalog {
			if catalog[index].ID == providerID {
				item = &catalog[index]
				break
			}
		}
		if item == nil {
			t.Fatalf("provider %q missing from administrator catalog", providerID)
		}
		found := false
		for _, parameter := range item.Parameters {
			if parameter.Name == parameterName && parameter.Mapping != "" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("provider %q parameters = %#v", providerID, item.Parameters)
		}
	}
}

func TestAPIMartMusicProviderCatalog(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	catalog := (&Service{pluginRuntime: center}).PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityAudio), false)
	for _, providerID := range []string{"apimart-flowmusic", "apimart-suno"} {
		found := false
		for _, item := range catalog {
			if item.ID != providerID {
				continue
			}
			found = true
			if item.Create != "POST /v1/music/generations" || item.Poll != "GET /v1/music/tasks/{task_id}" {
				t.Fatalf("%s catalog operations: create=%q poll=%q", providerID, item.Create, item.Poll)
			}
			break
		}
		if !found {
			t.Fatalf("APIMart provider %q missing from administrator catalog", providerID)
		}
	}
}

func TestAPIMartSeedanceProviderCatalog(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	catalog := (&Service{pluginRuntime: center}).PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityVideo), false)
	for _, item := range catalog {
		if item.ID == "apimart-seedance-2" {
			if item.Create != "POST /v1/videos/generations" || item.Poll != "GET /v1/tasks/{task_id}" {
				t.Fatalf("Seedance catalog operations: create=%q poll=%q", item.Create, item.Poll)
			}
			return
		}
	}
	t.Fatal("APIMart Seedance 2.0 missing from administrator catalog")
}

func TestPluginRuntimeIsTheProtocolSourceOfTruth(t *testing.T) {
	dataDir := t.TempDir()
	center, err := newPluginRuntime(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := center.registrySnapshot().List("", "", false); len(got) == 0 {
		t.Fatal("bundled providers were not reconciled into the unified plugin registry")
	}
	if _, err := center.install([]byte(`{"apiVersion":"yingce.plugin/v1"}`), "legacy.json"); err == nil {
		t.Fatal("bare JSON manifest was accepted by the upload runtime")
	}
	manifest := []byte(`{"apiVersion":"yingce.plugin/v1","id":"uploaded-runtime","version":"1.0.0","name":"Uploaded Runtime","author":"Test","documentation":"# Uploaded Runtime","contributes":{"providers":[{"id":"uploaded-runtime","label":"Uploaded Runtime","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"prompt":"request.prompt"}},"response":{"statusPaths":["status"]}}]}}`)
	archive := testPluginPackage(t, manifest)
	plugin, err := center.install(archive, "uploaded-runtime.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	if plugin.Status != "enabled" || !center.registrySnapshot().IsCapability("uploaded-runtime", protocol.CapabilityVideo) {
		t.Fatalf("installed plugin was not activated: %#v", plugin)
	}
	repeated, err := center.install(archive, "same-package.yingce-plugin")
	if err != nil || repeated.SHA256 != plugin.SHA256 || !repeated.UpdatedAt.Equal(plugin.UpdatedAt) {
		t.Fatalf("reinstall changed release: %#v err=%v", repeated, err)
	}
	changed := testPluginPackage(t, bytes.ReplaceAll(manifest, []byte("/tasks"), []byte("/other")))
	if _, err := center.install(changed, "changed-package.yingce-plugin"); err == nil || !strings.Contains(err.Error(), "摘要不同") {
		t.Fatalf("same version replacement: %v", err)
	}
	updatedManifest := []byte(`{"apiVersion":"yingce.plugin/v1","id":"uploaded-runtime","version":"2.0.0","name":"Uploaded Runtime v2","author":"Test","documentation":"# Uploaded Runtime v2","contributes":{"providers":[{"id":"uploaded-runtime","label":"Uploaded Runtime v2","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"prompt":"request.prompt"}},"response":{"statusPaths":["status"]}}]}}`)
	updated, err := center.install(testPluginPackage(t, updatedManifest), "uploaded-runtime-v2.yingce-plugin")
	if err != nil || updated.Manifest.Version != "2.0.0" || updated.Manifest.Name != "Uploaded Runtime v2" {
		t.Fatalf("plugin update = %#v, err = %v", updated, err)
	}
	if _, err := center.setEnabled("uploaded-runtime", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := center.registrySnapshot().Resolve("uploaded-runtime"); !ok {
		t.Fatal("disabled plugin was removed from registry snapshot instead of being represented as unavailable")
	}
	if center.registrySnapshot().IsCapability("uploaded-runtime", protocol.CapabilityVideo) {
		t.Fatal("disabled plugin remained selectable")
	}
	if err := center.uninstall("uploaded-runtime"); err != nil {
		t.Fatal(err)
	}
	if _, ok := center.registrySnapshot().Resolve("uploaded-runtime"); ok {
		t.Fatal("uninstalled plugin remained selectable")
	}
}

func TestPluginRuntimeReloadsSharedReleases(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("CANVAS_PLUGIN_REGISTRY_FOLLOWER", "")
	writer, err := newPluginRuntime(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(writer.registryPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CANVAS_PLUGIN_REGISTRY_FOLLOWER", "true")
	reader, err := newPluginRuntime(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(writer.registryPath)
	if err != nil || !sameOfficialPluginFile(before, after) {
		t.Fatal("follower rewrote the shared registry")
	}
	manifest := []byte(`{"apiVersion":"yingce.plugin/v1","id":"shared-video","version":"1.0.0","name":"Shared Video","author":"Test","documentation":"# Shared Video","contributes":{"providers":[{"id":"shared-video","label":"Shared Video","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"prompt":"request.prompt"}},"response":{"statusPaths":["status"]}}]}}`)
	first, err := writer.install(testPluginPackage(t, manifest), "shared-video.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := selectModelRelease(reader.registrySnapshot(), "shared-video", first.SHA256); err != nil {
		t.Fatalf("running follower missed first release: %v", err)
	}
	second, err := writer.install(testPluginPackage(t, bytes.ReplaceAll(manifest, []byte("1.0.0"), []byte("1.1.0"))), "shared-video.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := selectModelRelease(reader.registrySnapshot(), "shared-video", second.SHA256); err != nil {
		t.Fatalf("running follower missed updated release: %v", err)
	}
	if _, err := reader.registrySnapshot().BoundRelease("shared-video", first.SHA256); err != nil {
		t.Fatalf("existing tasks lost the first release: %v", err)
	}
	if _, err := writer.setEnabled("shared-video", false); err != nil {
		t.Fatal(err)
	}
	if _, err := selectModelRelease(reader.registrySnapshot(), "shared-video", second.SHA256); err == nil {
		t.Fatal("follower continued selecting disabled release")
	}
}

func TestPluginRuntimeDropsRemovedOfficialProtocol(t *testing.T) {
	staleManifest := json.RawMessage(`{"apiVersion":"yingce.plugin/v2","id":"removed-official-protocol","version":"1.0.0","name":"Removed Official Protocol","author":"Test","documentation":"# Removed\n\n## 影策运行时合同","contributes":{"providers":[{"id":"removed-official-protocol","label":"Removed","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","body":{"prompt":{"$ref":"request.prompt"}}},"response":{"status":"pending"}}]}}`)
	registryData, err := json.Marshal([]pluginRegistryRecord{{ID: "removed-official-protocol", Raw: staleManifest, Source: PluginOriginOfficial}})
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "plugin_registry.json"), registryData, 0o600); err != nil {
		t.Fatal(err)
	}
	center, err := newPluginRuntime(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := center.registrySnapshot().Resolve("removed-official-protocol"); ok {
		t.Fatal("removed official protocol survived bootstrap")
	}
}

func TestPluginRuntimeRejectsPersistedUploadedPaymentProvider(t *testing.T) {
	manifest := json.RawMessage(`{"apiVersion":"yingce.plugin/v1","id":"uploaded-payment-provider","version":"1.0.0","name":"Uploaded Payment Provider","author":"Test","enabled":true,"runtime":{"backend":"host:untrusted-payment"},"contributes":{"paymentProviders":[{"id":"untrusted-payment","label":"Untrusted Payment","icon":"brand:untrusted","checkoutMode":"redirect","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}}`)
	registryData, err := json.Marshal([]pluginRegistryRecord{{ID: "uploaded-payment-provider", Raw: manifest, Source: "uploaded"}})
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "plugin_registry.json"), registryData, 0o600); err != nil {
		t.Fatal(err)
	}
	center, err := newPluginRuntime(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, plugin := range center.list() {
		if plugin.Manifest.ID != "uploaded-payment-provider" {
			continue
		}
		if plugin.Status != "invalid" || !strings.Contains(plugin.Error, "系统宿主适配器") {
			t.Fatalf("persisted uploaded payment plugin = %#v", plugin)
		}
		return
	}
	t.Fatal("persisted uploaded payment plugin was not retained as invalid")
}

func TestAutoDLPluginPackageLoadsAsOfficialRuntime(t *testing.T) {
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var plugin *PluginView
	for _, item := range center.list() {
		if item.Manifest.ID == "autodl-comfyui" {
			copy := item
			plugin = &copy
			break
		}
	}
	if plugin == nil || plugin.Status != "enabled" || plugin.Source != PluginOriginOfficial || plugin.Package != protocol.PluginPackageFormat {
		t.Fatalf("official AutoDL plugin = %#v", plugin)
	}
	if !center.registrySnapshot().IsCapability("autodl-comfyui", protocol.CapabilityVideo) {
		t.Fatal("AutoDL package provider was not registered")
	}
	catalog := (&Service{pluginRuntime: center}).PluginProviderCatalog(string(protocol.SurfaceAdminSystemChannel), string(protocol.CapabilityVideo), false)
	var autoDL *PluginProviderCatalogItem
	for index := range catalog {
		if catalog[index].ID == "autodl-comfyui" {
			autoDL = &catalog[index]
		}
		if catalog[index].ID == "autodl-comfyui-plugin" {
			t.Fatal("legacy AutoDL provider ID leaked into administrator catalog")
		}
	}
	if autoDL == nil || len(autoDL.Workflows) == 0 {
		t.Fatalf("AutoDL administrator catalog = %#v", catalog)
	}
}

func TestDeclarativeProtocolRuntimeExecutesCreatePollAndDownload(t *testing.T) {
	allowLoopbackProviderTest(t)
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
			"id":"test-declarative-video-runtime","version":"1.0.0","name":"Test Declarative Video","author":"Test","documentation":"# Test Declarative Video",
		"contributes":{"providers":[{"id":"test-declarative-video-runtime","label":"Test Declarative Video","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"model":"request.model","prompt":"request.prompt","seconds":"request.duration"}},"poll":{"method":"GET","path":"/tasks/{{taskId}}","intervalSeconds":5},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultPaths":["video_url"],"resultKind":"video"}}]}
	}`)
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.install(testPluginPackage(t, manifest), "test-declarative-video-runtime.yingce-plugin"); err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task-1","status":"pending"}`))
		case "/v1/tasks/task-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task-1","status":"succeeded","video_url":"` + server.URL + `/media.mp4"}`))
		case "/media.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "test-model", APIFormat: "openai", InterfaceType: "test-declarative-video-runtime"}
	ctx, cancel := context.WithTimeout(withProtocolRegistry(t.Context(), center.registrySnapshot()), 15*time.Second)
	defer cancel()
	result, err := runVideoTask(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config})
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" {
		t.Fatalf("result = %#v", result)
	}
}

func TestDeclarativeProtocolWaitsForLateCompletedResult(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-declarative-late-result","version":"1.0.0","name":"Test Declarative Late Result","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-declarative-late-result","label":"Test Declarative Late Result","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks"},"poll":{"method":"GET","path":"/tasks/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultPaths":["video_url"],"resultKind":"video"}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	pollCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task-late-result","status":"completed","video_url":""}`))
		case "/v1/tasks/task-late-result":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			if pollCalls == 1 {
				_, _ = w.Write([]byte(`{"id":"task-late-result","status":"completed","video_url":""}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"task-late-result","status":"completed","video_url":"` + server.URL + `/media.mp4"}`))
		case "/media.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := runProtocolAdapterTaskWithPolicy(context.Background(), canvasGenerationInput{
		Mode: "video", Config: providerConfig{BaseURL: server.URL + "/v1", InterfaceType: "test-declarative-late-result"},
	}, adapter, fastVideoPollPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" || pollCalls != 2 {
		t.Fatalf("result = %#v, poll calls = %d", result, pollCalls)
	}
}

func TestDeclarativeProtocolPollingPolicyOnlyChangesVideoBehavior(t *testing.T) {
	t.Setenv(asyncPollTransientRetriesEnv, "")
	video := declarativeProtocolPollPolicy("video", 0)
	if video.InitialDelay != 0 || video.Interval != defaultVideoPollInterval || !video.RetryTransient {
		t.Fatalf("video polling policy = %#v, want immediate resilient polling", video)
	}

	// 非视频任务忽略清单声明的轮询间隔（上游 v1.9.0）。
	image := declarativeProtocolPollPolicy("image", 5)
	if image.InitialDelay != 0 || image.Interval != 2500*time.Millisecond || image.RetryTransient || image.TransientRetryLimit != 0 {
		t.Fatalf("image polling policy = %#v, want immediate fail-fast polling by default", image)
	}
}

func TestBriaUnknownStatusRetriesOnlyWithoutExplicitError(t *testing.T) {
	if !briaStatusAwaitingRegistration("bria-v2-video-edit-replace-background", []byte(`{"request_id":"job-1","status":"UNKNOWN"}`)) {
		t.Fatal("a bare Bria UNKNOWN should be retried")
	}
	for _, body := range []string{
		`{"status":"UNKNOWN","error":{"message":"expired"}}`,
		`{"status":"UNKNOWN","message":"expired"}`,
		`{"status":"FAILED"}`,
	} {
		if briaStatusAwaitingRegistration("bria-v2-video-edit-replace-background", []byte(body)) {
			t.Fatalf("terminal Bria response treated as transient: %s", body)
		}
	}
	if briaStatusAwaitingRegistration("another-provider", []byte(`{"status":"UNKNOWN"}`)) {
		t.Fatal("non-Bria status should retain its existing meaning")
	}
}

func TestDeclarativeBriaPollRecoversFromEarlyUnknown(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-bria-early-unknown","version":"1.0.0","name":"Test Bria Early Unknown","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"bria-v2-video-edit-test","label":"Test Bria Video","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"model":"request.model"}},"poll":{"method":"GET","path":"/tasks/{{taskId}}"},"response":{"taskIdPaths":["request_id"],"statusPaths":["status"],"resultPaths":["result.video_url"],"resultKind":"video"}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	pollCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			_, _ = w.Write([]byte(`{"request_id":"bria-job-1","status":"IN_PROGRESS"}`))
		case "/v1/tasks/bria-job-1":
			pollCalls++
			if pollCalls == 1 {
				_, _ = w.Write([]byte(`{"request_id":"unrelated-unknown-id","status":"UNKNOWN"}`))
				return
			}
			_, _ = w.Write([]byte(`{"request_id":"bria-job-1","status":"COMPLETED","result":{"video_url":"` + server.URL + `/media.mp4"}}`))
		case "/media.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "video-model", InterfaceType: "bria-v2-video-edit-test"}
	result, err := runProtocolAdapterTaskWithPolicy(context.Background(), canvasGenerationInput{Mode: "video", Prompt: "test", Config: config}, adapter, fastVideoPollPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" || pollCalls != 2 {
		t.Fatalf("result = %#v, poll calls = %d", result, pollCalls)
	}
}

func TestDeclarativeProtocolPollRecoversFromTransientGatewayFailure(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-declarative-video-retry","version":"1.0.0","name":"Test Declarative Video Retry","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-declarative-video-retry","label":"Test Declarative Video Retry","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"model":"request.model"}},"poll":{"method":"GET","path":"/tasks/{{taskId}}","intervalSeconds":5},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultPaths":["video_url"],"resultKind":"video"}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	createCalls := 0
	pollCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			createCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"pending"}`))
		case "/v1/tasks/provider-task-1":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			if pollCalls == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"message":"temporary gateway failure"}`))
				return
			}
			if pollCalls == 2 {
				_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"processing"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"succeeded","video_url":"` + server.URL + `/media.mp4"}`))
		case "/media.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "video-model", InterfaceType: "test-declarative-video-retry"}
	ctx := context.Background()
	policy := declarativeProtocolPollPolicy("video", adapter.Metadata().PollIntervalSeconds)
	var waits []time.Duration
	policy.Sleep = func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		return nil
	}
	result, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config}, adapter, policy)
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" || createCalls != 1 || pollCalls != 3 {
		t.Fatalf("result = %#v, create calls = %d, poll calls = %d", result, createCalls, pollCalls)
	}
	if !slices.Equal(waits, []time.Duration{5 * time.Second, defaultVideoPollInterval, 5 * time.Second}) {
		t.Fatalf("initial, retry and pending delays = %v", waits)
	}
}

func TestDeclarativeProtocolRetriesResultDownloadWithoutRepolling(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-declarative-download-retry","version":"1.0.0","name":"Test Declarative Download Retry","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-declarative-download-retry","label":"Test Declarative Download Retry","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"model":"request.model"}},"poll":{"method":"GET","path":"/tasks/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultPaths":["video_url"],"resultKind":"video"}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	pollCalls := 0
	downloadCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"pending"}`))
		case "/v1/tasks/provider-task-1":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"succeeded","video_url":"` + server.URL + `/media.mp4"}`))
		case "/media.mp4":
			downloadCalls++
			if downloadCalls == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "video-model", InterfaceType: "test-declarative-download-retry"}
	ctx := context.Background()
	result, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config}, adapter, fastVideoPollPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" || pollCalls != 1 || downloadCalls != 2 {
		t.Fatalf("result = %#v, poll calls = %d, download calls = %d", result, pollCalls, downloadCalls)
	}
}

func TestDeclarativeProtocolRuntimeGeneratesPerCreateIdempotencyKey(t *testing.T) {
	allowLoopbackProviderTest(t)
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-idempotency-key-runtime","version":"1.0.0","name":"Test Idempotency Key","author":"Test","documentation":"# Test Idempotency Key",
		"contributes":{"providers":[{"id":"test-idempotency-key-runtime","label":"Test Idempotency Key","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","headers":{"Idempotency-Key":{"$ref":"request.extra.idempotencyKey"}},"body":{"model":{"$ref":"request.model"},"prompt":{"$ref":"request.prompt"}}},"poll":{"method":"GET","path":"/tasks/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultPaths":["video_url"],"resultKind":"video"}}]}
	}`)
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.install(testPluginPackage(t, manifest), "test-idempotency-key-runtime.yingce-plugin"); err != nil {
		t.Fatal(err)
	}

	var keys []string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			key := r.Header.Get("Idempotency-Key")
			if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(key) {
				t.Errorf("Idempotency-Key = %q, want UUID", key)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode create body: %v", err)
			}
			if _, ok := body["idempotencyKey"]; ok {
				t.Error("host idempotency key leaked into provider JSON body")
			}
			keys = append(keys, key)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task-1","status":"pending"}`))
		case "/v1/tasks/task-1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"task-1","status":"succeeded","video_url":"` + server.URL + `/media.mp4"}`))
		case "/media.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "test-model", APIFormat: "openai", InterfaceType: "test-idempotency-key-runtime"}
	ctx := context.Background()
	ctx = withProtocolRegistry(ctx, center.registrySnapshot())
	adapter, ok := declarativeProtocolAdapterForContext(ctx, config.InterfaceType)
	if !ok {
		t.Fatal("declarative adapter is unavailable")
	}
	for i := 0; i < 2; i++ {
		result, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config}, adapter, fastVideoPollPolicy())
		if err != nil {
			t.Fatal(err)
		}
		if result["mode"] != "video" {
			t.Fatalf("result = %#v", result)
		}
	}
	if len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("create idempotency keys = %#v, want two different UUIDs", keys)
	}
}

func TestDeclarativeNewAPIChannel2TaskNotExistRetry(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter := newDeclarativeNewAPIChannel2TestAdapter(t)
	createCalls := 0
	pollCalls := 0
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/video/generations":
			createCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"pending"}`))
		case "/v1/video/generations/provider-task-1":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			if pollCalls <= 2 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":"task_not_exist","data":null,"message":"task_not_exist"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"succeeded","video_url":"` + server.URL + `/media.mp4"}`))
		case "/media.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "video-model", InterfaceType: "newapi-channel-2"}
	ctx := context.Background()
	result, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config}, adapter, fastVideoPollPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if result["mode"] != "video" || createCalls != 1 || pollCalls != 3 {
		t.Fatalf("result = %#v, create calls = %d, poll calls = %d", result, createCalls, pollCalls)
	}
}

func TestDeclarativeNewAPIChannel2TaskNotExistExhaustion(t *testing.T) {
	allowLoopbackProviderTest(t)
	adapter := newDeclarativeNewAPIChannel2TestAdapter(t)
	createCalls := 0
	pollCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/video/generations":
			createCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"provider-task-1","status":"pending"}`))
		case "/v1/video/generations/provider-task-1":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"task_not_exist","message":"task_not_exist"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "video-model", InterfaceType: "newapi-channel-2"}
	ctx := context.Background()
	_, err := runProtocolAdapterTaskWithPolicy(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config}, adapter, fastVideoPollPolicy())
	var httpErr providerHTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("error = %#v, want provider HTTP error", err)
	}
	if createCalls != 1 || pollCalls != 3 {
		t.Fatalf("create calls = %d, poll calls = %d, want 1 and 3", createCalls, pollCalls)
	}
}

func TestDeclarativeMiniMaxFailureReachesTaskError(t *testing.T) {
	allowLoopbackProviderTest(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "plugin-packages", "minimax-hailuo-video-v2.yingce-plugin"))
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil)
	if err != nil || len(adapters) != 1 {
		t.Fatalf("load MiniMax adapter: count=%d, error=%v", len(adapters), err)
	}
	const message = "content[1].image_url: media dimensions must be between 256 and 5760 pixels"
	const failedResponse = `{"task":{"id":"video-1","status":"failed","error":{"code":"2013","message":"` + message + `"}}}`
	for _, phase := range []string{"create", "poll"} {
		t.Run(phase, func(t *testing.T) {
			createCalls, pollCalls := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/v2/video_generation":
					createCalls++
					if phase == "create" {
						_, _ = w.Write([]byte(failedResponse))
					} else {
						_, _ = w.Write([]byte(`{"task":{"id":"video-1","status":"pending"}}`))
					}
				case "/v2/query/video_generation/video-1":
					pollCalls++
					_, _ = w.Write([]byte(failedResponse))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			config := providerConfig{BaseURL: server.URL, APIKey: "test-key", Model: "MiniMax-H3", InterfaceType: "minimax-video", VideoSeconds: "12"}
			result, err := runProtocolAdapterTaskWithPolicy(context.Background(), canvasGenerationInput{Mode: "video", Prompt: "test", Config: config}, adapters[0], fastVideoPollPolicy())
			want := "声明式协议任务失败（任务 video-1）：" + message
			if result != nil || err == nil || taskFailureMessage(err) != want {
				t.Fatalf("result=%#v, error=%v, want task error %q", result, err, want)
			}
			wantPollCalls := 0
			if phase == "poll" {
				wantPollCalls = 1
			}
			if createCalls != 1 || pollCalls != wantPollCalls {
				t.Fatalf("create calls=%d, poll calls=%d; failed tasks must not be retried", createCalls, pollCalls)
			}
		})
	}
}

func TestProviderTaskNotReadyStrictClassification(t *testing.T) {
	tests := []struct {
		name string
		err  providerHTTPError
		want bool
	}{
		{name: "error code", err: providerHTTPError{StatusCode: 400, Body: `{"code":"task_not_exist"}`}, want: true},
		{name: "error message", err: providerHTTPError{StatusCode: 400, Body: `{"message":"task_not_exist"}`}, want: true},
		{name: "not found spelling", err: providerHTTPError{StatusCode: 404, Body: `{"code":"task_not_found"}`}, want: true},
		{name: "other status", err: providerHTTPError{StatusCode: 502, Body: `{"code":"task_not_exist"}`}},
		{name: "unstructured body", err: providerHTTPError{StatusCode: 400, Body: "task_not_exist"}},
		{name: "partial match", err: providerHTTPError{StatusCode: 400, Body: `{"code":"task_not_exist_later"}`}},
		{name: "other provider error", err: providerHTTPError{StatusCode: 400, Body: `{"code":"invalid_parameter"}`}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isProviderTaskNotReadyError(test.err); got != test.want {
				t.Fatalf("isProviderTaskNotReadyError() = %v, want %v", got, test.want)
			}
		})
	}
}

func newDeclarativeNewAPIChannel2TestAdapter(t *testing.T) protocol.Adapter {
	t.Helper()
	adapter, err := protocol.LoadManifest([]byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"newapi-channel-2","version":"1.0.0","name":"NewAPI Channel 2","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"newapi-channel-2","label":"NewAPI Channel 2","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/video/generations","fields":{"model":"request.model"}},"poll":{"method":"GET","path":"/video/generations/{{taskId}}"},"response":{"taskIdPaths":["id"],"statusPaths":["status"],"resultPaths":["video_url"],"resultKind":"video"}}]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func TestDeclarativeProtocolRecoveryQueriesExistingTaskWithoutCreating(t *testing.T) {
	allowLoopbackProviderTest(t)
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v2",
		"id":"test-declarative-video-recovery","version":"1.0.0","name":"Test Declarative Video Recovery","author":"Test","documentation":"# Test Declarative Video Recovery",
		"contributes":{"providers":[{"id":"test-declarative-video-recovery","label":"Test Declarative Video Recovery","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","body":{"model":{"$ref":"request.model"}}},"poll":{"method":"GET","path":"/videos/{{taskId}}"},"result":{"method":"GET","path":"/videos/{{taskId}}/content"},"response":{"taskId":{"$coalesce":[{"$ref":"response.id"},{"$ref":"taskId"}]},"status":{"$coalesce":[{"$ref":"response.status"},"pending"]}}}]}
	}`)
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.install(testPluginPackage(t, manifest), "test-declarative-video-recovery.yingce-plugin"); err != nil {
		t.Fatal(err)
	}

	createCalls := 0
	pollCalls := 0
	downloadCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/tasks":
			createCalls++
			http.Error(w, "recovery must not create", http.StatusConflict)
		case "/v1/videos/existing-task":
			pollCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"existing-task","status":"completed"}`))
		case "/v1/videos/existing-task/content":
			downloadCalls++
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "test-model", APIFormat: "openai", InterfaceType: "test-declarative-video-recovery"}
	ctx := context.Background()
	ctx = withProtocolRegistry(ctx, center.registrySnapshot())
	adapter, ok := declarativeProtocolAdapterForContext(ctx, config.InterfaceType)
	if !ok {
		t.Fatal("declarative recovery adapter is unavailable")
	}
	result, status, err := queryProtocolAdapterVideoTask(ctx, canvasGenerationInput{Mode: "video", Prompt: "a clip", Config: config}, adapter, "existing-task")
	if err != nil {
		t.Fatal(err)
	}
	if status != string(protocol.StatusSucceeded) || result["mode"] != "video" || createCalls != 0 || pollCalls != 1 || downloadCalls != 1 {
		t.Fatalf("recovery result=%#v status=%q calls=create:%d poll:%d download:%d", result, status, createCalls, pollCalls, downloadCalls)
	}
}

func TestDeclarativeProtocolRuntimeMapsReferenceImageURL(t *testing.T) {
	allowLoopbackProviderTest(t)
	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-declarative-reference-image-runtime","version":"1.0.0","name":"Test Declarative Reference Image","author":"Test","documentation":"# Test Declarative Reference Image",
		"contributes":{"providers":[{"id":"test-declarative-reference-image-runtime","label":"Test Declarative Reference Image","capabilities":["video"],"scopes":["canvas"],"create":{"method":"POST","path":"/tasks","fields":{"prompt":"request.prompt","ref_image_0":"request.images.0.url"}},"response":{"statusPaths":["status"],"messagePaths":["msg"]}}]}
	}`)
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.install(testPluginPackage(t, manifest), "test-declarative-reference-image-runtime.yingce-plugin"); err != nil {
		t.Fatal(err)
	}

	var createBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tasks" {
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&createBody); err != nil {
			t.Errorf("decode create body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"failed","msg":"stop after request capture"}`))
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL + "/v1", APIKey: "key", Model: "test-model", APIFormat: "openai", InterfaceType: "test-declarative-reference-image-runtime"}
	ctx := context.Background()
	ctx = withProtocolRegistry(ctx, center.registrySnapshot())
	_, err = runDeclarativeProtocolTask(ctx, canvasGenerationInput{
		Mode: "video", Prompt: "a clip", Config: config,
		ReferenceImages: []providerMedia{{URL: "https://cdn.example/reference.png"}},
	})
	if err == nil || !strings.Contains(err.Error(), "stop after request capture") {
		t.Fatalf("runDeclarativeProtocolTask() error = %v", err)
	}
	if createBody["prompt"] != "a clip" || createBody["ref_image_0"] != "https://cdn.example/reference.png" {
		t.Fatalf("create body = %#v", createBody)
	}
}

func allowLoopbackProviderTest(t *testing.T) {
	t.Helper()
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
}

func testPluginPackage(t *testing.T, manifest []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(manifest); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// 未声明能力时显式关闭网关默认思考；已声明能力时遵循模型的档位和默认值。
func TestDeclarativeClaudeWireThinkingCapabilities(t *testing.T) {
	allowLoopbackProviderTest(t)
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"deepseek-flash\"}}\n\nevent: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"正文\"}}\n\nevent: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	manifest := []byte(`{
		"apiVersion":"yingce.plugin/v1",
		"id":"test-declarative-claude-thinking","version":"1.0.0","name":"Test Declarative Claude Thinking","author":"Test","documentation":"# Test",
		"contributes":{"providers":[{"id":"test-declarative-claude-thinking","label":"Test Declarative Claude Thinking","capabilities":["text"],"scopes":["canvas"],"create":{"method":"POST","path":"/v1/messages","fields":{"model":"request.model","messages":"request.messages","max_tokens":"request.extra.max_tokens","thinking":"request.providerOptions.test-declarative-claude-thinking.thinking"}},"response":{"status":"succeeded","textPaths":["content.0.text"]}}]}
	}`)
	center, err := newPluginRuntime(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := center.install(testPluginPackage(t, manifest), "test-declarative-claude-thinking.yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	config := providerConfig{BaseURL: server.URL, APIKey: "key", Model: "deepseek-flash", APIFormat: "anthropic", InterfaceType: "test-declarative-claude-thinking"}
	ctx := withProtocolRegistry(context.Background(), center.registrySnapshot())
	adapter, ok := declarativeProtocolAdapterForContext(ctx, config.InterfaceType)
	if !ok {
		t.Fatal("declarative adapter is unavailable")
	}
	adaptive := mustThinkingPreset(t, "claude-adaptive", protocol.TextWireClaude)
	adaptiveDefault := *adaptive
	adaptiveDefault.Default = ThinkingLevelHigh
	toggle := mustThinkingPreset(t, "thinking-type-toggle", protocol.TextWireClaude)
	for _, tt := range []struct {
		name         string
		capability   *TextThinkingConfig
		level        string
		thinkingType string
		effort       string
		budget       int
	}{
		{name: "legacy default", thinkingType: "disabled"},
		{name: "legacy auto", level: "auto", thinkingType: "disabled"},
		{name: "legacy explicit off", level: "off", thinkingType: "disabled"},
		{name: "legacy on retains budget", level: "high", thinkingType: "enabled", budget: 1024},
		{name: "adaptive auto without default", capability: adaptive, level: "auto"},
		{name: "adaptive auto uses model default", capability: &adaptiveDefault, level: "auto", thinkingType: "adaptive", effort: "high"},
		{name: "adaptive high", capability: adaptive, level: "high", thinkingType: "adaptive", effort: "high"},
		{name: "adaptive max", capability: adaptive, level: "max", thinkingType: "adaptive", effort: "max"},
		{name: "adaptive off normalizes to lowest", capability: adaptive, level: "off", thinkingType: "adaptive", effort: "low"},
		{name: "toggle auto without default", capability: toggle, level: "auto"},
		{name: "toggle explicit off", capability: toggle, level: "off", thinkingType: "disabled"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := canvasGenerationInput{Mode: "text", Prompt: "describe", Config: config, StreamText: true,
				TextOptions: canvasTextOptions{ThinkingLevel: tt.level}}
			if tt.capability != nil {
				input.Config.CapabilityConfig = &ModelCapabilityConfig{Text: &TextCapabilityConfig{Thinking: tt.capability}}
			}
			gotBody = nil
			result, err := runProtocolAdapterTaskWithPolicy(ctx, input, adapter, fastVideoPollPolicy())
			if err != nil {
				t.Fatal(err)
			}
			if result["text"] != "正文" {
				t.Fatalf("text result = %#v", result)
			}
			var body map[string]interface{}
			if err := json.Unmarshal(gotBody, &body); err != nil {
				t.Fatal(err)
			}
			thinking, _ := body["thinking"].(map[string]interface{})
			if tt.thinkingType == "" {
				if _, exists := body["thinking"]; exists {
					t.Fatalf("model default must omit thinking: %#v", body)
				}
			} else if thinking["type"] != tt.thinkingType {
				t.Fatalf("request thinking = %#v, want type %q", body["thinking"], tt.thinkingType)
			}
			if tt.budget == 0 {
				if _, exists := thinking["budget_tokens"]; exists {
					t.Fatalf("unexpected thinking budget: %#v", thinking)
				}
			} else if intFromAny(thinking["budget_tokens"]) != tt.budget {
				t.Fatalf("request thinking budget = %#v, want %d", thinking["budget_tokens"], tt.budget)
			}
			if tt.effort == "" {
				if _, exists := body["output_config"]; exists {
					t.Fatalf("unexpected output_config: %#v", body["output_config"])
				}
			} else if output, _ := body["output_config"].(map[string]interface{}); output["effort"] != tt.effort {
				t.Fatalf("request output_config = %#v, want effort %q", output, tt.effort)
			}
		})
	}
}
