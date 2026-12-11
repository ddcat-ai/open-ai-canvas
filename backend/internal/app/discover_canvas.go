package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

const (
	discoverDefaultCategory = "短剧分镜"
	discoverTitleMaxRunes   = 120
	discoverTagMaxCount     = 12
	discoverTagMaxRunes     = 32
)

type DiscoverCanvasFilter struct {
	Category string `json:"category"`
	Query    string `json:"query"`
	Status   string `json:"status"`
	Sort     string `json:"sort"`
}

type DiscoverCanvasItem struct {
	ID              string                     `json:"id"`
	SourceCanvasID  string                     `json:"sourceCanvasId,omitempty"`
	Title           string                     `json:"title"`
	Description     string                     `json:"description"`
	CoverResourceID string                     `json:"coverResourceId"`
	CustomCover     bool                       `json:"customCover,omitempty"`
	CoverURL        string                     `json:"coverUrl"`
	Category        string                     `json:"category"`
	Tags            []string                   `json:"tags"`
	NodeCount       int                        `json:"nodeCount"`
	AssetCount      int                        `json:"assetCount"`
	TotalBytes      int64                      `json:"totalBytes"`
	Status          model.DiscoverCanvasStatus `json:"status"`
	SortOrder       int                        `json:"sortOrder"`
	ViewCount       int64                      `json:"viewCount"`
	LikeCount       int64                      `json:"likeCount"`
	CloneCount      int64                      `json:"cloneCount"`
	Liked           bool                       `json:"liked"`
	PublishedAt     *time.Time                 `json:"publishedAt,omitempty"`
	CreatedAt       time.Time                  `json:"createdAt"`
	UpdatedAt       time.Time                  `json:"updatedAt"`
}

type DiscoverCategoryFacet struct {
	Category string `json:"category"`
	Count    int64  `json:"count"`
}

type DiscoverCanvasPage struct {
	Items      []DiscoverCanvasItem    `json:"items"`
	Categories []DiscoverCategoryFacet `json:"categories"`
	Page       int                     `json:"page"`
	PageSize   int                     `json:"pageSize"`
	Total      int64                   `json:"total"`
	HasMore    bool                    `json:"hasMore"`
}

type PublicDiscoverCanvasDetail struct {
	Item    DiscoverCanvasItem `json:"item"`
	Project map[string]any     `json:"project"`
}

type DiscoverSourceCanvasSummary struct {
	ID        string    `json:"id"`
	UserID    string    `json:"userId"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type AdminCreateDiscoverCanvasRequest struct {
	SourceCanvasID  string   `json:"sourceCanvasId"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	CoverResourceID string   `json:"coverResourceId"`
	Category        string   `json:"category"`
	Tags            []string `json:"tags"`
	SortOrder       int      `json:"sortOrder"`
	PublishNow      bool     `json:"publishNow"`
}

type AdminUpdateDiscoverCanvasRequest struct {
	Title           *string  `json:"title"`
	Description     *string  `json:"description"`
	CoverResourceID *string  `json:"coverResourceId"`
	Category        *string  `json:"category"`
	Tags            []string `json:"tags"`
	TagsSet         bool     `json:"-"`
	SortOrder       *int     `json:"sortOrder"`
	RefreshSnapshot bool     `json:"refreshSnapshot"`
}

func normalizeDiscoverTitle(raw string, fallback string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		title = strings.TrimSpace(fallback)
	}
	if title == "" {
		title = "未命名画布模板"
	}
	if utf8.RuneCountInString(title) > discoverTitleMaxRunes {
		return "", BadAuthRequest(fmt.Sprintf("画布模板标题不能超过 %d 个字符", discoverTitleMaxRunes))
	}
	return title, nil
}

func normalizeDiscoverCategory(raw string) string {
	category := strings.TrimSpace(raw)
	if category == "" {
		return discoverDefaultCategory
	}
	if utf8.RuneCountInString(category) > 40 {
		runes := []rune(category)
		category = string(runes[:40])
	}
	return category
}

