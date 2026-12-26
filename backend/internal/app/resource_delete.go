package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/gorm"
)

func (s *Service) deleteUserAssetWithResources(userID string, assetID string, purge bool) error {
	return s.deleteUserAssetsWithResources(userID, []string{assetID}, purge)
}

func (s *Service) deleteUserAssetsWithResources(userID string, ids []string, purge bool) error {
	if strings.TrimSpace(userID) == "" || len(ids) == 0 || len(ids) > 1000 {
		return BadAuthRequest("每次删除须提供 1–1000 个素材 ID 和有效用户")
	}
	assetIDs, err := normalizeAssetDeleteIDs(ids)
	if err != nil {
		return err
	}
	assetRecords, err := s.repo.AssetsForUserIDs(userID, assetIDs)
	if err != nil {
		return err
	}
	if len(assetRecords) != len(assetIDs) {
		return NotFound("素材不存在或无权删除")
	}
	// 删除语义（遵循 AGENTS.md 第 4 节素材删除规则）：
	//   - 无论普通删除、回收站（archived）直删还是 purge=true 彻底删除，都先检查项目、画布、
	//     任务和其他业务引用；有引用则保留素材并返回引用来源，无引用才清理素材记录。
	//   - purge=true 与回收站直删仅不再因「画布历史快照」拦截，并清理已删资源的画布历史索引；
	//     实时画布、项目关联与进行中的任务引用对所有删除方式均生效。
	//   - 被其他素材复用的资源与物理对象都保留，物理删除一律经 Outbox 异步执行。
	deleteReferencedResources, team, err := resolveAssetDeleteMode(userID, assetRecords, purge)
	if err != nil {
		return err
	}
	versions, representations, err := s.repo.AssetsResourceRecords(assetIDs)
	if err != nil {
		return err
	}
	resourceIDs, err := collectAssetDeleteResourceIDs(assetRecords, versions, representations)
	if err != nil {
		return err
	}
	candidateIDs := sortedReferenceIDs(resourceIDs)
	resources, err := s.repo.ResourcesForUserIDs(userID, candidateIDs)
	if err != nil {
		return err
	}
	ownedIDs, ownedIDSet := ownedResourceIDs(resources)

	usages := make([]resourceUsage, 0)
	if !deleteReferencedResources {
		usages, err = s.assetBusinessUsages(userID, assetIDs)
		if err != nil {
			return err
		}
	}
	if err := s.checkAssetDeleteProtectedResources(userID, ownedIDs, team); err != nil {
		return err
	}
	if len(ownedIDs) > 0 || team {
		if ownedIDs, usages, err = s.collectAssetDeleteReferenceUsages(userID, assetIDs, ownedIDs, ownedIDSet, team, deleteReferencedResources, usages); err != nil {
			return err
		}
	}
	if err := resourceOccupiedError(usages, team); err != nil {
		return err
	}

	// 所有引用校验必须先完成；仍被其他资源记录共享的物理对象不会进入删除队列。
	physicalObjects, err := s.resourcePhysicalObjects(resources, ownedIDs)
	if err != nil {
		return err
	}
	deletionJobs := resourceDeletionJobs(userID, physicalObjects)
	// 业务记录和 Outbox 必须在同一事务提交。事务失败时物理文件完全不动；
	// 提交成功后由幂等 worker 清理，进程退出或对象存储暂时失败都可继续重试。
	if err := s.repo.DeleteAssetsAndResources(userID, assetIDs, ownedIDs, deletionJobs, deleteReferencedResources); err != nil {
		return assetDeleteFailure(err, team)
	}
	if len(deletionJobs) > 0 {
		// 纳入停机等待；排空期间拒绝新 worker 时，已提交的 outbox 留待下次启动处理。
		s.runWorkerTask(func() { s.drainResourceDeletionJobs(len(deletionJobs)) })
	}
	return nil
}

