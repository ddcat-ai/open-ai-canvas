package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

func applyEpisodeSourceWindows(episode *model.DramaEpisode, chapters []model.ProjectUnit) (map[string]production.SourceWindow, error) {
	if strings.TrimSpace(episode.SourceWindowsJSON) == "" {
		return nil, nil
	}
	var windows map[string]production.SourceWindow
	if err := json.Unmarshal([]byte(episode.SourceWindowsJSON), &windows); err != nil {
		return nil, fmt.Errorf("分集取材记录无法读取：%w", err)
	}
	matched := 0
	for index, chapter := range chapters {
		window, ok := windows[chapter.ID]
		if !ok {
			continue
		}
		start, end, err := window.Bounds(chapter.SourceText)
		if err != nil {
			return nil, fmt.Errorf("《%s》的分集取材无效：%w", chapter.Title, err)
		}
		chapters[index].SourceText = chapter.SourceText[start:end]
		matched++
	}
	if matched != len(windows) {
		return nil, fmt.Errorf("分集取材引用的原文章节已不存在或不属于本集")
	}
	return windows, nil
}

func (r *dramaRun) loadEpisodeSources(episode *model.DramaEpisode) ([]production.Chapter, error) {
	units, err := r.s.repo.DramaChaptersByIDs(r.project.ID, decodeStringList(episode.ChapterIDsJSON))
	if err != nil {
		return nil, err
	}
	windows, err := applyEpisodeSourceWindows(episode, units)
	if err != nil {
		return nil, err
	}
	chapters := dramaSourceChapters(units)
	for index := range chapters {
		chapters[index].RevisitReason = strings.TrimSpace(windows[chapters[index].ID].RevisitReason)
	}
	return chapters, nil
}

func retryInvalidDramaPlan(repo *repository.Repository, row *model.DramaProduction) error {
	if row.PlanDone {
		return nil
	}
	job, err := repo.LatestDramaJob(row.ProjectID, model.DramaJobPlan, "")
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil || job.Status != model.DramaJobFailed {
		return err
	}
	var payload dramaTextJobPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if payload.InvalidOutput == "" || payload.Start != row.PlanCursor {
		return nil
	}
	previousTask := job.TaskID
	job.Status, job.TaskID, job.Error = model.DramaJobQueued, "", ""
	job.StartedAt, job.FinishedAt = nil, nil
	job.Attempt++
	return repo.BindDramaJobTask(job, model.DramaJobFailed, previousTask)
}
