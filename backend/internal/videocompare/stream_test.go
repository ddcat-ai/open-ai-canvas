package videocompare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

type writeFunc func([]byte) (int, error)

func (f writeFunc) Write(p []byte) (int, error) { return f(p) }

func TestStreamFragmentedMP4(t *testing.T) {
	for _, binary := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip(binary)
		}
	}
	dir := t.TempDir()
	left, right, out := filepath.Join(dir, "left.mp4"), filepath.Join(dir, "right.mp4"), filepath.Join(dir, "out.mp4")
	ffmpeg(t, "-f", "lavfi", "-i", "color=c=red:s=360x640:r=30:d=1", "-f", "lavfi", "-i", "color=c=blue:s=360x640:r=30:d=1", "-f", "lavfi", "-i", "sine=f=440:d=2", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-map", "2:a", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", left)
	ffmpeg(t, "-f", "lavfi", "-i", "color=c=green:s=360x640:r=30:d=3", "-c:v", "libx264", "-pix_fmt", "yuv420p", right)
	options := Options{Reference: Media{Width: 360, Height: 640, DurationMs: 2000, HasAudio: true}, Generated: Media{Width: 360, Height: 640, DurationMs: 3000}}
	var dst bytes.Buffer
	started := time.Now()
	var first, firstFragment time.Duration
	sink := writeFunc(func(p []byte) (int, error) {
		if dst.Len() == 0 {
			first = time.Since(started)
		}
		n, err := dst.Write(p)
		if firstFragment == 0 && bytes.Contains(dst.Bytes(), []byte("mdat")) {
			firstFragment = time.Since(started)
		}
		return n, err
	})
	if err := Stream(context.Background(), "ffmpeg", left, right, sink, options); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	t.Logf("3s ffmpeg first=%v first media fragment=%v complete=%v bytes=%d", first, firstFragment, elapsed, dst.Len())
	if first <= 0 || firstFragment <= 0 || firstFragment >= elapsed || bytes.Count(dst.Bytes(), []byte("moof")) < 3 || !bytes.Contains(dst.Bytes(), []byte("ftyp")) {
		t.Fatal("missing fragments")
	}
	if err := os.WriteFile(out, dst.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,width,height,pix_fmt:format=duration", "-of", "json", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	var probe struct {
		Streams []struct {
			Codec         string `json:"codec_name"`
			Width, Height int
			Format        string `json:"pix_fmt"`
		}
		Format struct{ Duration string }
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatal(err)
	}
	seconds, _ := strconv.ParseFloat(probe.Format.Duration, 64)
	if len(probe.Streams) != 2 || probe.Streams[0].Width != 808 || probe.Streams[0].Height != 720 || probe.Streams[0].Codec != "h264" || probe.Streams[0].Format != "yuv420p" || probe.Streams[1].Codec != "aac" || seconds < 2.97 || seconds > 3.08 {
		t.Fatalf("ffprobe: %s", data)
	}
	// Decode all frames at 16x8 to check the first and last actual frame, not a timestamp guess.
	pixels := ffmpeg(t, "-i", out, "-vf", "scale=16:8:flags=neighbor,format=rgb24", "-fps_mode", "passthrough", "-f", "rawvideo", "pipe:1")
	const size = 16 * 8 * 3
	if len(pixels) != 90*size {
		t.Fatalf("expected 90 frames, got %d bytes", len(pixels))
	}
	sample := func(frame []byte) []byte {
		l, r := (16*4+4)*3, (16*4+12)*3
		return append(append([]byte{}, frame[l:l+3]...), frame[r:r+3]...)
	}
	a, b := sample(pixels[:size]), sample(pixels[len(pixels)-size:])
	if a[0] < 150 || a[2] > 50 || b[2] < 150 || b[0] > 50 || a[4] < 80 || b[4] < 80 {
		t.Fatalf("first %v last %v", a, b)
	}
	t.Logf("decoded first=%v last=%v duration=%v", a, b, seconds)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := Stream(ctx, "ffmpeg", left, right, writeFunc(func(p []byte) (int, error) { return 0, io.ErrClosedPipe }), options); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("failed write: %v", err)
	}
	if err := Stream(ctx, "ffmpeg", left, right, writeFunc(func(p []byte) (int, error) { cancel(); return len(p), nil }), options); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