func normalizeDiscoverTags(tags []string) ([]string, error) {
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		tag := strings.TrimSpace(raw)
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > discoverTagMaxRunes {
			return nil, BadAuthRequest(fmt.Sprintf("单个标签不能超过 %d 个字符", discoverTagMaxRunes))
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
		if len(out) > discoverTagMaxCount {
			return nil, BadAuthRequest(fmt.Sprintf("标签最多只能设置 %d 个", discoverTagMaxCount))
		}
	}
	return out, nil
}

func discoverAdminCanvasResourceURL(discoverID string, resourceID string) string {
	return "/api/admin/discover/canvases/" + discoverID + "/resources/" + resourceID + "/file"
}

func discoverCanvasItem(row model.DiscoverCanvas, liked bool, includeSource bool) DiscoverCanvasItem {
	coverURL := ""
	if strings.TrimSpace(row.CoverResourceID) != "" {
		if includeSource && row.Status != model.DiscoverCanvasStatusPublished {
			coverURL = discoverAdminCanvasResourceURL(row.ID, row.CoverResourceID)
		} else {
			coverURL = canvas.DiscoverCanvasResourceURL(row.ID, row.CoverResourceID)
		}
	}
	item := DiscoverCanvasItem{
		ID:              row.ID,
		Title:           row.Title,
		Description:     row.Description,
		CoverResourceID: row.CoverResourceID,
		CustomCover:     includeSource && row.CoverMode != "",
		CoverURL:        coverURL,
		Category:        row.Category,
		Tags:            model.DecodeDiscoverStringSlice(row.TagsJSON),
		NodeCount:       row.NodeCount,
		AssetCount:      row.AssetCount,
		TotalBytes:      row.TotalBytes,
		Status:          row.Status,
		SortOrder:       row.SortOrder,
		ViewCount:       row.ViewCount,
		LikeCount:       row.LikeCount,
		CloneCount:      row.CloneCount,
		Liked:           liked,
		PublishedAt:     row.PublishedAt,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
	if includeSource {
		item.SourceCanvasID = row.SourceCanvasID
	}
	return item
}

func (s *Service) resolveDiscoverSnapshotStats(project *model.CanvasProject, actorID, requestedCoverID string, previous *model.DiscoverCanvas) (snapshotJSON string, resourceIDs []string, nodeCount int, assetCount int, totalBytes int64, coverID string, err error) {
	snapshotJSON, resourceIDs, nodeCount, err = canvas.BuildDiscoverSnapshot(project)
	if err != nil {
		return "", nil, 0, 0, 0, "", err
	}
	resList := make([]model.Resource, 0, len(resourceIDs))
	if len(resourceIDs) > 0 {
		for _, resourceID := range resourceIDs {
			resource, resourceErr := s.discoverSourceResource(project, resourceID)
			if resourceErr != nil {
				if errors.Is(resourceErr, gorm.ErrRecordNotFound) {
					return "", nil, 0, 0, 0, "", BadAuthRequest("源画布引用了不存在或无权访问的资源")
				}
				return "", nil, 0, 0, 0, "", resourceErr
			}
			resList = append(resList, *resource)
		}
	}
	sourceCoverID := discoverSnapshotCoverID(snapshotJSON)
	firstImageID := ""
	for _, res := range resList {
		if res.ID == sourceCoverID && (res.Kind != "image" || res.Status != model.ResourceStatusReady) {
			return "", nil, 0, 0, 0, "", BadAuthRequest("源画布封面必须是已就绪的图片")
		}
		if res.Status != model.ResourceStatusReady {
			continue
		}
		assetCount++
		totalBytes += res.Size
		if firstImageID == "" && res.Kind == "image" {
			firstImageID = res.ID
		}
	}
	coverID = strings.TrimSpace(requestedCoverID)
	if coverID == "" {
		coverID = sourceCoverID
		if coverID == "" {
			coverID = firstImageID
		}
	} else if err := s.validateDiscoverCoverResource(coverID, actorID, previous, resourceIDs); err != nil {
		return "", nil, 0, 0, 0, "", err
	}
	return snapshotJSON, resourceIDs, nodeCount, assetCount, totalBytes, coverID, nil
}

func discoverSnapshotCoverID(snapshot string) string {
	var doc struct {
		Cover struct {
			StorageKey string `json:"storageKey"`
		} `json:"cover"`
	}
	if json.Unmarshal([]byte(snapshot), &doc) != nil {
		return ""
	}
	return assets.ResourceID(doc.Cover.StorageKey)
}

// Clearing an override uses the saved snapshot, including after the source is deleted.
func (s *Service) defaultDiscoverCover(row *model.DiscoverCanvas) (string, error) {
	ids := model.DecodeDiscoverStringSlice(row.SnapshotResourceIDsJSON)
	if id := discoverSnapshotCoverID(row.SnapshotPayloadJSON); id != "" && containsString(ids, id) {
		return id, nil
	}
	for _, id := range ids {
		resource, err := s.discoverSnapshotResource(row, id)
		if err != nil {
			return "", err
		}
		if resource.Status == model.ResourceStatusReady && resource.Kind == "image" {
			return resource.ID, nil
		}
	}
	return "", nil
}

// A pinned snapshot image may outlive its source node. Keep its verified
// provenance so delivery can still check the source owner after a refresh.
func discoverCoverMode(requested string, previous *model.DiscoverCanvas, snapshotIDs []string) string {
	if requested == "" {
		return ""
	}
	if containsString(snapshotIDs, requested) || previouslyPinnedSnapshotCover(previous, requested) {
		return "snapshot_custom"
	}
	return "custom"
}

func previouslyPinnedSnapshotCover(row *model.DiscoverCanvas, id string) bool {
	return row != nil && row.CoverResourceID == id && (row.CoverMode == "snapshot_custom" || containsString(model.DecodeDiscoverStringSlice(row.SnapshotResourceIDsJSON), id))
}

func (s *Service) validateDiscoverCoverResource(resourceID, actorID string, previous *model.DiscoverCanvas, snapshotIDs []string) error {
	var resource *model.Resource
	var err error
	switch {
	case containsString(snapshotIDs, resourceID):
		resource, err = s.repo.Resource(resourceID)
	case previouslyPinnedSnapshotCover(previous, resourceID):
		resource, err = s.discoverSnapshotResource(previous, resourceID)
	case previous != nil && resourceID == previous.CoverResourceID:
		resource, err = s.discoverStandaloneCover(resourceID)
	default:
		resource, err = s.repo.ResourceForUser(actorID, resourceID)
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BadAuthRequest("指定的封面资源不存在或无权使用")
	}
	if err != nil {
		return err
	}
	if resource.Status != model.ResourceStatusReady {
		return BadAuthRequest("封面资源尚未就绪")
	}
	if resource.Kind != "image" {
		return BadAuthRequest("封面资源必须是图片")
	}
	return nil
}

func (s *Service) discoverStandaloneCover(resourceID string) (*model.Resource, error) {
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		return nil, err
	}
	if resource.Kind != "image" {
		return nil, gorm.ErrRecordNotFound
	}
	// 旧版本允许按任意资源 ID 保存封面。公开读取仅放行管理员自己上传的独立图片。
	owner, err := s.repo.User(resource.UserID)
	if err != nil {
		return nil, err
	}
	if owner.Role != model.UserRoleAdmin {
		return nil, gorm.ErrRecordNotFound
	}
	return resource, nil
}

