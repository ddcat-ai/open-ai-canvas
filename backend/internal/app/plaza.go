package app

import (
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type PlazaSubmission struct {
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Category        string   `json:"category"`
	Author          string   `json:"author"`
	SourcePlatform  string   `json:"sourcePlatform"`
	SourceURL       string   `json:"sourceUrl"`
	MediaType       string   `json:"mediaType"`
	MediaResourceID string   `json:"mediaResourceId"`
	CoverResourceID string   `json:"coverResourceId"`
	ProjectID       string   `json:"projectId"`
	FocusNodeID     string   `json:"focusNodeId"`
	DisplayConsent  bool     `json:"displayConsent"`
	RemixRequested  bool     `json:"remixRequested"`
	RightsNote      string   `json:"rightsNote"`
	CopyNodeIDs     []string `json:"copyNodeIds"`
}

type PublicPlazaWork struct {
	DurationMs      int64               `json:"durationMs,omitempty"`
	OriginalCredits []model.PlazaCredit `json:"originalCredits,omitempty"`
	ID              string              `json:"id"`
	Title           string              `json:"title"`
	Description     string              `json:"description"`
	Category        string              `json:"category"`
	Author          string              `json:"author"`
	SourcePlatform  string              `json:"sourcePlatform"`
	SourceURL       string              `json:"sourceUrl"`
	MediaType       string              `json:"mediaType"`
	MediaURL        string              `json:"mediaUrl"`
	CoverURL        string              `json:"coverUrl"`
	Featured        bool                `json:"featured"`
	RemixEnabled    bool                `json:"remixEnabled"`
	PublishedAt     *time.Time          `json:"publishedAt"`
}

func plazaMediaLinks(work model.PlazaWork) model.PlazaWork {
	if work.MediaResourceID != "" {
		work.MediaURL = "/api/plaza/works/" + work.ID + "/media/media"
	}
	if work.CoverResourceID != "" {
		work.CoverURL = "/api/plaza/works/" + work.ID + "/media/cover"
	}
	return work
}

func publicPlazaWork(row model.PlazaWork) PublicPlazaWork {
	w := plazaMediaLinks(row)
	return PublicPlazaWork{DurationMs: w.DurationMs, OriginalCredits: w.OriginalCredits, ID: w.ID, Title: w.Title, Description: w.Description, Category: w.Category, Author: w.Author, SourcePlatform: w.SourcePlatform, SourceURL: w.SourceURL, MediaType: w.MediaType, MediaURL: w.MediaURL, CoverURL: w.CoverURL, Featured: w.Featured, RemixEnabled: w.RemixEnabled, PublishedAt: w.PublishedAt}
}

func (s *Service) PublicPlazaWorks() ([]PublicPlazaWork, error) {
	rows, err := s.repo.ListPlazaWorks("published", "")
	if err != nil {
		return nil, err
	}
	items := make([]PublicPlazaWork, 0, len(rows))
	for _, row := range rows {
		items = append(items, publicPlazaWork(row))
	}
	return items, nil
}

func (s *Service) PublicPlazaDetail(id string) (*PublicPlazaWork, error) {
	row, err := s.repo.PublishedPlazaWork(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("作品不存在或已下架")
	}
	if err != nil {
		return nil, err
	}
	item := publicPlazaWork(*row)
	return &item, nil
}

func (s *Service) PlazaSubmissions(actor *model.User, admin bool, status string) ([]model.PlazaWork, error) {
	if actor == nil || actor.ID == "" {
		return nil, Unauthorized("请先登录")
	}
	submitter := actor.ID
	if admin {
		if err := s.RequireAdmin(actor); err != nil {
			return nil, err
		}
		submitter = ""
	}
	rows, err := s.repo.ListPlazaWorks(status, submitter)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i] = plazaMediaLinks(rows[i])
	}
	return rows, nil
}

func validPlazaText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= limit
}

func plazaWebURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && len(raw) <= 4096 && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil
}

func (input PlazaSubmission) apply(work *model.PlazaWork) error {
	if !validPlazaText(input.Title, 220) || !validPlazaText(input.Author, 220) || !validPlazaText(input.Category, 100) || !validPlazaText(input.SourcePlatform, 100) {
		return BadAuthRequest("请填写标题、作者、分类及来源平台，并检查长度")
	}
	if !input.DisplayConsent || !validPlazaText(input.RightsNote, 4000) {
		return BadAuthRequest("请确认展示授权并填写授权说明")
	}
	if input.MediaType != "video" && input.MediaType != "image" {
		return BadAuthRequest("媒体类型应为图片或视频")
	}
	if utf8.RuneCountInString(input.Description) > 8000 || len(input.CopyNodeIDs) > 2000 || len(input.MediaResourceID) > 100 || len(input.CoverResourceID) > 100 || len(input.ProjectID) > 120 || len(input.FocusNodeID) > 180 {
		return BadAuthRequest("投稿字段超出允许范围")
	}
	if input.SourceURL != "" && !plazaWebURL(input.SourceURL) {
		return BadAuthRequest("原作链接必须为有效的 HTTPS 地址")
	}
	if work.CandidateID != "" && (input.SourcePlatform != "LibTV" || input.SourceURL != work.SourceURL) {
		return BadAuthRequest("采集作品的原始平台和链接必须与候选记录一致")
	}
	if work.CandidateID == "" && (input.MediaResourceID == "" || (input.MediaType == "video" && input.CoverResourceID == "")) {
		return BadAuthRequest("请选择站内作品和封面资源")
	}
	if input.RemixRequested && (input.ProjectID == "" || input.FocusNodeID == "") {
		return BadAuthRequest("可复用作品需选择画布和待替换节点")
	}
	work.Title, work.Author, work.Category = strings.TrimSpace(input.Title), strings.TrimSpace(input.Author), strings.TrimSpace(input.Category)
	work.Description, work.SourcePlatform, work.SourceURL = strings.TrimSpace(input.Description), strings.TrimSpace(input.SourcePlatform), input.SourceURL
	work.MediaType, work.MediaResourceID, work.CoverResourceID = input.MediaType, input.MediaResourceID, input.CoverResourceID
	work.ProjectID, work.FocusNodeID = input.ProjectID, input.FocusNodeID
	work.DisplayConsent, work.RightsNote, work.RemixRequested = input.DisplayConsent, strings.TrimSpace(input.RightsNote), input.RemixRequested
	work.Status, work.ReviewNote, work.ReviewerID, work.SnapshotJSON = "pending", "", "", ""
	work.Featured, work.Previewed, work.RemixEnabled = false, false, false
	return nil
}

func plazaNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NotFound("记录不存在")
	}
	return err
}

func (s *Service) SubmitPlazaWork(actor *model.User, id string, input PlazaSubmission) (*model.PlazaWork, error) {
	if actor == nil || actor.ID == "" {
		return nil, Unauthorized("请先登录")
	}
	var result model.PlazaWork
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		work := &model.PlazaWork{ID: newID(), SubmitterID: actor.ID}
		if id != "" {
			existing, err := tx.PlazaWork(id, true)
			if err != nil {
				return plazaNotFound(err)
			}
			if existing.SubmitterID != actor.ID {
				return Forbidden("只能修改自己的投稿")
			}
			if existing.Status != "draft" && existing.Status != "returned" {
				return NewAppError(409, "当前状态不能重新提交")
			}
			work = existing
		}
		if err := input.apply(work); err != nil {
			return err
		}
		if err := s.preparePlazaCanvas(tx, actor, work, input.CopyNodeIDs); err != nil {
			return err
		}
		work.CopyNodeIDs = nil
		if work.RemixRequested {
			work.CopyNodeIDs = input.CopyNodeIDs
		}
		work.OriginalCredits = nil
		if work.ProjectID != "" {
			credits, err := tx.PlazaOriginCredits(work.ProjectID)
			if err != nil {
				return err
			}
			work.OriginalCredits = credits
		}
		if err := tx.SavePlazaWork(work); err != nil {
			return err
		}
		if err := tx.ReplacePlazaWorkResources(work); err != nil {
			return err
		}
		result = plazaMediaLinks(*work)
		return nil
	})
	return &result, err
}

type PlazaReview struct {
	Action     string `json:"action"`
	Note       string `json:"note"`
	AllowRemix bool   `json:"allowRemix"`
}

func (s *Service) ReviewPlazaWork(actor *model.User, id string, input PlazaReview) (*model.PlazaWork, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(input.Note) > 4000 {
		return nil, BadAuthRequest("审核说明过长")
	}
	var result model.PlazaWork
	err := s.repo.Transaction(func(tx *repository.Repository) error {
		work, err := tx.PlazaWork(id, true)
		if err != nil {
			return plazaNotFound(err)
		}
		switch input.Action {
		case "approve", "return", "reject":
			if work.Status != "pending" {
				return NewAppError(409, "作品当前未处于待审核状态")
			}
			if input.Action == "approve" {
				if !work.DisplayConsent || strings.TrimSpace(work.RightsNote) == "" {
					return BadAuthRequest("缺少展示许可或授权说明")
				}
				if input.AllowRemix && (!work.RemixRequested || work.SnapshotJSON == "" || !work.Previewed) {
					return BadAuthRequest("请先核对复用申请和许可并试开画布")
				}
				now := time.Now().UTC()
				work.PublishedAt = &now
				work.Status, work.RemixEnabled = "published", input.AllowRemix
			} else {
				if strings.TrimSpace(input.Note) == "" {
					return BadAuthRequest("请填写退回或拒绝的原因")
				}
				work.Status = "returned"
				if input.Action == "reject" {
					work.Status = "rejected"
				}
			}
		case "feature", "unfeature", "unpublish", "disableRemix":
			if work.Status != "published" {
				return NewAppError(409, "只能操作已上架的作品")
			}
			switch input.Action {
			case "feature", "unfeature":
				work.Featured = input.Action == "feature"
			case "disableRemix":
				work.RemixEnabled = false
			case "unpublish":
				work.Status, work.Featured, work.RemixEnabled = "unpublished", false, false
			}
		default:
			return BadAuthRequest("未知审核操作")
		}
		work.ReviewerID, work.ReviewNote = actor.ID, strings.TrimSpace(input.Note)
		if err := tx.SavePlazaWork(work); err != nil {
			return err
		}
		if err := tx.AppendAdminAudit(&model.AdminAuditEvent{ID: newID(), ActorUserID: actor.ID, Action: "plaza." + input.Action, TargetType: "plaza_work", TargetID: id, Summary: work.Title, MetadataJSON: plazaReviewMetadata(input), CreatedAt: time.Now().UTC()}); err != nil {
			return err
		}
		result = plazaMediaLinks(*work)
		return nil
	})
	return &result, err
}
