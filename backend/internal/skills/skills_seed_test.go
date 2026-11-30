package skills

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"yingce/backend/builtin"
	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func newCatalogTest(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	svc, db := newSkillEditTestService(t)
	if err := db.AutoMigrate(&model.BuiltinSkillTombstone{}, &model.SystemSetting{}, &model.SkillCurationAssignment{}, &model.SkillCurationRootAssignment{}); err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func TestCuratedSkillsSeedOfflineAndPreserveCatalogState(t *testing.T) {
	svc, db := newCatalogTest(t)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureSkillPackages(); err != nil {
		t.Fatal(err)
	}
	entries, err := builtin.CuratedSkills()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		skill, err := svc.repo.Skill(entry.Key)
		if err != nil || skill.SourceType != "github" || !skill.AutoUpdate || skill.Name != entry.Name || skill.Description != entry.Description || skill.SourceURL != "https://github.com/"+entry.Repo || skill.SourceCommit != entry.Commit || skill.SourceRef != entry.Ref || skill.SourceSubdir != entry.Subdir {
			t.Fatalf("seed %s source or presentation: %#v %v", entry.Key, skill, err)
		}
		files, err := svc.SkillPackageFiles("owner", entry.Key)
		if err != nil || len(files) < 2 {
			t.Fatalf("files of %s: %v %v", entry.Key, files, err)
		}
		license, err := svc.SkillPackageFile("owner", entry.Key, "LICENSE")
		if err != nil || builtin.ValidateCuratedLicense(entry.Key, []byte(license.Content)) != nil {
			t.Fatalf("packaged license of %s: %v", entry.Key, err)
		}
	}
	firstParty, err := svc.repo.Skill("yingce-short-drama-workflow")
	if err != nil || firstParty.SourceType != "builtin" {
		t.Fatalf("first-party workflow: %#v %v", firstParty, err)
	}
	admin, err := svc.repo.User("owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminDeleteSkill(admin, entries[0].Key); err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.UpdateSkillStatus(entries[1].Key, 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	builtinPackages, err := loadBuiltinSkillPackages(nil)
	if err != nil {
		t.Fatal(err)
	}
	var versions, active int64
	if err := db.Model(&model.SkillVersion{}).Count(&versions).Error; err != nil || versions != int64(len(builtinPackages)-1) {
		t.Fatalf("unexpected versions after second boot: %d %v", versions, err)
	}
	if err := db.Model(&model.Skill{}).Where("status = 1").Count(&active).Error; err != nil || active != int64(len(builtinPackages)-2) {
		t.Fatalf("deleted or disabled seeds returned: %d %v", active, err)
	}
}

func TestInstalledDramaWorkflowUpgradeExposesStudioMethods(t *testing.T) {
	svc, db := newCatalogTest(t)
	const workflowID = "yingce-short-drama-workflow"
	const oldBody = "# 影策短剧制作工作流\n\n制作短剧。\n"
	const segmentPath = "references/studio-segment-prompt.md"
	const oldSegment = "按已定分镜写视频提示词。"
	oldArchive, err := archiveFromZip(skillZip(t, map[string]string{"SKILL.md": oldBody, segmentPath: oldSegment}), "")
	if err != nil {
		t.Fatal(err)
	}
	oldArchive.Metadata.Version = "1.8.0"
	if err := svc.createSeedSkill(builtinSkillPackage{skill: model.Skill{ID: workflowID, OwnerID: "yingce-system", SourceType: "builtin", Source: 3, Status: model.SkillStatusEnabled, Instruction: oldBody}, archive: oldArchive}); err != nil {
		t.Fatal(err)
	}
	createSkillTestUser(t, db, "studio-reader", model.UserRoleUser, model.UserStatusActive)
	previous, err := svc.SetSkillAdded("studio-reader", workflowID, true)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := svc.OpenWritingSkill("studio-reader", workflowID, previous.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := reader.ReadText(segmentPath)
	if err != nil || selected != oldSegment {
		t.Fatalf("selected guide before upgrade: %q, %v", selected, err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	installed, err := svc.AddedSkills("studio-reader")
	if err != nil || len(installed) != 1 || installed[0].SkillID != workflowID || installed[0].VersionID == previous.VersionID || installed[0].Version == previous.Version {
		t.Fatalf("installed workflow after upgrade: %+v, %v", installed, err)
	}
	version, err := svc.repo.SkillVersion(previous.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	oldFile, err := svc.readSkillArchiveEntry(version, "SKILL.md")
	if err != nil || string(oldFile) != oldBody {
		t.Fatalf("previous version after upgrade: %q, %v", oldFile, err)
	}
	files, err := svc.SkillPackageFiles("studio-reader", workflowID)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"references/studio-storyboard.md", segmentPath} {
		if !slices.ContainsFunc(files, func(file SkillPackageFileItem) bool { return file.Path == path && file.Kind == "markdown" }) {
			t.Fatalf("writing method unavailable in file picker: %s", path)
		}
		file, err := svc.SkillPackageFile("studio-reader", workflowID, path)
		if err != nil || file.Binary || file.Content == "" {
			t.Fatalf("writing method preview unreadable: %s, %v", path, err)
		}
	}
	shipped, err := builtin.FS.ReadFile("影策短剧制作工作流/" + segmentPath)
	if err != nil {
		t.Fatal(err)
	}
	reader, err = svc.OpenWritingSkill("studio-reader", workflowID, installed[0].VersionID)
	if err != nil {
		t.Fatal(err)
	}
	selected, err = reader.ReadText(segmentPath)
	if err != nil || selected != string(shipped) {
		t.Fatalf("selected guide after upgrade did not match embedded package: %v", err)
	}
}

// 总纲名录里写死的 `cards/…` 路径会被 Agent 直接交给 skill_read_file；
// 包里缺卡时只会在运行时报「读取参考资料失败」，所以在这里提前拦住。
func TestBuiltinPackagesShipReferencedCards(t *testing.T) {
	packages, err := loadBuiltinSkillPackages(nil)
	if err != nil {
		t.Fatal(err)
	}
	// 只认具体文件名；`cards/<slug>.md` 这类占位写法不算引用。
	reference := regexp.MustCompile("`(cards/[^`<>\\s]+\\.md)`")
	for _, item := range packages {
		for _, match := range reference.FindAllStringSubmatch(string(item.archive.Files["SKILL.md"]), -1) {
			if _, ok := item.archive.Files[match[1]]; !ok {
				t.Errorf("builtin skill %s (%s) references missing %s", item.skill.ID, item.skill.Name, match[1])
			}
		}
	}
}

func TestRetireOnlyUnmodifiedLegacyBuiltinSkillsOnce(t *testing.T) {
	svc, db := newCatalogTest(t)
	const retiredID, author = "16000000000081", "community-itswyatt-k"
	const body = "# 旧版短剧手册\n\n旧版分镜制作要求。"
	const filePath, reference = "cards/old-shot.md", "沿用上一镜的运动方向"
	archive, err := archiveFromZip(skillZip(t, map[string]string{"SKILL.md": body, filePath: reference}), "")
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now()
	legacy := []model.Skill{
		{ID: retiredID, OwnerID: author, SourceType: "builtin", Source: 3},
		{ID: "doubao-audio-prompt", OwnerID: "yingce-official", SourceType: "builtin", Source: 1},
		{ID: "16000000000082", OwnerID: author, SourceType: "builtin", Source: 3, AdminInfoEditedAt: &stamp},
		{ID: "16000000000083", OwnerID: author, SourceType: "builtin", Source: 3, AdminContentEditedAt: &stamp},
		{ID: "16000000000084", OwnerID: "owner", SourceType: "github", Source: 1},
		{ID: "16000000000085", OwnerID: "different-owner", SourceType: "builtin", Source: 3},
		{ID: "16000000000086", OwnerID: author, SourceType: "builtin", Source: 1},
		{ID: "user-custom-package", OwnerID: "owner", SourceType: "markdown", Source: 1},
		{ID: "16000000000087", OwnerID: author, SourceType: "builtin", Source: 3},
		{ID: "16000000000088", OwnerID: author, SourceType: "builtin", Source: 3, IsPrivate: true},
	}
	for _, skill := range legacy {
		skill.Status, skill.Name, skill.Instruction = 1, "旧版短剧手册", body
		if err := svc.createSeedSkill(builtinSkillPackage{skill: skill, archive: archive}); err != nil {
			t.Fatal(err)
		}
	}
	old, err := svc.repo.Skill(retiredID)
	if err != nil {
		t.Fatal(err)
	}
	createSkillTestUser(t, db, "reader", model.UserRoleUser, model.UserStatusActive)
	createSkillTestUser(t, db, "fresh", model.UserRoleUser, model.UserStatusActive)
	admin, err := svc.repo.User("owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminSetSkillEnabled(admin, "16000000000087", false); err != nil {
		t.Fatal(err)
	}
	state := model.UserSkillState{ID: "test-state", UserID: "reader", SkillID: retiredID, Added: true, Liked: true, InstalledVersionID: old.CurrentVersionID}
	if err := db.Create(&state).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	for _, skill := range legacy {
		current, err := svc.repo.SkillAnyStatus(skill.ID)
		expected := model.SkillStatusEnabled
		switch skill.ID {
		case retiredID, "doubao-audio-prompt", "16000000000088":
			expected = model.SkillStatusRetired
		case "16000000000087":
			expected = model.SkillStatusDisabled
		}
		if err != nil || current.Status != expected {
			t.Fatalf("unexpected retirement of %s: %#v %v", skill.ID, current, err)
		}
	}
	var saved model.UserSkillState
	if err := db.First(&saved, "id = ?", state.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !saved.Added || !saved.Liked || saved.InstalledVersionID != old.CurrentVersionID {
		t.Fatalf("user state lost: %#v", saved)
	}
	version, err := svc.repo.SkillVersion(old.CurrentVersionID)
	if err != nil {
		t.Fatal(err)
	}
	contents, err := readSkillArchiveEntries(svc.dataDir, version.PackageKey)
	if err != nil || string(contents["SKILL.md"]) != body {
		t.Fatalf("historical text unavailable: %v", err)
	}
	for _, check := range []struct {
		userID, scope string
		found         bool
	}{{"reader", "mine", true}, {"reader", "favorites", true}, {"reader", "public", false}, {"fresh", "public", false}, {"fresh", "mine", false}, {"reader", "available", true}, {"fresh", "available", false}} {
		list, err := svc.Skills(check.userID, SkillListRequest{Scope: check.scope, PageSize: 100})
		if err != nil || slices.ContainsFunc(list.Skills, func(item SkillItem) bool { return item.SkillID == retiredID }) != check.found {
			t.Fatalf("%s / %s visibility should be %v: %v", check.userID, check.scope, check.found, err)
		}
	}
	file, err := svc.SkillPackageFile("fresh", retiredID, filePath)
	if err != nil || file.Content != reference {
		t.Fatalf("project selection lost its original reference: %+v, %v", file, err)
	}
	if _, err := svc.SkillPackageFile("reader", "16000000000087", filePath); err == nil {
		t.Fatal("a previously disabled skill became readable")
	}
	if _, err := svc.SkillPackageFile("reader", "16000000000088", filePath); err == nil {
		t.Fatal("retirement exposed a private file")
	}
	installed, err := svc.AgentSkillCatalog("reader")
	if err != nil || !slices.ContainsFunc(installed, func(item AgentSkillCatalogEntry) bool {
		return item.SkillID == retiredID && item.VersionID == old.CurrentVersionID
	}) {
		t.Fatalf("installed Agent catalog lost its original version: %+v, %v", installed, err)
	}
	market, err := svc.MarketSkillCatalog("fresh")
	if err != nil || slices.ContainsFunc(market, func(item AgentSkillCatalogEntry) bool { return item.SkillID == retiredID }) {
		t.Fatalf("retired skill exposed in market: %v", err)
	}
	retired, err := svc.AdminSkills(admin, AdminSkillListRequest{Status: "retired"})
	if err != nil || retired.Total != 3 {
		t.Fatalf("retired admin filter: %+v, %v", retired, err)
	}
	if _, err := svc.AdminSetSkillEnabled(admin, retiredID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SkillPackageFile("reader", retiredID, filePath); err == nil {
		t.Fatal("administrator could not stop access to a retired skill")
	}
	if _, err := svc.AdminSetSkillEnabled(admin, retiredID, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	republished, err := svc.Skills("fresh", SkillListRequest{Scope: "public", PageSize: 100})
	if err != nil || !slices.ContainsFunc(republished.Skills, func(item SkillItem) bool { return item.SkillID == retiredID }) {
		t.Fatalf("administrator's decision to republish was lost: %v", err)
	}
	if _, err := svc.AdminDeleteSkill(admin, retiredID); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SkillPackageFile("reader", retiredID, filePath); err == nil {
		t.Fatal("a deleted retired package became readable after restart")
	}
}

func TestBuiltinSkillPackageMetadataParser(t *testing.T) {
	body := []byte("---\nname: 测试\ndescription: 描述\nmetadata:\n  version: \"1.0.0\"\n  tag: drama\n---\n\n正文\n")
	metadata, err := parseBuiltinSkillMetadata(body)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "测试" || metadata.Description != "描述" || metadata.Version != "1.0.0" || metadata.Tag != "drama" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if _, err := parseBuiltinSkillMetadata([]byte("# no frontmatter")); err == nil {
		t.Fatal("expected missing frontmatter error")
	}
}
