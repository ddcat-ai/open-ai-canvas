package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"encoding/binary"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"testing"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

func mp4TestBox(boxType string, body []byte) []byte {
	out := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], boxType)
	copy(out[8:], body)
	return out
}

func writeMP4ForProbe(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "probe.mp4")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBoxBodiesRejectsOverflowingExtendedSize(t *testing.T) {
	free := mp4TestBox("free", nil)
	// size=1 后 largesize 极大：int(size) + pos 在 int 加法下回绕为负数。
	evil := make([]byte, 16)
	binary.BigEndian.PutUint32(evil[0:4], 1)
	copy(evil[4:8], "stsd")
	binary.BigEndian.PutUint64(evil[8:16], 0x7FFFFFFFFFFFFFF8)
	moovBody := append(append([]byte{}, free...), evil...)
	moov := mp4TestBox("moov", moovBody)

	got := boxBodies(moov, "stsd")
	if len(got) != 0 {
		t.Fatalf("expected overflowing box to be rejected, got %v", got)
	}
	// 直接在顶层传含溢出 box 的切片也必须返回空且不 panic。
	if got := boxBodies(evil, "stsd"); len(got) != 0 {
		t.Fatalf("expected top-level overflowing box to return empty, got %v", got)
	}
}

func TestProbeVideoCodecRejectsOverflowingBox(t *testing.T) {
	ftyp := mp4TestBox("ftyp", []byte("isom"))
	free := mp4TestBox("free", nil)
	evil := make([]byte, 16)
	binary.BigEndian.PutUint32(evil[0:4], 1)
	copy(evil[4:8], "stsd")
	binary.BigEndian.PutUint64(evil[8:16], 0x7FFFFFFFFFFFFFF8)
	moov := mp4TestBox("moov", append(append([]byte{}, free...), evil...))
	full := append(append(append([]byte{}, ftyp...), moov...), stsdBoxWithFourcc("hvc1")...)

	if got := probeVideoCodec(writeMP4ForProbe(t, full)); got != "" {
		t.Fatalf("probeVideoCodec with overflowing box = %q, want empty", got)
	}
}

func TestProbeVideoCodecExtendedSizeMoov(t *testing.T) {
	stsd := stsdBoxWithFourcc("hvc1")
	largesize := uint64(16 + len(stsd))
	moov := make([]byte, 16)
	binary.BigEndian.PutUint32(moov[0:4], 1)
	copy(moov[4:8], "moov")
	binary.BigEndian.PutUint64(moov[8:16], largesize)
	moov = append(moov, stsd...)
	ftyp := mp4TestBox("ftyp", []byte("isom"))
	full := append(append([]byte{}, ftyp...), moov...)

	if got := probeVideoCodec(writeMP4ForProbe(t, full)); got != videoCodecH265 {
		t.Fatalf("probeVideoCodec extended-size moov = %q, want %q", got, videoCodecH265)
	}
}

