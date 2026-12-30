package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/storage"
)

// 播放副本转码：HEVC/H.265 原片在 Chrome/Firefox 等无法解码（<video> 黑屏），
// 上传就绪后若探测到 hvc1/hev1 且本机可用 ffmpeg，则异步转 H.264/AAC 到本地
// playback 目录，供 file 端点 variant=playback 读取。转码只作用于本地原件；
// OSS 原件不转码（避免每次上传拉取远端）。

// ErrPlaybackNotReady 表示资源没有可用的浏览器兼容播放副本（未转码/转码中/失败），
// file 端点应回退 serve 原件。
var ErrPlaybackNotReady = errors.New("播放副本尚未就绪")

const (
	playbackDirName                 = "playback"
	videoCodecH264                  = "h264"
	videoCodecH265                  = "h265"
	videoCodecAV1                   = "av1"
	videoCodecVP9                   = "vp9"
	videoCodecMPEG4                 = "mpeg4"
	probeMaxMoovSize                = 128 << 20
	playbackPersistAttempts         = 3
	playbackTranscodeTimeout        = 30 * time.Minute
	playbackTranscodeMaxConcurrency = 64
	remotePlaybackMinBytes          = 4 << 20
	remotePlaybackMaxInputBytes     = 300 << 20
	remotePlaybackMinBitrateBps     = 3_500_000
	remotePlaybackSuffix            = ".playback-v1.mp4"
	remotePlaybackSkipMarker        = "preview_skipped"
)

// playbackTranscodeConcurrencyLimit 复用运行时 worker 并发配置限制 ffmpeg 进程数。
func playbackTranscodeConcurrencyLimit() int {
	if raw := strings.TrimSpace(os.Getenv("CANVAS_WORKER_CONCURRENCY")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return min(n, playbackTranscodeMaxConcurrency)
		}
	}
	return max(1, taskWorkerConcurrency)
}

var (
	playbackTranscodeSem = make(chan struct{}, playbackTranscodeConcurrencyLimit())
	// 终态回写重试间隔：ffmpeg 已完成但 DB 短暂抖动时不应让资源永久停在 processing。
	playbackTerminalBackoffs = []time.Duration{time.Second, 4 * time.Second, 16 * time.Second}
)

// remotePlaybackTranscodeSem 限制远端视频轻量预览转码并发数，避免批量生成或启动回填占满 CPU/内存。
var remotePlaybackTranscodeSem = make(chan struct{}, 1)

// probeVideoCodec 解析本地 mp4 的 stsd 首个视频 sample entry fourcc，返回 h264/h265 等。
// 非 mp4 容器或解析失败返回空串（调用方按“无需转码”处理，前端仍可用原件）。
func probeVideoCodec(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	// 顶层 box 遍历（跳过 mdat 数据体），定位 moov。
	var moovSize int64
	var moovData []byte
	pos := int64(0)
	for {
		boxType, size, hdrSize, err := readMP4BoxHeaderAt(f, pos)
		if err != nil {
			return ""
		}
		if size < hdrSize || pos > math.MaxInt64-size {
			return ""
		}
		switch boxType {
		case "moov":
			if size-hdrSize > probeMaxMoovSize {
				return ""
			}
			moovData = make([]byte, size-hdrSize)
			if _, err := f.ReadAt(moovData, pos+hdrSize); err != nil {
				return ""
			}
			moovSize = size
		}
		pos += size
		if moovSize != 0 {
			break
		}
	}
	return codecFromMoov(moovData)
}

