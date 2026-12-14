package canvastransfer

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func fixture() Snapshot {
	return Snapshot{Projects: []Document{{"id": "canvas", "nodes": []any{Document{"id": "node", "type": "image", "metadata": Document{"assetId": "asset", "storageKey": "resource:media", "content": "/api/resources/media/file", "apiKey": "must-remove", "taskId": "old-task"}}}, "connections": []any{}}}, Assets: []Asset{{ID: "asset", Payload: Document{"id": "asset", "kind": "image", "title": "人物", "coverUrl": "/api/resources/media/file", "tags": []any{}, "data": Document{"storageKey": "resource:media", "dataUrl": "/api/resources/media/file", "width": 100, "height": 100, "bytes": 3, "mimeType": "image/png"}}}}, Files: []File{{ID: "media", Path: "files/media", Kind: "image", MimeType: "image/png", Bytes: 3}}}
}

func TestRewritePreservesPlainTextResourceLiterals(t *testing.T) {
	for _, discriminator := range []string{"type", "kind"} {
		for _, content := range []string{"resource:media", "/api/resources/media/file"} {
			t.Run(discriminator+":"+content, func(t *testing.T) {
				snapshot := Snapshot{Projects: []Document{{"id": "canvas", "nodes": []any{Document{"id": "text", discriminator: "text", "metadata": Document{"content": content}}}, "connections": []any{}}}}
				if err := ValidateSnapshot(snapshot); err != nil {
					t.Fatal(err)
				}
				result, err := Rewrite(snapshot, NewIdentityMap(snapshot, func() string { return "new" }))
				if err != nil {
					t.Fatalf("普通文本被当成媒体依赖：%v", err)
				}
				metadata := result.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)
				if metadata["content"] != content {
					t.Fatalf("正文发生变化：%#v", metadata)
				}
			})
		}
	}
}

func TestRejectEmptyAssetPayloadBeforeRewrite(t *testing.T) {
	for _, raw := range []string{`{"id":"asset"}`, `{"id":"asset","payload":null}`, `{"id":"asset","payload":{}}`} {
		t.Run(raw, func(t *testing.T) {
			snapshot := fixture()
			snapshot.Assets[0] = Asset{}
			if err := json.Unmarshal([]byte(raw), &snapshot.Assets[0]); err != nil {
				t.Fatal(err)
			}
			if err := ValidateSnapshot(snapshot); err == nil {
				t.Fatal("接受空资产载荷")
			}
			if _, err := Rewrite(snapshot, NewIdentityMap(snapshot, func() string { return "new" })); err == nil {
				t.Fatal("重写接受空资产载荷")
			}
		})
	}
}

func TestRewritePreservesReferencesAndRemovesCredentials(t *testing.T) {
	snapshot := fixture()
	counter := 0
	ids := NewIdentityMap(snapshot, func() string { counter++; return fmt.Sprintf("new-%d", counter) })
	rewritten, err := Rewrite(snapshot, ids)
	if err != nil {
		t.Fatal(err)
	}
	metadata := rewritten.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)
	if metadata["storageKey"] != "resource:"+ids.Resources["media"] || metadata["assetId"] != ids.Assets["asset"] {
		t.Fatalf("依赖未重写: %#v", metadata)
	}
	if metadata["apiKey"] != nil || metadata["taskId"] != nil {
		t.Fatal("泄露个人绑定")
	}
	if snapshot.Projects[0]["id"] != "canvas" {
		t.Fatal("改变源快照")
	}
}

func TestBuildFindsAssetDefinitionDependency(t *testing.T) {
	snapshot := fixture()
	calls := 0
	source := testSource(snapshot.Assets, func(id string) (File, error) { return snapshot.Files[0], nil })
	lookup := source.Assets
	source.Assets = func(ids []string) (map[string]Asset, error) { calls++; return lookup(ids) }
	result, err := Build(snapshot.Projects, source)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(result.Files) != 1 || len(result.Assets) != 1 {
		t.Fatal("依赖未去重")
	}
}

func TestPortableArchiveRoundTripAndCorruption(t *testing.T) {
	var output bytes.Buffer
	err := WritePortable(&output, fixture(), func(File) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("png")), nil })
	if err != nil {
		t.Fatal(err)
	}
	manifest, entries, err := ReadArchive(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Snapshot.Files[0].SHA256) != 64 || entries["files/media"] == nil {
		t.Fatal("缺少原文件或摘要")
	}
}

