package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"errors"
	"strings"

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
	playbackDirName             = "playback"
	videoCodecH264              = "h264"
	videoCodecH265              = "h265"
	videoCodecAV1               = "av1"
	videoCodecVP9               = "vp9"
	videoCodecMPEG4             = "mpeg4"
	probeMaxMoovSize            = 128 << 20
	playbackPersistAttempts     = 3
	remotePlaybackMinBytes      = 4 << 20
	remotePlaybackMaxInputBytes = 300 << 20
	remotePlaybackMinBitrateBps = 3_500_000
	remotePlaybackSuffix        = ".playback-v1.mp4"
	remotePlaybackSkipMarker    = "preview_skipped"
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
		boxType, size, err := readMP4BoxHeaderAt(f, pos)
		if err != nil {
			return ""
		}
		switch boxType {
		case "moov":
			if size > probeMaxMoovSize {
				return ""
			}
			moovData = make([]byte, size-8)
			if _, err := f.ReadAt(moovData, pos+8); err != nil {
				return ""
			}
			moovSize = size
		}
		pos += size
		if moovSize != 0 {
			break
		}
		if size < 8 {
			return ""
		}
	}
	return codecFromMoov(moovData)
}

// readMP4BoxHeaderAt 定位文件 pos 处的 box（8/16 字节头），返回类型与总大小。
func readMP4BoxHeaderAt(r io.ReaderAt, pos int64) (string, int64, error) {
	var hdr [16]byte
	if _, err := r.ReadAt(hdr[:8], pos); err != nil {
		return "", 0, err
	}
	size := int64(binary.BigEndian.Uint32(hdr[:4]))
	boxType := string(hdr[4:8])
	if size == 1 {
		if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
			return "", 0, err
		}
		size = int64(binary.BigEndian.Uint64(hdr[8:16]))
	}
	if size < 8 {
		return "", 0, fmt.Errorf("invalid box size %d", size)
	}
	return boxType, size, nil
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
		for pos+8 <= end {
			size := int(binary.BigEndian.Uint32(data[pos : pos+4]))
			boxType := string(data[pos+4 : pos+8])
			hdr := 8
			if size == 1 {
				if pos+16 > end {
					return
				}
				size = int(binary.BigEndian.Uint64(data[pos+8 : pos+16]))
				hdr = 16
			}
			if size < 8 || pos+size > end {
				return
			}
			if boxType == want {
				out = append(out, pos+hdr)
			}
			switch boxType {
			case "moov", "trak", "mdia", "minf", "stbl":
				walk(pos+hdr, pos+size)
			}
			pos += size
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
func (s *Service) maybeStartPlaybackTranscode(resource *model.Resource) {
	if resource == nil || resource.Kind != "video" {
		return
	}
	if resource.Status != model.ResourceStatusReady {
		return
	}
	if resource.Provider != "local" {
		if resource.PlaybackStatus == model.PlaybackStatusReady || resource.PlaybackStatus == model.PlaybackStatusProcessing {
			return
		}
		if resource.PlaybackStatus == model.PlaybackStatusNone && strings.TrimSpace(resource.PlaybackError) != "" {
			return
		}
		if !shouldTranscodeRemotePreview(resource) {
			markPlaybackNone(s, resource)
			return
		}
		if _, err := exec.LookPath("ffmpeg"); err != nil {
			markPlaybackNone(s, resource)
			return
		}
		claimed, err := s.repo.ClaimPlaybackTranscode(resource.ID)
		if err != nil || !claimed {
			return
		}
		resource.PlaybackStatus = model.PlaybackStatusProcessing
		go s.runRemotePlaybackTranscode(resource.UserID, resource.ID)
		return
	}
	if resource.PlaybackStatus != "" && resource.PlaybackStatus != model.PlaybackStatusNone {
		return
	}
	// 不可转码场景（无 ffmpeg）落 none：状态为空会被前端当成 processing 无限轮询，
	// 也会让启动回填每次重试探测。none 表示"无需转码"，按原生播放处理。
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		markPlaybackNone(s, resource)
		return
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
		if err != nil || !claimed {
			return
		}
		resource.PlaybackStatus = model.PlaybackStatusProcessing
		go s.runPlaybackTranscode(resource.UserID, resource.ID, src)
	case videoCodecH264, videoCodecAV1, videoCodecVP9, "":
		// H.264 浏览器可直接解码；AV1/VP9 现代浏览器可直接解码，均不需转码；
		// 探针读不出编码（非 mp4 / moov 在尾部 / 加密容器）也无法处理 —— 均标 none，
		// 避免重复探测与前端无限轮询。
		markPlaybackNone(s, resource)
	}
}

