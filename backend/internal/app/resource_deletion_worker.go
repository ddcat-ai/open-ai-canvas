package app

import (
	"context"
	"log"
	"log/slog"
	"math"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

const resourceDeletionLease = 2 * time.Minute
const incompleteResourceRetention = time.Hour
const detachedReadyResourceRetention = 24 * time.Hour

func (s *Service) startResourceDeletionWorker(ctx context.Context) {
	s.runWorkerLoop(func(ctx context.Context) {
		s.cleanupCanvasTransferSessions()
		s.drainResourceDeletionJobs(32)
		s.cleanupExpiredTeamAssetPublications()
		s.cleanupStaleAnnouncementImageDrafts()
		s.cleanupExpiredArchivedAssets()
		s.cleanupDetachedResources()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		lastPeriodicCleanup := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.drainResourceDeletionJobs(32)
				s.cleanupExpiredTeamAssetPublications()
				if time.Since(lastPeriodicCleanup) >= time.Hour {
					s.cleanupCanvasTransferSessions()
					s.cleanupStaleAnnouncementImageDrafts()
					s.cleanupExpiredArchivedAssets()
					s.cleanupDetachedResources()
					lastPeriodicCleanup = time.Now()
				}
			}
		}
	})
}

func (s *Service) cleanupCanvasTransferSessions() {
	if err := s.repo.CleanupCanvasTransfers(time.Now().Add(-7 * 24 * time.Hour)); err != nil {
		log.Printf("canvas transfer cleanup failed: %v", err)
	}
}

func (s *Service) cleanupDetachedResources() {
	now := time.Now()
	candidates, err := s.repo.ResourceCleanupCandidates(
		now.Add(-incompleteResourceRetention),
		now.Add(-detachedReadyResourceRetention),
		500,
	)
	if err != nil {
		log.Printf("detached resource cleanup query failed: %v", err)
		return
	}
	byUser := map[string][]model.Resource{}
	for _, resource := range candidates {
		byUser[resource.UserID] = append(byUser[resource.UserID], resource)
	}
	for userID, resources := range byUser {
		if err := s.cleanupDetachedUserResources(userID, resources); err != nil {
			log.Printf("detached resource cleanup failed for user %s: %v", userID, err)
		}
	}
}

func (s *Service) cleanupDetachedUserResources(userID string, candidates []model.Resource) error {
	// 引用快照要逐行扫描该用户全部任务与任务日志正文，大账号一次就要一分多钟。持有 storageMu
	// 扫描会让同一时间所有用户的任务创建、上传和保存一起卡住，所以先在锁外找出疑似无引用的资源，
	// 锁内只对这一小部分重新确认后再删；锁内的扫描量随待删资源数量缩小。
	detached, err := s.detachedUserResources(userID, candidates)
	if err != nil || len(detached) == 0 {
		return err
	}
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	detached, err = s.detachedUserResources(userID, detached)
	if err != nil || len(detached) == 0 {
		return err
	}
	detachedIDs := make([]string, 0, len(detached))
	for _, resource := range detached {
		detachedIDs = append(detachedIDs, resource.ID)
	}
	physicalObjects := map[string]*model.Resource{}
	for index := range detached {
		resource := &detached[index]
		if strings.TrimSpace(resource.ObjectKey) == "" {
			continue
		}
		sharedCount, countErr := s.repo.ResourceStorageReferenceCount(resource, detachedIDs)
		if countErr != nil {
			return countErr
		}
		if sharedCount == 0 {
			physicalObjects[resourceStorageIdentity(resource)] = resource
		}
	}
	deletionJobs := resourceDeletionJobs(userID, physicalObjects)
	if err := s.repo.DeleteDetachedResources(detached, deletionJobs); err != nil {
		return err
	}
	slog.Info("detached resource cleanup", "removed", len(detached), "user", userID)
	if len(deletionJobs) > 0 {
		s.runWorkerTask(func() { s.drainResourceDeletionJobs(len(deletionJobs)) })
	}
	return nil
}

