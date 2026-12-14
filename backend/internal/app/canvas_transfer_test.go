package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func canvasTransferTestService(t *testing.T, loggers ...logger.Interface) (*Service, []byte) {
	t.Helper()
	db := newSQLiteTestDB(t)
	db.Logger = logger.Default.LogMode(logger.Silent)
	if len(loggers) > 0 {
		db.Logger = loggers[0]
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), t.TempDir())
	data := testPNG(t, 8, 8)
	resource := model.Resource{ID: "transfer-file", UserID: "alice", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "users/alice/test.png", Kind: "image", MimeType: "image/png", Size: int64(len(data)), Width: 8, Height: 8}
	if err := svc.repo.CreateResource(&resource); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(svc.dataDir, "resources", resource.ObjectKey)
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0640); err != nil {
		t.Fatal(err)
	}
	payload := `{"id":"source-canvas","title":"测试画布","nodes":[{"id":"image","title":"人物","type":"image","position":{"x":10,"y":20},"width":100,"height":100,"metadata":{"storageKey":"resource:transfer-file","content":"/api/resources/transfer-file/file","status":"success"}}],"connections":[],"previsScenes":[]}`
	if err := svc.repo.Create(&model.CanvasProject{ID: "source-canvas", UserID: "alice", Title: "测试画布", PayloadJSON: payload, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	return svc, data
}

type transferUsageQueryLogger struct {
	logger.Interface
	enabled     bool
	queries     int
	fileQueries int
}

func (l *transferUsageQueryLogger) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	query, _ := sql()
	if l.enabled && strings.Contains(query, "AS asset_count") {
		l.queries++
	}
	if l.enabled && (strings.Contains(query, "FROM `resources`") || strings.Contains(query, "FROM `resource_objects`")) {
		l.fileQueries++
	}
}

func TestCanvasTransferExportBatchesFileDependencies(t *testing.T) {
	for _, mode := range []string{"portable", "internal"} {
		t.Run(mode, func(t *testing.T) {
			queries := []int{}
			for _, count := range []int{1, 100} {
				queryLog := &transferUsageQueryLogger{Interface: logger.Default.LogMode(logger.Silent)}
				svc, _ := canvasTransferTestService(t, queryLog)
				nodes := []any{}
				for i := 0; i < count; i++ {
					id := fmt.Sprintf("batch-file-%d", i)
					if err := svc.repo.CreateResource(&model.Resource{ID: id, UserID: "alice", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: id + ".png", Kind: "image", MimeType: "image/png", Size: 7}); err != nil {
						t.Fatal(err)
					}
					nodes = append(nodes, map[string]any{"id": id, "type": "image", "metadata": map[string]any{"storageKey": "resource:" + id}})
				}
				if err := svc.repo.Create(&model.CanvasProject{ID: "batch-canvas", UserID: "alice", PayloadJSON: mustJSON(map[string]any{"id": "batch-canvas", "nodes": nodes, "connections": []any{}})}); err != nil {
					t.Fatal(err)
				}
				queryLog.enabled = true
				exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"batch-canvas"}, Mode: mode})
				if err != nil || exported.FileCount != count {
					t.Fatalf("files=%d expected=%d err=%v", exported.FileCount, count, err)
				}
				queries = append(queries, queryLog.fileQueries)
			}
			if queries[0] == 0 || queries[0] != queries[1] {
				t.Fatalf("导出文件仍逐个查询：%v", queries)
			}
		})
	}
}