func (s *Service) discoverSourceResource(project *model.CanvasProject, resourceID string) (*model.Resource, error) {
	if project == nil {
		return nil, gorm.ErrRecordNotFound
	}
	resourceID = strings.TrimSpace(resourceID)
	resource, err := s.repo.ResourceForUser(project.UserID, resourceID)
	if err == nil {
		return resource, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	published, err := s.repo.PublishedOfficialResource(resourceID)
	if err != nil {
		return nil, err
	}
	if published {
		return s.repo.Resource(resourceID)
	}
	retained, err := s.repo.RetainedCanvasOfficialResource(project.UserID, project.ID, resourceID)
	if err != nil {
		return nil, err
	}
	if retained {
		return s.repo.Resource(resourceID)
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *Service) ListPublicDiscoverCanvases(userID string, page int, pageSize int, filter DiscoverCanvasFilter) (DiscoverCanvasPage, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 60 {
		pageSize = 20
	}
	repoFilter := repository.DiscoverCanvasFilter{
		Category: filter.Category,
		Query:    filter.Query,
		Sort:     filter.Sort,
	}
	rows, total, err := s.repo.DiscoverCanvasesPage(page, pageSize, repoFilter, true)
	if err != nil {
		return DiscoverCanvasPage{}, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	likedMap, err := s.repo.DiscoverLikedMap(userID, ids)
	if err != nil {
		return DiscoverCanvasPage{}, err
	}
	items := make([]DiscoverCanvasItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, discoverCanvasItem(row, likedMap[row.ID], false))
	}
	facetRows, err := s.repo.DiscoverCanvasCategories(true)
	if err != nil {
		return DiscoverCanvasPage{}, err
	}
	categories := make([]DiscoverCategoryFacet, 0, len(facetRows))
	for _, facet := range facetRows {
		if strings.TrimSpace(facet.Key) == "" {
			continue
		}
		categories = append(categories, DiscoverCategoryFacet{Category: facet.Key, Count: facet.Count})
	}
	return DiscoverCanvasPage{
		Items:      items,
		Categories: categories,
		Page:       page,
		PageSize:   pageSize,
		Total:      total,
		HasMore:    int64(page*pageSize) < total,
	}, nil
}

func (s *Service) GetPublicDiscoverCanvas(userID string, id string) (PublicDiscoverCanvasDetail, error) {
	row, err := s.repo.DiscoverCanvasByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return PublicDiscoverCanvasDetail{}, NotFound("发现画布不存在或已下架")
		}
		return PublicDiscoverCanvasDetail{}, err
	}
	if row.Status != model.DiscoverCanvasStatusPublished {
		return PublicDiscoverCanvasDetail{}, NotFound("发现画布不存在或已下架")
	}
	var (
		project   map[string]any
		renderErr error
	)
	if row.Status != model.DiscoverCanvasStatusPublished {
		project, _, renderErr = canvas.RenderDiscoverSnapshotWithURLBuilder(row.SnapshotPayloadJSON, func(resourceID string) string {
			return discoverAdminCanvasResourceURL(row.ID, resourceID)
		})
	} else {
		project, _, renderErr = canvas.RenderDiscoverSnapshotForPreview(row.ID, row.SnapshotPayloadJSON)
	}
	if renderErr != nil {
		return PublicDiscoverCanvasDetail{}, renderErr
	}
	_ = s.repo.IncrementDiscoverCanvasViews(row.ID)
	row.ViewCount++
	likedMap, err := s.repo.DiscoverLikedMap(userID, []string{row.ID})
	if err != nil {
		return PublicDiscoverCanvasDetail{}, err
	}
	return PublicDiscoverCanvasDetail{
		Item:    discoverCanvasItem(*row, likedMap[row.ID], false),
		Project: project,
	}, nil
}