func normalizeAssetDeleteIDs(ids []string) ([]string, error) {
	assetIDs := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, BadAuthRequest("素材 ID 不能为空")
		}
		if _, exists := seen[id]; !exists {
			seen[id] = struct{}{}
			assetIDs = append(assetIDs, id)
		}
	}
	return assetIDs, nil
}

func resolveAssetDeleteMode(userID string, assetRecords []model.Asset, purge bool) (bool, bool, error) {
	_, team := model.TeamIDFromContentKey(userID)
	if team {
		for _, asset := range assetRecords {
			if asset.Status != model.AssetVersionStatusArchived {
				return false, true, BadAuthRequest("请先归档素材，再执行清理")
			}
		}
		return false, true, nil
	}
	if purge {
		return true, false, nil
	}
	if len(assetRecords) != 1 {
		return false, false, BadAuthRequest("普通删除仅支持单个素材")
	}
	return assetRecords[0].Status == model.AssetVersionStatusArchived, false, nil
}

func collectAssetDeleteResourceIDs(assetRecords []model.Asset, versions []model.AssetVersion, representations []model.AssetRepresentation) (map[string]struct{}, error) {
	resourceIDs := map[string]struct{}{}
	for _, asset := range assetRecords {
		if err := collectOwnedAssetDocumentReferences(asset.PayloadJSON, resourceIDs); err != nil {
			return nil, BadAuthRequest("素材数据无法解析，已停止删除以避免误删文件")
		}
	}
	for _, version := range versions {
		if err := collectOwnedAssetDocumentReferences(version.DefinitionJSON, resourceIDs); err != nil {
			return nil, BadAuthRequest("素材版本数据无法解析，已停止删除以避免误删文件")
		}
	}
	for _, representation := range representations {
		if resourceID := validCanvasResourceID(representation.ResourceID); resourceID != "" {
			resourceIDs[resourceID] = struct{}{}
		}
		if err := collectOwnedAssetDocumentReferences(representation.MetadataJSON, resourceIDs); err != nil {
			return nil, BadAuthRequest("素材表现数据无法解析，已停止删除以避免误删文件")
		}
	}
	return resourceIDs, nil
}

func ownedResourceIDs(resources []model.Resource) ([]string, map[string]struct{}) {
	ownedIDs := make([]string, 0, len(resources))
	ownedIDSet := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		ownedIDs = append(ownedIDs, resource.ID)
		ownedIDSet[resource.ID] = struct{}{}
	}
	return ownedIDs, ownedIDSet
}

func (s *Service) assetBusinessUsages(userID string, assetIDs []string) ([]resourceUsage, error) {
	usages := make([]resourceUsage, 0)
	for _, assetID := range assetIDs {
		assetReferences, err := s.repo.AssetBusinessReferences(userID, assetID)
		if err != nil {
			return nil, err
		}
		for _, reference := range assetReferences {
			usages = append(usages, resourceUsage{Kind: reference.Kind, ID: reference.ID, Title: reference.Title})
		}
	}
	return usages, nil
}

func (s *Service) checkAssetDeleteProtectedResources(userID string, ownedIDs []string, team bool) error {
	if len(ownedIDs) == 0 && !team {
		return nil
	}
	retained, err := s.repo.OfficialRecommendationResourceIDs()
	if err != nil {
		return err
	}
	for _, resourceID := range ownedIDs {
		if _, exists := retained[resourceID]; exists {
			return BadAuthRequest("素材正在被官方素材库或待审核推荐引用，暂不能删除")
		}
	}
	discoverRetained, err := s.repo.DiscoverProtectedResourceIDs()
	if err != nil {
		return err
	}
	for _, resourceID := range ownedIDs {
		if _, exists := discoverRetained[resourceID]; exists {
			return BadAuthRequest("素材正在被发现广场画布引用，暂不能删除")
		}
	}
	return nil
}

func (s *Service) assetDeleteReferenceSnapshot(userID string, assetIDs, ownedIDs []string) (repository.ResourceReferenceSnapshot, error) {
	// 实时任务、画布与项目引用对普通删除和彻底删除都必须拦截；画布历史索引在彻底删除时由事务清理。
	return s.repo.ResourceReferenceSnapshotExcludingAssets(userID, assetIDs, ownedIDs)
}