func TestCanvasTransferAssetUsageQueriesAndCumulativeQuota(t *testing.T) {
	queryLog := &transferUsageQueryLogger{Interface: logger.Default.LogMode(logger.Silent)}
	svc, png := canvasTransferTestService(t, queryLog)
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	for _, scenario := range []string{"allowed", "asset-limit", "byte-limit"} {
		t.Run(scenario, func(t *testing.T) {
			if _, err := svc.UpdateRuntimePolicySetting(actor, defaultRuntimePolicy()); err != nil {
				t.Fatal(err)
			}
			exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "portable"})
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := svc.WriteCanvasTransferExport("alice", exported.ID, &output); err != nil {
				t.Fatal(err)
			}
			manifest, _, err := canvastransfer.ReadArchive(bytes.NewReader(output.Bytes()), int64(output.Len()))
			if err != nil {
				t.Fatal(err)
			}
			content := "正文"
			if scenario == "byte-limit" {
				content = strings.Repeat("x", 350000)
			}
			for i := 0; i < 3; i++ {
				id := fmt.Sprintf("text-%d", i)
				manifest.Snapshot.Assets = append(manifest.Snapshot.Assets, canvastransfer.Asset{ID: id, Payload: canvastransfer.Document{"id": id, "kind": "text", "title": id, "coverUrl": "", "tags": []any{}, "data": canvastransfer.Document{"content": content}}})
			}
			userID := "recipient-" + scenario
			prepared, err := svc.PrepareCanvasTransferImport(userID, CanvasTransferImportRequest{RequestID: scenario, Manifest: manifest})
			if err != nil {
				t.Fatal(err)
			}
			file := manifest.Snapshot.Files[0]
			if _, err := svc.UploadCanvasTransferFile(userID, prepared.ID, file.ID, multipartFileHeader(t, "test.png", "image/png", png)); err != nil {
				t.Fatal(err)
			}
			policy := defaultRuntimePolicy()
			if scenario == "asset-limit" {
				policy.Resource.AssetCount = 3
			}
			if scenario == "byte-limit" {
				policy.Resource.StructuredDataMB = 1
			}
			if _, err := svc.UpdateRuntimePolicySetting(actor, policy); err != nil {
				t.Fatal(err)
			}
			queryLog.queries, queryLog.enabled = 0, true
			result, err := svc.CommitCanvasTransferImport(userID, prepared.ID)
			queryLog.enabled = false
			if scenario == "allowed" {
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Result.Assets) != 4 {
					t.Fatalf("未覆盖清单资产及文件补建素材：%d", len(result.Result.Assets))
				}
				if queryLog.queries != 2 {
					t.Fatalf("资产用量查询随条目增长：%d 次，期望资产批次与画布各一次", queryLog.queries)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "上限") {
					t.Fatalf("未拒绝累计超额：%v", err)
				}
				usage, usageErr := svc.repo.UserStructuredStorageUsage(userID)
				if usageErr != nil || usage.AssetCount != 0 || usage.CanvasCount != 0 {
					t.Fatalf("超额未整体回滚：%+v %v", usage, usageErr)
				}
			}
		})
	}
}