func (s *Service) PrepareDiscoverCanvasResourceDelivery(discoverID string, resourceID string, options assets.AccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	row, err := s.repo.DiscoverCanvasByID(discoverID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("发现画布资源不存在")
		}
		return nil, err
	}
	if row.Status != model.DiscoverCanvasStatusPublished {
		return nil, NotFound("发现画布资源不存在")
	}
	return s.deliverDiscoverCanvasResource(row, resourceID, options, rangeHeader)
}

func (s *Service) PrepareAdminDiscoverCanvasResourceDelivery(actor *model.User, discoverID string, resourceID string, options assets.AccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	row, err := s.repo.DiscoverCanvasByID(discoverID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("发现画布资源不存在")
		}
		return nil, err
	}
	return s.deliverDiscoverCanvasResource(row, resourceID, options, rangeHeader)
}

func (s *Service) deliverDiscoverCanvasResource(row *model.DiscoverCanvas, resourceID string, options assets.AccessOptions, rangeHeader string) (*ResourceDelivery, error) {
	options, err := assets.NormalizeAccessOptions(options, false)
	if err != nil {
		return nil, err
	}
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return nil, NotFound("发现画布资源不存在")
	}
	var resource *model.Resource
	switch {
	case containsString(model.DecodeDiscoverStringSlice(row.SnapshotResourceIDsJSON), resourceID):
		resource, err = s.discoverSnapshotResource(row, resourceID)
	case row.CoverMode == "snapshot_custom" && resourceID == row.CoverResourceID:
		resource, err = s.discoverSnapshotResource(row, resourceID)
		if err == nil && resource.Kind != "image" {
			return nil, NotFound("发现画布封面不存在")
		}
	case resourceID == strings.TrimSpace(row.CoverResourceID):
		resource, err = s.discoverStandaloneCover(resourceID)
	default:
		return nil, NotFound("发现画布资源不存在")
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, NotFound("发现画布资源不存在")
		}
		return nil, err
	}
	if resource.Status != model.ResourceStatusReady {
		return nil, NotFound("发现画布资源尚未就绪")
	}
	return s.prepareResourceDelivery(resource.UserID, resource, options, rangeHeader)
}