func (s *Service) collectAssetDeleteReferenceUsages(userID string, assetIDs, ownedIDs []string, ownedIDSet map[string]struct{}, team, deleteReferencedResources bool, usages []resourceUsage) ([]string, []resourceUsage, error) {
	snapshot, err := s.assetDeleteReferenceSnapshot(userID, assetIDs, ownedIDs)
	if err != nil {
		return ownedIDs, nil, err
	}
	sharedAssetResourceIDs, usages := addDirectReferenceUsages(snapshot, ownedIDSet, deleteReferencedResources, usages)
	usages, err = s.addDocumentReferenceUsages(snapshot, assetIDs, ownedIDSet, team, deleteReferencedResources, sharedAssetResourceIDs, usages)
	if err != nil {
		return ownedIDs, nil, err
	}
	return excludeSharedOwnedResources(ownedIDs, sharedAssetResourceIDs), usages, nil
}

func addDirectReferenceUsages(snapshot repository.ResourceReferenceSnapshot, ownedIDSet map[string]struct{}, deleteReferencedResources bool, usages []resourceUsage) (map[string]struct{}, []resourceUsage) {
	sharedAssetResourceIDs := map[string]struct{}{}
	for _, reference := range snapshot.Direct {
		if _, exists := ownedIDSet[reference.ResourceID]; !exists {
			continue
		}
		if reference.Kind == "任务" && !reference.BlocksAssetDelete() {
			continue
		}
		if reference.Kind == repository.APICallLogResourceReferenceKind && deleteReferencedResources {
			sharedAssetResourceIDs[reference.ResourceID] = struct{}{}
			continue
		}
		if reference.Kind == "素材" || reference.Kind == repository.DramaResourceReferenceKind {
			sharedAssetResourceIDs[reference.ResourceID] = struct{}{}
			continue
		}
		// 画布历史快照索引在彻底删除/回收站直删时由事务内清理，非彻底删除由事务内 RequireNoCanvasHistoryReferences 拦截。
		if reference.Kind == "画布历史版本" || reference.Kind == "画布历史" {
			continue
		}
		usages = append(usages, resourceUsage{Kind: reference.Kind, ID: reference.ID, Title: reference.Title})
	}
	return sharedAssetResourceIDs, usages
}

func (s *Service) addDocumentReferenceUsages(snapshot repository.ResourceReferenceSnapshot, assetIDs []string, ownedIDSet map[string]struct{}, team, deleteReferencedResources bool, sharedAssetResourceIDs map[string]struct{}, usages []resourceUsage) ([]resourceUsage, error) {
	seen := make(map[string]struct{}, len(assetIDs))
	for _, id := range assetIDs {
		seen[id] = struct{}{}
	}
	for _, document := range snapshot.Documents {
		// 已结束任务的输出和日志仅记录生成历史，不构成素材占用。
		// 仅在素材删除时放行；孤儿清理仍保留尚未入库的任务产物。
		switch document.TaskStatus {
		case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
			if document.Kind == "任务日志" || document.Kind == "任务结果" {
				continue
			}
			if document.Kind == "任务" {
				document.SecondaryJSON = ""
			}
		}
		if team {
			for _, raw := range []string{document.PrimaryJSON, document.SecondaryJSON} {
				found, err := referencesWorkspaceAsset(raw, seen)
				if err != nil {
					return nil, fmt.Errorf("%s引用无法解析，已停止清理：%w", document.Kind, err)
				}
				if found {
					usages = append(usages, resourceUsage{Kind: document.Kind, ID: document.ID, Title: document.Title})
					break
				}
			}
		}
		referencedIDs := documentReferencedResourceIDs(document.PrimaryJSON, ownedIDSet)
		for resourceID := range documentReferencedResourceIDs(document.SecondaryJSON, ownedIDSet) {
			referencedIDs[resourceID] = struct{}{}
		}
		if len(referencedIDs) > 0 {
			if document.Kind == "素材" {
				for resourceID := range referencedIDs {
					sharedAssetResourceIDs[resourceID] = struct{}{}
				}
				continue
			}
			usages = append(usages, resourceUsage{Kind: document.Kind, ID: document.ID, Title: document.Title})
		}
	}
	return usages, nil
}