// readMP4BoxHeaderAt 定位文件 pos 处的 box（8/16 字节头），返回类型、总大小与头长度。
func readMP4BoxHeaderAt(r io.ReaderAt, pos int64) (string, int64, int64, error) {
	var hdr [16]byte
	if pos < 0 {
		return "", 0, 0, fmt.Errorf("negative box offset %d", pos)
	}
	if _, err := r.ReadAt(hdr[:8], pos); err != nil {
		return "", 0, 0, err
	}
	size := uint64(binary.BigEndian.Uint32(hdr[:4]))
	boxType := string(hdr[4:8])
	hdrSize := int64(8)
	if size == 1 {
		if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
			return "", 0, 0, err
		}
		size = binary.BigEndian.Uint64(hdr[8:16])
		hdrSize = 16
	}
	// 超过 MaxInt64 的 64 位长度无法用 int64 偏移表示，直接拒绝。
	if size < uint64(hdrSize) || size > math.MaxInt64 {
		return "", 0, 0, fmt.Errorf("invalid box size %d", size)
	}
	return boxType, int64(size), hdrSize, nil
}

// codecFromMoov 在 moov 子树中找出所有 stsd，取首个视频 sample entry fourcc。
func codecFromMoov(moov []byte) string {
	for _, stsdBody := range boxBodies(moov, "stsd") {
		// stsd = fullbox(4) + entry_count(4) + entries…
		// 首个 sample entry：entry_size(4) + fourcc(4) → fourcc 在 body+12。
		if stsdBody+16 > len(moov) {
			continue
		}
		fourcc := string(moov[stsdBody+12 : stsdBody+16])
		switch fourcc {
		case "avc1":
			return videoCodecH264
		case "hvc1", "hev1":
			return videoCodecH265
		case "av01":
			return videoCodecAV1
		case "vp09":
			return videoCodecVP9
		case "mp4v":
			return videoCodecMPEG4
		}
	}
	return ""
}

// boxBodies 在 data 中递归查找类型为 want 的 box，返回其 body 起始偏移。
// 只下钻容器 box（moov/trak/mdia/minf/stbl），避免误入 sample entry 内部。
func boxBodies(data []byte, want string) []int {
	var out []int
	var walk func(start, end int)
	walk = func(start, end int) {
		pos := start
		for pos >= 0 && pos+8 <= end {
			size := uint64(binary.BigEndian.Uint32(data[pos : pos+4]))
			boxType := string(data[pos+4 : pos+8])
			hdr := 8
			if size == 1 {
				if pos+16 > end {
					return
				}
				size = binary.BigEndian.Uint64(data[pos+8 : pos+16])
				hdr = 16
			}
			// 先用 uint64 与剩余字节比较，避免 64 位长度转 int 后与 pos 相加溢出回绕。
			if size < uint64(hdr) || size > uint64(end-pos) {
				return
			}
			boxLen := int(size)
			if boxType == want {
				out = append(out, pos+hdr)
			}
			switch boxType {
			case "moov", "trak", "mdia", "minf", "stbl":
				walk(pos+hdr, pos+boxLen)
			}
			pos += boxLen
		}
	}
	walk(0, len(data))
	return out
}

func shouldTranscodeRemotePreview(resource *model.Resource) bool {
	if resource == nil || resource.Kind != "video" || resource.Status != model.ResourceStatusReady || resource.Provider == "local" {
		return false
	}
	if resource.ObjectKey == "" || strings.HasSuffix(resource.ObjectKey, remotePlaybackSuffix) {
		return false
	}
	if resource.Size < remotePlaybackMinBytes || resource.Size > remotePlaybackMaxInputBytes {
		return false
	}
	if resource.DurationMs > 0 {
		bps := (resource.Size * 8 * 1000) / resource.DurationMs
		if bps < remotePlaybackMinBitrateBps {
			return false
		}
	}
	return true
}

func remotePlaybackObjectKey(objectKey string) string {
	return strings.TrimLeft(objectKey, "/") + remotePlaybackSuffix
}