func TestRejectUnsafeArchiveAndMissingDependency(t *testing.T) {
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	entry, _ := writer.Create("../transfer.json")
	_, _ = entry.Write([]byte("{}"))
	_ = writer.Close()
	if _, _, err := ReadArchive(bytes.NewReader(output.Bytes()), int64(output.Len())); err == nil {
		t.Fatal("接受路径穿越")
	}
	snapshot := fixture()
	snapshot.Files = nil
	if err := ValidateSnapshot(snapshot); err == nil {
		t.Fatal("接受缺失媒体")
	}
	file := fixture()
	file.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)["voiceProfileId"] = "private"
	if err := ValidateSnapshot(file); err == nil {
		t.Fatal("接受个人音色绑定")
	}
}

func TestSnapshotDoesNotSerializeSecretMetadata(t *testing.T) {
	snapshot := fixture()
	clean := Sanitize(snapshotValue(snapshot))
	raw, _ := json.Marshal(clean)
	if bytes.Contains(raw, []byte("must-remove")) {
		t.Fatal("敏感字段未过滤")
	}
}

func TestBuildSelectsReferencedAndPrimaryAssetVersions(t *testing.T) {
	snapshot := fixture()
	snapshot.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)["assetVersionId"] = "v1"
	asset := snapshot.Assets[0]
	asset.Payload["primaryVersionId"] = "v2"
	for index := 1; index <= 3; index++ {
		id := fmt.Sprintf("v%d", index)
		asset.Versions = append(asset.Versions, Version{ID: id, Number: index, Definition: json.RawMessage(fmt.Sprintf(`{"resourceId":"version-%d"}`, index))})
	}
	result, err := Build(snapshot.Projects, testSource([]Asset{asset}, func(id string) (File, error) {
		if id == "version-3" {
			t.Fatal("读取了未引用历史版本")
		}
		return File{ID: id, Path: "files/" + id, Bytes: 3}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Assets[0].Versions) != 2 || len(result.Files) != 3 {
		t.Fatalf("版本闭包错误：%#v", result)
	}
}

func TestBuildBatchesFilesAfterVersionClosure(t *testing.T) {
	snapshot := fixture()
	asset := snapshot.Assets[0]
	asset.Payload["primaryVersionId"] = "primary"
	asset.Versions = []Version{{ID: "primary", Definition: json.RawMessage(`{"resourceId":"version-file"}`)}}
	source := testSource([]Asset{asset}, func(id string) (File, error) { return File{ID: id, Path: "files/" + id, Bytes: 3}, nil })
	calls := 0
	read := source.Files
	source.Files = func(ids []string) (map[string]File, error) {
		calls++
		if len(ids) != 2 {
			t.Fatalf("未收齐项目和版本文件：%v", ids)
		}
		return read(ids)
	}
	if _, err := Build(snapshot.Projects, source); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("文件批次=%d", calls)
	}
	source.Files = func([]string) (map[string]File, error) { return map[string]File{}, nil }
	if _, err := Build(snapshot.Projects, source); err == nil {
		t.Fatal("批量结果遗漏依赖时仍成功导出")
	}
}