func (s *Service) discoverSnapshotResource(row *model.DiscoverCanvas, resourceID string) (*model.Resource, error) {
	resource, err := s.repo.Resource(resourceID)
	if err != nil {
		return nil, err
	}
	if resource.UserID == row.SourceUserID {
		return resource, nil
	}
	published, err := s.repo.PublishedOfficialResource(resourceID)
	if err != nil {
		return nil, err
	}
	if published {
		return resource, nil
	}
	if row.SourceCanvasID != "" {
		retained, retainedErr := s.repo.RetainedCanvasOfficialResource(row.SourceUserID, row.SourceCanvasID, resourceID)
		if retainedErr != nil {
			return nil, retainedErr
		}
		if retained {
			return resource, nil
		}
	}
	// A published official resource may be unpublished after the snapshot was
	// created. The discover row protects that retained reference even when the
	// source canvas has since been removed.
	official, officialErr := s.repo.OfficialAssetByResourceID(resourceID)
	if officialErr == nil && official.PublishedAt != nil {
		return resource, nil
	}
	if officialErr != nil && !errors.Is(officialErr, gorm.ErrRecordNotFound) {
		return nil, officialErr
	}
	return nil, gorm.ErrRecordNotFound
}

func (s *Service) ToggleDiscoverCanvasLike(userID string, discoverID string) (bool, int64, error) {
	if strings.TrimSpace(userID) == "" {
		return false, 0, Unauthorized("请先登录")
	}
	liked, count, err := s.repo.ToggleDiscoverCanvasLike(strings.TrimSpace(discoverID), userID, newID())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, 0, NotFound("发现画布不存在或已下架")
	}
	return liked, count, err
}

func (s *Service) AdminListDiscoverSourceCanvases(actor *model.User, queryText string, limit int) ([]DiscoverSourceCanvasSummary, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	projects, err := s.repo.AdminListSourceCanvasProjects(queryText, limit)
	if err != nil {
		return nil, err
	}
	out := make([]DiscoverSourceCanvasSummary, 0, len(projects))
	for _, project := range projects {
		out = append(out, DiscoverSourceCanvasSummary{
			ID:        project.ID,
			UserID:    project.UserID,
			Title:     kernel.DefaultString(project.Title, "未命名画布"),
			UpdatedAt: project.UpdatedAt,
		})
	}
	return out, nil
}