// maybeStartPlaybackTranscode 由上传就绪路径调用；本地 H.265/MPEG-4 转兼容副本，
// 对象存储高码率视频异步生成 720p 轻量预览副本供在线播放秒开（下载与导出仍用原片）。
func (s *Service) maybeStartPlaybackTranscode(resource *model.Resource) error {
	if resource == nil || resource.Kind != "video" {
		return nil
	}
	if resource.Status != model.ResourceStatusReady {
		return nil
	}
	if resource.Provider != "local" {
		if resource.PlaybackStatus == model.PlaybackStatusReady || resource.PlaybackStatus == model.PlaybackStatusProcessing {
			return nil
		}
		if resource.PlaybackStatus == model.PlaybackStatusNone && strings.TrimSpace(resource.PlaybackError) != "" {
			return nil
		}
		if !shouldTranscodeRemotePreview(resource) {
			return markPlaybackNone(s, resource)
		}
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			return markPlaybackNone(s, resource)
		}
		claimed, err := s.repo.ClaimPlaybackTranscode(resource.ID)
		if err != nil || !claimed {
			return err
		}
		resource.PlaybackStatus = model.PlaybackStatusProcessing
		go s.runRemotePlaybackTranscode(resource.UserID, resource.ID)
		return nil
	}
	if resource.PlaybackStatus != "" && resource.PlaybackStatus != model.PlaybackStatusNone {
		return nil
	}
	// 不可转码场景（无 ffmpeg）落 none：状态为空会被前端当成 processing 无限轮询，
	// 也会让启动回填每次重试探测。none 表示"无需转码"，按原生播放处理。
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return markPlaybackNone(s, resource)
	}
	src := filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey))
	switch probeVideoCodec(src) {
	case videoCodecH265, videoCodecMPEG4:
		// H.265 与 MPEG-4 Part 2（mp4v）Chromium/Firefox/Edge 均不能解码：
		// H.265 需转 H.264；MPEG-4 Part 2 浏览器不支持，老式/损坏文件只能转码兜底
		// （转码失败会落 failed，前端据此显示终止性错误，不再出现死循环）。
		// 原子抢占（空/none → processing）：并发上传 + 回填、多实例同抢时
		// 仅一个能成功置位，其余直接返回，避免重复转码。
		claimed, err := s.repo.ClaimPlaybackTranscode(resource.ID)
		if err != nil {
			return err
		}
		if !claimed {
			return nil
		}
		resource.PlaybackStatus = model.PlaybackStatusProcessing
		workerCtx, _ := s.backgroundWorkers().Start()
		if workerCtx == nil {
			workerCtx = context.Background()
		}
		started := s.runWorkerTask(func() { s.runPlaybackTranscode(workerCtx, resource.UserID, resource.ID, src) })
		if !started {
			// Worker 正在排空：退回待判定状态，避免永久卡在 processing 导致补传 worker 死等。
			resource.PlaybackStatus = ""
			resource.PlaybackError = ""
			if saveErr := persistPlaybackResource(s.repo, resource, "claim_rollback"); saveErr != nil {
				return saveErr
			}
		}
	case videoCodecH264, videoCodecAV1, videoCodecVP9, "":
		// H.264 浏览器可直接解码；AV1/VP9 现代浏览器可直接解码，均不需转码；
		// 探针读不出编码（非 mp4 / moov 在尾部 / 加密容器）也无法处理 —— 均标 none，
		// 避免重复探测与前端无限轮询。
		return markPlaybackNone(s, resource)
	}
	return nil
}

// markPlaybackNone 将资源标记为无需播放副本（幂等）。写失败必须可见：空状态会被前端当成 processing 轮询。
func markPlaybackNone(s *Service, resource *model.Resource) error {
	if resource == nil || resource.PlaybackStatus == model.PlaybackStatusNone {
		return nil
	}
	previous := resource.PlaybackStatus
	resource.PlaybackStatus = model.PlaybackStatusNone
	if err := persistPlaybackResource(s.repo, resource, "mark_none"); err != nil {
		resource.PlaybackStatus = previous
		return err
	}
	return nil
}

