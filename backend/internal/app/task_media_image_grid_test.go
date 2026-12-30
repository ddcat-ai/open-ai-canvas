package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func buildTextured2x2GridPNG(t *testing.T) []byte {
	t.Helper()
	bounds := image.Rect(0, 0, 320, 320)
	picture := image.NewNRGBA(bounds)
	draw.Draw(picture, bounds, image.NewUniform(color.Black), image.Point{}, draw.Src)
	palettes := [][3]float64{{165, 55, 42}, {40, 148, 108}, {52, 66, 174}, {170, 130, 40}}
	for row := 0; row < 2; row++ {
		for col := 0; col < 2; col++ {
			scene := row*2 + col
			base := palettes[scene]
			x0, x1 := col*160, (col+1)*160
			y0, y1 := row*160, (row+1)*160
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					wave := 12*math.Sin(float64(x+scene*17)/15) + 10*math.Cos(float64(y-scene*11)/19)
					ridge := 6 * math.Sin(float64(x+y+scene*29)/8)
					picture.SetNRGBA(x, y, color.NRGBA{uint8(base[0] + wave), uint8(base[1] + wave/2 + ridge), uint8(base[2] + wave/3 - ridge), 255})
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildContinuousSingleScenePNG(t *testing.T) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, 320, 320))
	for y := 0; y < 320; y++ {
		for x := 0; x < 320; x++ {
			shade := float64(x)/10 + 8*math.Sin(float64(y)/28)
			picture.SetNRGBA(x, y, color.NRGBA{uint8(120 + shade), uint8(135 + shade), uint8(150 + shade), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRecoverProtocolMediaSplitsDeclaredGridAndRetainsSource(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	s, db := newMediaRecoveryTestService(t)
	gridBytes := buildTextured2x2GridPNG(t)
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(gridBytes)
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL}
	task := seedMediaTask(t, db, config)
	ctx := context.WithValue(withProviderAnalytics(context.Background(), s, *task), mediaExecutionTaskKey{}, *task)

	ref := protocol.MediaReference{
		URL:      "/grid.png",
		Role:     "grid",
		Metadata: map[string]any{"imageGrid": map[string]any{"mode": "detect-panels"}, "secretToken": "must-be-dropped"},
	}
	result, handled, err := recoverProtocolMedia(ctx, config, "image", []protocol.MediaReference{ref})
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	if downloads.Load() != 1 {
		t.Fatalf("downloads = %d, want 1", downloads.Load())
	}
	images, ok := result["images"].([]interface{})
	if !ok || len(images) != 4 {
		t.Fatalf("expected 4 split tiles, got %+v", result["images"])
	}
	sources, ok := result["sourceImages"].([]interface{})
	if !ok || len(sources) != 1 {
		t.Fatalf("expected 1 retained source grid, got %+v", result["sourceImages"])
	}
	sourceMap := sources[0].(map[string]any)
	sourceResID := sourceMap["resourceId"].(string)
	if sourceResID == "" {
		t.Fatal("missing retained source resourceId")
	}
	for i, raw := range images {
		tile := raw.(map[string]interface{})
		if tile["width"] != 160 || tile["height"] != 160 {
			t.Fatalf("tile %d size = %vx%v, want 160x160", i, tile["width"], tile["height"])
		}
		meta := tile["metadata"].(map[string]any)
		if _, leaked := meta["secretToken"]; leaked {
			t.Fatalf("arbitrary metadata leaked into tile %d: %+v", i, meta)
		}
		gridMeta := meta["imageGrid"].(map[string]any)
		if gridMeta["status"] != "tile" || gridMeta["rows"] != 2 || gridMeta["columns"] != 2 || gridMeta["index"] != i {
			t.Fatalf("tile %d grid metadata = %+v", i, gridMeta)
		}
		sourceMeta := meta["sourceGrid"].(map[string]any)
		if sourceMeta["resourceId"] != sourceResID {
			t.Fatalf("tile %d sourceGrid = %+v, want %s", i, sourceMeta, sourceResID)
		}
	}

	// Simulate worker restart after temp files are purged: resuming from checkpoint must
	// restore tiles from the retained negative-ordinal source without hitting the CDN again.
	latest, err := s.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := s.decodeMediaCheckpoint(latest)
	if err != nil {
		t.Fatal(err)
	}
	if len(checkpoint.SourceImages) != 1 {
		t.Fatalf("checkpoint sourceImages = %d", len(checkpoint.SourceImages))
	}
	if path := s.mediaTempPath(checkpoint.SourceImages[0].TempName); path != "" {
		_ = os.Remove(path)
	}
	checkpoint.SourceImages[0].TempName = ""
	tileItem := checkpoint.Items[0]
	tileItem.TempName = ""
	var cache *mediaImageGridCache
	if err := s.stageTaskImageGridTile(ctx, latest, checkpoint, &tileItem, &cache); err != nil {
		t.Fatalf("stageTaskImageGridTile after temp purge failed: %v", err)
	}
	if tileItem.TempName == "" || !s.mediaTempExists(tileItem.TempName) {
		t.Fatalf("expected restored tile temp file, got %q", tileItem.TempName)
	}
	if downloads.Load() != 1 {
		t.Fatalf("tile staging must not re-download from CDN, downloads=%d", downloads.Load())
	}
}

func TestRecoverProtocolMediaPreservesUnresolvedGridWithNotice(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	s, db := newMediaRecoveryTestService(t)
	singleBytes := buildContinuousSingleScenePNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(singleBytes)
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL}
	task := seedMediaTask(t, db, config)
	ctx := context.WithValue(withProviderAnalytics(context.Background(), s, *task), mediaExecutionTaskKey{}, *task)

	ref := protocol.MediaReference{
		URL:      "/single.png",
		Role:     "grid",
		Metadata: map[string]any{"imageGrid": map[string]any{"mode": "detect-panels"}},
	}
	result, handled, err := recoverProtocolMedia(ctx, config, "image", []protocol.MediaReference{ref})
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	images := result["images"].([]interface{})
	if len(images) != 1 {
		t.Fatalf("unresolved grid must remain unsplit, got %d images", len(images))
	}
	if _, hasSources := result["sourceImages"]; hasSources {
		t.Fatalf("unresolved grid should not populate sourceImages: %+v", result["sourceImages"])
	}
	first := images[0].(map[string]interface{})
	gridMeta := first["metadata"].(map[string]any)["imageGrid"].(map[string]any)
	if gridMeta["status"] != "not-detected" || gridMeta["notice"] != unresolvedImageGridNotice {
		t.Fatalf("unexpected unresolved grid metadata: %+v", gridMeta)
	}
	var logs []model.TaskLog
	if err := db.Find(&logs, "task_id = ?", task.ID).Error; err != nil {
		t.Fatal(err)
	}
	foundNotice := false
	for _, entry := range logs {
		if entry.Level == "warn" && entry.Message == unresolvedImageGridNotice {
			foundNotice = true
			break
		}
	}
	if !foundNotice {
		t.Fatalf("expected warn task log with unresolved grid notice, got %+v", logs)
	}
}

func TestRecoverProtocolMediaIgnoresGridWithoutDetectPanelsIntent(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	s, db := newMediaRecoveryTestService(t)
	gridBytes := buildTextured2x2GridPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(gridBytes)
	}))
	defer server.Close()

	config := providerConfig{BaseURL: server.URL}
	task := seedMediaTask(t, db, config)
	ctx := context.WithValue(withProviderAnalytics(context.Background(), s, *task), mediaExecutionTaskKey{}, *task)

	result, handled, err := recoverProtocolMedia(ctx, config, "image", []protocol.MediaReference{{URL: "/grid.png"}})
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	images := result["images"].([]interface{})
	if len(images) != 1 {
		t.Fatalf("image without detect-panels intent must stay unsplit, got %d", len(images))
	}
}