func TestCanvasTransferInternalIndependentAndIdempotent(t *testing.T) {
	svc, _ := canvasTransferTestService(t)
	exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "request-one", Manifest: exported.Manifest})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.CommitCanvasTransferImport("bob", prepared.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "succeeded" || len(result.Result.Projects) != 1 || len(result.Result.Assets) != 1 {
		t.Fatalf("导入结果错误：%#v", result)
	}
	first := result.Result.Projects[0]["id"]
	retried, err := svc.CommitCanvasTransferImport("bob", prepared.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Result.Projects[0]["id"] != first {
		t.Fatal("重试产生重复画布")
	}
	if err := svc.CloseCanvasTransferExport("alice", exported.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.DeleteResource("alice", "transfer-file"); err != nil {
		t.Fatal(err)
	}
	asset := result.Result.Assets[0]
	key := asset["data"].(map[string]any)["storageKey"].(string)
	resource, err := svc.repo.ResourceForUser("bob", key[len("resource:"):])
	if err != nil {
		t.Fatal(err)
	}
	stream, err := svc.openResourceRange("bob", resource, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Body.Close()
	if _, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "request-two", Manifest: exported.Manifest}); err == nil {
		t.Fatal("关闭后仍可领取")
	}
	if _, err := svc.CanvasTransferImportStatus("mallory", prepared.ID); err == nil {
		t.Fatal("跨账号读取导入会话")
	}
}

func TestCanvasTransferPortableRoundTrip(t *testing.T) {
	svc, png := canvasTransferTestService(t)
	exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "portable"})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := svc.WriteCanvasTransferExport("alice", exported.ID, &output); err != nil {
		t.Fatal(err)
	}
	manifest, _, err := canvastransfer.ReadArchive(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "portable-one", Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	file := manifest.Snapshot.Files[0]
	if _, err := svc.CommitCanvasTransferImport("bob", prepared.ID); err == nil {
		t.Fatal("未上传文件就提交")
	}
	header := multipartFileHeader(t, "test.png", "image/png", png)
	if _, err := svc.UploadCanvasTransferFile("bob", prepared.ID, file.ID, header); err != nil {
		t.Fatal(err)
	}
	result, err := svc.CommitCanvasTransferImport("bob", prepared.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "succeeded" {
		t.Fatal("完整导入未成功")
	}
}

func TestCanvasTransferMergeAndRejectStaleTarget(t *testing.T) {
	svc, _ := canvasTransferTestService(t)
	target := model.CanvasProject{ID: "bob-canvas", UserID: "bob", Title: "已有画布", Revision: 3, PayloadJSON: `{"id":"bob-canvas","nodes":[{"id":"original","type":"text","title":"原节点","position":{"x":0,"y":0},"width":200,"height":100}],"connections":[],"previsScenes":[]}`}
	if err := svc.repo.Create(&target); err != nil {
		t.Fatal(err)
	}
	exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	revision := int64(3)
	req := CanvasTransferImportRequest{RequestID: "merge-one", Manifest: exported.Manifest, Target: canvastransfer.Target{CanvasID: target.ID, Revision: &revision, X: 500, Y: 500}}
	prepared, err := svc.PrepareCanvasTransferImport("bob", req)
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.CommitCanvasTransferImport("bob", prepared.ID)
	if err != nil {
		t.Fatal(err)
	}
	nodes := result.Result.Projects[0]["nodes"].([]any)
	if len(nodes) != 3 || nodes[0].(map[string]any)["id"] != "original" || len(result.Result.NodeIDs) != 2 {
		t.Fatalf("合并覆盖原图：%s", transferJSON(result))
	}
	req.RequestID = "stale"
	if _, err := svc.PrepareCanvasTransferImport("bob", req); err == nil {
		t.Fatal("接受过期版本")
	}
	var decoded canvastransfer.Document
	_ = json.Unmarshal([]byte(transferJSON(nodes[1])), &decoded)
}

func TestCanvasTransferClaimsCancellationAndExpiry(t *testing.T) {
	svc, _ := canvasTransferTestService(t)
	exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"claim", "instance"} {
		manifest := exported.Manifest
		ticket := *manifest.Ticket
		manifest.Ticket = &ticket
		if field == "claim" {
			ticket.Claim = "invalid"
		} else {
			ticket.InstanceID = "another-instance"
		}
		if _, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: field, Manifest: manifest}); err == nil {
			t.Fatalf("接受无效领取信息：%s", field)
		}
	}
	prepared, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "cancel", Manifest: exported.Manifest})
	if err != nil {
		t.Fatal(err)
	}
	if state, err := svc.CancelCanvasTransferImport("bob", prepared.ID); err != nil || state.Status != "cancelled" {
		t.Fatalf("取消失败：%#v %v", state, err)
	}
	if _, err := svc.CommitCanvasTransferImport("bob", prepared.ID); err == nil {
		t.Fatal("取消后仍可提交")
	}
	prepared, err = svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "close-before-commit", Manifest: exported.Manifest})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.CloseCanvasTransferExport("alice", exported.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CommitCanvasTransferImport("bob", prepared.ID); err == nil {
		t.Fatal("关闭后仍可提交尚未生效的领取")
	}
	exported, err = svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	record, err := svc.repo.CanvasTransferExport(exported.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	record.ExpiresAt = time.Now().Add(-time.Minute)
	if err := svc.repo.Save(record); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "expired", Manifest: exported.Manifest}); err == nil {
		t.Fatal("过期后仍可领取")
	}
}