// runPlaybackTranscode 转码本地原件到 playback/<id>.mp4 并回写状态（幂等按 id 重载）。
func (s *Service) runPlaybackTranscode(ctx context.Context, userID string, resourceID string, src string) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case playbackTranscodeSem <- struct{}{}:
		defer func() { <-playbackTranscodeSem }()
	case <-ctx.Done():
		return
	}
	// 转码 goroutine 意外 panic 时把状态落 failed，避免 processing 卡死到下次重启。
	defer func() {
		if r := recover(); r != nil {
			errText := truncateRunes(fmt.Sprintf("转码 panic：%v", r), 1000)
			if err := s.persistTerminalPlayback(userID, resourceID, model.PlaybackStatusFailed, "", errText); err != nil {
				slog.Error("playback transcode panic persist failed", "resource_id", resourceID, "user_id", userID, "error", err)
			}
		}
	}()
	status := model.PlaybackStatusFailed
	objectKey := ""
	var errText string
	dst := filepath.Join(s.dataDir, playbackDirName, resourceID+".mp4")
	// 副本已存在且为 H.264（上次转码完成但回写随进程崩溃丢失）：直接置 ready 不重转。
	if probeVideoCodec(dst) == videoCodecH264 {
		status = model.PlaybackStatusReady
		objectKey = resourceID + ".mp4"
	} else if err := runH264TranscodeContext(ctx, src, dst); err != nil {
		errText = truncateRunes(err.Error(), 1000)
	} else {
		status = model.PlaybackStatusReady
		objectKey = resourceID + ".mp4"
	}
	if ctx.Err() != nil {
		// 停机取消（ffmpeg 已被 CommandContext 终止）：不写 failed 终态，保留 processing
		// 交由下次启动 ResetStuckPlaybackTranscodes 重置后重转；已写出的临时文件由 defer 清理。
		slog.Info("playback transcode interrupted by shutdown", "resource_id", resourceID)
		return
	}
	if err := s.persistTerminalPlayback(userID, resourceID, status, objectKey, errText); err != nil {
		slog.Error("playback transcode terminal persist failed", "resource_id", resourceID, "user_id", userID, "status", status, "error", err)
	}
}

// persistTerminalPlayback 对终态回写做退避重试；只有资源已被删除时才放弃重试。
func (s *Service) persistTerminalPlayback(userID string, resourceID string, status string, objectKey string, errText string) error {
	var lastErr error
	for attempt := 0; ; attempt++ {
		res, err := s.repo.ResourceForUser(userID, resourceID)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && res == nil) {
			return gorm.ErrRecordNotFound
		}
		if err != nil {
			lastErr = err
		} else {
			res.PlaybackStatus = status
			res.PlaybackObjectKey = objectKey
			res.PlaybackError = errText
			if err := persistPlaybackResource(s.repo, res, "transcode_complete"); err != nil {
				lastErr = err
			} else {
				return nil
			}
		}
		if attempt >= len(playbackTerminalBackoffs) {
			return lastErr
		}
		time.Sleep(playbackTerminalBackoffs[attempt])
	}
}

type resourcePersister interface {
	SaveResourcePlayback(resource *model.Resource) error
}

func persistPlaybackResource(saver resourcePersister, resource *model.Resource, context string) error {
	var err error
	for attempt := 1; attempt <= playbackPersistAttempts; attempt++ {
		err = saver.SaveResourcePlayback(resource)
		if err == nil {
			return nil
		}
	}
	log.Printf("playback transcode persist failed: resource=%s context=%s attempts=%d error=%v", resource.ID, context, playbackPersistAttempts, err)
	return err
}