func TestPersistTerminalPlaybackRetriesUntilSuccess(t *testing.T) {
	svc, db := newProjectAssetLinkTestService(t)
	res := model.Resource{ID: "term-res", UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "videos/term.mp4", PlaybackStatus: model.PlaybackStatusProcessing}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	prevBackoffs := playbackTerminalBackoffs
	playbackTerminalBackoffs = []time.Duration{time.Millisecond, time.Millisecond}
	defer func() { playbackTerminalBackoffs = prevBackoffs }()

	var saveCalls int64
	if err := db.Callback().Update().Before("gorm:update").Register("wp06_inject_playback_save_failure", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "resources" {
			if atomic.AddInt64(&saveCalls, 1) <= 2 {
				tx.AddError(errors.New("injected playback save failure"))
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer db.Callback().Update().Remove("wp06_inject_playback_save_failure")

	// 前两次保存失败、第三次成功（对齐 finding 验证条件），终态应落 ready。
	if err := svc.persistTerminalPlayback("user-1", "term-res", model.PlaybackStatusReady, "term-res.mp4", ""); err != nil {
		t.Fatalf("persistTerminalPlayback failed: %v", err)
	}
	var got model.Resource
	if err := db.First(&got, "id = ?", res.ID).Error; err != nil {
		t.Fatal(err)
	}
	if got.PlaybackStatus != model.PlaybackStatusReady || got.PlaybackObjectKey != "term-res.mp4" {
		t.Fatalf("playback terminal state = %+v, want ready", got.PlaybackStatus)
	}
	if n := atomic.LoadInt64(&saveCalls); n < 3 {
		t.Fatalf("expected at least 3 save attempts, got %d", n)
	}

	// 已删除资源应立即放弃。
	if err := svc.persistTerminalPlayback("user-1", "missing-res", model.PlaybackStatusReady, "x.mp4", ""); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected ErrRecordNotFound for deleted resource, got %v", err)
	}
}

func TestBackfillPlaybackTranscodesLogsResetErrorAndTerminates(t *testing.T) {
	svc, db := newProjectAssetLinkTestService(t)
	svc.dataDir = t.TempDir()
	for i := 0; i < 5; i++ {
		res := model.Resource{ID: "bf-" + string(rune('a'+i)), UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "videos/missing.mp4", PlaybackStatus: ""}
		if err := db.Create(&res).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 让 markPlaybackNone 的写库永远失败；修复前 Backfill 会在 for{} 中反复选中同一批行。
	if err := db.Exec(`CREATE TRIGGER fail_none_save BEFORE UPDATE ON resources
		WHEN NEW.playback_status = 'none'
		BEGIN SELECT RAISE(ABORT, 'forced none write failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	var selects int64
	if err := db.Callback().Query().Before("gorm:query").Register("wp06_count_backfill_queries", func(tx *gorm.DB) {
		atomic.AddInt64(&selects, 1)
	}); err != nil {
		t.Fatal(err)
	}
	defer db.Callback().Query().Remove("wp06_count_backfill_queries")

	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.BackfillPlaybackTranscodes(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatal("BackfillPlaybackTranscodes did not terminate when persistence keeps failing")
	}
	if n := atomic.LoadInt64(&selects); n > 20 {
		t.Fatalf("backfill executed %d queries on persistently failing rows, want bounded <= 20", n)
	}

	// ResetStuck 失败必须记录错误日志而不是静默丢弃。
	if err := db.Exec("DROP TRIGGER fail_none_save").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE resources SET playback_status = ?, updated_at = ?", model.PlaybackStatusProcessing, time.Now().Add(-3*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER fail_reset_save BEFORE UPDATE ON resources
		WHEN OLD.playback_status = 'processing' AND NEW.playback_status = ''
		BEGIN SELECT RAISE(ABORT, 'forced reset failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	svc.BackfillPlaybackTranscodes(context.Background())
	slog.SetDefault(prevLogger)
	if !strings.Contains(logBuf.String(), "reset stuck playback transcodes failed") {
		t.Fatalf("expected reset error log, got: %s", logBuf.String())
	}
}

func TestPlaybackTranscodeConcurrencyAndPathRedaction(t *testing.T) {
	prevSem := playbackTranscodeSem
	playbackTranscodeSem = make(chan struct{}, 2)
	defer func() { playbackTranscodeSem = prevSem }()

	svc, db := newProjectAssetLinkTestService(t)
	dataDir := t.TempDir()
	svc.dataDir = dataDir

	binDir := filepath.Join(dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 预置合法 H.264 mp4，供假 ffmpeg 拷贝到输出路径。
	validMP4 := append(mp4TestBox("ftyp", []byte("isom")), mp4TestBox("moov", stsdBoxWithFourcc("avc1"))...)
	validPath := filepath.Join(dataDir, "valid.mp4")
	if err := os.WriteFile(validPath, validMP4, 0o644); err != nil {
		t.Fatal(err)
	}
	markerDir := filepath.Join(dataDir, "active-markers")
	if err := os.MkdirAll(markerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
for last; do :; done
touch "$MARKER_DIR/$$"
trap 'rm -f "$MARKER_DIR/$$"' EXIT
sleep 0.25
cp "$VALID_MP4" "$last"
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MARKER_DIR", markerDir)
	t.Setenv("VALID_MP4", validPath)

	ids := []string{"cc-1", "cc-2", "cc-3", "cc-4", "cc-5", "cc-6"}
	for _, id := range ids {
		src := filepath.Join(dataDir, "resources", id+".mp4")
		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(src, []byte("not-h264"), 0o644); err != nil {
			t.Fatal(err)
		}
		res := model.Resource{ID: id, UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: id + ".mp4", PlaybackStatus: model.PlaybackStatusProcessing}
		if err := db.Create(&res).Error; err != nil {
			t.Fatal(err)
		}
	}

	maxActive := 0
	stopSampling := make(chan struct{})
	samplingDone := make(chan struct{})
	go func() {
		defer close(samplingDone)
		for {
			select {
			case <-stopSampling:
				return
			default:
			}
			entries, _ := os.ReadDir(markerDir)
			count := 0
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") == false {
					count++
				}
			}
			if count > maxActive {
				maxActive = count
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			svc.runPlaybackTranscode(context.Background(), "user-1", id, filepath.Join(dataDir, "resources", id+".mp4"))
		}(id)
	}
	wg.Wait()
	close(stopSampling)
	<-samplingDone
	if maxActive > 2 {
		t.Fatalf("max concurrent ffmpeg = %d, want <= 2", maxActive)
	}
	for _, id := range ids {
		var got model.Resource
		if err := db.First(&got, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if got.PlaybackStatus != model.PlaybackStatusReady {
			t.Fatalf("resource %s playback status = %q, want ready (err=%s)", id, got.PlaybackStatus, got.PlaybackError)
		}
	}

	// ffmpeg 报错原文含服务器绝对路径时，写入 PlaybackError 前必须脱敏。
	failScript := `#!/bin/sh
echo "Error opening $1 input file $SRC_PATH" >&2
echo "failed to write $DST_PATH" >&2
exit 1
`
	// 直接用真实输入路径回显 stderr。
	redactSrc := filepath.Join(dataDir, "resources", "secret", "private.mp4")
	redactScript := "#!/bin/sh\nlast=\nfor last; do :; done\necho \"cannot open $1 input " + redactSrc + " or output $last\" >&2\nexit 1\n"
	_ = failScript
	if err := os.WriteFile(filepath.Join(binDir, "ffmpeg"), []byte(redactScript), 0o755); err != nil {
		t.Fatal(err)
	}
	redactID := "redact-res"
	if err := db.Create(&model.Resource{ID: redactID, UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "secret/private.mp4", PlaybackStatus: model.PlaybackStatusProcessing}).Error; err != nil {
		t.Fatal(err)
	}
	svc.runPlaybackTranscode(context.Background(), "user-1", redactID, redactSrc)
	var redacted model.Resource
	if err := db.First(&redacted, "id = ?", redactID).Error; err != nil {
		t.Fatal(err)
	}
	if redacted.PlaybackStatus != model.PlaybackStatusFailed || redacted.PlaybackError == "" {
		t.Fatalf("expected failed status with error message, got %+v", redacted)
	}
	if strings.Contains(redacted.PlaybackError, dataDir) || strings.Contains(redacted.PlaybackError, redactSrc) {
		t.Fatalf("PlaybackError leaked server path: %s", redacted.PlaybackError)
	}
}

func TestPlaybackDeliveryFallsBackToOriginalWhenCopyMissing(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	objectKey := "videos/original.mp4"
	origPath := filepath.Join(svc.dataDir, "resources", objectKey)
	if err := os.MkdirAll(filepath.Dir(origPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("original-video-bytes")
	if err := os.WriteFile(origPath, content, 0o644); err != nil {
		t.Fatal(err)
	}
	res := model.Resource{
		ID: "fb-res", UserID: "user-1", Kind: "video", MimeType: "video/mp4",
		Provider: "local", ObjectKey: objectKey, Size: int64(len(content)),
		Status: model.ResourceStatusReady, PlaybackStatus: model.PlaybackStatusReady, PlaybackObjectKey: "fb-res.mp4",
	}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	delivery, err := svc.PrepareResourceDelivery("user-1", res.ID, ResourceAccessOptions{Variant: assets.VariantPlayback}, "")
	if err != nil {
		t.Fatalf("PrepareResourceDelivery returned error: %v", err)
	}
	if delivery.Stream == nil {
		t.Fatal("expected fallback stream to original")
	}
	defer delivery.Stream.Body.Close()
	body, err := io.ReadAll(delivery.Stream.Body)
	if err != nil || string(body) != string(content) {
		t.Fatalf("fallback body = %q err=%v, want original content", body, err)
	}
	if delivery.Access == nil || delivery.Access.FallbackReason != "playback_not_ready" {
		t.Fatalf("expected playback_not_ready fallback reason, got %+v", delivery.Access)
	}
}

func TestOfficialResourceForUserSurfacesDatabaseError(t *testing.T) {
	svc, db, _ := newResourceDeletionTestService(t)
	res := model.Resource{ID: "off-res", UserID: "owner-2", Kind: "image", Provider: "local", ObjectKey: "o.png", Status: model.ResourceStatusReady}
	off := model.OfficialAsset{ID: "off-1", ResourceID: res.ID, Title: "草稿素材", MediaType: "image", Status: model.OfficialAssetStatusDraft}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&off).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().RenameTable(&model.OfficialAssetImport{}, "official_asset_imports_broken"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.officialResourceForUser("viewer-1", res.ID)
	if err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected database error rather than ErrRecordNotFound, got %v", err)
	}
}

func TestBackfillAndTranscodeRegisteredWithWorkerLifecycle(t *testing.T) {
	svc, db := newProjectAssetLinkTestService(t)
	dataDir := t.TempDir()
	svc.dataDir = dataDir
	if _, ok := svc.backgroundWorkers().Start(); !ok {
		t.Fatal("expected to start background workers for test")
	}

	// 1) 已启动 worker 时 Backfill 登记到 Worker 循环并异步执行完毕。
	stsd := stsdBoxWithFourcc("avc1")
	moov := mp4TestBox("moov", stsd)
	rel := "clips/backfill-h264.mp4"
	p := filepath.Join(dataDir, "resources", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	full := append(mp4TestBox("ftyp", []byte("isom")), moov...)
	if err := os.WriteFile(p, full, 0o644); err != nil {
		t.Fatal(err)
	}
	res := model.Resource{ID: "w-bf-h264", UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: rel}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
	svc.BackfillPlaybackTranscodes(context.Background())
	deadline := time.Now().Add(5 * time.Second)
	for {
		var got model.Resource
		if err := db.First(&got, "id = ?", res.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got.PlaybackStatus == model.PlaybackStatusNone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker-tracked backfill did not finish, status=%q", got.PlaybackStatus)
		}
		time.Sleep(30 * time.Millisecond)
	}

	// 2) runPlaybackTranscode 经 runWorkerTask 登记：StopWorker 取消 worker ctx 会终止运行中的 ffmpeg 并等待任务退出。
	binDir := filepath.Join(dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	slowScript := `#!/bin/sh
trap 'exit 0' TERM
sleep 20
`
	if err := os.WriteFile(filepath.Join(binDir, "ffmpeg"), []byte(slowScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	h265Rel := "clips/h265-slow.mp4"
	h265Path := filepath.Join(dataDir, "resources", h265Rel)
	if err := os.WriteFile(h265Path, append(mp4TestBox("ftyp", []byte("isom")), mp4TestBox("moov", stsdBoxWithFourcc("hvc1"))...), 0o644); err != nil {
		t.Fatal(err)
	}
	h265 := model.Resource{ID: "w-tc-slow", UserID: "user-1", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: h265Rel}
	if err := db.Create(&h265).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.maybeStartPlaybackTranscode(&h265); err != nil {
		t.Fatalf("maybeStartPlaybackTranscode failed: %v", err)
	}
	// 等子进程起来（给个短暂窗口让它进入 exec）。
	time.Sleep(300 * time.Millisecond)
	stopCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	start := time.Now()
	if err := svc.StopWorker(stopCtx); err != nil {
		t.Fatalf("StopWorker did not wait for transcode task: %v", err)
	}
	if time.Since(start) > 6*time.Second {
		t.Fatalf("StopWorker took too long waiting for ffmpeg cancellation: %v", time.Since(start))
	}
}