func excludeSharedOwnedResources(ownedIDs []string, shared map[string]struct{}) []string {
	if len(shared) == 0 {
		return ownedIDs
	}
	deletableOwnedIDs := ownedIDs[:0]
	for _, resourceID := range ownedIDs {
		if _, shared := shared[resourceID]; !shared {
			deletableOwnedIDs = append(deletableOwnedIDs, resourceID)
		}
	}
	return deletableOwnedIDs
}

func resourceOccupiedError(usages []resourceUsage, team bool) error {
	message := resourceOccupiedMessage(usages)
	if message == "" {
		return nil
	}
	if team {
		return teamError(409, "team_asset_referenced", message)
	}
	return BadAuthRequest(message)
}

func (s *Service) resourcePhysicalObjects(resources []model.Resource, ownedIDs []string) (map[string]*model.Resource, error) {
	physicalObjects := map[string]*model.Resource{}
	for index := range resources {
		resource := &resources[index]
		sharedCount, err := s.repo.ResourceStorageReferenceCount(resource, ownedIDs)
		if err != nil {
			return nil, err
		}
		if sharedCount > 0 {
			continue
		}
		physicalObjects[resourceStorageIdentity(resource)] = resource
	}
	return physicalObjects, nil
}

func assetDeleteFailure(err error, team bool) error {
	var assetRefErr *repository.AssetBusinessReferenceError
	if errors.As(err, &assetRefErr) {
		refs := make([]resourceUsage, 0, len(assetRefErr.References))
		for _, ref := range assetRefErr.References {
			refs = append(refs, resourceUsage{Kind: ref.Kind, ID: ref.ID, Title: ref.Title})
		}
		message := resourceOccupiedMessage(refs)
		if message == "" {
			message = "素材仍被业务记录引用，已保留文件"
		}
		if team {
			return teamError(409, "team_asset_referenced", message)
		}
		return BadAuthRequest(message)
	}
	if errors.Is(err, repository.ErrOfficialResourceReferenced) {
		return BadAuthRequest("素材正在被官方素材库或待审核推荐引用，暂不能删除")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return NotFound("素材不存在或无权删除")
	}
	if errors.Is(err, repository.ErrCanvasHistoryResourceReferenced) {
		return BadAuthRequest("素材仍被画布历史版本引用，已保留文件")
	}
	if errors.Is(err, repository.ErrResourceCleanupStillReferenced) {
		return BadAuthRequest("素材仍被任务引用，已保留文件")
	}
	return fmt.Errorf("素材记录删除失败，请重试：%w", err)
}