// runH264TranscodeContext 用 ffmpeg 将任意输入转为 H.264/AAC mp4（faststart、yuv420p、偶数尺寸）。
// 先写同目录临时文件并校验为 H.264，再原子替换目标文件，避免并发或中途失败留下半截副本。
func runH264TranscodeContext(parent context.Context, src string, dst string) error {
	if parent == nil {
		parent = context.Background()
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	ctx, cancel := context.WithTimeout(parent, playbackTranscodeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-i", src,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
		tmpPath)
	hideCommandWindow(cmd)
	// 取消时 Go 只杀直接子进程；若 shell/ffmpeg 留下了继承 stderr 的孙进程，
	// Wait 会被管道拖到孙进程退出。WaitDelay 在取消或主进程退出后最多再等 2 秒。
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg 转码失败：%s", truncateRunes(redactPlaybackPaths(msg, src, dst, tmpPath), 800))
	}
	if probeVideoCodec(tmpPath) != videoCodecH264 {
		return errors.New("ffmpeg 转码输出不是有效的 H.264 播放副本")
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	return nil
}

// runPreviewH264Transcode 为在线预览压制轻量 H.264/AAC mp4（长边不超 1280、码率封顶 2.5Mbps、faststart）。
func runPreviewH264Transcode(src string, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-threads", "2",
		"-i", src,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "25",
		"-maxrate", "2500k", "-bufsize", "5000k",
		"-pix_fmt", "yuv420p",
		"-vf", "scale='if(gte(iw,ih),min(1280,iw),-2)':'if(gte(iw,ih),-2,min(1280,ih))',scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:a", "aac", "-b:a", "96k", "-movflags", "+faststart",
		dst)
	hideCommandWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg 预览转码失败：%s", clipText(redactPlaybackPaths(msg, src, dst), 800))
	}
	return nil
}