// detachedUserResources 返回候选资源中没有任何业务引用的部分。
func (s *Service) detachedUserResources(userID string, candidates []model.Resource) ([]model.Resource, error) {
	resourceIDs := make([]string, 0, len(candidates))
	candidateSet := make(map[string]struct{}, len(candidates))
	for _, resource := range candidates {
		resourceIDs = append(resourceIDs, resource.ID)
		candidateSet[resource.ID] = struct{}{}
	}
	snapshot, err := s.repo.ResourceReferenceSnapshot(userID, "", resourceIDs)
	if err != nil {
		return nil, err
	}
	referenced := map[string]struct{}{}
	retained, err := s.repo.OfficialRecommendationResourceIDs()
	if err != nil {
		return nil, err
	}
	for resourceID := range retained {
		referenced[resourceID] = struct{}{}
	}
	// Site assets are global references and are not part of a user's canvas snapshot.
	for resourceID := range s.appearanceResourceReferences(resourceIDs) {
		referenced[resourceID] = struct{}{}
	}
	skillCoverReferences, err := s.skillCoverResourceReferences(resourceIDs)
	if err != nil {
		return nil, err
	}
	for resourceID := range skillCoverReferences {
		referenced[resourceID] = struct{}{}
	}
	for _, reference := range snapshot.Direct {
		if _, exists := candidateSet[reference.ResourceID]; exists {
			referenced[reference.ResourceID] = struct{}{}
		}
	}
	for _, document := range snapshot.Documents {
		for resourceID := range documentReferencedResourceIDs(document.PrimaryJSON, candidateSet) {
			referenced[resourceID] = struct{}{}
		}
		for resourceID := range documentReferencedResourceIDs(document.SecondaryJSON, candidateSet) {
			referenced[resourceID] = struct{}{}
		}
	}
	detached := make([]model.Resource, 0, len(candidates))
	for _, resource := range candidates {
		if _, exists := referenced[resource.ID]; !exists {
			detached = append(detached, resource)
		}
	}
	return detached, nil
}

func (s *Service) cleanupExpiredArchivedAssets() {
	policy, err := s.RuntimePolicy()
	if err != nil {
		return
	}
	retentionDays := policy.Resource.RecycleBinRetentionDays
	if retentionDays <= 0 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour)
	expired, err := s.repo.FindExpiredArchivedAssets(cutoff, 100)
	if err != nil {
		log.Printf("expired archived assets query failed: %v", err)
		return
	}
	deleted := 0
	for _, asset := range expired {
		// 自动清理与用户手动删除走同一条强校验路径：先检查业务引用，
		// 再以事务 + Outbox 删除资源记录和物理对象，不能从 repository 旁路。
		if err := s.DeleteUserAsset(asset.UserID, asset.ID); err != nil {
			log.Printf("expired archived asset delete failed for %s: %v", asset.ID, err)
			continue
		}
		deleted++
	}
	if deleted > 0 {
		slog.Info("recycle bin cleanup", "deleted", deleted, "retention_days", retentionDays)
	}
}

func (s *Service) drainResourceDeletionJobs(limit int) {
	owner := s.workerID
	if owner == "" {
		owner = newID()
	}
	for index := 0; index < limit; index++ {
		job, err := s.repo.ClaimNextResourceDeletionJob(owner, resourceDeletionLease)
		if err != nil {
			log.Printf("resource deletion worker claim failed: %v", err)
			return
		}
		if job == nil {
			return
		}
		resource := &model.Resource{
			ID: job.ResourceID, UserID: job.UserID, Provider: job.Provider,
			ObjectID: job.ObjectID,
			Endpoint: job.Endpoint, Bucket: job.Bucket, StorageSettingID: job.StorageSettingID,
			ObjectKey: job.ObjectKey,
		}
		if err := s.deleteStoredResourceObject(job.UserID, resource); err != nil {
			delay := resourceDeletionRetryDelay(job.Attempts)
			if retryErr := s.repo.RetryResourceDeletionJob(job.ID, owner, err.Error(), time.Now().Add(delay)); retryErr != nil {
				log.Printf("resource deletion worker retry update failed for %s: %v", job.ID, retryErr)
			}
			continue
		}
		if err := s.repo.CompleteResourceDeletionJob(job.ID, owner); err != nil {
			log.Printf("resource deletion worker completion failed for %s: %v", job.ID, err)
		}
	}
}

func resourceDeletionRetryDelay(attempts int) time.Duration {
	exponent := math.Min(float64(max(attempts-1, 0)), 8)
	return time.Duration(math.Pow(2, exponent)) * 15 * time.Second
}