func TestCanvasTransferRejectsEmptyPayloadAtPrepareAndCommit(t *testing.T) {
	svc, _ := canvasTransferTestService(t)
	for index, asset := range []string{`{"id":"asset"}`, `{"id":"asset","payload":null}`, `{"id":"asset","payload":{}}`} {
		var snapshot canvastransfer.Snapshot
		if err := json.Unmarshal([]byte(`{"projects":[{"id":"canvas","nodes":[],"connections":[]}],"assets":[`+asset+`],"files":[]}`), &snapshot); err != nil {
			t.Fatal(err)
		}
		req := CanvasTransferImportRequest{RequestID: fmt.Sprintf("empty-%d", index), Manifest: canvastransfer.Manifest{Format: canvastransfer.Format, SchemaVersion: 1, Mode: "portable", Snapshot: &snapshot}}
		if _, err := svc.PrepareCanvasTransferImport("bob", req); err == nil || !strings.Contains(err.Error(), "载荷") {
			t.Fatalf("准备未拒绝空载荷：%v", err)
		}
		bad := snapshot
		snapshot.Assets = nil
		prepared, err := svc.PrepareCanvasTransferImport("bob", req)
		if err != nil {
			t.Fatal(err)
		}
		record, err := svc.repo.CanvasTransferImport("bob", prepared.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		record.SnapshotJSON = transferJSON(bad)
		if err := svc.repo.Save(record); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CommitCanvasTransferImport("bob", prepared.ID); err == nil || !strings.Contains(err.Error(), "载荷") {
			t.Fatalf("提交未拒绝损坏会话：%v", err)
		}
	}
}

func TestCanvasTransferBatchesSelectedAssetVersions(t *testing.T) {
	db := newSQLiteTestDB(t)
	db.Logger = logger.Default.LogMode(logger.Silent)
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), t.TempDir())
	nodes := []any{}
	for index := 0; index < 12; index++ {
		id := fmt.Sprintf("asset-%d", index)
		payload := fmt.Sprintf(`{"id":%q,"kind":"image","title":"人物","data":{},"tags":[],"coverUrl":"","primaryVersionId":%q}`, id, id+"-v2")
		asset := model.Asset{ID: id, UserID: "alice", Kind: "image", PrimaryVersionID: id + "-v2", PayloadJSON: payload}
		if err := db.Create(&asset).Error; err != nil {
			t.Fatal(err)
		}
		for number := 1; number <= 3; number++ {
			definition := `{}`
			// 未引用历史版本即使已损坏或含私有音色，也不应被解析或拖慢本次导出。
			if number == 3 {
				definition = `{`
			}
			version := model.AssetVersion{ID: fmt.Sprintf("%s-v%d", id, number), AssetID: id, Version: number, DefinitionJSON: definition}
			if err := db.Create(&version).Error; err != nil {
				t.Fatal(err)
			}
			metadata := `{}`
			if number == 3 {
				metadata = `{`
			}
			if err := db.Create(&model.AssetRepresentation{ID: version.ID + "-rep", AssetVersionID: version.ID, TaskID: version.ID, MetadataJSON: metadata}).Error; err != nil {
				t.Fatal(err)
			}
			if number == 3 {
				if err := db.Create(&model.CharacterVoiceBinding{ID: version.ID + "-voice", AssetVersionID: version.ID, VoiceProfileID: "private"}).Error; err != nil {
					t.Fatal(err)
				}
			}
		}
		nodes = append(nodes, canvastransfer.Document{"id": id + "-node", "metadata": canvastransfer.Document{"assetId": id, "assetVersionId": id + "-v1"}})
	}
	project := model.CanvasProject{ID: "batch-canvas", UserID: "alice", PayloadJSON: transferJSON(canvastransfer.Document{"id": "batch-canvas", "nodes": nodes, "connections": []any{}})}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	reads := map[string]int{}
	rows := map[string]int64{}
	if err := db.Callback().Query().After("gorm:query").Register("transfer:batch_reads", func(query *gorm.DB) {
		reads[query.Statement.Table]++
		rows[query.Statement.Table] += query.RowsAffected
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove("transfer:batch_reads") })
	exported, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{project.ID}, Mode: "internal"})
	if err != nil {
		t.Fatal(err)
	}
	if exported.AssetCount != 12 {
		t.Fatalf("资产数量错误：%d", exported.AssetCount)
	}
	for _, table := range []string{"assets", "asset_versions", "asset_representations", "character_voice_bindings"} {
		if reads[table] != 1 {
			t.Fatalf("%s 查询未批量化：%d", table, reads[table])
		}
	}
	if rows["asset_versions"] != 24 || rows["asset_representations"] != 24 || rows["character_voice_bindings"] != 0 {
		t.Fatalf("读取了非选中版本：%v", rows)
	}
	if foreign, err := svc.canvasTransferVersions("bob", []string{"asset-0"}, []string{"asset-0-v1"}); err != nil || len(foreign) != 0 {
		t.Fatalf("批量查询读取了其他账号版本：%v %v", foreign, err)
	}
	if err := db.Create(&model.CharacterVoiceBinding{ID: "selected-voice", AssetVersionID: "asset-0-v1", VoiceProfileID: "private"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{project.ID}, Mode: "internal"}); err == nil || !strings.Contains(err.Error(), "音色") {
		t.Fatalf("选中版本的个人音色未拦截：%v", err)
	}
}