// runRemotePlaybackTranscode 从对象存储拉取高码率原片，压制轻量预览副本并上传回对象存储。
func (s *Service) runRemotePlaybackTranscode(userID string, resourceID string) {
	remotePlaybackTranscodeSem <- struct{}{}
	defer func() { <-remotePlaybackTranscodeSem }()
	defer func() {
		if r := recover(); r != nil {
			if res, err := s.repo.ResourceForUser(userID, resourceID); err == nil && res != nil {
				res.PlaybackStatus = model.PlaybackStatusFailed
				res.PlaybackError = clipText(fmt.Sprintf("预览转码 panic：%v", r), 1000)
				_ = persistPlaybackResource(s.repo, res, "remote_panic")
			}
		}
	}()

	res, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil || res == nil || res.Provider == "local" || res.Status != model.ResourceStatusReady {
		return
	}
	setting, err := s.ossSettingForResource(res.UserID, res)
	if err != nil {
		res.PlaybackStatus = model.PlaybackStatusNone
		res.PlaybackError = remotePlaybackSkipMarker
		_ = persistPlaybackResource(s.repo, res, "remote_setting_missing")
		return
	}
	tmpDir, err := os.MkdirTemp("", "yingce-preview-*")
	if err != nil {
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText(err.Error(), 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_tmpdir")
		return
	}
	defer os.RemoveAll(tmpDir)

	srcPath := filepath.Join(tmpDir, "source.mp4")
	dstPath := filepath.Join(tmpDir, "preview.mp4")
	stream, err := s.openResourceRange(res.UserID, res, "")
	if err != nil {
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText("读取原片失败："+err.Error(), 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_download")
		return
	}
	srcFile, err := os.Create(srcPath)
	if err != nil {
		stream.Body.Close()
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText(err.Error(), 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_srcfile")
		return
	}
	copied, copyErr := io.Copy(srcFile, io.LimitReader(stream.Body, remotePlaybackMaxInputBytes+1))
	closeErr := srcFile.Close()
	stream.Body.Close()
	if copyErr != nil || closeErr != nil || copied > remotePlaybackMaxInputBytes {
		msg := "下载原片失败"
		if copyErr != nil {
			msg = copyErr.Error()
		} else if closeErr != nil {
			msg = closeErr.Error()
		} else {
			msg = "原片超过预览转码上限"
		}
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText(msg, 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_copy")
		return
	}

	if err := runPreviewH264Transcode(srcPath, dstPath); err != nil {
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText(err.Error(), 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_ffmpeg")
		return
	}
	st, err := os.Stat(dstPath)
	if err != nil || st.Size() <= 0 {
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = "预览转码产物为空"
		_ = persistPlaybackResource(s.repo, res, "remote_stat")
		return
	}
	// 压缩后未明显变小（>= 原片 80%）时直接保留原片，标记跳过以免重复回填。
	if res.Size > 0 && st.Size() >= res.Size*80/100 {
		res.PlaybackStatus = model.PlaybackStatusNone
		res.PlaybackObjectKey = ""
		res.PlaybackError = remotePlaybackSkipMarker
		_ = persistPlaybackResource(s.repo, res, "remote_no_gain")
		return
	}
	dstFile, err := os.Open(dstPath)
	if err != nil {
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText(err.Error(), 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_open_dst")
		return
	}
	defer dstFile.Close()

	playbackKey := remotePlaybackObjectKey(res.ObjectKey)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := storage.PutOSSObjectContext(ctx, s.storageSettingWithRuntimePolicy(setting), playbackKey, "video/mp4", st.Size(), dstFile); err != nil {
		res.PlaybackStatus = model.PlaybackStatusFailed
		res.PlaybackError = clipText("上传预览副本失败："+err.Error(), 1000)
		_ = persistPlaybackResource(s.repo, res, "remote_upload")
		return
	}
	latest, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil || latest == nil {
		return
	}
	latest.PlaybackStatus = model.PlaybackStatusReady
	latest.PlaybackObjectKey = playbackKey
	latest.PlaybackError = ""
	if err := persistPlaybackResource(s.repo, latest, "remote_complete"); err == nil {
		log.Printf("remote playback preview ready: resource=%s orig=%dB preview=%dB key=%s", resourceID, res.Size, st.Size(), playbackKey)
	}
}

func (s *Service) backfillRemotePlaybackTranscodes() {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return
	}
	candidates, err := s.repo.RemotePlaybackCandidates(remotePlaybackMinBytes, 50)
	if err != nil || len(candidates) == 0 {
		return
	}
	for i := range candidates {
		res := &candidates[i]
		if !shouldTranscodeRemotePreview(res) {
			res.PlaybackStatus = model.PlaybackStatusNone
			res.PlaybackError = remotePlaybackSkipMarker
			_ = persistPlaybackResource(s.repo, res, "remote_backfill_skip")
			continue
		}
		claimed, claimErr := s.repo.ClaimPlaybackTranscode(res.ID)
		if claimErr != nil || !claimed {
			continue
		}
		s.runRemotePlaybackTranscode(res.UserID, res.ID)
	}
}

func clipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// redactPlaybackPaths 去掉 ffmpeg stderr 中的服务器绝对路径，避免写入 PlaybackError 后外泄目录结构。
func redactPlaybackPaths(msg string, paths ...string) string {
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		msg = strings.ReplaceAll(msg, p, "<media>")
		if dir := filepath.Dir(p); dir != "." && dir != "/" {
			msg = strings.ReplaceAll(msg, dir, "<dir>")
		}
	}
	return msg
}

// OpenResourcePlaybackRange 打开浏览器兼容播放副本（本地 ffmpeg 转码的 H.264）。
// 仅当资源为本地存储且副本 ready 时可用；否则返回 ErrPlaybackNotReady，调用方回退原件。
func (s *Service) OpenResourcePlaybackRange(userID string, resourceID string) (*ResourceStream, error) {
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil {
		return nil, err
	}
	if resource == nil || resource.Status != model.ResourceStatusReady || resource.Provider != "local" ||
		resource.PlaybackStatus != model.PlaybackStatusReady || resource.PlaybackObjectKey == "" {
		return nil, ErrPlaybackNotReady
	}
	body, err := os.Open(filepath.Join(s.dataDir, playbackDirName, filepath.FromSlash(resource.PlaybackObjectKey)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrPlaybackNotReady
		}
		return nil, err
	}
	playback := *resource
	playback.MimeType = "video/mp4"
	playback.ObjectKey = filepath.Join(playbackDirName, resource.PlaybackObjectKey)
	size := int64(0)
	if st, err := body.Stat(); err == nil {
		size = st.Size()
	}
	return &ResourceStream{Resource: &playback, Body: body, StatusCode: http.StatusOK, ContentLength: size, AcceptRanges: "bytes"}, nil
}

// BackfillPlaybackTranscodes 在服务启动后扫描存量本地视频：未判定 codec 的补判定，
// H.265/MPEG-4 Part 2 触发转码、H.264 标记 none；再对旧规则遗留的 none 行做一次
// 有界重判（见 PlaybackNoneVideos）。幂等：maybeStartPlaybackTranscode 先置
// processing/none 再入库，重复扫描不会重复转码。
// BackfillPlaybackTranscodes 把启动回填登记到 Worker 循环（受 StopWorker 跟踪与取消）。
// 调用方传入的 ctx 取消也会中断回填；未启动 Worker 运行时的单测环境退化为同步执行。
func (s *Service) BackfillPlaybackTranscodes(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	dispatched := s.runWorkerLoop(func(loopCtx context.Context) {
		merged, cancel := context.WithCancel(loopCtx)
		stop := context.AfterFunc(ctx, cancel)
		defer func() {
			stop()
			cancel()
		}()
		s.backfillPlaybackTranscodes(merged)
	})
	if !dispatched {
		if s.IsDraining() {
			return
		}
		s.backfillPlaybackTranscodes(ctx)
	}
}

func (s *Service) backfillPlaybackTranscodes(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("backfill playback transcodes panicked", "panic", r)
		}
	}()
	// 上次进程可能崩溃在转码中途（状态卡 processing），先重置为待判定。
	// 只回收超过两个转码超时窗口的 processing 行，避免多实例启动时抢走其他实例正在转码的任务。
	if err := s.repo.ResetStuckPlaybackTranscodes(time.Now().Add(-2 * playbackTranscodeTimeout)); err != nil {
		slog.Error("reset stuck playback transcodes failed", "error", err)
	}
	attempted := make(map[string]struct{})
	for {
		if ctx.Err() != nil {
			return
		}
		resources, err := s.repo.PlaybackPendingVideos(20)
		if err != nil {
			slog.Error("query pending playback videos failed", "error", err)
			break
		}
		if len(resources) == 0 {
			break
		}
		progressed := false
		for i := range resources {
			if ctx.Err() != nil {
				return
			}
			id := resources[i].ID
			if _, seen := attempted[id]; seen {
				continue
			}
			attempted[id] = struct{}{}
			progressed = true
			if err := s.safeMaybeStartPlaybackTranscode(&resources[i]); err != nil {
				slog.Error("backfill playback transcode item failed", "resource_id", id, "error", err)
			}
		}
		if !progressed {
			// 本批行全部已尝试过但仍处于待判定（通常是写库持续失败），结束本轮避免死循环刷库。
			break
		}
	}
	if ctx.Err() != nil {
		return
	}
	// 旧版本曾把 H.265/MPEG-4 Part 2 误判为浏览器可播并落 none；对存量 none 行
	// 做一次有界重判（H.264 保持 none，H.265/MPEG-4 Part 2 触发转码），使 codec
	// 判定规则的变更覆盖规则变更前已导入的文件。每次启动最多重判 20 条最旧行，
	// 天然收敛且不会重复转码（claim 原子地把 none → processing）。
	legacy, err := s.repo.PlaybackNoneVideos(20)
	if err == nil {
		for i := range legacy {
			if _, seen := attempted[legacy[i].ID]; seen {
				continue
			}
			if err := s.safeMaybeStartPlaybackTranscode(&legacy[i]); err != nil {
				slog.Error("backfill legacy none playback item failed", "resource_id", legacy[i].ID, "error", err)
			}
		}
	} else {
		slog.Error("query legacy none playback videos failed", "error", err)
	}
	go s.backfillRemotePlaybackTranscodes()
}

// safeMaybeStartPlaybackTranscode 把单条资源的解析 panic 降级为错误返回，避免启动回填进程崩溃。
func (s *Service) safeMaybeStartPlaybackTranscode(resource *model.Resource) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("playback transcode probe panic: %v", r)
		}
	}()
	return s.maybeStartPlaybackTranscode(resource)
}
