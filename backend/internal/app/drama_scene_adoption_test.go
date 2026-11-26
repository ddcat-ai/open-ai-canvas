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
				shots = append(shots, model.DramaShot{ID: newID(), ProjectID: projectID, EpisodeID: episodeID, Position: index, SegmentIndex: index, Scene: scene.Scene, SceneCastID: scene.SceneCastID})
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
	settings := DramaSettings{EpisodeMode: DramaEpisodeModeChapter, Models: fakeDramaModels, MediaMode: DramaMediaManual}
	settings.Storyboard.SegmentMode, settings.Storyboard.SegmentSeconds = production.SegmentFixed, 5
	const board = `{"shots":[{"scene":"客运总站","action":"旅客停下","durationSeconds":2},{"scene":"老车站","action":"两人对望","durationSeconds":2},{"scene":"老车站","transition":"fadeblack","action":"天亮时再次上车","durationSeconds":2},{"scene":"老车站（次日）","action":"客车发车","durationSeconds":2}]}`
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
	if err != nil || len(shots) != 4 {
		t.Fatalf("read imported shots: %d, %v", len(shots), err)
	}
	for index, want := range []int{0, 0, 1, 2} {
		if shots[index].SceneCastID != station.ID || shots[index].SegmentIndex != want || index > 0 && dramaSceneCut(shots[index-1], shots[index]) != (want != shots[index-1].SegmentIndex) {
			t.Fatalf("shot %d: %q / %q, segment %d, expected scene ID %q and segment %d", index, shots[index].Scene, shots[index].SceneCastID, shots[index].SegmentIndex, station.ID, want)
		}
	}
}
