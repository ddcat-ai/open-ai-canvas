package app

import (
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func TestDramaSceneTakeAdoptionCascade(t *testing.T) {
	const owner = "usr-drama"
	for _, test := range []struct {
		name       string
		continuity string
		cascade    bool
		requeued   int64
	}{
		{"same scene", DramaContinuityScene, true, 1},
		{"entire tail chain", DramaContinuityTailFrame, true, 2},
		{"current segment only", DramaContinuityScene, false, 0},
		{"independent segments", DramaContinuityParallel, true, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			service, upstream := newDramaTestService(t)
			settings := DramaSettings{EpisodeMode: DramaEpisodeModeChapter, ChaptersPerEpisode: 1, Models: fakeDramaModels, MediaMode: DramaMediaManual, VideoContinuity: test.continuity}
			summary, err := service.CreateDrama(owner, CreateDramaRequest{Name: "渡口", Settings: settings, Chapters: []DramaChapterInput{{Title: "抵达", Text: "她走过站台，登上渡船。"}}})
			if err != nil || len(summary.Episodes) != 1 {
				t.Fatalf("create drama: %v", err)
			}
			projectID, episodeID := summary.Project.ID, summary.Episodes[0].ID
			platform := model.DramaCast{ID: newID(), ProjectID: projectID, Kind: "scene", Name: "中心站台", AliasesJSON: `["一号站台"]`}
			ferry := model.DramaCast{ID: newID(), ProjectID: projectID, Kind: "scene", Name: "渡船"}
			if err := service.repo.CreateDramaCasts([]model.DramaCast{platform, ferry}); err != nil {
				t.Fatal(err)
			}
			var rows []model.DramaSegment
			var shots []model.DramaShot
			for index, scene := range []model.DramaShot{{Scene: platform.Name, SceneCastID: platform.ID}, {Scene: "一号站台", SceneCastID: platform.ID}, {Scene: ferry.Name, SceneCastID: ferry.ID}} {
				rows = append(rows, model.DramaSegment{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, SegmentIndex: index, VideoResourceID: upstream.resource(owner, "video", "video/mp4"), VideoStatus: model.DramaMediaReady, Revision: 5})
				shots = append(shots, model.DramaShot{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, Position: len(shots), SegmentIndex: index, Scene: scene.Scene, SceneCastID: scene.SceneCastID})
				if index == 1 {
					shots = append(shots, model.DramaShot{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, Position: len(shots), SegmentIndex: index})
				}
			}
			if err := upstream.db.Create(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if err := upstream.db.Create(&shots).Error; err != nil {
				t.Fatal(err)
			}
			historical := &model.DramaTake{ID: newID(), ProjectID: projectID, OwnerID: rows[0].ID, Kind: "video", ResourceID: upstream.resource(owner, "video", "video/mp4")}
			if err := service.repo.CreateDramaTake(historical); err != nil {
				t.Fatal(err)
			}
			restored, err := service.RestoreDramaSegmentTake(owner, projectID, episodeID, 0, RestoreDramaSegmentTakeRequest{TakeID: historical.ID})
			if err != nil || restored["restored"] != true || restored["requeued"] != int64(0) {
				t.Fatalf("history restore = %v, %v", restored, err)
			}
			checkLater := func(requeued int64) {
				t.Helper()
				updated, err := service.repo.DramaSegments(episodeID)
				if err != nil || len(updated) != len(rows) {
					t.Fatalf("persisted segments = %d, %v", len(updated), err)
				}
				for index := 1; index < len(rows); index++ {
					wantStatus, wantRevision := model.DramaMediaReady, rows[index].Revision
					if int64(index) <= requeued {
						wantStatus, wantRevision = model.DramaMediaQueued, wantRevision+1
					}
					if updated[index].VideoResourceID != rows[index].VideoResourceID || updated[index].VideoStatus != wantStatus || updated[index].Revision != wantRevision {
						t.Fatalf("segment %d = %s / revision %d, want %s / revision %d and original video", index, updated[index].VideoStatus, updated[index].Revision, wantStatus, wantRevision)
					}
				}
			}
			checkLater(0)
			adopted, err := service.AdoptDramaSegmentVideo(owner, projectID, episodeID, 0, AdoptDramaSegmentVideoRequest{ResourceID: upstream.resource(owner, "video", "video/mp4"), Cascade: test.cascade})
			if err != nil || adopted["adopted"] != true || adopted["requeued"] != test.requeued {
				t.Fatalf("new adoption = %v, want %d requeued, %v", adopted, test.requeued, err)
			}
			checkLater(test.requeued)
		})
	}
}

func TestDramaSceneAliasesResolveBeforeScriptPartition(t *testing.T) {
	service, _ := newDramaTestService(t)
	settings := DramaSettings{EpisodeMode: DramaEpisodeModeChapter, Models: fakeDramaModels, MediaMode: DramaMediaManual, VideoContinuity: DramaContinuityScene}
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	const board = `场景	动作	时长	转场
客运总站	旅客停下	2	cut
老车站	两人对望	2	cut
老车站	旅客等待检票	5	cut
老车站	天亮时再次上车	2	fadeblack
老车站（次日）	客车发车	2	cut
	车票落下	2	cut
码头（内景）	旅客取行李	2	cut
码头（外景）	渡船靠岸	2	cut`
	summary, err := service.CreateDrama("usr-drama", CreateDramaRequest{Name: "清晨班车", SourceFormat: production.SourceStoryboard, Settings: settings, Chapters: []DramaChapterInput{{Title: "相遇", Text: board}}})
	if err != nil || len(summary.Episodes) != 1 {
		t.Fatalf("create storyboard: %v", err)
	}
	station := model.DramaCast{ID: newID(), ProjectID: summary.Project.ID, Kind: "scene", Name: "客运总站", AliasesJSON: `["老车站","老车站（次日）"]`}
	if err := service.repo.CreateDramaCasts([]model.DramaCast{station}); err != nil {
		t.Fatal(err)
	}
	row, err := service.repo.DramaProduction(summary.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := service.repo.DramaEpisode(summary.Project.ID, summary.Episodes[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	run := lateAssetRun(service, &summary.Project, row)
	if handled, err := run.applyDirectStoryboard(episode); err != nil || !handled {
		t.Fatalf("read supplied storyboard: handled %v, %v", handled, err)
	}
	shots, err := service.repo.DramaShots(episode.ID)
	if err != nil || len(shots) != 8 {
		t.Fatalf("read imported shots: %d, %v", len(shots), err)
	}
	casts, err := service.repo.DramaCasts(summary.Project.ID)
	if err != nil || len(casts) != 3 {
		t.Fatalf("expected the station and two distinct sets: %d, %v", len(casts), err)
	}
	castByID := make(map[string]model.DramaCast, len(casts))
	for _, cast := range casts {
		castByID[cast.ID] = cast
	}
	drafts := buildDramaSegmentDrafts(settings, dramaBibleMeta{}, shots, castByID, nil)
	for index, want := range []struct {
		name, asset string
		segment     int
		newScene    bool
	}{
		{"客运总站", station.Name, 0, false}, {"老车站", station.Name, 0, false}, {"老车站", station.Name, 1, false},
		{"老车站", station.Name, 2, true}, {"老车站（次日）", station.Name, 3, true}, {"", "", 3, false},
		{"码头（内景）", "码头（内景）", 4, true}, {"码头（外景）", "码头（外景）", 5, true},
	} {
		shot := shots[index]
		if shot.Scene != want.name || castByID[shot.SceneCastID].Name != want.asset || shot.SegmentIndex != want.segment || dramaSceneCut(shots, index) != want.newScene {
			t.Fatalf("shot %d: %q / %q, segment %d, expected %+v", index, shot.Scene, shot.SceneCastID, shot.SegmentIndex, want)
		}
		if want.asset == "" && shot.SceneCastID != "" {
			t.Fatalf("shot %d with no location gained a scene asset", index)
		}
		draft := drafts[want.segment]
		if refs := draft.view.Request.References; want.asset != "" && (len(refs) != 1 || refs[0].CastID != shot.SceneCastID) {
			t.Fatalf("segment %d references %+v, want set %q", want.segment, refs, want.asset)
		}
		if index > 0 && shot.SegmentIndex != shots[index-1].SegmentIndex && (draft.input.NewScene != want.newScene || drafts[want.segment-1].input.EndAtCut != want.newScene) {
			t.Fatalf("segment %d: expected both sides of the cut to agree on newScene=%t", want.segment, want.newScene)
		}
	}
}
