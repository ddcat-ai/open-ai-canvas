package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
)

const s3MigrationTestSourceEndpoint = "https://source.example.com"
const s3MigrationTestSourceBucket = "source-bucket"

type s3MigrationTestEnv struct {
	svc            *Service
	db             *gorm.DB
	actor          *model.User
	targetSetting  storage.Settings
	targetLocation *model.StorageLocation
}

type s3MigrationFixture struct {
	Provider         string
	Endpoint         string
	Bucket           string
	StorageSettingID string
	ObjectKey        string
	Size             int64
	ContentSHA256    string
	ResourceCount    int
}

func newS3MigrationTestEnv(t *testing.T) *s3MigrationTestEnv {
	t.Helper()
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(
		&model.Resource{},
		&model.ResourceObject{},
		&model.ResourceObjectPin{},
		&model.ResourceDeletionJob{},
		&model.StorageLocation{},
		&model.SystemSetting{},
		&model.AdminAuditEvent{},
	); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, ".settings-key"), []byte("0123456789abcdef0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.New(db), dataDir: dataDir}
	target := normalizeOSSSetting(ossSettingValue{
		Enabled: true, Provider: s3Provider, Endpoint: "https://target.example.com", Region: "us-east-1",
		Bucket: "target-bucket", PathPrefix: "open-ai-canvas", AccessKeyID: "target-ak", AccessKeySecret: "test-target-secret",
		StorageLocationID: "target-location",
	})
	testedAt := time.Now()
	targetLocation := &model.StorageLocation{
		ID: "target-location", Scope: "platform", OwnerID: "", Provider: s3Provider,
		LocationDigest: storageLocationDigest(target), TestedDigest: storageTestDigest(target),
		TestedAt: &testedAt, Active: true, ValueJSON: "{}",
	}
	if err := db.Create(targetLocation).Error; err != nil {
		t.Fatal(err)
	}
	stored, err := svc.encryptOSSSettingSecrets(target)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: ossSettingKey, ValueJSON: string(encoded)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StorageLocation{
		ID: "source-location", Scope: "platform", OwnerID: "", Provider: s3Provider,
		LocationDigest: "source-location-digest", Active: false, ValueJSON: "{}",
	}).Error; err != nil {
		t.Fatal(err)
	}
	return &s3MigrationTestEnv{
		svc: svc, db: db,
		actor:          &model.User{ID: "admin-1", Username: "admin", Role: model.UserRoleAdmin},
		targetSetting:  target,
		targetLocation: targetLocation,
	}
}

func (e *s3MigrationTestEnv) sourceFixture(key string, size int64, sha string, resourceCount int) s3MigrationFixture {
	return s3MigrationFixture{
		Provider: s3Provider, Endpoint: s3MigrationTestSourceEndpoint, Bucket: s3MigrationTestSourceBucket,
		StorageSettingID: "source-location", ObjectKey: key, Size: size, ContentSHA256: sha, ResourceCount: resourceCount,
	}
}

func (e *s3MigrationTestEnv) targetFixture(key string, size int64, resourceCount int) s3MigrationFixture {
	return s3MigrationFixture{
		Provider: e.targetSetting.Provider, Endpoint: e.targetSetting.Endpoint, Bucket: e.targetSetting.Bucket,
		StorageSettingID: e.targetLocation.ID, ObjectKey: key, Size: size, ResourceCount: resourceCount,
	}
}

func (e *s3MigrationTestEnv) createObject(t *testing.T, fixture s3MigrationFixture) (*model.ResourceObject, []model.Resource) {
	t.Helper()
	if fixture.ResourceCount <= 0 {
		fixture.ResourceCount = 1
	}
	provider := fixture.Provider
	if provider == "" {
		provider = s3Provider
	}
	objectID := repository.ResourceObjectIdentity(&model.Resource{Provider: provider, Endpoint: fixture.Endpoint, Bucket: fixture.Bucket, ObjectKey: fixture.ObjectKey})
	sum := sha256.Sum256([]byte(fixture.ObjectKey))
	prefix := hex.EncodeToString(sum[:8])
	resources := make([]model.Resource, 0, fixture.ResourceCount)
	for index := 0; index < fixture.ResourceCount; index++ {
		resources = append(resources, model.Resource{
			ID: fmt.Sprintf("res-%s-%d", prefix, index), ObjectID: objectID, UserID: fmt.Sprintf("user-%d", index%2),
			Kind: "image", Status: model.ResourceStatusReady, Provider: provider,
			Endpoint: fixture.Endpoint, Bucket: fixture.Bucket, StorageSettingID: fixture.StorageSettingID,
			ObjectKey: fixture.ObjectKey, MimeType: "image/png", Size: fixture.Size, ContentSHA256: fixture.ContentSHA256,
			ThumbnailStatus: model.ThumbnailStatusNone, PlaybackStatus: model.PlaybackStatusNone,
		})
	}
	object := &model.ResourceObject{
		ID: objectID, Status: "ready", ResourceID: resources[0].ID,
		Provider: provider, Endpoint: fixture.Endpoint, Bucket: fixture.Bucket, StorageSettingID: fixture.StorageSettingID,
		ObjectKey: fixture.ObjectKey, MimeType: "image/png", Kind: "image", Size: fixture.Size,
		ContentSHA256: fixture.ContentSHA256, ETag: "source-etag",
		ThumbnailStatus: model.ThumbnailStatusNone, PlaybackStatus: model.PlaybackStatusNone,
	}
	if err := e.db.Create(object).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Create(&resources).Error; err != nil {
		t.Fatal(err)
	}
	return object, resources
}

func stubS3MigrationProbe(t *testing.T, fn func(context.Context, storage.Settings, string) (*storage.S3ObjectProbe, error)) {
	t.Helper()
	previous := probeS3MigrationObject
	probeS3MigrationObject = fn
	t.Cleanup(func() { probeS3MigrationObject = previous })
}

