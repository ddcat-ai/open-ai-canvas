package skills

import (
	"net/http"
	"slices"
	"testing"

	"yingce/backend/internal/model"
)

func TestBuiltinCoversAppearInCatalogAndSurviveAdminEdits(t *testing.T) {
	svc, db := newCatalogTest(t)
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	covers, err := builtinSkillCovers()
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.Skills("owner", SkillListRequest{Scope: "public", PageSize: 100})
	if err != nil || len(list.Skills) == 0 {
		t.Fatalf("public catalog: %#v, %v", list, err)
	}
	for _, item := range list.Skills {
		want := SkillShowcaseMedia{Type: "image", ShowcaseURL: covers[item.SkillID]}
		if want.ShowcaseURL == "" || !slices.Equal(item.ShowcaseMedia, []SkillShowcaseMedia{want}) {
			t.Fatalf("%s catalog media = %#v, want %#v", item.SkillID, item.ShowcaseMedia, want)
		}
	}
	admin, err := svc.repo.User("owner")
	if err != nil {
		t.Fatal(err)
	}
	const missing = "zen-drama-storyboard"
	const firstParty = "yingce-short-drama-workflow"
	const cleared = "commerce-product-image"
	const edited = "laoli-camera-decisions"
	const existingMedia = `[{"type":"image","showcaseUrl":"https://example.com/our-shot.webp"}]`
	for id, media := range map[string]any{missing: nil, firstParty: existingMedia} {
		if err := db.Model(&model.Skill{}).Where("id = ?", id).UpdateColumn("showcase_media_json", media).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.repo.UpdateSkillStatus(missing, 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{cleared, edited} {
		detail, err := svc.SkillDetail(admin.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		media := detail.ShowcaseMedia
		if id == cleared {
			media = []SkillShowcaseMedia{}
		}
		updated, err := svc.AdminUpdateSkillInfo(admin, id, AdminSkillInfoRequest{SkillName: detail.SkillName, Description: "后台自定义说明", Tag: detail.Tag, MarkdownURL: detail.MarkdownURL, ShowcaseMedia: media})
		if err != nil || !slices.Equal(updated.ShowcaseMedia, media) {
			t.Fatalf("saving %s presentation: %#v, %v", id, updated, err)
		}
	}
	before, err := svc.repo.SkillAnyStatus(missing)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnsureBuiltinSkills(); err != nil {
		t.Fatal(err)
	}
	repaired, err := svc.repo.SkillAnyStatus(missing)
	if err != nil {
		t.Fatal(err)
	}
	media, err := parseShowcaseMedia(repaired.ShowcaseMediaJSON)
	if err != nil || len(media) != 1 || media[0].ShowcaseURL != covers[missing] || repaired.CurrentVersionID != before.CurrentVersionID || repaired.ContentHash != before.ContentHash || repaired.Status != before.Status {
		t.Fatalf("cover backfill changed the version or status: %#v, %v", repaired, err)
	}
	untouched, err := svc.repo.Skill(firstParty)
	if err != nil || untouched.ShowcaseMediaJSON != existingMedia {
		t.Fatalf("existing workflow cover changed: %#v, %v", untouched, err)
	}
	for _, id := range []string{cleared, edited} {
		detail, err := svc.SkillDetail(admin.ID, id)
		if err != nil || detail.Description != "后台自定义说明" {
			t.Fatalf("admin presentation of %s after upgrade: %#v, %v", id, detail, err)
		}
		if id == cleared && len(detail.ShowcaseMedia) != 0 || id == edited && (len(detail.ShowcaseMedia) != 1 || detail.ShowcaseMedia[0].ShowcaseURL != covers[edited]) {
			t.Fatalf("admin-selected media of %s changed: %#v", id, detail.ShowcaseMedia)
		}
	}
}

func TestShowcaseURLAcceptsOnlyKnownLocalImagesOrHTTP(t *testing.T) {
	covers, err := builtinSkillCovers()
	if err != nil {
		t.Fatal(err)
	}
	cover := covers["yingce-short-drama-workflow"]
	for _, example := range []struct {
		kind, url string
		valid     bool
	}{
		{"image", cover, true},
		{"image", "https://example.com/product", true},
		{"video", "http://example.com/clip.mp4", true},
		{"video", cover, false},
		{"image", "/skill-covers/unlisted.webp", false},
		{"image", cover + "?other", false},
		{"image", "//example.com/external.webp", false},
		{"image", "/api/skills", false},
	} {
		req := SkillMutationRequest{SkillName: "技能", Description: "用途", Tag: "drama", ShowcaseMedia: []SkillShowcaseMedia{{Type: example.kind, ShowcaseURL: example.url}}}
		_, _, err := normalizeSkillMutationRequest(req, false)
		if !example.valid {
			requireAppError(t, err, http.StatusBadRequest, "")
		} else if err != nil {
			t.Errorf("%s %s: %v", example.kind, example.url, err)
		}
	}
}
