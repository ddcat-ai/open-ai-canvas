package skills

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestCuratedGitHubUpdatesKeepLocalPresentationAndLicensedSnapshots(t *testing.T) {
	for _, item := range []struct{ key, notice string }{
		{"laoli-camera-decisions", ""},
		{"kunka-character-arc", "NOTICE.md"},
		{"guagua-visual-comedy", "THIRD_PARTY_NOTICES.md"},
	} {
		t.Run(item.key, func(t *testing.T) { testCuratedGitHubUpdate(t, item.key, item.notice) })
	}
}

func testCuratedGitHubUpdate(t *testing.T, key, notice string) {
	t.Helper()
	svc, db := newCatalogTest(t)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	seed, err := svc.repo.Skill(key)
	if err != nil {
		t.Fatal(err)
	}
	version, err := svc.repo.SkillVersion(seed.CurrentVersionID)
	if err != nil {
		t.Fatal(err)
	}
	upstream, err := readSkillArchiveEntries(svc.dataDir, version.PackageKey)
	if err != nil {
		t.Fatal(err)
	}
	legalFiles := map[string][]byte{"LICENSE": upstream["LICENSE"]}
	delete(upstream, "LICENSE")
	if notice != "" {
		if len(upstream[notice]) == 0 {
			t.Fatalf("seed package is missing its reviewed %s", notice)
		}
		legalFiles[notice] = upstream[notice]
		delete(upstream, notice)
	}
	repo := strings.TrimPrefix(seed.SourceURL, "https://github.com/")
	commit := seed.SourceCommit
	treeCalls, fileCalls := 0, 0
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = githubRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch {
		case request.URL.Host == "api.github.com" && request.URL.Path == "/repos/"+repo+"/commits/"+seed.SourceRef:
			body, _ := json.Marshal(map[string]string{"sha": commit})
			return githubTestResponse(200, string(body)), nil
		case request.URL.Path == "/repos/"+repo+"/git/trees/"+commit:
			treeCalls++
			tree := githubSkillTree{}
			for name, data := range legalFiles {
				tree.Tree = append(tree.Tree, githubSkillTreeEntry{Path: name, Mode: "100644", Type: "blob", Size: int64(len(data))})
			}
			for name, data := range upstream {
				tree.Tree = append(tree.Tree, githubSkillTreeEntry{Path: seed.SourceSubdir + "/" + name, Mode: "100644", Type: "blob", Size: int64(len(data))})
			}
			body, _ := json.Marshal(tree)
			return githubTestResponse(200, string(body)), nil
		case request.URL.Host == "raw.githubusercontent.com" && strings.HasPrefix(request.URL.Path, "/"+repo+"/"+commit+"/"+seed.SourceSubdir+"/"):
			fileCalls++
			name := strings.TrimPrefix(request.URL.Path, "/"+repo+"/"+commit+"/"+seed.SourceSubdir+"/")
			if data, exists := upstream[name]; exists {
				return githubTestResponse(200, string(data)), nil
			}
		case request.URL.Host == "api.github.com" && strings.HasPrefix(request.URL.Path, "/repos/"+repo+"/contents/") && request.URL.Query().Get("ref") == commit:
			fileCalls++
			name := strings.TrimPrefix(request.URL.Path, "/repos/"+repo+"/contents/")
			if data, exists := legalFiles[name]; exists {
				return githubTestResponse(http.StatusOK, string(data)), nil
			}
			if name == notice {
				return githubTestResponse(http.StatusNotFound, ""), nil
			}
		}
		t.Errorf("unexpected upstream request %s", request.URL)
		return githubTestResponse(404, ""), nil
	})
	member := createSkillTestUser(t, db, "member", model.UserRoleUser, model.UserStatusActive)
	_, err = svc.SyncGitHubSkill(member.ID, key)
	requireAppError(t, err, http.StatusForbidden, "")
	if _, err := svc.SyncGitHubSkill("owner", key); err != nil || treeCalls != 0 {
		t.Fatalf("unchanged commit fetched files: %d %v", treeCalls, err)
	}
	commit = strings.Repeat("b", 40)
	unchanged, err := svc.SyncGitHubSkill("owner", key)
	if err != nil || unchanged.VersionID != seed.CurrentVersionID || unchanged.SourceCommit != commit || treeCalls != 1 {
		t.Fatalf("unchanged subdirectory after %d tree requests: %#v %v", treeCalls, unchanged, err)
	}
	base, err := svc.repo.Skill(key)
	if err != nil {
		t.Fatal(err)
	}
	commit = strings.Repeat("c", 40)
	const nextText = "---\nname: Camera method\ndescription: New English upstream summary.\n---\n\n# Camera\n\n新的镜头指导。\n"
	upstream["SKILL.md"] = []byte(nextText)
	for range 2 {
		if err := svc.syncGitHubSkillWithContext(context.Background(), base, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureSkillPackages(); err != nil {
		t.Fatal(err)
	}
	current, err := svc.repo.Skill(key)
	if err != nil || current.Name != seed.Name || current.Description != seed.Description || current.SourceCommit != commit || current.Instruction != nextText || current.CurrentVersionID == seed.CurrentVersionID {
		t.Fatalf("synced presentation, contents, or restart freshness: %#v %v", current, err)
	}
	var versionCount int64
	if err := db.Model(&model.SkillVersion{}).Where("skill_id = ?", key).Count(&versionCount).Error; err != nil || versionCount != 2 {
		t.Fatalf("versions after competing updates %d, err=%v", versionCount, err)
	}
	for name, reviewed := range legalFiles {
		file, err := svc.SkillPackageFile("owner", key, name)
		if err != nil || file.Content != string(reviewed) {
			t.Fatalf("synced package %s: %#v %v", name, file, err)
		}
	}
	name := notice
	if name == "" {
		name = "LICENSE"
	}
	reviewed := legalFiles[name]
	assertReviewRequired := func(changedName string) {
		t.Helper()
		if _, err := svc.SyncGitHubSkill("owner", key); err == nil {
			t.Fatalf("upstream %s change was published", changedName)
		}
		failed, err := svc.repo.Skill(key)
		if err != nil || failed.CurrentVersionID != current.CurrentVersionID || failed.SourceCommit != current.SourceCommit || failed.SyncStatus != "failed" || !strings.Contains(failed.SyncError, changedName) || !strings.Contains(failed.SyncError, "重新审核") {
			t.Fatalf("failed %s check lost last good version: %#v %v", changedName, failed, err)
		}
		file, err := svc.SkillPackageFile("owner", key, name)
		if err != nil || file.Content != string(reviewed) {
			t.Fatalf("failed %s check replaced the readable notice: %#v %v", name, file, err)
		}
	}
	addedNotice := map[string]string{"": "NOTICE.md", "NOTICE.md": "third_party_notices.txt", "THIRD_PARTY_NOTICES.md": "COPYING"}[notice]
	commit, legalFiles[addedNotice] = strings.Repeat("a", 40), []byte("new redistribution requirements")
	upstream["SKILL.md"] = []byte(nextText + "此提交还有技能正文变更。\n")
	previousTrees, previousFiles := treeCalls, fileCalls
	assertReviewRequired(addedNotice)
	if treeCalls != previousTrees+1 || fileCalls != previousFiles {
		t.Fatalf("new %s required %d tree and %d file reads", addedNotice, treeCalls-previousTrees, fileCalls-previousFiles)
	}
	delete(legalFiles, addedNotice)
	commit, legalFiles[name] = strings.Repeat("d", 40), []byte("changed legal terms")
	assertReviewRequired(name)
	if notice == "" {
		return
	}
	commit = strings.Repeat("e", 40)
	delete(legalFiles, name)
	assertReviewRequired(name)
	commit, legalFiles[name] = strings.Repeat("f", 40), reviewed
	upstream[name] = []byte("different terms nested beside SKILL.md")
	assertReviewRequired(name)
}

func TestGitHubSyncBatchChecksEachBranchOnceIncludingErrors(t *testing.T) {
	svc, _ := newCatalogTest(t)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	seeds, err := svc.repo.AutoUpdatingGitHubSkills()
	if err != nil {
		t.Fatal(err)
	}
	branches, calls := map[string]string{}, map[string]int{}
	for _, seed := range seeds {
		branch := "/repos/" + strings.TrimPrefix(seed.SourceURL, "https://github.com/") + "/commits/" + seed.SourceRef
		branches[branch] = seed.SourceCommit
	}
	if len(branches) >= len(seeds) {
		t.Fatal("expected multiple skill subdirectories tracking the same GitHub branch")
	}
	limited := false
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = githubRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		commit, ok := branches[request.URL.Path]
		if !ok || request.URL.Host != "api.github.com" {
			t.Errorf("unexpected request %s", request.URL)
			return githubTestResponse(404, ""), nil
		}
		calls[request.URL.Path]++
		if limited {
			return githubTestResponse(http.StatusForbidden, "rate limit exceeded"), nil
		}
		body, _ := json.Marshal(map[string]string{"sha": commit})
		return githubTestResponse(http.StatusOK, string(body)), nil
	})
	for batch := 1; batch <= 2; batch++ {
		limited = batch == 2
		if err := svc.syncGitHubSkillsBatch(context.Background()); err != nil {
			t.Fatal(err)
		}
		for branch := range branches {
			if calls[branch] != batch {
				t.Fatalf("branch %s requested %d times after %d batches", branch, calls[branch], batch)
			}
		}
		for _, seed := range seeds {
			saved, err := svc.repo.Skill(seed.ID)
			if err != nil || saved.CurrentVersionID != seed.CurrentVersionID || saved.SourceCommit != seed.SourceCommit || saved.SourceSubdir != seed.SourceSubdir || saved.LastCheckedAt == nil || (saved.SyncStatus == "failed") != limited {
				t.Fatalf("unexpected state for %s: %#v %v", seed.ID, saved, err)
			}
			file, err := svc.SkillPackageFile("owner", seed.ID, "SKILL.md")
			if err != nil || file.Content != seed.Instruction {
				t.Fatalf("local package %s unavailable: %v", seed.ID, err)
			}
		}
	}
	limited = false
	manual := seeds[0]
	branch := "/repos/" + strings.TrimPrefix(manual.SourceURL, "https://github.com/") + "/commits/" + manual.SourceRef
	for range 2 {
		if _, err := svc.SyncGitHubSkill("owner", manual.ID); err != nil {
			t.Fatal(err)
		}
	}
	if calls[branch] != 4 {
		t.Fatalf("two manual syncs should each check their branch, requests=%d", calls[branch])
	}
}