// markPlaybackNone 将资源标记为无需播放副本（幂等）。写失败必须可见：空状态会被前端当成 processing 轮询。
func markPlaybackNone(s *Service, resource *model.Resource) {
	if resource.PlaybackStatus == model.PlaybackStatusNone {
		return
	}
	previous := resource.PlaybackStatus
	resource.PlaybackStatus = model.PlaybackStatusNone
	if err := persistPlaybackResource(s.repo, resource, "mark_none"); err != nil {
		resource.PlaybackStatus = previous
	}
}

// runPlaybackTranscode 转码本地原件到 playback/<id>.mp4 并回写状态（幂等按 id 重载）。
func (s *Service) runPlaybackTranscode(userID string, resourceID string, src string) {
	// 转码 goroutine 意外 panic 时把状态落 failed，避免 processing 卡死到下次重启。
	defer func() {
		if r := recover(); r != nil {
			if res, err := s.repo.ResourceForUser(userID, resourceID); err == nil && res != nil {
				res.PlaybackStatus = model.PlaybackStatusFailed
				res.PlaybackError = clipText(fmt.Sprintf("转码 panic：%v", r), 1000)
				_ = persistPlaybackResource(s.repo, res, "panic")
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
	} else if err := runH264Transcode(src, dst); err != nil {
		errText = clipText(err.Error(), 1000)
	} else {
		status = model.PlaybackStatusReady
		objectKey = resourceID + ".mp4"
	}
	res, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil || res == nil {
		log.Printf("playback transcode persist skipped: resource=%s user=%s lookup_error=%v", resourceID, userID, err)
		return
	}
	res.PlaybackStatus = status
	res.PlaybackObjectKey = objectKey
	res.PlaybackError = errText
	_ = persistPlaybackResource(s.repo, res, "transcode_complete")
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

// runH264Transcode 用 ffmpeg 将任意输入转为 H.264/AAC mp4（faststart、yuv420p、偶数尺寸）。
func runH264Transcode(src string, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-i", src,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
		dst)
	hideCommandWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("ffmpeg 转码失败：%s", clipText(msg, 800))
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
		return fmt.Errorf("ffmpeg 预览转码失败：%s", clipText(msg, 800))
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
func (s *Service) BackfillPlaybackTranscodes() {
	// 上次进程可能崩溃在转码中途（状态卡 processing），先重置为待判定。
	_ = s.repo.ResetStuckPlaybackTranscodes()
	for {
		resources, err := s.repo.PlaybackPendingVideos(20)
		if err != nil || len(resources) == 0 {
			break
		}
		for i := range resources {
			s.maybeStartPlaybackTranscode(&resources[i])
		}
	}
	// 旧版本曾把 H.265/MPEG-4 Part 2 误判为浏览器可播并落 none；对存量 none 行
	// 做一次有界重判（H.264 保持 none，H.265/MPEG-4 Part 2 触发转码），使 codec
	// 判定规则的变更覆盖规则变更前已导入的文件。每次启动最多重判 20 条最旧行，
	// 天然收敛且不会重复转码（claim 原子地把 none → processing）。
	legacy, err := s.repo.PlaybackNoneVideos(20)
	if err == nil {
		for i := range legacy {
			s.maybeStartPlaybackTranscode(&legacy[i])
		}
	}
	go s.backfillRemotePlaybackTranscodes()
}
