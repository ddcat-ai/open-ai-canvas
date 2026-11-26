package handler

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

func TestPlazaMediaPlaybackDurationAndSeek(t *testing.T) {
	encoder, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("需要 ffmpeg 生成真实测试视频")
	}
	probe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("需要 ffprobe 检查视频时长")
	}
	dataDir := t.TempDir()
	for _, dir := range []string{"resources", "playback"} {
		if err = os.Mkdir(filepath.Join(dataDir, dir), 0750); err != nil {
			t.Fatal(err)
		}
	}
	original := filepath.Join(dataDir, "resources", "original.mp4")
	if out, e := exec.Command(encoder, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=10:duration=2", "-c:v", "libx264", "-g", "10", "-movflags", "+faststart", original).CombinedOutput(); e != nil {
		t.Fatalf("生成视频: %s %v", out, e)
	}
	compat := filepath.Join(dataDir, "playback", "compatible.mp4")
	if out, e := exec.Command(encoder, "-v", "error", "-i", original, "-vf", "hflip", "-c:v", "libx264", "-movflags", "+faststart", compat).CombinedOutput(); e != nil {
		t.Fatalf("生成播放副本: %s %v", out, e)
	}
	db, err := gorm.Open(sqlite.Open(filepath.Join(dataDir, "range.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&model.Resource{}, &model.PlazaWork{}); err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "film", UserID: "creator", Provider: "local", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", ObjectKey: "original.mp4", Size: file.Size(), DurationMs: 2000}
	work := model.PlazaWork{ID: "film-post", SubmitterID: "creator", Status: "published", MediaResourceID: resource.ID, MediaType: "video"}
	if err = db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&work).Error; err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	RegisterPlazaMediaRoutes(router.Group("/api"), service.New(repository.New(db), dataDir))
	server := httptest.NewServer(router)
	defer server.Close()
	path := "/api/plaza/works/film-post/media/media"
	for _, variant := range []struct{ name, path string }{{"original", original}, {"playback", compat}} {
		t.Run(variant.name, func(t *testing.T) {
			if variant.name == "playback" {
				if err := db.Model(&resource).Updates(map[string]any{"playback_status": model.PlaybackStatusReady, "playback_object_key": "compatible.mp4"}).Error; err != nil {
					t.Fatal(err)
				}
			}
			fileBytes, err := os.ReadFile(variant.path)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.Header.Set("Range", "bytes=48-99")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != 206 || response.Header().Get("Content-Range") != fmt.Sprintf("bytes 48-99/%d", len(fileBytes)) || !bytes.Equal(response.Body.Bytes(), fileBytes[48:100]) {
				t.Fatalf("错误媒体或 seek 响应: %d %v", response.Code, response.Header())
			}
			out, err := exec.Command(probe, "-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", server.URL+path).CombinedOutput()
			duration, parseErr := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
			if err != nil || parseErr != nil || duration != 2 {
				t.Fatalf("HTTP 视频时长: %q %v", out, err)
			}
			out, err = exec.Command(encoder, "-v", "error", "-ss", "1.2", "-i", server.URL+path, "-frames:v", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1").Output()
			if err != nil || len(out) != 64*64*3 {
				t.Fatalf("HTTP 定位后首帧: %d bytes %v", len(out), err)
			}
		})
	}
}