func s3MigrationSHA(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestAdminS3MigrationCandidatesFiltersPaginatesAndExcludesTarget(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	eligible, _ := env.createObject(t, env.sourceFixture("assets/eligible.png", 120, s3MigrationSHA("eligible"), 2))
	_, _ = env.createObject(t, env.targetFixture("assets/already-target.png", 10, 1))
	personal := env.sourceFixture("assets/personal.png", 10, "", 1)
	personal.StorageSettingID = "personal-location"
	if err := env.db.Create(&model.StorageLocation{ID: "personal-location", Scope: "user", OwnerID: "user-1", Provider: s3Provider, LocationDigest: "personal-digest", ValueJSON: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	personalObject, _ := env.createObject(t, personal)
	localObject, _ := env.createObject(t, s3MigrationFixture{Provider: "local", ObjectKey: "assets/local.png", Size: 10, ResourceCount: 1})

	page, err := env.svc.AdminS3MigrationCandidates(context.Background(), env.actor, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextCursor == "" {
		t.Fatalf("first page should have more: %+v", page)
	}
	if page.Totals.ObjectCount != 3 || page.Totals.ReadyResourceCount != 4 || page.Totals.Bytes != 140 {
		t.Fatalf("totals = %+v", page.Totals)
	}
	seen := map[string]AdminS3MigrationObject{}
	cursor := ""
	for {
		page, err = env.svc.AdminS3MigrationCandidates(context.Background(), env.actor, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			seen[item.ObjectID] = item
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	if len(seen) != 3 {
		t.Fatalf("seen = %d", len(seen))
	}
	if item := seen[eligible.ID]; !item.Eligible || item.ResourceCount != 2 {
		t.Fatalf("eligible item = %+v", item)
	}
	if item := seen[personalObject.ID]; item.Eligible || item.Reason != s3MigrationReasonSourcePersonalStorage {
		t.Fatalf("personal item = %+v", item)
	}
	if item := seen[localObject.ID]; item.Eligible || item.Reason != s3MigrationReasonSourceLocal {
		t.Fatalf("local item = %+v", item)
	}
	if _, exists := seen[repository.ResourceObjectIdentity(&model.Resource{Provider: env.targetSetting.Provider, Endpoint: env.targetSetting.Endpoint, Bucket: env.targetSetting.Bucket, ObjectKey: "assets/already-target.png"})]; exists {
		t.Fatal("already-target object must be excluded")
	}

	_, err = env.svc.AdminS3MigrationCandidates(context.Background(), &model.User{ID: "user-1", Role: model.UserRoleUser}, "", 20)
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusForbidden {
		t.Fatalf("non-admin error = %v", err)
	}
	if _, err := env.svc.AdminS3MigrationCandidates(context.Background(), env.actor, "not-a-cursor", 20); err == nil {
		t.Fatal("invalid cursor should fail")
	}
}

func TestAdminS3MigrationVerifyClassifiesTargetObjectsAndDoesNotMutate(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	shaMatch := env.sourceFixture("assets/sha-match.png", 30, s3MigrationSHA("hello"), 1)
	sizeOnly := env.sourceFixture("assets/size-only.png", 30, "", 1)
	hashMismatch := env.sourceFixture("assets/hash-mismatch.png", 30, s3MigrationSHA("hello"), 1)
	missing := env.sourceFixture("assets/missing.png", 30, "", 1)
	forbidden := env.sourceFixture("assets/forbidden.png", 30, "", 1)
	timeout := env.sourceFixture("assets/timeout.png", 30, "", 1)
	sizeMismatch := env.sourceFixture("assets/size-mismatch.png", 30, "", 1)
	fixtures := []s3MigrationFixture{shaMatch, sizeOnly, hashMismatch, missing, forbidden, timeout, sizeMismatch}
	objects := make(map[string]*model.ResourceObject, len(fixtures))
	originalResources := make(map[string]model.Resource)
	for _, fixture := range fixtures {
		object, resources := env.createObject(t, fixture)
		objects[fixture.ObjectKey] = object
		originalResources[object.ID] = resources[0]
	}
	targetEndpoint := env.targetSetting.Endpoint
	var probeKeys []string
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		if setting.Endpoint != targetEndpoint {
			t.Errorf("probe endpoint = %q, want target", setting.Endpoint)
		}
		probeKeys = append(probeKeys, key)
		switch key {
		case shaMatch.ObjectKey:
			return &storage.S3ObjectProbe{Size: 30, SHA256: s3MigrationSHA("hello"), ETag: "target-etag", Readable: true}, nil
		case sizeOnly.ObjectKey:
			return &storage.S3ObjectProbe{Size: 30, ETag: "target-etag", Readable: true}, nil
		case hashMismatch.ObjectKey:
			return &storage.S3ObjectProbe{Size: 30, SHA256: s3MigrationSHA("other"), Readable: true}, nil
		case missing.ObjectKey:
			return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeNotFound}
		case forbidden.ObjectKey:
			return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeForbidden}
		case timeout.ObjectKey:
			return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeTimeout}
		case sizeMismatch.ObjectKey:
			return &storage.S3ObjectProbe{Size: 31, Readable: true}, nil
		}
		return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeUnavailable}
	})

	page, err := env.svc.AdminS3MigrationVerify(context.Background(), env.actor, AdminS3MigrationVerifyRequest{Limit: 50, TargetStorageLocationID: env.targetLocation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != len(fixtures) || len(probeKeys) != len(fixtures) {
		t.Fatalf("items = %d probes = %d", len(page.Items), len(probeKeys))
	}
	byKey := make(map[string]AdminS3MigrationVerifyItem, len(page.Items))
	for _, item := range page.Items {
		byKey[item.ObjectID] = item
	}
	if item := byKey[objects[shaMatch.ObjectKey].ID]; item.Verification != s3MigrationVerificationSHA256Match || !item.ContentVerified || !item.SizeMatched || item.RequiresConfirmation {
		t.Fatalf("sha match item = %+v", item)
	}
	if item := byKey[objects[sizeOnly.ObjectKey].ID]; item.Verification != s3MigrationVerificationSizeOnly || item.ContentVerified || !item.RequiresConfirmation {
		t.Fatalf("size only item = %+v", item)
	}
	if item := byKey[objects[hashMismatch.ObjectKey].ID]; item.Verification != s3MigrationVerificationHashMismatch || item.ContentVerified {
		t.Fatalf("hash mismatch item = %+v", item)
	}
	for key, want := range map[string]string{
		missing.ObjectKey: s3MigrationVerificationNotFound, forbidden.ObjectKey: s3MigrationVerificationForbidden,
		timeout.ObjectKey: s3MigrationVerificationTimeout, sizeMismatch.ObjectKey: s3MigrationVerificationSizeMismatch,
	} {
		if item := byKey[objects[key].ID]; item.Verification != want {
			t.Fatalf("%s = %+v", key, item)
		}
	}
	if len(page.NeedsConfirmation) != 1 || page.NeedsConfirmation[0] != objects[sizeOnly.ObjectKey].ID {
		t.Fatalf("needs confirmation = %v", page.NeedsConfirmation)
	}
	if page.Counts.ContentVerified != 1 || page.Counts.SizeOnly != 1 || page.Counts.Failed != 5 || page.Counts.Skipped != 0 {
		t.Fatalf("counts = %+v", page.Counts)
	}
	for objectID, resource := range originalResources {
		var current model.Resource
		if err := env.db.First(&current, "id = ?", resource.ID).Error; err != nil {
			t.Fatal(err)
		}
		if current.ObjectID != objectID || current.Provider != s3Provider || current.Endpoint != s3MigrationTestSourceEndpoint {
			t.Fatalf("verify mutated resource: %+v", current)
		}
		var object model.ResourceObject
		if err := env.db.First(&object, "id = ?", objectID).Error; err != nil {
			t.Fatal(err)
		}
		if object.Status != "ready" {
			t.Fatalf("verify mutated object: %+v", object)
		}
	}
	var audits int64
	if err := env.db.Model(&model.AdminAuditEvent{}).Count(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if audits != 0 {
		t.Fatalf("audits = %d", audits)
	}
	if _, err := env.svc.AdminS3MigrationVerify(context.Background(), env.actor, AdminS3MigrationVerifyRequest{Limit: 50, TargetStorageLocationID: "other-location"}); err == nil {
		t.Fatal("stale target location id should fail")
	} else {
		var appErr *AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusConflict {
			t.Fatalf("stale target error = %v", err)
		}
	}
}

func TestAdminS3MigrationSwitchRebindsSharedResourcesAtomically(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	object, resources := env.createObject(t, env.sourceFixture("assets/shared.png", 64, s3MigrationSHA("shared"), 2))
	stale, err := env.svc.repo.Resource(resources[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if stale.ObjectID != object.ID || stale.Endpoint != s3MigrationTestSourceEndpoint {
		t.Fatalf("stale snapshot = %+v", stale)
	}
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		return &storage.S3ObjectProbe{Size: 64, SHA256: s3MigrationSHA("shared"), ETag: "target-etag", Readable: true}, nil
	})
	result, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{object.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Switched) != 1 || len(result.Skipped) != 0 || result.TargetChanged {
		t.Fatalf("result = %+v", result)
	}
	switched := result.Switched[0]
	expectedTargetID := repository.ResourceObjectIdentity(&model.Resource{
		Provider: env.targetSetting.Provider, Endpoint: env.targetSetting.Endpoint, Bucket: env.targetSetting.Bucket, ObjectKey: object.ObjectKey,
	})
	if switched.TargetObjectID != expectedTargetID || switched.ResourceCount != 2 || switched.Verification != s3MigrationVerificationSHA256Match {
		t.Fatalf("switched = %+v", switched)
	}
	for _, resourceID := range switched.ResourceIDs {
		var resource model.Resource
		if err := env.db.First(&resource, "id = ?", resourceID).Error; err != nil {
			t.Fatal(err)
		}
		if resource.ObjectID != expectedTargetID || resource.Provider != s3Provider ||
			resource.Endpoint != env.targetSetting.Endpoint || resource.Bucket != env.targetSetting.Bucket ||
			resource.StorageSettingID != env.targetLocation.ID || resource.ETag != "target-etag" {
			t.Fatalf("resource binding = %+v", resource)
		}
		if resource.ObjectKey != object.ObjectKey || resource.Size != object.Size {
			t.Fatalf("business identity changed: %+v", resource)
		}
	}
	var oldObject model.ResourceObject
	if err := env.db.First(&oldObject, "id = ?", object.ID).Error; err != nil {
		t.Fatal(err)
	}
	if oldObject.Status != "migrated" {
		t.Fatalf("old object status = %q", oldObject.Status)
	}
	var newObject model.ResourceObject
	if err := env.db.First(&newObject, "id = ?", expectedTargetID).Error; err != nil {
		t.Fatal(err)
	}
	if newObject.Status != "ready" || newObject.Endpoint != env.targetSetting.Endpoint || newObject.Bucket != env.targetSetting.Bucket ||
		newObject.StorageSettingID != env.targetLocation.ID || newObject.ObjectKey != object.ObjectKey || newObject.Size != object.Size {
		t.Fatalf("new object = %+v", newObject)
	}
	if err := env.svc.repo.ResolveResourceObject(stale); err != nil {
		t.Fatalf("stale read should resolve old binding: %v", err)
	}
	if stale.ObjectID != object.ID || stale.Endpoint != s3MigrationTestSourceEndpoint {
		t.Fatalf("stale read changed: %+v", stale)
	}
	if err := env.svc.repo.SaveResource(stale); !errors.Is(err, repository.ErrResourceObjectUnavailable) {
		t.Fatalf("stale SaveResource = %v", err)
	}
	if ensured, err := env.svc.repo.EnsureResourceObject(stale); err != nil {
		t.Fatalf("stale EnsureResourceObject = %v", err)
	} else if ensured.ID != expectedTargetID {
		t.Fatalf("EnsureResourceObject should reconverge on current binding: %+v", ensured)
	}
	if _, err := env.svc.repo.CloneResourceObject("user-2", "clone-1", object.ID); !errors.Is(err, repository.ErrResourceObjectUnavailable) {
		t.Fatalf("clone retired object = %v", err)
	}
	var audit model.AdminAuditEvent
	if err := env.db.First(&audit, "action = ?", "storage.s3_migration.switch").Error; err != nil {
		t.Fatal(err)
	}
	if audit.TargetID != object.ID || !strings.Contains(audit.MetadataJSON, env.targetLocation.ID) || !strings.Contains(audit.MetadataJSON, s3MigrationVerificationSHA256Match) {
		t.Fatalf("audit = %+v", audit)
	}
	if strings.Contains(audit.MetadataJSON, "test-target-secret") || strings.Contains(audit.MetadataJSON, "target-ak") {
		t.Fatal("audit leaked target credentials")
	}

	again, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{object.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Switched) != 0 || len(again.Skipped) != 1 || again.Skipped[0].Reason != s3MigrationReasonAlreadyTarget {
		t.Fatalf("idempotent result = %+v", again)
	}
	var auditCount int64
	if err := env.db.Model(&model.AdminAuditEvent{}).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestAdminS3MigrationSizeOnlyRequiresExplicitConfirmation(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	object, resources := env.createObject(t, env.sourceFixture("assets/size-only.png", 20, "", 1))
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		return &storage.S3ObjectProbe{Size: 20, ETag: "target-etag", Readable: true}, nil
	})
	verify, err := env.svc.AdminS3MigrationVerify(context.Background(), env.actor, AdminS3MigrationVerifyRequest{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(verify.Items) != 1 || verify.Items[0].Verification != s3MigrationVerificationSizeOnly ||
		verify.Items[0].ContentVerified || !verify.Items[0].RequiresConfirmation || len(verify.NeedsConfirmation) != 1 {
		t.Fatalf("verify = %+v", verify)
	}
	skipped, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{object.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped.Switched) != 0 || len(skipped.Skipped) != 1 || skipped.Skipped[0].Reason != s3MigrationReasonConfirmationRequired ||
		len(skipped.NeedsConfirmation) != 1 || skipped.NeedsConfirmation[0] != object.ID {
		t.Fatalf("skipped = %+v", skipped)
	}
	var unchanged model.Resource
	if err := env.db.First(&unchanged, "id = ?", resources[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.ObjectID != object.ID || unchanged.Endpoint != s3MigrationTestSourceEndpoint {
		t.Fatalf("unconfirmed switch mutated resource: %+v", unchanged)
	}
	confirmed, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{object.ID}, ConfirmSizeOnly: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(confirmed.Switched) != 1 || confirmed.Switched[0].Verification != s3MigrationVerificationSizeOnlyConfirmed {
		t.Fatalf("confirmed = %+v", confirmed)
	}
	var audit model.AdminAuditEvent
	if err := env.db.First(&audit, "action = ?", "storage.s3_migration.switch").Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(audit.MetadataJSON, s3MigrationVerificationSizeOnlyConfirmed) || strings.Contains(audit.MetadataJSON, s3MigrationVerificationSHA256Match) {
		t.Fatalf("audit metadata = %s", audit.MetadataJSON)
	}
}

func TestAdminS3MigrationSkipsBusyAndUnknownSources(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	activePin, _ := env.createObject(t, env.sourceFixture("assets/active-pin.png", 10, "", 1))
	expiredPin, _ := env.createObject(t, env.sourceFixture("assets/expired-pin.png", 10, "", 1))
	deletion, deletionResources := env.createObject(t, env.sourceFixture("assets/deletion.png", 10, "", 1))
	thumbnailReady, _ := env.createObject(t, env.sourceFixture("assets/thumb-ready.png", 10, "", 1))
	thumbnailPending, _ := env.createObject(t, env.sourceFixture("assets/thumb-pending.png", 10, "", 1))
	playbackProcessing, _ := env.createObject(t, env.sourceFixture("assets/playback-processing.png", 10, "", 1))
	playbackReady, _ := env.createObject(t, env.sourceFixture("assets/playback-ready.png", 10, "", 1))
	notReady, notReadyResources := env.createObject(t, env.sourceFixture("assets/not-ready.png", 10, "", 1))
	personal, _ := env.createObject(t, env.sourceFixture("assets/personal-source.png", 10, "", 1))
	unknown, _ := env.createObject(t, env.sourceFixture("assets/unknown-source.png", 10, "", 1))
	localObject, _ := env.createObject(t, s3MigrationFixture{Provider: "local", ObjectKey: "assets/local-source.png", Size: 10, ResourceCount: 1})

	now := time.Now()
	if err := env.db.Create(&model.ResourceObjectPin{ID: "pin-active", ObjectID: activePin.ID, OwnerID: "user-1", ExpiresAt: now.Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Create(&model.ResourceObjectPin{ID: "pin-expired", ObjectID: expiredPin.ID, OwnerID: "user-1", ExpiresAt: now.Add(-time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Create(&model.ResourceDeletionJob{
		ID: "job-1", ObjectID: deletion.ID, ResourceID: deletionResources[0].ID, Status: model.ResourceDeletionStatusPending,
		NextAttemptAt: now, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, update := range []struct {
		objectID string
		values   map[string]any
	}{
		{thumbnailReady.ID, map[string]any{"thumbnail_status": model.ThumbnailStatusReady}},
		{thumbnailPending.ID, map[string]any{"thumbnail_status": ""}},
		{playbackProcessing.ID, map[string]any{"kind": "video", "mime_type": "video/mp4", "playback_status": model.PlaybackStatusProcessing}},
		{playbackReady.ID, map[string]any{"kind": "video", "mime_type": "video/mp4", "playback_status": model.PlaybackStatusReady, "playback_object_key": "playback/ready.mp4"}},
		{personal.ID, map[string]any{"storage_setting_id": "personal-location"}},
		{unknown.ID, map[string]any{"storage_setting_id": "missing-location"}},
	} {
		if err := env.db.Model(&model.ResourceObject{}).Where("id = ?", update.objectID).Updates(update.values).Error; err != nil {
			t.Fatal(err)
		}
		if err := env.db.Model(&model.Resource{}).Where("object_id = ?", update.objectID).Updates(update.values).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := env.db.Create(&model.StorageLocation{ID: "personal-location", Scope: "user", OwnerID: "user-1", Provider: s3Provider, LocationDigest: "personal-digest", ValueJSON: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := env.db.Model(&model.Resource{}).Where("id = ?", notReadyResources[0].ID).Update("status", model.ResourceStatusPending).Error; err != nil {
		t.Fatal(err)
	}

	wantReasons := map[string]string{
		activePin.ID:          s3MigrationReasonExportPinned,
		deletion.ID:           s3MigrationReasonDeletionPending,
		thumbnailReady.ID:     s3MigrationReasonThumbnailBusy,
		thumbnailPending.ID:   s3MigrationReasonThumbnailBusy,
		playbackProcessing.ID: s3MigrationReasonPlaybackBusy,
		playbackReady.ID:      s3MigrationReasonPlaybackBusy,
		notReady.ID:           s3MigrationReasonResourceNotReady,
		personal.ID:           s3MigrationReasonSourcePersonalStorage,
		unknown.ID:            s3MigrationReasonSourceOwnership,
		localObject.ID:        s3MigrationReasonSourceLocal,
	}
	probeCalls := 0
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		probeCalls++
		return &storage.S3ObjectProbe{Size: 10, ETag: "target-etag", Readable: true}, nil
	})
	page, err := env.svc.AdminS3MigrationVerify(context.Background(), env.actor, AdminS3MigrationVerifyRequest{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]AdminS3MigrationVerifyItem, len(page.Items))
	for _, item := range page.Items {
		byID[item.ObjectID] = item
	}
	for objectID, reason := range wantReasons {
		item := byID[objectID]
		if item.Eligible || item.Reason != reason || item.Verification != s3MigrationVerificationSkipped {
			t.Fatalf("object %s = %+v, want reason %s", objectID, item, reason)
		}
	}
	if item := byID[expiredPin.ID]; !item.Eligible || item.Verification != s3MigrationVerificationSizeOnly {
		t.Fatalf("expired pin should be eligible: %+v", item)
	}
	if probeCalls != 1 {
		t.Fatalf("probe calls = %d, only expired pin object should be probed", probeCalls)
	}
	if page.Counts.Skipped != len(wantReasons) || page.Counts.SizeOnly != 1 {
		t.Fatalf("counts = %+v", page.Counts)
	}
	pinnedSwitch, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{activePin.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pinnedSwitch.Switched) != 0 || len(pinnedSwitch.Skipped) != 1 || pinnedSwitch.Skipped[0].Reason != s3MigrationReasonExportPinned {
		t.Fatalf("pinned switch = %+v", pinnedSwitch)
	}
}

func TestAdminS3MigrationTargetChangeDuringProbeIsReportedAsSkipped(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	object, resources := env.createObject(t, env.sourceFixture("assets/race.png", 12, s3MigrationSHA("race"), 1))
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		if err := env.db.Model(&model.StorageLocation{}).Where("id = ?", env.targetLocation.ID).Update("active", false).Error; err != nil {
			t.Fatal(err)
		}
		return &storage.S3ObjectProbe{Size: 12, SHA256: s3MigrationSHA("race"), ETag: "target-etag", Readable: true}, nil
	})
	result, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{object.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.TargetChanged || len(result.Switched) != 0 || len(result.Skipped) != 1 || result.Skipped[0].Reason != s3MigrationReasonTargetChanged {
		t.Fatalf("result = %+v", result)
	}
	var resource model.Resource
	if err := env.db.First(&resource, "id = ?", resources[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if resource.ObjectID != object.ID || resource.Endpoint != s3MigrationTestSourceEndpoint {
		t.Fatalf("resource mutated: %+v", resource)
	}
	var auditCount int64
	if err := env.db.Model(&model.AdminAuditEvent{}).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestAdminS3MigrationBusyStateAppearingDuringProbeRollsBack(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	object, resources := env.createObject(t, env.sourceFixture("assets/busy-race.png", 12, s3MigrationSHA("busy"), 1))
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		if err := env.db.Create(&model.ResourceObjectPin{ID: "pin-race", ObjectID: object.ID, OwnerID: "user-1", ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
		return &storage.S3ObjectProbe{Size: 12, SHA256: s3MigrationSHA("busy"), ETag: "target-etag", Readable: true}, nil
	})
	result, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{object.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Switched) != 0 || len(result.Skipped) != 1 || result.Skipped[0].Reason != s3MigrationReasonSourceBusy {
		t.Fatalf("result = %+v", result)
	}
	var oldObject model.ResourceObject
	if err := env.db.First(&oldObject, "id = ?", object.ID).Error; err != nil {
		t.Fatal(err)
	}
	if oldObject.Status != "ready" {
		t.Fatalf("old object = %+v", oldObject)
	}
	var resource model.Resource
	if err := env.db.First(&resource, "id = ?", resources[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if resource.ObjectID != object.ID {
		t.Fatalf("resource = %+v", resource)
	}
	var auditCount int64
	if err := env.db.Model(&model.AdminAuditEvent{}).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestAdminS3MigrationVerifyCancellationStopsWithoutMutation(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	_, _ = env.createObject(t, env.sourceFixture("assets/cancel-a.png", 10, s3MigrationSHA("a"), 1))
	_, _ = env.createObject(t, env.sourceFixture("assets/cancel-b.png", 10, s3MigrationSHA("b"), 1))
	ctx, cancel := context.WithCancel(context.Background())
	probeCalls := 0
	stubS3MigrationProbe(t, func(probeCtx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		probeCalls++
		if probeCalls == 2 {
			cancel()
			return nil, context.Canceled
		}
		return &storage.S3ObjectProbe{Size: 10, SHA256: s3MigrationSHA("a"), Readable: true}, nil
	})
	_, err := env.svc.AdminS3MigrationVerify(ctx, env.actor, AdminS3MigrationVerifyRequest{Limit: 20})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("verify cancellation = %v", err)
	}
	page, err := env.svc.AdminS3MigrationCandidates(context.Background(), env.actor, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("rescan items = %d", len(page.Items))
	}
	var auditCount int64
	if err := env.db.Model(&model.AdminAuditEvent{}).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestAdminS3MigrationVerifyStopsWhenTargetChangesDuringBatch(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, env *s3MigrationTestEnv)
	}{
		{
			name: "location deactivated",
			mutate: func(t *testing.T, env *s3MigrationTestEnv) {
				if err := env.db.Model(&model.StorageLocation{}).Where("id = ?", env.targetLocation.ID).Update("active", false).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "location digest changed",
			mutate: func(t *testing.T, env *s3MigrationTestEnv) {
				if err := env.db.Model(&model.StorageLocation{}).Where("id = ?", env.targetLocation.ID).Update("location_digest", "changed-location-digest").Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "tested digest changed",
			mutate: func(t *testing.T, env *s3MigrationTestEnv) {
				if err := env.db.Model(&model.StorageLocation{}).Where("id = ?", env.targetLocation.ID).Update("tested_digest", "changed-tested-digest").Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "active location id changed",
			mutate: func(t *testing.T, env *s3MigrationTestEnv) {
				nextTarget := env.targetSetting
				nextTarget.Bucket = "target-bucket-next"
				nextTarget.StorageLocationID = "target-location-next"
				nextTarget = normalizeOSSSetting(nextTarget)
				nextLocation := &model.StorageLocation{
					ID: nextTarget.StorageLocationID, Scope: "platform", OwnerID: "", Provider: s3Provider,
					LocationDigest: storageLocationDigest(nextTarget), TestedDigest: storageTestDigest(nextTarget),
					TestedAt: env.targetLocation.TestedAt, Active: true, ValueJSON: "{}",
				}
				if err := env.db.Create(nextLocation).Error; err != nil {
					t.Fatal(err)
				}
				var setting model.SystemSetting
				if err := env.db.First(&setting, "key = ?", ossSettingKey).Error; err != nil {
					t.Fatal(err)
				}
				var raw map[string]any
				if err := json.Unmarshal([]byte(setting.ValueJSON), &raw); err != nil {
					t.Fatal(err)
				}
				raw["storageLocationId"] = nextLocation.ID
				raw["bucket"] = nextTarget.Bucket
				encoded, err := json.Marshal(raw)
				if err != nil {
					t.Fatal(err)
				}
				setting.ValueJSON = string(encoded)
				if err := env.db.Save(&setting).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newS3MigrationTestEnv(t)
			_, _ = env.createObject(t, env.sourceFixture("assets/target-change-a.png", 12, s3MigrationSHA("a"), 1))
			_, _ = env.createObject(t, env.sourceFixture("assets/target-change-b.png", 12, s3MigrationSHA("b"), 1))
			probeCalls := 0
			stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
				probeCalls++
				tc.mutate(t, env)
				return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeNotFound}
			})
			page, err := env.svc.AdminS3MigrationVerify(context.Background(), env.actor, AdminS3MigrationVerifyRequest{Limit: 20, TargetStorageLocationID: env.targetLocation.ID})
			if page != nil {
				t.Fatalf("page should be nil on target change: %+v", page)
			}
			var appErr *AppError
			if !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != ErrorReason(s3MigrationReasonTargetChanged) {
				t.Fatalf("target change error = %v", err)
			}
			if probeCalls != 1 {
				t.Fatalf("probe calls = %d, stale target must not receive new probes", probeCalls)
			}
		})
	}
}

func TestAdminS3MigrationSwitchStopsWhenTargetChangesBeforeNextProbe(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	first, firstResources := env.createObject(t, env.sourceFixture("assets/switch-target-change-a.png", 12, s3MigrationSHA("a"), 1))
	second, _ := env.createObject(t, env.sourceFixture("assets/switch-target-change-b.png", 12, s3MigrationSHA("b"), 1))
	probeCalls := 0
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		probeCalls++
		if probeCalls == 1 {
			if err := env.db.Model(&model.StorageLocation{}).Where("id = ?", env.targetLocation.ID).Update("active", false).Error; err != nil {
				t.Fatal(err)
			}
			return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeNotFound}
		}
		return &storage.S3ObjectProbe{Size: 12, SHA256: s3MigrationSHA("b"), ETag: "target-etag", Readable: true}, nil
	})
	result, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{first.ID, second.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.TargetChanged || len(result.Switched) != 0 || len(result.Skipped) != 2 {
		t.Fatalf("result = %+v", result)
	}
	if result.Skipped[0].ObjectID != first.ID || result.Skipped[0].Reason != s3MigrationVerificationNotFound || result.Skipped[0].Verification != s3MigrationVerificationNotFound {
		t.Fatalf("first skipped = %+v", result.Skipped[0])
	}
	if result.Skipped[1].ObjectID != second.ID || result.Skipped[1].Reason != s3MigrationReasonTargetChanged || result.Skipped[1].Size != second.Size {
		t.Fatalf("second skipped = %+v", result.Skipped[1])
	}
	if probeCalls != 1 {
		t.Fatalf("probe calls = %d, stale target must not receive new probes", probeCalls)
	}
	var current model.Resource
	if err := env.db.First(&current, "id = ?", firstResources[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.ObjectID != first.ID || current.Endpoint != s3MigrationTestSourceEndpoint {
		t.Fatalf("resource mutated: %+v", current)
	}
	var object model.ResourceObject
	if err := env.db.First(&object, "id = ?", second.ID).Error; err != nil {
		t.Fatal(err)
	}
	if object.Status != "ready" || object.Endpoint != s3MigrationTestSourceEndpoint {
		t.Fatalf("second object mutated: %+v", object)
	}
	var auditCount int64
	if err := env.db.Model(&model.AdminAuditEvent{}).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("audit count = %d", auditCount)
	}
}

func TestAdminS3MigrationAPIJSONOmitsEndpointBucketObjectKeyAndCredentials(t *testing.T) {
	env := newS3MigrationTestEnv(t)
	if env.targetSetting.Endpoint == "" || env.targetSetting.Bucket == "" || env.targetSetting.AccessKeyID == "" || env.targetSetting.AccessKeySecret == "" {
		t.Fatal("target setting fixture must include endpoint, bucket and credentials")
	}
	eligible, _ := env.createObject(t, env.sourceFixture("assets/secret-eligible.png", 32, s3MigrationSHA("eligible"), 2))
	sizeOnly, _ := env.createObject(t, env.sourceFixture("assets/secret-size-only.png", 32, "", 1))
	if err := env.db.Create(&model.StorageLocation{
		ID: "personal-location", Scope: "user", OwnerID: "user-1", Provider: s3Provider, LocationDigest: "personal-digest", ValueJSON: "{}",
	}).Error; err != nil {
		t.Fatal(err)
	}
	personalFixture := env.sourceFixture("assets/secret-personal.png", 12, "", 1)
	personalFixture.StorageSettingID = "personal-location"
	personal, _ := env.createObject(t, personalFixture)
	stubS3MigrationProbe(t, func(ctx context.Context, setting storage.Settings, key string) (*storage.S3ObjectProbe, error) {
		switch key {
		case "assets/secret-eligible.png":
			return &storage.S3ObjectProbe{Size: 32, SHA256: s3MigrationSHA("eligible"), ETag: "target-etag", Readable: true}, nil
		case "assets/secret-size-only.png":
			return &storage.S3ObjectProbe{Size: 32, ETag: "target-etag", Readable: true}, nil
		default:
			return nil, &storage.S3ObjectProbeError{Kind: storage.S3ObjectProbeNotFound}
		}
	})

	scanPage, err := env.svc.AdminS3MigrationCandidates(context.Background(), env.actor, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	verifyPage, err := env.svc.AdminS3MigrationVerify(context.Background(), env.actor, AdminS3MigrationVerifyRequest{
		Limit: 20, TargetStorageLocationID: env.targetLocation.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	skipped, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{sizeOnly.ID, personal.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped.Switched) != 0 || len(skipped.Skipped) != 2 {
		t.Fatalf("skipped switch = %+v", skipped)
	}
	switched, err := env.svc.AdminS3MigrationSwitch(context.Background(), env.actor, AdminS3MigrationSwitchRequest{
		TargetStorageLocationID: env.targetLocation.ID, ObjectIDs: []string{eligible.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(switched.Switched) != 1 || len(switched.Skipped) != 0 {
		t.Fatalf("switched switch = %+v", switched)
	}

	forbiddenValues := []string{
		env.targetSetting.Endpoint, env.targetSetting.Bucket, env.targetSetting.AccessKeyID, env.targetSetting.AccessKeySecret,
		s3MigrationTestSourceEndpoint, s3MigrationTestSourceBucket,
		"assets/secret-eligible.png", "assets/secret-size-only.png", "assets/secret-personal.png",
	}
	cases := []struct {
		name  string
		value any
	}{
		{name: "candidates", value: scanPage},
		{name: "verify", value: verifyPage},
		{name: "switch-skipped", value: skipped},
		{name: "switch-switched", value: switched},
	}
	for _, tc := range cases {
		data, err := json.Marshal(tc.value)
		if err != nil {
			t.Fatalf("%s marshal: %v", tc.name, err)
		}
		root := decodeS3MigrationJSON(t, tc.name, data)
		assertNoS3MigrationSensitiveJSON(t, tc.name, data, root, forbiddenValues)
		switch tc.name {
		case "candidates":
			assertS3MigrationCandidatesJSON(t, tc.name, root, env, eligible.ID, sizeOnly.ID, personal.ID)
		case "verify":
			assertS3MigrationVerifyJSON(t, tc.name, root, env, eligible.ID, sizeOnly.ID, personal.ID)
		case "switch-skipped":
			assertS3MigrationSwitchJSON(t, tc.name, root, env, nil, []string{sizeOnly.ID, personal.ID})
		case "switch-switched":
			assertS3MigrationSwitchJSON(t, tc.name, root, env, []string{eligible.ID}, nil)
		}
	}
}

func decodeS3MigrationJSON(t *testing.T, label string, data []byte) map[string]any {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("%s JSON decode: %v", label, err)
	}
	return root
}

func assertNoS3MigrationSensitiveJSON(t *testing.T, label string, data []byte, root map[string]any, forbiddenValues []string) {
	t.Helper()
	forbiddenKeys := map[string]bool{
		"endpoint": true, "bucket": true, "objectkey": true,
		"accesskeyid": true, "accesskeysecret": true, "secretaccesskey": true, "sessiontoken": true, "authorization": true,
	}
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			for key, child := range typed {
				if forbiddenKeys[strings.ToLower(key)] {
					t.Errorf("%s JSON contains forbidden field %q", label, key)
				}
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(root)
	text := string(data)
	for _, value := range forbiddenValues {
		if strings.Contains(text, value) {
			t.Errorf("%s JSON leaked sensitive value %q", label, value)
		}
	}
}

func requireJSONKeys(t *testing.T, label string, object map[string]any, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, exists := object[key]; !exists {
			t.Errorf("%s JSON missing required field %q", label, key)
		}
	}
}

func jsonObjectAt(t *testing.T, label string, object map[string]any, key string) map[string]any {
	t.Helper()
	child, ok := object[key].(map[string]any)
	if !ok {
		t.Fatalf("%s JSON missing object %q", label, key)
	}
	return child
}

func jsonArrayAt(t *testing.T, label string, object map[string]any, key string) []any {
	t.Helper()
	children, ok := object[key].([]any)
	if !ok {
		t.Fatalf("%s JSON missing array %q", label, key)
	}
	return children
}

func assertS3MigrationTargetJSON(t *testing.T, label string, root map[string]any, env *s3MigrationTestEnv) {
	t.Helper()
	target := jsonObjectAt(t, label, root, "target")
	requireJSONKeys(t, label+" target", target, "storageLocationId", "provider", "region")
	if target["storageLocationId"] != env.targetLocation.ID || target["region"] != env.targetSetting.Region {
		t.Errorf("%s target = %#v", label, target)
	}
}

func assertS3MigrationCandidatesJSON(t *testing.T, label string, root map[string]any, env *s3MigrationTestEnv, eligibleID string, sizeOnlyID string, personalID string) {
	t.Helper()
	requireJSONKeys(t, label, root, "target", "items", "hasMore", "totals")
	assertS3MigrationTargetJSON(t, label, root, env)
	totals := jsonObjectAt(t, label, root, "totals")
	requireJSONKeys(t, label+" totals", totals, "objectCount", "readyResourceCount", "bytes")
	items := jsonArrayAt(t, label, root, "items")
	if len(items) != 3 {
		t.Fatalf("%s items = %d", label, len(items))
	}
	byID := make(map[string]map[string]any, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s item is not an object: %#v", label, raw)
		}
		id, _ := item["objectId"].(string)
		byID[id] = item
	}
	for _, id := range []string{eligibleID, sizeOnlyID} {
		requireJSONKeys(t, label+" eligible item", byID[id], "objectId", "provider", "size", "resourceCount", "eligible")
	}
	if personal, ok := byID[personalID]; !ok {
		t.Fatalf("%s missing personal item", label)
	} else {
		requireJSONKeys(t, label+" personal item", personal, "objectId", "size", "resourceCount", "eligible", "reason", "message")
	}
}

func assertS3MigrationVerifyJSON(t *testing.T, label string, root map[string]any, env *s3MigrationTestEnv, eligibleID string, sizeOnlyID string, personalID string) {
	t.Helper()
	requireJSONKeys(t, label, root, "target", "items", "hasMore", "needsConfirmation", "counts")
	assertS3MigrationTargetJSON(t, label, root, env)
	counts := jsonObjectAt(t, label, root, "counts")
	requireJSONKeys(t, label+" counts", counts, "contentVerified", "sizeOnly", "failed", "skipped")
	items := jsonArrayAt(t, label, root, "items")
	if len(items) != 3 {
		t.Fatalf("%s items = %d", label, len(items))
	}
	byID := make(map[string]map[string]any, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s item is not an object: %#v", label, raw)
		}
		id, _ := item["objectId"].(string)
		byID[id] = item
	}
	for _, id := range []string{eligibleID, sizeOnlyID} {
		requireJSONKeys(t, label+" verified item", byID[id], "objectId", "size", "resourceCount", "eligible", "verification", "readable", "sizeMatched", "contentVerified", "requiresConfirmation", "detail")
	}
	requireJSONKeys(t, label+" skipped item", byID[personalID], "objectId", "size", "resourceCount", "eligible", "reason", "message", "verification", "readable", "sizeMatched", "contentVerified", "requiresConfirmation", "detail")
	if byID[personalID]["verification"] != s3MigrationVerificationSkipped {
		t.Errorf("%s skipped item verification = %#v", label, byID[personalID]["verification"])
	}
}

func assertS3MigrationSwitchJSON(t *testing.T, label string, root map[string]any, env *s3MigrationTestEnv, switchedIDs []string, skippedIDs []string) {
	t.Helper()
	requireJSONKeys(t, label, root, "target", "switched", "skipped", "needsConfirmation", "targetChanged")
	assertS3MigrationTargetJSON(t, label, root, env)
	switchedItems := jsonArrayAt(t, label, root, "switched")
	skippedItems := jsonArrayAt(t, label, root, "skipped")
	if len(switchedItems) != len(switchedIDs) || len(skippedItems) != len(skippedIDs) {
		t.Fatalf("%s switched = %d skipped = %d", label, len(switchedItems), len(skippedItems))
	}
	for _, raw := range switchedItems {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s switched item is not an object: %#v", label, raw)
		}
		requireJSONKeys(t, label+" switched item", item, "objectId", "size", "resourceCount", "targetObjectId", "resourceIds", "verification")
	}
	for _, raw := range skippedItems {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s skipped item is not an object: %#v", label, raw)
		}
		requireJSONKeys(t, label+" skipped item", item, "objectId", "size", "resourceCount", "reason", "message")
	}
}
