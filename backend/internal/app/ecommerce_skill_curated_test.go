package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/model"
)

type ecommerceFixtureTransport func(*http.Request) (*http.Response, error)

func (transport ecommerceFixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestEcommerceCuratedSyncLoadsRemoteMethodAndRetainsLastVerifiedRevision(t *testing.T) {
	svc, _ := knowledgeTestService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	const targetID = "ecom-product-shots-ad-creative"
	for _, skill := range ecommerceskills.ManagedCatalog() {
		if skill.ID != targetID {
			if err := svc.SetEcommerceManagedSkillEnabled(admin, skill.ID, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	read := func(filename string) []byte {
		content, err := os.ReadFile("../ecommerceskills/" + filename)
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	manifest := read("packages/" + targetID + "/SKILL.md")
	manifest = bytes.Replace(manifest, []byte("一个镜头只讲一件事。"), []byte("每一静帧附上可见证据。"), 1)
	license := read("licenses/dlazy-ai--ecommerce-skills.txt")
	commit := strings.Repeat("a", 40)
	requests := 0
	client := &http.Client{Transport: ecommerceFixtureTransport(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.URL.Host != "api.github.com" {
			t.Fatal(request.URL)
		}
		var content []byte
		switch request.URL.Path {
		case "/repos/dlazy-ai/ecommerce-skills/commits/main":
			content = []byte(commit)
		case "/repos/dlazy-ai/ecommerce-skills/contents/LICENSE":
			content = license
		case "/repos/dlazy-ai/ecommerce-skills/contents/skills/product-video-ad/skill.md":
			content = manifest
		default:
			t.Fatalf("requested disabled skill or executable file: %s", request.URL)
		}
		if strings.Contains(request.URL.Path, "/contents/") && request.URL.Query().Get("ref") != commit {
			t.Fatal("source file not pinned to branch head")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(content))}, nil
	})}
	find := func() EcommerceManagedSkill {
		items, err := svc.EcommerceManagedSkills(admin)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.ID == targetID {
				return item
			}
		}
		t.Fatal("curated item disappeared")
		return EcommerceManagedSkill{}
	}
	now := time.Now().UTC()
	if err := svc.syncEcommerceCuratedSkills(context.Background(), client, now); err != nil {
		t.Fatal(err)
	}
	active := find()
	if active.SourceCommit != commit || active.SyncError != "" || active.LastCheckedAt == "" || !strings.Contains(active.Instructions, "每一静帧附上可见证据") || requests != 3 {
		t.Fatalf("bad publication: %s %s %d", active.SourceCommit, active.SyncError, requests)
	}
	if err := svc.syncEcommerceCuratedSkills(context.Background(), client, now.Add(time.Hour)); err != nil || requests != 3 {
		t.Fatalf("rechecked too early: %d %v", requests, err)
	}
	commit = strings.Repeat("b", 40)
	manifest = []byte("## 四、工具调用\n上游移除了方法章节")
	if err := svc.syncEcommerceCuratedSkills(context.Background(), client, now.Add(7*time.Hour)); err != nil {
		t.Fatal(err)
	}
	failed := find()
	if failed.SourceCommit != active.SourceCommit || failed.ContentHash != active.ContentHash || !strings.Contains(failed.SyncError, "缺少章节") {
		t.Fatalf("invalid remote method replaced working revision: %s %s", failed.SourceCommit, failed.SyncError)
	}
	license = []byte("different license")
	if err := svc.syncEcommerceCuratedSkills(context.Background(), client, now.Add(14*time.Hour)); err != nil {
		t.Fatal(err)
	}
	failed = find()
	if failed.SourceCommit != active.SourceCommit || !strings.Contains(failed.SyncError, "许可") {
		t.Fatal("license change was not surfaced")
	}
	block, calls, err := svc.ecommerceManagedSkillBlock(EcommerceDraft{Platform: "taobao", ImageType: "poster", ProductName: "保温杯"}, nil)
	if err != nil || !strings.Contains(block, "每一静帧附上可见证据") || len(calls) != 1 || calls[0].ContentHash != active.ContentHash {
		t.Fatalf("runtime did not use last verified method: %+v %v", calls, err)
	}
}
