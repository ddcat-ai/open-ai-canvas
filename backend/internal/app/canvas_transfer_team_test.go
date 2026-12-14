package app

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func addTransferTeam(t *testing.T, s *Service, id, owner, member string) {
	t.Helper()
	for _, row := range []any{
		&model.User{ID: owner, Username: owner, Status: model.UserStatusActive, Role: model.UserRoleUser},
		&model.User{ID: member, Username: member, Status: model.UserStatusActive, Role: model.UserRoleUser},
		&model.Team{ID: id, Name: id, OwnerUserID: owner, Status: model.TeamActive},
		&model.TeamMembership{ID: id + "-owner", TeamID: id, UserID: owner, Role: model.TeamOwner, Status: model.TeamActive},
		&model.TeamMembership{ID: id + "-member", TeamID: id, UserID: member, Role: model.TeamMember, Status: model.TeamActive},
	} {
		if err := s.repo.Create(row); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCanvasTransferTeamPortableOwnershipAndRevocation(t *testing.T) {
	s, png := canvasTransferTestService(t)
	addTransferTeam(t, s, "team", "alice", "bob")
	exported, err := s.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{"source-canvas"}, Mode: "portable"})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := s.WriteCanvasTransferExport("alice", exported.ID, &output); err != nil {
		t.Fatal(err)
	}
	manifest, _, err := canvastransfer.ReadArchive(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatal(err)
	}
	request := CanvasTransferImportRequest{RequestID: "team-portable", Manifest: manifest}
	if _, err := s.PrepareCanvasTransferImport("bob", request, "team"); err == nil {
		t.Fatal("普通成员可导入团队")
	}
	prepared, err := s.PrepareCanvasTransferImport("alice", request, "team")
	if err != nil {
		t.Fatal(err)
	}
	header := multipartFileHeader(t, "image.png", "image/png", png)
	if _, err := s.UploadCanvasTransferFile("alice", prepared.ID, manifest.Snapshot.Files[0].ID, header, "team"); err != nil {
		t.Fatal(err)
	}
	result, err := s.CommitCanvasTransferImport("alice", prepared.ID, "team")
	if err != nil {
		t.Fatal(err)
	}
	projectID := result.Result.Projects[0]["id"].(string)
	content := result.Result.Projects[0]["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)["content"].(string)
	if !strings.HasPrefix(content, "/api/teams/team/workspace/resources/") {
		t.Fatalf("团队媒体仍指向个人接口：%s", content)
	}
	if _, err := s.repo.CanvasProjectForUser(model.TeamContentKey("team"), projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.CanvasProjectForUser("alice", projectID); err == nil {
		t.Fatal("团队画布落入个人空间")
	}
	for _, asset := range result.Result.Assets {
		if _, err := s.repo.AssetForUser(model.TeamContentKey("team"), asset["id"].(string)); err != nil {
			t.Fatal(err)
		}
	}
	teamExport, err := s.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{projectID}, Mode: "internal"}, "team")
	if err != nil {
		t.Fatal(err)
	}
	portable, err := s.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{projectID}, Mode: "portable"}, "team")
	if err != nil {
		t.Fatal(err)
	}
	var teamZip bytes.Buffer
	if err := s.WriteCanvasTransferExport("alice", portable.ID, &teamZip, "team"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := canvastransfer.ReadArchive(bytes.NewReader(teamZip.Bytes()), int64(teamZip.Len())); err != nil {
		t.Fatal(err)
	}
	personal, err := s.PrepareCanvasTransferImport("bob", CanvasTransferImportRequest{RequestID: "team-to-personal", Manifest: teamExport.Manifest})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CommitCanvasTransferImport("bob", personal.ID); err != nil {
		t.Fatal(err)
	}
	addTransferTeam(t, s, "second", "carol", "dave")
	next, err := s.PrepareCanvasTransferImport("carol", CanvasTransferImportRequest{RequestID: "team-to-team", Manifest: teamExport.Manifest}, "second")
	if err != nil {
		t.Fatal(err)
	}
	nextResult, err := s.CommitCanvasTransferImport("carol", next.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.CanvasProjectForUser(model.TeamContentKey("second"), nextResult.Result.Projects[0]["id"].(string)); err != nil {
		t.Fatal(err)
	}
	forged, err := s.repo.CanvasProjectForUser(model.TeamContentKey("team"), projectID)
	if err != nil {
		t.Fatal(err)
	}
	forged.PayloadJSON = `{"id":"` + projectID + `","nodes":[{"id":"forged","type":"image","metadata":{"storageKey":"resource:transfer-file"}}],"connections":[]}`
	if err := s.repo.Save(forged); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCanvasTransferExport("alice", CanvasTransferExportRequest{CanvasIDs: []string{projectID}, Mode: "internal"}, "team"); err == nil {
		t.Fatal("团队导出读取了伪造的个人私有资源引用")
	}
	for _, who := range []string{"bob", "outsider"} {
		if _, err := s.CreateCanvasTransferExport(who, CanvasTransferExportRequest{CanvasIDs: []string{projectID}, Mode: "internal"}, "team"); err == nil {
			t.Fatalf("%s可导出团队", who)
		}
		if _, err := s.CanvasTransferImportStatus(who, prepared.ID, "team"); err == nil {
			t.Fatalf("%s可读团队迁移会话", who)
		}
	}
	access, err := s.canvasTransferScope("alice", []string{"team"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.Save(&model.TeamMembership{ID: "team-owner", TeamID: "team", UserID: "alice", Role: model.TeamOwner, Status: model.TeamLeft}); err != nil {
		t.Fatal(err)
	}
	wrote := false
	if err := access.storageWrite(s.repo, func(*repository.Repository) error { wrote = true; return nil }); err == nil || wrote {
		t.Fatal("事务未复验离队权限")
	}
	if _, err := s.CommitCanvasTransferImport("alice", prepared.ID, "team"); err == nil {
		t.Fatal("离队后仍可读成功提交结果")
	}
	if err := s.CloseCanvasTransferExport("alice", teamExport.ID, "team"); err == nil {
		t.Fatal("离队后仍可管理团队分享")
	}
	if _, err := s.CanvasTransferExports(model.TeamContentKey("team")); err == nil {
		t.Fatal("伪造团队内容键绕过身份验证")
	}
}

func TestCanvasTransferResourceErrorReasonsStaySpecific(t *testing.T) {
	for _, tc := range []struct {
		source error
		reason string
		status int
	}{
		{repository.ErrResourceObjectNotTransferable, "transfer_requires_portable", 409},
		{repository.ErrResourceObjectOffloadPending, "transfer_resource_pending", 409},
		{repository.ErrResourceObjectUnavailable, "transfer_resource_unavailable", 409},
		{repository.ErrResourceObjectStorageUnknown, "transfer_storage_unresolved", 409},
		{errors.New("database password=private-diagnostic"), "transfer_read_failed", 500},
	} {
		err := transferExportError(&canvastransfer.DependencyError{NodeID: "node", ResourceID: "file", Path: "nodes[node].metadata.content", Label: "节点「封面」的素材", Cause: transferResourceError(tc.source)})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || string(appErr.Reason) != tc.reason || appErr.Status != tc.status {
			t.Fatalf("错误分类丢失：%#v", err)
		}
		if strings.Contains(appErr.Message, "private-diagnostic") || !strings.Contains(appErr.Message, "封面") {
			t.Fatalf("错误未脱敏或缺少定位：%s", appErr.Message)
		}
		if !errors.Is(err, tc.source) || appErr.Details["nodeId"] != "node" {
			t.Fatal("丢失内部原因或结构化节点定位")
		}
	}
}
