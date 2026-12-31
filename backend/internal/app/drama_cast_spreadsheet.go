package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/assettable"
	"yingce/backend/internal/model"
)

const DramaSpreadsheetMaxBytes = 50 << 20

type DramaSpreadsheetImportOptions struct {
	DryRun          bool `json:"dryRun"`
	ReplaceExisting bool `json:"replaceExisting"`
}

type DramaSpreadsheetImportRow struct {
	Key       string   `json:"key"`
	Sheet     string   `json:"sheet"`
	Row       int      `json:"row"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	State     string   `json:"state"`
	Aliases   []string `json:"aliases,omitempty"`
	ImageName string   `json:"imageName,omitempty"`
	Action    string   `json:"action"` // create | update | skip | error
	CastID    string   `json:"castId,omitempty"`
	Errors    []string `json:"errors,omitempty"`
}

type DramaSpreadsheetImportResult struct {
	DryRun    bool                        `json:"dryRun"`
	TotalRows int                         `json:"totalRows"`
	ValidRows int                         `json:"validRows"`
	ErrorRows int                         `json:"errorRows"`
	Imported  int                         `json:"imported"`
	Updated   int                         `json:"updated"`
	Skipped   int                         `json:"skipped"`
	Warnings  []string                    `json:"warnings,omitempty"`
	Rows      []DramaSpreadsheetImportRow `json:"rows"`
}

func dramaCastKindFromAssetTable(category string) string {
	switch category {
	case "character":
		return "character"
	case "environment":
		return "scene"
	case "prop":
		return "prop"
	default:
		return ""
	}
}

func dramaCastLookupKey(kind, name string) string {
	return strings.ToLower(strings.TrimSpace(kind)) + "::" + strings.ToLower(strings.TrimSpace(name))
}

// ImportDramaCastSpreadsheet 解析带图 .xlsx 资产表格并预览或写入短剧设定（角色/场景/道具）。
// 写路径遇到单行校验不通过时记录行级错误并跳过；资源落盘或数据库写入失败时立即返回明确错误。
func (s *Service) ImportDramaCastSpreadsheet(userID, projectID string, reader io.ReaderAt, size int64, opts DramaSpreadsheetImportOptions) (DramaSpreadsheetImportResult, error) {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaSpreadsheetImportResult{}, err
	}
	if size <= 0 || size > DramaSpreadsheetMaxBytes {
		return DramaSpreadsheetImportResult{}, BadAuthRequest("资产表格大小须在 1 字节至 50 MB 之间")
	}
	zipReader, err := zip.NewReader(reader, size)
	if err != nil {
		return DramaSpreadsheetImportResult{}, BadAuthRequest("无法读取 .xlsx 文件，请确认是标准 Excel 表格")
	}
	workbook, err := assettable.Parse(zipReader)
	if err != nil {
		return DramaSpreadsheetImportResult{}, BadAuthRequest(err.Error())
	}
	existingCasts, err := s.repo.DramaCasts(project.ID)
	if err != nil {
		return DramaSpreadsheetImportResult{}, err
	}
	existingByKey := make(map[string]model.DramaCast, len(existingCasts))
	maxPosition := -1
	for _, cast := range existingCasts {
		if cast.ParentID == "" {
			maxPosition = max(maxPosition, cast.Position)
			existingByKey[dramaCastLookupKey(cast.Kind, cast.Name)] = cast
		}
	}

	result := DramaSpreadsheetImportResult{
		DryRun:    opts.DryRun,
		TotalRows: len(workbook.Rows),
		Warnings:  workbook.Warnings,
		Rows:      make([]DramaSpreadsheetImportRow, 0, len(workbook.Rows)),
	}
	seenInSheet := make(map[string]bool, len(workbook.Rows))

	for _, row := range workbook.Rows {
		kind := dramaCastKindFromAssetTable(row.Category)
		name := strings.TrimSpace(row.Name)
		state := strings.TrimSpace(row.State)
		rowErrors := append([]string(nil), row.Errors...)
		if utf8.RuneCountInString(name) > 60 {
			rowErrors = append(rowErrors, "名称最多 60 字")
		}
		if utf8.RuneCountInString(state) > 1000 {
			rowErrors = append(rowErrors, "形态描述最多 1000 字")
		}
		lookupKey := dramaCastLookupKey(kind, name)
		if kind != "" && name != "" {
			if seenInSheet[lookupKey] {
				rowErrors = append(rowErrors, "表格内存在重复的同名同类型设定")
			}
			seenInSheet[lookupKey] = true
		}

		item := DramaSpreadsheetImportRow{
			Key:     row.Key,
			Sheet:   row.Sheet,
			Row:     row.Row,
			Name:    name,
			Kind:    kind,
			State:   state,
			Aliases: row.Aliases,
			Errors:  rowErrors,
		}
		if len(row.Images) > 0 {
			item.ImageName = path.Base(row.Images[0].Entry)
		}
		if len(rowErrors) > 0 || kind == "" {
			item.Action = "error"
			result.ErrorRows++
			result.Rows = append(result.Rows, item)
			continue
		}
		result.ValidRows++

		existing, exists := existingByKey[lookupKey]
		if exists && !opts.ReplaceExisting {
			item.Action = "skip"
			item.CastID = existing.ID
			result.Skipped++
			result.Rows = append(result.Rows, item)
			continue
		}
		if opts.DryRun {
			if exists {
				item.Action = "update"
				item.CastID = existing.ID
			} else {
				item.Action = "create"
			}
			result.Rows = append(result.Rows, item)
			continue
		}

		rc, imgSize, openErr := assettable.OpenImage(zipReader, row.Images[0].Entry)
		if openErr != nil {
			return DramaSpreadsheetImportResult{}, BadAuthRequest(fmt.Sprintf("第 %d 行图片读取失败：%v", row.Row, openErr))
		}
		imgBytes, readErr := io.ReadAll(io.LimitReader(rc, assettable.MaxImageBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return DramaSpreadsheetImportResult{}, fmt.Errorf("读取第 %d 行图片失败：%w", row.Row, readErr)
		}
		if len(imgBytes) == 0 || int64(len(imgBytes)) > assettable.MaxImageBytes || (imgSize > 0 && int64(len(imgBytes)) > assettable.MaxImageBytes) {
			return DramaSpreadsheetImportResult{}, BadAuthRequest(fmt.Sprintf("第 %d 行图片为空或超过 20 MB", row.Row))
		}
		fileName := path.Base(row.Images[0].Entry)
		resource, uploadErr := s.UploadResourceFile(userID, fileName, int64(len(imgBytes)), "image", 0, 0, 0, bytes.NewReader(imgBytes))
		if uploadErr != nil {
			return DramaSpreadsheetImportResult{}, uploadErr
		}

		aliasesJSON := "[]"
		if len(row.Aliases) > 0 {
			if encoded, marshalErr := json.Marshal(row.Aliases); marshalErr == nil {
				aliasesJSON = string(encoded)
			}
		}

		if exists {
			if _, bindErr := s.SetDramaCastImage(userID, project.ID, existing.ID, SetDramaCastImageRequest{ResourceID: resource.ID, Source: "upload"}); bindErr != nil {
				return DramaSpreadsheetImportResult{}, bindErr
			}
			updateFields := map[string]any{"appearance": state, "aliases_json": aliasesJSON}
			if updateErr := s.repo.UpdateDramaCastFields(existing.ID, updateFields); updateErr != nil {
				return DramaSpreadsheetImportResult{}, updateErr
			}
			item.Action = "update"
			item.CastID = existing.ID
			result.Updated++
			result.Rows = append(result.Rows, item)
			continue
		}

		maxPosition++
		now := time.Now()
		cast := model.DramaCast{
			ID:              newID(),
			ProjectID:       project.ID,
			Kind:            kind,
			Name:            name,
			Appearance:      state,
			AliasesJSON:     aliasesJSON,
			ImageResourceID: resource.ID,
			ImageStatus:     model.DramaMediaReady,
			ImageVersion:    1,
			Locked:          true,
			Position:        maxPosition,
			Revision:        1,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if createErr := s.repo.CreateDramaCasts([]model.DramaCast{cast}); createErr != nil {
			return DramaSpreadsheetImportResult{}, createErr
		}
		take := &model.DramaTake{
			ID:         newID(),
			ProjectID:  project.ID,
			OwnerID:    cast.ID,
			Kind:       "cast",
			ResourceID: resource.ID,
			Prompt:     dramaTakeUploadPrompt,
			CreatedAt:  now,
		}
		if takeErr := s.repo.CreateDramaTake(take); takeErr != nil {
			return DramaSpreadsheetImportResult{}, takeErr
		}
		existingByKey[lookupKey] = cast
		item.Action = "create"
		item.CastID = cast.ID
		result.Imported++
		result.Rows = append(result.Rows, item)
	}

	return result, nil
}
