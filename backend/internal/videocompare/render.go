// Package videocompare renders a local, side-by-side comparison without changing either source.
package videocompare

import (
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strings"
)

type Media struct {
	Width, Height int
	DurationMs    int64
	HasAudio      bool
}

type Options struct {
	Reference, Generated Media
	StartMs, EndMs       int64
}

// Args keeps the generated duration, freezes a shorter reference's last frame,
// and uses one soundtrack: generated audio first, reference audio otherwise.
func Args(reference, generated, output string, o Options) ([]string, error) {
	return renderArgs(reference, generated, output, o, false)
}

// Fit each decoded stream by its display aspect ratio. FFmpeg's older
// force_original_aspect_ratio fits coded dimensions and leaves SAR for the
// player to apply. Both halves of a single MP4 must instead use square pixels.
// Round to even chroma dimensions and keep the existing comparison canvas.
func comparisonFit(w, h int) string {
	const dar = "if(gt(sar,0),dar,iw/ih)"
	return fmt.Sprintf("setpts=PTS-STARTPTS,fps=30,"+
		"scale=w='max(2,2*round(min(%d,%d*%s)/2))':h='max(2,2*round(min(%d,%d/%s)/2))',"+
		"setsar=1,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,format=yuv420p",
		w, h, dar, h, w, dar, w, h)
}

func renderArgs(reference, generated, output string, o Options, stream bool) ([]string, error) {
	if o.Generated.Width <= 0 || o.Generated.Height <= 0 || o.Reference.DurationMs <= 0 || o.Generated.DurationMs <= 0 || o.Generated.DurationMs > 120100 {
		return nil, fmt.Errorf("对比视频仅支持 120 秒以内的有效成片")
	}
	end := o.Reference.DurationMs
	if o.EndMs > 0 {
		end = min(end, o.EndMs)
	}
	if o.StartMs < 0 || o.StartMs >= end {
		return nil, fmt.Errorf("原视频裁剪区间无效")
	}
	scale := math.Min(960/float64(o.Generated.Width), 720/float64(o.Generated.Height))
	w := max(2, int(float64(o.Generated.Width)*scale)/2*2)
	h := max(2, int(float64(o.Generated.Height)*scale)/2*2)
	seconds := fmt.Sprintf("%.3f", float64(o.Generated.DurationMs)/1000)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-threads", "2",
		"-ss", fmt.Sprintf("%.3f", float64(o.StartMs)/1000), "-t", fmt.Sprintf("%.3f", float64(end-o.StartMs)/1000), "-i", reference,
		"-threads", "2", "-i", generated, "-filter_complex_threads", "1"}
	fit := comparisonFit(w, h)
	filters := []string{fmt.Sprintf("[0:v:0]%s,tpad=stop_mode=clone:stop_duration=%s[left]", fit, seconds),
		fmt.Sprintf("[1:v:0]%s[right]", fit), "[left][right]hstack=inputs=2:shortest=1[v]"}
	audio := -1
	if o.Generated.HasAudio {
		audio = 1
	} else if o.Reference.HasAudio {
		audio = 0
	}
	if audio >= 0 {
		filters = append(filters, fmt.Sprintf("[%d:a:0]asetpts=PTS-STARTPTS,aresample=48000,apad[a]", audio))
	}
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]")
	if audio >= 0 {
		args = append(args, "-map", "[a]", "-c:a", "aac", "-b:a", "160k")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-t", seconds, "-c:v", "libx264", "-threads", "2", "-preset", "veryfast", "-pix_fmt", "yuv420p")
	if stream {
		// Short closed GOPs yield independently decodable fragments without a seekable output.
		return append(args, "-crf", "23", "-maxrate", "4500k", "-bufsize", "4500k", "-tune", "zerolatency", "-g", "30", "-sc_threshold", "0", "-movflags", "+frag_keyframe+empty_moov+default_base_moof", "-flush_packets", "1", "-f", "mp4", "pipe:1"), nil
	}
	return append(args, "-crf", "20", "-movflags", "+faststart", output), nil
}

func Render(ctx context.Context, binary, reference, generated, output string, options Options) error {
	args, err := Args(reference, generated, output, options)
	if err != nil {
		return err
	}
	if data, err := exec.CommandContext(ctx, binary, args...).CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("对比视频合成超时或已取消，请稍后重试: %w", ctx.Err())
		}
		// The caller logs diagnostics; media paths and FFmpeg internals are not user copy.
		return fmt.Errorf("对比视频合成失败: %w (%s)", err, strings.TrimSpace(string(data)))
	}
	return nil
}

// Stream sends fragmented H.264/AAC MP4 in bounded chunks. Copy on the calling
// goroutine so the HTTP writer is never used after this call returns.
func Stream(ctx context.Context, binary, reference, generated string, dst io.Writer, options Options) error {
	args, err := renderArgs(reference, generated, "", options, true)
	if err != nil {
		return err
	}
	if dst == nil {
		return io.ErrClosedPipe
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(child, binary, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	// If the writer panics or fails, reap FFmpeg even if it would block on the pipe.
	defer func() {
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	n, copyErr := io.Copy(dst, stdout)
	if copyErr != nil {
		cancel()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if copyErr != nil {
		return copyErr
	}
	if err != nil {
		return fmt.Errorf("对比视频流合成失败: %w", err)
	}
	if n == 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}