func (s *Service) AdminListDiscoverCanvases(actor *model.User, page int, pageSize int, filter DiscoverCanvasFilter) (DiscoverCanvasPage, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return DiscoverCanvasPage{}, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	rows, total, err := s.repo.DiscoverCanvasesPage(page, pageSize, repository.DiscoverCanvasFilter{
		Category: filter.Category,
		Query:    filter.Query,
		Status:   filter.Status,
		Sort:     filter.Sort,
	}, false)
	if err != nil {
		return DiscoverCanvasPage{}, err
	}
	items := make([]DiscoverCanvasItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, discoverCanvasItem(row, false, true))
	}
	facetRows, err := s.repo.DiscoverCanvasCategories(false)
	if err != nil {
		return DiscoverCanvasPage{}, err
	}
	categories := make([]DiscoverCategoryFacet, 0, len(facetRows))
	for _, facet := range facetRows {
		if strings.TrimSpace(facet.Key) == "" {
			continue
		}
		categories = append(categories, DiscoverCategoryFacet{Category: facet.Key, Count: facet.Count})
	}
	return DiscoverCanvasPage{
		Items:      items,
		Categories: categories,
		Page:       page,
		PageSize:   pageSize,
		Total:      total,
		HasMore:    int64(page*pageSize) < total,
	}, nil
}

func (s *Service) AdminGetDiscoverCanvas(actor *model.User, id string) (PublicDiscoverCanvasDetail, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return PublicDiscoverCanvasDetail{}, err
	}
	row, err := s.repo.DiscoverCanvasByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return PublicDiscoverCanvasDetail{}, NotFound("发现画布不存在")
		}
		return PublicDiscoverCanvasDetail{}, err
	}
	var (
		project   map[string]any
		renderErr error
	)
	if row.Status != model.DiscoverCanvasStatusPublished {
		project, _, renderErr = canvas.RenderDiscoverSnapshotWithURLBuilder(row.SnapshotPayloadJSON, func(resourceID string) string {
			return discoverAdminCanvasResourceURL(row.ID, resourceID)
		})
	} else {
		project, _, renderErr = canvas.RenderDiscoverSnapshotForPreview(row.ID, row.SnapshotPayloadJSON)
	}
	if renderErr != nil {
		return PublicDiscoverCanvasDetail{}, renderErr
	}
	return PublicDiscoverCanvasDetail{
		Item:    discoverCanvasItem(*row, false, true),
		Project: project,
	}, nil
}

func (s *Service) AdminCreateDiscoverCanvas(actor *model.User, req AdminCreateDiscoverCanvasRequest) (DiscoverCanvasItem, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return DiscoverCanvasItem{}, err
	}
	sourceID := strings.TrimSpace(req.SourceCanvasID)
	if sourceID == "" {
		return DiscoverCanvasItem{}, BadAuthRequest("请选择要上架的源画布")
	}
	project, err := s.repo.CanvasProjectByID(sourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return DiscoverCanvasItem{}, NotFound("源画布不存在")
		}
		return DiscoverCanvasItem{}, err
	}
	title, err := normalizeDiscoverTitle(req.Title, project.Title)
	if err != nil {
		return DiscoverCanvasItem{}, err
	}
	tags, err := normalizeDiscoverTags(req.Tags)
	if err != nil {
		return DiscoverCanvasItem{}, err
	}
	snapshotJSON, resourceIDs, nodeCount, assetCount, totalBytes, coverID, err := s.resolveDiscoverSnapshotStats(project, actor.ID, req.CoverResourceID, nil)
	if err != nil {
		return DiscoverCanvasItem{}, err
	}
	now := time.Now().UTC()
	status := model.DiscoverCanvasStatusDraft
	var publishedAt *time.Time
	if req.PublishNow {
		status = model.DiscoverCanvasStatusPublished
		publishedAt = &now
	}
	row := &model.DiscoverCanvas{
		ID:                      newID(),
		SourceCanvasID:          project.ID,
		SourceUserID:            project.UserID,
		Title:                   title,
		Description:             strings.TrimSpace(req.Description),
		CoverResourceID:         coverID,
		CoverMode:               discoverCoverMode(strings.TrimSpace(req.CoverResourceID), nil, resourceIDs),
		Category:                normalizeDiscoverCategory(req.Category),
		TagsJSON:                model.EncodeDiscoverStringSlice(tags),
		SnapshotPayloadJSON:     snapshotJSON,
		SnapshotResourceIDsJSON: model.EncodeDiscoverStringSlice(resourceIDs),
		NodeCount:               nodeCount,
		AssetCount:              assetCount,
		TotalBytes:              totalBytes,
		Status:                  status,
		SortOrder:               req.SortOrder,
		CreatedBy:               actor.ID,
		PublishedAt:             publishedAt,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := s.repo.CreateDiscoverCanvas(row); err != nil {
		return DiscoverCanvasItem{}, err
	}
	_ = s.appendAdminAudit(actor, "discover_canvas.create", "discover_canvas", row.ID, "创建发现画布快照："+row.Title, map[string]any{
		"sourceCanvasId": row.SourceCanvasID,
		"publishNow":     req.PublishNow,
	})
	return discoverCanvasItem(*row, false, true), nil
}