func TestBuildDeduplicatesPhysicalFilesAndMapsAliases(t *testing.T) {
	snapshot := fixture()
	node := snapshot.Projects[0]["nodes"].([]any)[0].(Document)
	node["metadata"].(Document)["videoPreview"] = Document{"storageKey": "resource:alias"}
	result, err := Build(snapshot.Projects, testSource(snapshot.Assets, func(id string) (File, error) {
		return File{ID: id, Path: "files/" + id, Bytes: 3, ObjectIdentity: "same-object"}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 1 || len(result.Files[0].Aliases) != 1 {
		t.Fatalf("物理文件未去重：%#v", result.Files)
	}
	ids := NewIdentityMap(result, func() string { return "new" })
	if ids.Resources["media"] != ids.Resources["alias"] {
		t.Fatal("别名映射不一致")
	}
}

func testSource(assets []Asset, file func(string) (File, error)) Source {
	return Source{
		Assets: func(ids []string) (map[string]Asset, error) {
			result := map[string]Asset{}
			for _, id := range ids {
				for _, asset := range assets {
					if asset.ID == id {
						result[id] = asset
					}
				}
			}
			return result, nil
		},
		Versions: func(assetIDs, ids []string) (map[string][]Version, error) {
			result := map[string][]Version{}
			for _, asset := range assets {
				found := false
				for _, id := range assetIDs {
					if asset.ID == id {
						found = true
					}
				}
				if !found {
					continue
				}
				for _, version := range asset.Versions {
					for _, id := range ids {
						if version.ID == id {
							result[asset.ID] = append(result[asset.ID], version)
						}
					}
				}
			}
			return result, nil
		}, Files: func(ids []string) (map[string]File, error) {
			result := map[string]File{}
			for _, id := range ids {
				value, err := file(id)
				if err != nil {
					return nil, err
				}
				result[id] = value
			}
			return result, nil
		},
	}
}

func TestBuildExpandsBatchedVersionDependencies(t *testing.T) {
	for _, field := range []string{"versionId", "assetVersionId", "primaryVersionId", "characterVersionId", "requestedVersionId"} {
		for _, dependency := range []string{"definition", "representation"} {
			t.Run(field+"/"+dependency, func(t *testing.T) {
				snapshot := fixture()
				// 项目先引用下一层的版本；所属资产要等首层版本内容展开后才能发现。
				snapshot.Projects[0][field] = "second-version"
				first := snapshot.Assets[0]
				first.Payload["primaryVersionId"] = "first-version"
				first.Versions = []Version{{ID: "first-version", Definition: json.RawMessage(`{}`)}}
				if dependency == "definition" {
					first.Versions[0].Definition = json.RawMessage(`{"assetId":"second","assetVersionId":"second-version"}`)
				} else {
					first.Versions[0].Representations = []Representation{{Metadata: Document{"assetId": "second", "assetVersionId": "second-version"}}}
				}
				second := Asset{ID: "second", Payload: Document{"id": "second", "kind": "image", "primaryVersionId": "second-version"}, Versions: []Version{{ID: "second-version", Definition: json.RawMessage(`{"versionId":"drawing-version"}`)}}}
				source := testSource([]Asset{first, second}, func(id string) (File, error) { return snapshot.Files[0], nil })
				result, err := Build(snapshot.Projects, source)
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Assets) != 2 || len(result.Assets[0].Versions) != 1 || len(result.Assets[1].Versions) != 1 {
					t.Fatalf("多层版本依赖丢失：%#v", result.Assets)
				}
				// 闭包展开完成后，真正缺失的明确版本引用仍须拒绝。
				first.Versions[0].Definition = json.RawMessage(`{"assetVersionId":"missing"}`)
				first.Versions[0].Representations = nil
				missing := testSource([]Asset{first}, nil)
				missing.Files = source.Files
				if _, err := Build(snapshot.Projects, missing); err == nil {
					t.Fatal("明确的资产版本缺失未拒绝")
				}
			})
		}
	}
}

func TestRewriteNativeDirectorAndDrawingIdentifiers(t *testing.T) {
	snapshot := fixture()
	snapshot.Projects[0]["previsScenes"] = []any{Document{"id": "scene", "directorDocument": Document{"resources": []any{Document{"id": "canvas-model:media", "canvasResourceId": "media"}}, "scenes": []any{Document{"id": "cut", "state": Document{"entities": []any{Document{"id": "actor", "external": Document{"resourceId": "canvas-model:media"}}, Document{"id": "camera", "camera": Document{"targetId": "actor"}}}, "cuts": []any{Document{"cameraId": "camera"}}}}}}}}
	metadata := snapshot.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)
	metadata["drawingId"] = "drawing"
	metadata["drawingDocument"] = Document{"snapshot": Document{"store": Document{"shape:one": Document{"id": "shape:one", "parentId": "page:one", "props": Document{"assetId": "asset:one"}}, "page:one": Document{"id": "page:one"}, "asset:one": Document{"id": "asset:one", "props": Document{"src": "/api/resources/media/file"}}}}}
	index := 0
	ids := NewIdentityMap(snapshot, func() string { index++; return fmt.Sprintf("new-%d", index) })
	ids.Resources["media"] = "uploaded-resource"
	result, err := Rewrite(snapshot, ids)
	if err != nil {
		t.Fatal(err)
	}
	document := result.Projects[0]["previsScenes"].([]any)[0].(Document)["directorDocument"].(Document)
	model := document["resources"].([]any)[0].(Document)
	entities := document["scenes"].([]any)[0].(Document)["state"].(Document)["entities"].([]any)
	if model["id"] != "canvas-model:"+ids.Resources["media"] || entities[0].(Document)["external"].(Document)["resourceId"] != model["id"] {
		t.Fatal("导演台模型身份断开")
	}
	if entities[1].(Document)["camera"].(Document)["targetId"] != ids.Objects["canvas"]["actor"] {
		t.Fatal("机位跟随身份断开")
	}
	saved := result.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)
	store := saved["drawingDocument"].(Document)["snapshot"].(Document)["store"].(Document)
	shapeID := ids.Objects["canvas"]["shape:one"]
	if !strings.HasPrefix(shapeID, "shape:") || store[shapeID] == nil || saved["drawingId"] == "drawing" {
		t.Fatal("绘图协议前缀或文档身份丢失")
	}
}

