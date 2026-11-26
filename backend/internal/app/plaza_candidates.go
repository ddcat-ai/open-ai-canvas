package app

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var plazaSourceID = regexp.MustCompile("^[a-f0-9]{32}$")

func plazaReviewMetadata(input PlazaReview) string {
	data, _ := json.Marshal(input)
	return string(data)
}

func plazaCandidateFromInput(in PlazaCandidateInput) (model.PlazaCandidate, error) {
	id := strings.ToLower(strings.TrimSpace(in.SourceID))
	sourceURL := "https://www.liblib.tv/detail/" + id
	if !plazaSourceID.MatchString(id) || (in.SourceURL != sourceURL && in.SourceURL != "https://liblib.tv/detail/"+id) {
		return model.PlazaCandidate{}, BadAuthRequest("LibTV 原作链接与作品编号不匹配")
	}
	if !validPlazaText(in.Title, 220) || !validPlazaText(in.Author, 220) || utf8.RuneCountInString(in.Description) > 8000 || len(in.ProjectUUID) > 128 || len(in.SnapshotID) > 128 {
		return model.PlazaCandidate{}, BadAuthRequest("候选作品需有标题、原作者及有效元数据")
	}
	for _, raw := range []string{in.CoverURL, in.MediaURL} {
		if !plazaWebURL(raw) {
			return model.PlazaCandidate{}, BadAuthRequest("封面或成片地址无效")
		}
		location, _ := url.Parse(raw)
		if location.Host != "libtv-res.liblib.art" && location.Host != "liblibai-online.liblib.cloud" {
			return model.PlazaCandidate{}, BadAuthRequest("媒体必须来自 LibTV 素材域名")
		}
	}
	return model.PlazaCandidate{ID: newID(), SourceID: id, SourceURL: sourceURL, Title: strings.TrimSpace(in.Title), Author: strings.TrimSpace(in.Author), Description: strings.TrimSpace(in.Description), CoverURL: in.CoverURL, MediaURL: in.MediaURL, ProjectUUID: in.ProjectUUID, SnapshotID: in.SnapshotID}, nil
}

type PlazaCandidateInput struct {
	SourceID    string `json:"sourceId"`
	SourceURL   string `json:"sourceUrl"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Description string `json:"description"`
	CoverURL    string `json:"coverUrl"`
	MediaURL    string `json:"mediaUrl"`
	ProjectUUID string `json:"projectUuid"`
	SnapshotID  string `json:"snapshotId"`
}

func (s *Service) PlazaCandidates(actor *model.User) ([]model.PlazaCandidate, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.repo.ListPlazaCandidates()
}

func (s *Service) ImportPlazaCandidates(actor *model.User, inputs []PlazaCandidateInput) (int64, int64, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return 0, 0, err
	}
	if len(inputs) == 0 || len(inputs) > 2000 {
		return 0, 0, BadAuthRequest("每批需包含 1 至 2000 条候选")
	}
	records := make([]model.PlazaCandidate, 0, len(inputs))
	seen := map[string]int{}
	for _, input := range inputs {
		item, err := plazaCandidateFromInput(input)
		if err != nil {
			return 0, 0, err
		}
		if idx, exists := seen[item.SourceID]; exists {
			records[idx] = item
			continue
		}
		seen[item.SourceID] = len(records)
		records = append(records, item)
	}
	var count, total int64
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		var err error
		count, err = tx.UpsertPlazaCandidates(records)
		if err != nil {
			return err
		}
		total, err = tx.CountPlazaCandidates()
		return err
	})
	return count, total, err
}

func (s *Service) PlazaCandidateDraft(actor *model.User, id string) (*model.PlazaWork, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	var work *model.PlazaWork
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		item, err := tx.PlazaCandidate(id, true)
		if err != nil {
			return plazaNotFound(err)
		}
		if item.WorkID != "" {
			work, err = tx.PlazaWork(item.WorkID, false)
			return plazaNotFound(err)
		}
		work = &model.PlazaWork{ID: newID(), SubmitterID: actor.ID, CandidateID: item.ID, Title: item.Title, Description: item.Description, Author: item.Author, SourcePlatform: "LibTV", SourceURL: item.SourceURL, MediaType: "video", CoverURL: item.CoverURL, MediaURL: item.MediaURL, Status: "draft"}
		if err := tx.SavePlazaWork(work); err != nil {
			return err
		}
		return tx.LinkPlazaCandidate(id, work.ID)
	})
	return work, err
}
