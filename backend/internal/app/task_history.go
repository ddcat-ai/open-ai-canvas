package app

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"yingce/backend/internal/repository"
)

type TaskHistoryPage struct {
	Tasks      []TaskSummary `json:"tasks"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

func (s *Service) TaskHistory(userID string, options TaskListOptions, cursor string) (*TaskHistoryPage, error) {
	if options.Limit < 1 || options.Limit > 100 {
		return nil, BadAuthRequest("任务页大小必须在 1 到 100 之间")
	}
	if options.VideoResultsOnly && (options.ActiveOnly || strings.TrimSpace(options.ProjectID) == "") {
		return nil, BadAuthRequest("找回视频需要指定画布且不能只查询进行中的任务")
	}
	query := repository.TaskHistoryQuery{
		ProjectID: options.ProjectID, ActiveOnly: options.ActiveOnly, WorkbenchKind: options.WorkbenchKind,
		VideoResultsOnly: options.VideoResultsOnly, Limit: options.Limit + 1,
	}
	if cursor != "" {
		if len(cursor) > 512 {
			return nil, BadAuthRequest("任务分页游标无效")
		}
		var before repository.TaskHistoryCursor
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(raw, &before) != nil || before.CreatedAt.IsZero() || strings.TrimSpace(before.ID) == "" || len(before.ID) > 36 {
			return nil, BadAuthRequest("任务分页游标无效")
		}
		query.Before = &before
	}
	rows, err := s.repo.TaskHistoryRows(userID, query)
	if err != nil {
		return nil, err
	}
	var page TaskHistoryPage
	if len(rows) > options.Limit {
		rows = rows[:options.Limit]
		last := rows[len(rows)-1]
		raw, err := json.Marshal(repository.TaskHistoryCursor{CreatedAt: last.CreatedAt, ID: last.ID})
		if err != nil {
			return nil, err
		}
		page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	page.Tasks, err = s.taskListSummaries(userID, rows)
	if err != nil {
		return nil, err
	}
	return &page, nil
}