func TestMergeUsesWorldCoordinatesAndRetainsExistingGraph(t *testing.T) {
	before := Document{"id": "target", "nodes": []any{Document{"id": "old"}}, "connections": []any{}}
	source := Document{"id": "imported", "title": "来源", "nodes": []any{Document{"id": "parent", "type": "frame", "position": Document{"x": float64(10), "y": float64(20)}, "width": float64(300), "height": float64(200)}, Document{"id": "child", "parentId": "parent", "position": Document{"x": float64(30), "y": float64(50)}, "width": float64(100), "height": float64(100)}}, "connections": []any{}}
	after, _, _ := MergeProjects(before, []Document{source}, 500, 600)
	nodes := after["nodes"].([]any)
	parent := nodes[2].(Document)
	child := nodes[3].(Document)
	if parent["position"].(Document)["x"] != float64(540) || child["position"].(Document)["x"] != float64(560) {
		t.Fatal("分组错误使用相对坐标")
	}
	if nodes[0].(Document)["id"] != "old" || child["parentId"] != "parent" {
		t.Fatal("已有节点或父子关系改变")
	}
}

func TestRewritePreservesDrawingSingletonIdentities(t *testing.T) {
	snapshot := fixture()
	metadata := snapshot.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)
	store := Document{}
	for _, id := range []string{"document:document", "instance:instance", "pointer:pointer", "page:one", "shape:one"} {
		store[id] = Document{"id": id}
	}
	metadata["drawingId"] = "drawing"
	metadata["drawingDocument"] = Document{"snapshot": Document{"document": Document{"store": store}}}
	snapshot.Projects[0]["nodes"] = append(snapshot.Projects[0]["nodes"].([]any), Document{"id": "document:document", "type": "text"})
	index := 0
	ids := NewIdentityMap(snapshot, func() string { index++; return fmt.Sprintf("new-%d", index) })
	result, err := Rewrite(snapshot, ids)
	if err != nil {
		t.Fatal(err)
	}
	saved := result.Projects[0]["nodes"].([]any)[0].(Document)["metadata"].(Document)
	rewritten := saved["drawingDocument"].(Document)["snapshot"].(Document)["document"].(Document)["store"].(Document)
	for _, id := range []string{"document:document", "instance:instance", "pointer:pointer"} {
		record, ok := rewritten[id].(Document)
		if !ok || record["id"] != id {
			t.Fatalf("绘图单例身份被改写：%s %#v", id, rewritten)
		}
	}
	if rewritten["shape:one"] != nil || saved["drawingId"] == "drawing" {
		t.Fatal("普通图形或绘图身份未隔离")
	}
	if result.Projects[0]["nodes"].([]any)[1].(Document)["id"] == "document:document" {
		t.Fatal("绘图固定身份规则泄漏到画布节点命名空间")
	}
}

func TestRewriteNodeVersionAndEditingReferencesAreIndependent(t *testing.T) {
	snapshot := fixture()
	nodes := snapshot.Projects[0]["nodes"].([]any)
	nodes = append(nodes, Document{"id": "variant", "type": "image", "metadata": Document{"versionOfNodeId": "node", "copiedFromNodeId": "node", "imageEditSourceNodeId": "node"}})
	snapshot.Projects[0]["nodes"] = nodes
	index := 0
	newID := func() string { index++; return fmt.Sprintf("new-%d", index) }
	roots := map[string]bool{}
	for attempt := 0; attempt < 2; attempt++ {
		result, err := Rewrite(snapshot, NewIdentityMap(snapshot, newID))
		if err != nil {
			t.Fatal(err)
		}
		nodes := result.Projects[0]["nodes"].([]any)
		root := nodes[0].(Document)["id"].(string)
		metadata := nodes[1].(Document)["metadata"].(Document)
		for _, field := range []string{"versionOfNodeId", "copiedFromNodeId", "imageEditSourceNodeId"} {
			if metadata[field] != root {
				t.Fatalf("%s 未指向本次导入的根节点：%#v", field, metadata)
			}
		}
		if roots[root] {
			t.Fatal("两次导入复用了版本根身份")
		}
		roots[root] = true
	}
}
