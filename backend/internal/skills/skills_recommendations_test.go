package skills

import (
	"slices"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

func TestSkillRecommendationsReferenceBuiltinSkills(t *testing.T) {
	if err := ValidateSkillRecommendations(); err != nil {
		t.Fatal(err)
	}
	file, err := loadSkillRecommendations()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, industry := range file.Industries {
		if len(industry.Skills) == 0 {
			t.Fatalf("industry %s has no recommended skills", industry.IndustryID)
		}
		seen[industry.IndustryID] = true
	}
	for _, id := range []string{"drama", "drama-postproduction", "ecommerce"} {
		if !seen[id] {
			t.Fatalf("missing industry %s", id)
		}
	}
}

func TestMemberInstallsSelectedPostproductionMethodAfterCatalogRefresh(t *testing.T) {
	svc, db := newCatalogTest(t)
	member := createSkillTestUser(t, db, "producer", model.UserRoleUser, model.UserStatusActive)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	const previousID = "commerce-product-image"
	if _, err := svc.SetSkillAdded(member.ID, previousID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetSkillAgentMode(member.ID, previousID, model.UserSkillAgentModeManual); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	list, err := svc.SkillRecommendations(member.ID)
	if err != nil {
		t.Fatal(err)
	}
	group := slices.IndexFunc(list.Industries, func(item SkillRecommendationIndustry) bool { return item.IndustryID == "drama-postproduction" })
	if group < 0 || list.Industries[group].InstalledCount != 0 || list.InstalledTotal != 1 {
		t.Fatalf("unexpected installed skills after reseeding: %+v", list)
	}
	const reviewID = "zen-drama-review"
	result, err := svc.InstallSkillRecommendations(member.ID, "drama-postproduction", SkillRecommendationInstallRequest{SkillIDs: []string{reviewID}})
	if err != nil || !slices.Equal(result.Installed, []string{reviewID}) {
		t.Fatalf("install selected review method: %+v %v", result, err)
	}
	file, err := svc.SkillPackageFile(member.ID, reviewID, "references/rubric-visual-motion.md")
	if err != nil || !strings.Contains(file.Content, "跨镜连戏") {
		t.Fatalf("member could not read the packaged continuity checklist: %v", err)
	}
	catalog, err := svc.AgentSkillCatalog(member.ID)
	if err != nil || len(catalog) != 2 || !slices.ContainsFunc(catalog, func(item AgentSkillCatalogEntry) bool {
		return item.SkillID == previousID && item.AgentMode == model.UserSkillAgentModeManual
	}) {
		t.Fatalf("member's previous selection or mode changed: %+v %v", catalog, err)
	}
}

func TestRetiredSkillExcludedFromIndustryRecommendations(t *testing.T) {
	svc, _ := newCatalogTest(t)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	seeds, err := loadSkillRecommendations()
	if err != nil {
		t.Fatal(err)
	}
	industry := seeds.Industries[0]
	id := industry.Skills[0].SkillID
	if err := svc.repo.UpdateSkillStatus(id, model.SkillStatusRetired); err != nil {
		t.Fatal(err)
	}
	list, err := svc.SkillRecommendations("owner")
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range list.Industries {
		if slices.ContainsFunc(group.Skills, func(item SkillRecommendationItem) bool { return item.SkillID == id }) {
			t.Fatal("retired skill still advertised by the industry catalog")
		}
	}
	result, err := svc.InstallSkillRecommendations("owner", industry.IndustryID, SkillRecommendationInstallRequest{SkillIDs: []string{id}})
	if err != nil || !slices.Equal(result.Skipped, []string{id}) || len(result.Installed) != 0 {
		t.Fatalf("retired skill offered for recommendation install: %+v, %v", result, err)
	}
}

func TestNormalizeSkillAgentModeDefaultsToAuto(t *testing.T) {
	for input, want := range map[string]string{"": "auto", "auto": "auto", "manual": "manual", "bogus": "auto"} {
		if got := NormalizeSkillAgentMode(input); got != want {
			t.Fatalf("NormalizeSkillAgentMode(%q)=%q want %q", input, got, want)
		}
	}
}
