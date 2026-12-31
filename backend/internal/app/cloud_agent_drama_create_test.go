package app

import (
	"encoding/json"
	"testing"

	agenttool "yingce/backend/internal/agent/tool"
)

func TestCloudAgentDramaProjectCreateSplitsGeneratedNovel(t *testing.T) {
	call := cloudAgentStoryboardCall(t, agenttool.DramaProjectCreate, "create-novel", map[string]any{
		"title":        "雷种归来",
		"sourceText":   "第一章 雷种\n少年在雨夜醒来。\n\n第二章 旧账\n他走进城门。",
		"sourceFormat": "novel",
	})
	args, err := parseCloudAgentDramaProjectCreate(call)
	if err != nil {
		t.Fatal(err)
	}
	request := cloudAgentDramaProjectCreateRequest(args, DramaRecommendedSettingsPreset{})
	if len(request.Chapters) != 2 || request.Chapters[0].Title != "第一章 雷种" || request.Chapters[1].Title != "第二章 旧账" {
		t.Fatalf("chapters = %#v", request.Chapters)
	}
	if request.Start || request.Draft == nil || request.Settings.EpisodeMode != DramaEpisodeModeChapter {
		t.Fatalf("request defaults = %#v", request)
	}
}

func TestCloudAgentDramaProjectCreateWritesShortDrama(t *testing.T) {
	service, _, _, _ := creationTestService(t)
	call := cloudAgentStoryboardCall(t, agenttool.DramaProjectCreate, "create-project", map[string]any{
		"title":        "雷种归来",
		"sourceText":   "第一章 雷种\n少年在雨夜醒来。\n\n第二章 旧账\n他走进城门。",
		"sourceFormat": "novel",
	})
	result, err := applyCloudAgentDramaProjectCreate(service.repo, "user", &CloudAgentPageContext{Kind: "workspace", PageID: "newDrama"}, call, service)
	if err != nil {
		t.Fatal(err)
	}
	values := result.(map[string]any)
	projectID, ok := values["projectId"].(string)
	if !ok || projectID == "" {
		t.Fatalf("result = %#v", result)
	}
	summary, err := service.DramaSummary("user", projectID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Project.Name != "雷种归来" || summary.Project.SourceType != "novel" || summary.Production.ChapterCount != 2 {
		t.Fatalf("summary = %#v", summary)
	}
	if summary.Production.Settings.EpisodeSeconds != 85 || summary.Production.Settings.Storyboard.CameraMotion != 3 {
		t.Fatalf("agent creation missed platform defaults: %+v", summary.Production.Settings)
	}
	if summary.Production.Status != "draft" || summary.Production.HasDraftForm == false {
		t.Fatalf("production = %#v", summary.Production)
	}
	if destination, ok := values["destination"].(CloudAgentPageContext); !ok || destination.ProjectID != projectID || destination.View != "overview" {
		t.Fatalf("destination = %#v", values["destination"])
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatal(err)
	}
}

func TestCloudAgentDramaProjectCreateIsAvailableFromWorkspaceSurfaces(t *testing.T) {
	for _, pageID := range []string{"newDrama", "home", "projects", "channels", "storage"} {
		req := CloudAgentRequest{PermissionMode: "auto", PageContext: &CloudAgentPageContext{Kind: "workspace", PageID: pageID}}
		allowed := cloudAgentToolAllowed(req, agenttool.DramaProjectCreate)
		if !allowed {
			t.Fatalf("page %s exposed drama project create = %t", pageID, allowed)
		}
	}
	if !cloudAgentToolAllowed(CloudAgentRequest{PermissionMode: "auto", CanvasID: "canvas"}, agenttool.DramaProjectCreate) {
		t.Fatal("canvas-bound agent could not create a drama project")
	}
	readOnly := CloudAgentRequest{PermissionMode: "read_only", PageContext: &CloudAgentPageContext{Kind: "workspace", PageID: "newDrama"}}
	if cloudAgentToolAllowed(readOnly, agenttool.DramaProjectCreate) {
		t.Fatal("read-only new drama page exposed project creation")
	}
}

func TestCloudAgentDramaProjectCreateRejectsDramaPageAtExecution(t *testing.T) {
	service, db, _, _ := creationTestService(t)
	call := cloudAgentStoryboardCall(t, agenttool.DramaProjectCreate, "forged-page", map[string]any{
		"title":        "不应创建",
		"sourceText":   "第一章 正文",
		"sourceFormat": "novel",
	})
	if _, err := applyCloudAgentDramaProjectCreate(service.repo, "user", &CloudAgentPageContext{Kind: "drama", ProjectID: "not-a-workspace"}, call, service); err == nil {
		t.Fatal("drama page was accepted")
	}
	var count int64
	if err := db.Table("projects").Where("user_id = ? AND name = ?", "user", "不应创建").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("forged page left %d project rows", count)
	}
}