func resourceDeletionJobs(userID string, physicalObjects map[string]*model.Resource) []model.ResourceDeletionJob {
	keys := make([]string, 0, len(physicalObjects))
	for key := range physicalObjects {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	now := time.Now()
	jobs := make([]model.ResourceDeletionJob, 0, len(keys))
	for _, key := range keys {
		resource := physicalObjects[key]
		jobs = append(jobs, resourceObjectDeletionJob(userID, resource, resource.ObjectKey, now))
		if resource.ObjectID != "" {
			// 托管对象的原片和派生文件在同一把对象锁内回收，不拆成独立删除任务。
			continue
		}
		if resource.ThumbnailStatus == model.ThumbnailStatusReady || (resource.Status == model.ResourceStatusReady && resourceThumbnailEligible(resource) && resource.ThumbnailStatus != model.ThumbnailStatusNone) {
			jobs = append(jobs, resourceObjectDeletionJob(userID, resource, assets.ThumbnailObjectKey(resource.ObjectKey), now))
		}
		// 云端播放副本是独立对象；资源记录删除后只能由 outbox 保留其对象键。
		if resource.Provider != "local" && resource.PlaybackStatus == model.PlaybackStatusReady && resource.PlaybackObjectKey != "" && resource.PlaybackObjectKey != resource.ObjectKey {
			jobs = append(jobs, resourceObjectDeletionJob(userID, resource, resource.PlaybackObjectKey, now))
		}
	}
	return jobs
}

func resourceObjectDeletionJob(userID string, resource *model.Resource, objectKey string, now time.Time) model.ResourceDeletionJob {
	return model.ResourceDeletionJob{
		ID: newID(), UserID: userID, ResourceID: resource.ID,
		ObjectID: resource.ObjectID,
		Provider: resource.Provider, Endpoint: resource.Endpoint, Bucket: resource.Bucket,
		StorageSettingID: resource.StorageSettingID, ObjectKey: objectKey,
		Status: model.ResourceDeletionStatusPending, NextAttemptAt: now,
	}
}

type resourceUsage struct {
	Kind  string
	ID    string
	Title string
}

func resourceOccupiedMessage(usages []resourceUsage) string {
	seen := map[string]struct{}{}
	labels := make([]string, 0, len(usages))
	for _, usage := range usages {
		key := usage.Kind + "\x00" + usage.ID
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		title := strings.TrimSpace(usage.Title)
		if title == "" {
			title = usage.ID
		}
		title = truncateRunes(title, 32)
		labels = append(labels, usage.Kind+"「"+title+"」")
	}
	if len(labels) == 0 {
		return ""
	}
	sort.Strings(labels)
	visible := labels
	if len(visible) > 3 {
		visible = append(append([]string{}, visible[:3]...), fmt.Sprintf("等 %d 处", len(labels)))
	}
	return "素材仍被" + strings.Join(visible, "、") + "引用，请先在对应画布、任务或业务记录中解除引用后再删除"
}

func collectOwnedAssetDocumentReferences(raw string, resourceIDs map[string]struct{}) error {
	return assets.CollectOwnedDocumentReferences(raw, resourceIDs)
}

func documentReferencesResources(raw string, resourceIDs map[string]struct{}) bool {
	return assets.DocumentReferences(raw, resourceIDs)
}

func documentReferencedResourceIDs(raw string, resourceIDs map[string]struct{}) map[string]struct{} {
	return assets.DocumentReferencedIDs(raw, resourceIDs)
}

func sortedReferenceIDs(values map[string]struct{}) []string {
	return assets.SortedIDs(values)
}

func resourceStorageIdentity(resource *model.Resource) string {
	if resource == nil {
		return ""
	}
	provider := strings.ToLower(strings.TrimSpace(resource.Provider))
	if provider == "" {
		provider = "local"
	}
	return strings.Join([]string{provider, resource.Endpoint, resource.Bucket, resource.ObjectKey}, "\x00")
}

func (s *Service) deleteStoredResourceObject(userID string, resource *model.Resource) error {
	if resource == nil {
		return errors.New("资源记录为空")
	}
	if strings.TrimSpace(resource.ObjectKey) == "" {
		return fmt.Errorf("资源 %s 的存储路径为空", resource.ID)
	}
	// 历史引用必须先于共享引用的短路判断，否则旧 Outbox 会被误判为已完成。
	// 真正删除文件前仍再次复验，保留历史保护与对象锁各自的边界。
	protected, err := s.repo.CanvasHistoryReferencesObject(resource)
	if err != nil {
		return err
	}
	if protected {
		return errors.New("资源仍被画布历史版本引用")
	}
	return s.repo.WithResourceObjectDeletion(resource, func(original *model.Resource) error {
		if err := s.deleteStoredResourceFiles(userID, original); err != nil {
			return err
		}
		if original.ObjectID != "" {
			keys := []string{assets.ThumbnailObjectKey(original.ObjectKey)}
			if original.Provider != "local" {
				keys = append(keys, original.PlaybackObjectKey)
			}
			for _, key := range keys {
				if key == "" || key == original.ObjectKey {
					continue
				}
				variant := *original
				variant.ObjectKey = key
				if err := s.deleteStoredResourceFiles(userID, &variant); err != nil {
					return err
				}
			}
		}
		// 本地播放副本位于独立目录，普通未对象化上传（ObjectID 为空）同样可能有本地播放副本，
		// 必须与原片一起清理。Outbox 任务未携带 PlaybackObjectKey 时按转码约定回退为 <resourceID>.mp4。
		if strings.EqualFold(strings.TrimSpace(original.Provider), "local") || original.Provider == "" {
			playbackKey := original.PlaybackObjectKey
			if playbackKey == "" {
				playbackKey = resource.ID + ".mp4"
			}
			if playbackKey != ".mp4" {
				if filepath.Base(playbackKey) != playbackKey {
					return errors.New("播放副本路径不合法")
				}
				if err := os.Remove(filepath.Join(s.dataDir, playbackDirName, playbackKey)); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
		}
		return nil
	})
}

func (s *Service) deleteStoredResourceFiles(userID string, resource *model.Resource) error {
	if resource == nil {
		return errors.New("资源记录为空")
	}
	if strings.TrimSpace(resource.ObjectKey) == "" {
		return fmt.Errorf("资源 %s 的存储路径为空", resource.ID)
	}
	protected, err := s.repo.CanvasHistoryReferencesObject(resource)
	if err != nil {
		return err
	}
	if protected {
		return errors.New("资源仍被画布历史版本引用")
	}
	switch strings.ToLower(strings.TrimSpace(resource.Provider)) {
	case "", "local":
		return s.deleteLocalResourceObject(resource.ObjectKey)
	case aliyunOSSProvider:
		setting, err := s.ossSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取阿里云 OSS 配置：%w", err)
		}
		return deleteAliyunOSSObject(setting, resource.ObjectKey)
	case tencentCOSProvider:
		setting, err := s.ossSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取腾讯云 COS 配置：%w", err)
		}
		return deleteTencentCOSObject(setting, resource.ObjectKey)
	case qiniuKodoProvider:
		setting, err := s.ossSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取七牛云 Kodo 配置：%w", err)
		}
		return deleteQiniuObject(setting, resource.ObjectKey)
	case volcengineTOSProvider:
		setting, err := s.ossSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取火山引擎 TOS 配置：%w", err)
		}
		return deleteS3Object(setting, resource.ObjectKey)
	case s3Provider:
		setting, err := s.ossSettingForResource(userID, resource)
		if err != nil {
			return fmt.Errorf("无法读取 S3 配置：%w", err)
		}
		return deleteS3Object(setting, resource.ObjectKey)
	default:
		return fmt.Errorf("资源 %s 使用了不支持的存储类型 %q", resource.ID, resource.Provider)
	}
}

func (s *Service) deleteLocalResourceObject(objectKey string) error {
	root, err := filepath.Abs(filepath.Join(s.dataDir, "resources"))
	if err != nil {
		return fmt.Errorf("解析本地资源目录失败：%w", err)
	}
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(strings.TrimLeft(objectKey, "/\\"))))
	if err != nil {
		return fmt.Errorf("解析本地资源路径失败：%w", err)
	}
	relative, err := filepath.Rel(root, target)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("本地资源路径超出允许目录")
	}
	fileInfo, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("检查服务器本地文件失败：%w", err)
	}
	if fileInfo.IsDir() {
		return errors.New("本地资源路径指向目录，已停止删除")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("检查本地资源目录失败：%w", err)
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return fmt.Errorf("检查本地资源路径失败：%w", err)
	}
	resolvedRelative, err := filepath.Rel(resolvedRoot, resolvedTarget)
	if err != nil || resolvedRelative == "." || resolvedRelative == ".." || strings.HasPrefix(resolvedRelative, ".."+string(filepath.Separator)) {
		return errors.New("本地资源真实路径超出允许目录")
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("删除服务器本地文件失败：%w", err)
	}
	return nil
}