func (s *Service) AdminUpdateDiscoverCanvas(actor *model.User, id string, req AdminUpdateDiscoverCanvasRequest) (DiscoverCanvasItem, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return DiscoverCanvasItem{}, err
	}
	row, err := s.repo.DiscoverCanvasByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return DiscoverCanvasItem{}, NotFound("发现画布不存在")
		}
		return DiscoverCanvasItem{}, err
	}
	fields := map[string]any{}
	if req.Title != nil {
		title, titleErr := normalizeDiscoverTitle(*req.Title, row.Title)
		if titleErr != nil {
			return DiscoverCanvasItem{}, titleErr
		}
		fields["title"] = title
	}
	if req.Description != nil {
		fields["description"] = strings.TrimSpace(*req.Description)
	}
	if req.Category != nil {
		fields["category"] = normalizeDiscoverCategory(*req.Category)
	}
	if req.TagsSet {
		tags, tagErr := normalizeDiscoverTags(req.Tags)
		if tagErr != nil {
			return DiscoverCanvasItem{}, tagErr
		}
		fields["tags_json"] = model.EncodeDiscoverStringSlice(tags)
	}
	if req.SortOrder != nil {
		fields["sort_order"] = *req.SortOrder
	}
	if req.RefreshSnapshot {
		project, projErr := s.repo.CanvasProjectByID(row.SourceCanvasID)
		if projErr != nil {
			if errors.Is(projErr, gorm.ErrRecordNotFound) {
				return DiscoverCanvasItem{}, NotFound("源画布已被删除，无法刷新快照")
			}
			return DiscoverCanvasItem{}, projErr
		}
		requestedCover := ""
		if row.CoverMode != "" {
			requestedCover = row.CoverResourceID
		}
		if req.CoverResourceID != nil {
			requestedCover = strings.TrimSpace(*req.CoverResourceID)
		}
		snapshotJSON, resourceIDs, nodeCount, assetCount, totalBytes, coverID, snapErr := s.resolveDiscoverSnapshotStats(project, actor.ID, requestedCover, row)
		if snapErr != nil {
			return DiscoverCanvasItem{}, snapErr
		}
		fields["cover_mode"] = discoverCoverMode(requestedCover, row, resourceIDs)
		fields["snapshot_payload_json"] = snapshotJSON
		fields["snapshot_resource_ids_json"] = model.EncodeDiscoverStringSlice(resourceIDs)
		fields["node_count"] = nodeCount
		fields["asset_count"] = assetCount
		fields["total_bytes"] = totalBytes
		fields["cover_resource_id"] = coverID
	} else if req.CoverResourceID != nil {
		coverID := strings.TrimSpace(*req.CoverResourceID)
		snapshotIDs := model.DecodeDiscoverStringSlice(row.SnapshotResourceIDsJSON)
		fields["cover_mode"] = discoverCoverMode(coverID, row, snapshotIDs)
		if coverID == "" {
			coverID, err = s.defaultDiscoverCover(row)
			if err != nil {
				return DiscoverCanvasItem{}, err
			}
		} else {
			if err := s.validateDiscoverCoverResource(coverID, actor.ID, row, snapshotIDs); err != nil {
				return DiscoverCanvasItem{}, err
			}
		}
		fields["cover_resource_id"] = coverID
	}
	if len(fields) == 0 {
		return discoverCanvasItem(*row, false, true), nil
	}
	fields["updated_at"] = time.Now().UTC()
	if err := s.repo.UpdateDiscoverCanvasFields(row, fields); err != nil {
		if errors.Is(err, repository.ErrCanvasRevisionConflict) {
			return DiscoverCanvasItem{}, creationConflict("发现画布已变化，请刷新后重试")
		}
		return DiscoverCanvasItem{}, err
	}
	updated, err := s.repo.DiscoverCanvasByID(row.ID)
	if err != nil {
		return DiscoverCanvasItem{}, err
	}
	_ = s.appendAdminAudit(actor, "discover_canvas.update", "discover_canvas", row.ID, "更新发现画布："+updated.Title, nil)
	return discoverCanvasItem(*updated, false, true), nil
}

