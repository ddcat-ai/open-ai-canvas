package jianying

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Clip struct {
	ID          string  `json:"id"`
	Filename    string  `json:"filename"`
	DurationSec float64 `json:"durationSec"`
	StartSec    float64 `json:"startSec,omitempty"`
	Label       string  `json:"label,omitempty"`
}

type Subtitle struct {
	Text     string  `json:"text"`
	StartSec float64 `json:"startSec"`
	EndSec   float64 `json:"endSec"`
}

type DraftArgs struct {
	DraftName string     `json:"draftName"`
	Width     int        `json:"width,omitempty"`
	Height    int        `json:"height,omitempty"`
	FPS       int        `json:"fps,omitempty"`
	Videos    []Clip     `json:"videos,omitempty"`
	Audios    []Clip     `json:"audios,omitempty"`
	Subtitles []Subtitle `json:"subtitles,omitempty"`
}

type DraftResult struct {
	DraftName      string  `json:"draftName"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	FPS            int     `json:"fps"`
	VideoCount     int     `json:"videoCount"`
	AudioCount     int     `json:"audioCount"`
	SubtitleCount  int     `json:"subtitleCount"`
	TotalDuration  float64 `json:"totalDurationSec"`
	InstalledLocal bool    `json:"installedLocal"`
	ZipPath        string  `json:"-"`
}

func safeDraftName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "yingce-drama-" + time.Now().Format("20060102-150405")
	}
	var b strings.Builder
	for _, r := range s {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r < 0x20 {
			b.WriteRune('_')
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func secToMicros(sec float64) int64 {
	if sec <= 0 {
		return 0
	}
	return int64(sec * 1_000_000)
}

// BuildDraft writes a real JianyingPro/CapCut-compatible draft directory (draft_content.json,
// draft_meta_info.json, and yingpix_media/) and optionally packages a zip archive for artifact upload.
func BuildDraft(draftsDir string, args DraftArgs, mediaFiles map[string]string, zipOutPath string) (DraftResult, error) {
	if strings.TrimSpace(draftsDir) == "" {
		return DraftResult{}, errors.New("未配置剪映草稿目录")
	}
	name := safeDraftName(args.DraftName)
	width := args.Width
	if width <= 0 {
		width = 1080 // Short-drama vertical default 9:16
	}
	height := args.Height
	if height <= 0 {
		height = 1920
	}
	fps := args.FPS
	if fps <= 0 {
		fps = 30
	}
	targetDir := filepath.Join(draftsDir, name)
	mediaDir := filepath.Join(targetDir, "yingpix_media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return DraftResult{}, fmt.Errorf("创建剪映草稿目录失败: %w", err)
	}

	videoMats := make([]map[string]any, 0, len(args.Videos))
	audioMats := make([]map[string]any, 0, len(args.Audios))
	textMats := make([]map[string]any, 0, len(args.Subtitles))
	videoSegs := make([]map[string]any, 0, len(args.Videos))
	audioSegs := make([]map[string]any, 0, len(args.Audios))
	textSegs := make([]map[string]any, 0, len(args.Subtitles))

	var totalMicros int64
	var vCursor int64
	for i, c := range args.Videos {
		dur := c.DurationSec
		if dur <= 0 {
			dur = 3.0
		}
		durUs := secToMicros(dur)
		startUs := vCursor
		if c.StartSec > 0 {
			startUs = secToMicros(c.StartSec)
		}
		matID := fmt.Sprintf("vid_%d", i+1)
		localPath := copyMediaIntoDraft(mediaDir, c.Filename, mediaFiles)
		videoMats = append(videoMats, map[string]any{
			"id":            matID,
			"type":          "video",
			"material_name": c.Filename,
			"path":          localPath,
			"duration":      durUs,
			"width":         width,
			"height":        height,
		})
		videoSegs = append(videoSegs, map[string]any{
			"id":                 fmt.Sprintf("vseg_%d", i+1),
			"material_id":        matID,
			"source_timerange":   map[string]int64{"start": 0, "duration": durUs},
			"target_timerange":   map[string]int64{"start": startUs, "duration": durUs},
			"volume":             1.0,
		})
		vCursor = startUs + durUs
		if vCursor > totalMicros {
			totalMicros = vCursor
		}
	}

	var aCursor int64
	for i, c := range args.Audios {
		dur := c.DurationSec
		if dur <= 0 {
			dur = 3.0
		}
		durUs := secToMicros(dur)
		startUs := aCursor
		if c.StartSec > 0 {
			startUs = secToMicros(c.StartSec)
		}
		matID := fmt.Sprintf("aud_%d", i+1)
		localPath := copyMediaIntoDraft(mediaDir, c.Filename, mediaFiles)
		audioMats = append(audioMats, map[string]any{
			"id":            matID,
			"type":          "extract_music",
			"name":          c.Filename,
			"path":          localPath,
			"duration":      durUs,
		})
		audioSegs = append(audioSegs, map[string]any{
			"id":               fmt.Sprintf("aseg_%d", i+1),
			"material_id":      matID,
			"source_timerange": map[string]int64{"start": 0, "duration": durUs},
			"target_timerange": map[string]int64{"start": startUs, "duration": durUs},
			"volume":           1.0,
		})
		aCursor = startUs + durUs
		if aCursor > totalMicros {
			totalMicros = aCursor
		}
	}

	for i, sub := range args.Subtitles {
		startUs := secToMicros(sub.StartSec)
		endUs := secToMicros(sub.EndSec)
		if endUs <= startUs {
			endUs = startUs + secToMicros(2.0)
		}
		durUs := endUs - startUs
		matID := fmt.Sprintf("txt_%d", i+1)
		contentObj, _ := json.Marshal(map[string]any{
			"text": sub.Text,
			"styles": []map[string]any{
				{"fill": map[string]any{"content": map[string]any{"solid": map[string]any{"color": []float64{1, 1, 1}}}}, "size": 7.0},
			},
		})
		textMats = append(textMats, map[string]any{
			"id":      matID,
			"type":    "subtitle",
			"content": string(contentObj),
		})
		textSegs = append(textSegs, map[string]any{
			"id":               fmt.Sprintf("tseg_%d", i+1),
			"material_id":      matID,
			"target_timerange": map[string]int64{"start": startUs, "duration": durUs},
		})
		if endUs > totalMicros {
			totalMicros = endUs
		}
	}

	tracks := make([]map[string]any, 0, 3)
	if len(videoSegs) > 0 {
		tracks = append(tracks, map[string]any{"id": "trk_video", "type": "video", "segments": videoSegs})
	}
	if len(audioSegs) > 0 {
		tracks = append(tracks, map[string]any{"id": "trk_audio", "type": "audio", "segments": audioSegs})
	}
	if len(textSegs) > 0 {
		tracks = append(tracks, map[string]any{"id": "trk_text", "type": "text", "segments": textSegs})
	}

	draftID := fmt.Sprintf("yingpix_%d", time.Now().UnixNano())
	draftContent := map[string]any{
		"id":            draftID,
		"name":          name,
		"canvas_config": map[string]any{"width": width, "height": height, "ratio": fmt.Sprintf("%d:%d", width, height)},
		"fps":           float64(fps),
		"duration":      totalMicros,
		"materials": map[string]any{
			"videos": videoMats,
			"audios": audioMats,
			"texts":  textMats,
		},
		"tracks": tracks,
	}
	contentBytes, _ := json.MarshalIndent(draftContent, "", "  ")
	if err := os.WriteFile(filepath.Join(targetDir, "draft_content.json"), contentBytes, 0o644); err != nil {
		return DraftResult{}, err
	}

	nowUs := time.Now().UnixMicro()
	meta := map[string]any{
		"draft_id":                 draftID,
		"draft_name":               name,
		"draft_fold_path":          targetDir,
		"tm_duration":              totalMicros,
		"tm_draft_create":          nowUs,
		"tm_draft_modified":        nowUs,
		"draft_timeline_materials": len(videoMats) + len(audioMats),
		"generator":                "yingpix-bridge/2.0",
	}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(targetDir, "draft_meta_info.json"), metaBytes, 0o644); err != nil {
		return DraftResult{}, err
	}

	res := DraftResult{
		DraftName:      name,
		Width:          width,
		Height:         height,
		FPS:            fps,
		VideoCount:     len(videoMats),
		AudioCount:     len(audioMats),
		SubtitleCount:  len(textMats),
		TotalDuration:  float64(totalMicros) / 1_000_000,
		InstalledLocal: true,
	}
	if zipOutPath != "" {
		if err := zipDirectory(targetDir, zipOutPath); err != nil {
			return res, err
		}
		res.ZipPath = zipOutPath
	}
	return res, nil
}

func copyMediaIntoDraft(mediaDir, filename string, mediaFiles map[string]string) string {
	base := filepath.Base(strings.TrimSpace(filename))
	if src, ok := mediaFiles[base]; ok && src != "" {
		dst := filepath.Join(mediaDir, base)
		if copyFile(src, dst) == nil {
			return dst
		}
		return src
	}
	return filepath.Join(mediaDir, base)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func zipDirectory(srcDir, dstZip string) error {
	if err := os.MkdirAll(filepath.Dir(dstZip), 0o700); err != nil {
		return err
	}
	f, err := os.Create(dstZip)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
}
