package mediaqa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type Report struct {
	Filename      string  `json:"filename"`
	DurationSec   float64 `json:"durationSec"`
	SizeBytes     int64   `json:"sizeBytes"`
	Width         int     `json:"width,omitempty"`
	Height        int     `json:"height,omitempty"`
	FPS           float64 `json:"fps,omitempty"`
	VideoCodec    string  `json:"videoCodec,omitempty"`
	AudioCodec    string  `json:"audioCodec,omitempty"`
	HasAudio      bool    `json:"hasAudio"`
	FormatName    string  `json:"formatName,omitempty"`
}

func InspectFile(ctx context.Context, path, displayName string) (Report, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Report{}, err
	}
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return Report{}, errors.New("未找到 ffprobe，请确认本机已安装 FFmpeg")
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", path).Output()
	if err != nil {
		return Report{}, fmt.Errorf("ffprobe 检测失败: %w", err)
	}
	var parsed struct {
		Format struct {
			FormatName string `json:"format_name"`
			Duration   string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			AvgFrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return Report{}, err
	}
	dur, _ := strconv.ParseFloat(parsed.Format.Duration, 64)
	rep := Report{
		Filename:    displayName,
		DurationSec: dur,
		SizeBytes:   info.Size(),
		FormatName:  parsed.Format.FormatName,
	}
	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if rep.VideoCodec == "" {
				rep.VideoCodec = st.CodecName
				rep.Width = st.Width
				rep.Height = st.Height
				rep.FPS = parseRatio(st.AvgFrameRate)
			}
		case "audio":
			rep.HasAudio = true
			if rep.AudioCodec == "" {
				rep.AudioCodec = st.CodecName
			}
		}
	}
	return rep, nil
}

func parseRatio(s string) float64 {
	parts := strings.Split(strings.TrimSpace(s), "/")
	if len(parts) != 2 {
		v, _ := strconv.ParseFloat(s, 64)
		return v
	}
	num, err1 := strconv.ParseFloat(parts[0], 64)
	den, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil || den == 0 {
		return 0
	}
	return num / den
}