func (s *Service) setDiscoverCanvasStatus(actor *model.User, id string, target model.DiscoverCanvasStatus) (DiscoverCanvasItem, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return DiscoverCanvasItem{}, err
	}
	row, err := s.repo.DiscoverCanvasByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return DiscoverCanvasItem{}, NotFound("发现画布不存在")
		}
		return DiscoverCanvasItem{}, err
	}
	now := time.Now().UTC()
	fields := map[string]any{
		"status":     target,
		"updated_at": now,
	}
	if target == model.DiscoverCanvasStatusPublished && row.PublishedAt == nil {
		fields["published_at"] = &now
	}
	if err := s.repo.UpdateDiscoverCanvasFields(row, fields); err != nil {
		if errors.Is(err, repository.ErrCanvasRevisionConflict) {
			return DiscoverCanvasItem{}, creationConflict("发现画布已变化，请刷新后重试")
		}
		return DiscoverCanvasItem{}, err
	}
	updated, err := s.repo.DiscoverCanvasByID(row.ID)
	if err != nil {
		return DiscoverCanvasItem{}, err
	}
	action := "discover_canvas.unpublish"
	summary := "下架发现画布：" + updated.Title
	if target == model.DiscoverCanvasStatusPublished {
		action = "discover_canvas.publish"
		summary = "上架发现画布：" + updated.Title
	}
	_ = s.appendAdminAudit(actor, action, "discover_canvas", row.ID, summary, nil)
	return discoverCanvasItem(*updated, false, true), nil
}

func (s *Service) AdminPublishDiscoverCanvas(actor *model.User, id string) (DiscoverCanvasItem, error) {
	return s.setDiscoverCanvasStatus(actor, id, model.DiscoverCanvasStatusPublished)
}

func (s *Service) AdminUnpublishDiscoverCanvas(actor *model.User, id string) (DiscoverCanvasItem, error) {
	return s.setDiscoverCanvasStatus(actor, id, model.DiscoverCanvasStatusUnpublished)
}

func (s *Service) AdminDeleteDiscoverCanvas(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	row, err := s.repo.DiscoverCanvasByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return NotFound("发现画布不存在")
		}
		return err
	}
	if row.Status == model.DiscoverCanvasStatusPublished {
		return BadAuthRequest("已上架的发现画布不能直接删除，请先下架")
	}
	if err := s.repo.SoftDeleteDiscoverCanvas(row.ID, time.Now().UTC()); err != nil {
		return err
	}
	_ = s.appendAdminAudit(actor, "discover_canvas.delete", "discover_canvas", row.ID, "删除发现画布："+row.Title, nil)
	return nil
}

// unused helper prevention if needed
var _ = json.Marshal
