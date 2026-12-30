package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

const maxAudioTranscriptionRequestBytes = service.MaxAudioTranscriptionBytes + (2 << 20)

// RegisterAudioTranscriptionRoutes 注册语音输入转文字状态查询与上传转写接口。
func RegisterAudioTranscriptionRoutes(r *gin.RouterGroup, svc *service.Service) {
	r.GET("/audio/transcriptions/status", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		status, err := svc.AudioTranscriptionStatus(user)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, status)
	})

	r.POST("/audio/transcriptions", func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		// 通过按用户限流与 20 MB 体积上限控制上游负载；是否扣积分由后台渠道模型价格档决定（0 积分免费，>0 按次或按秒计费）。
		if !enforceRateLimit(c, "audio-transcriptions:"+user.ID, 20, time.Minute) {
			return
		}

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAudioTranscriptionRequestBytes)
		if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				fail(c, http.StatusRequestEntityTooLarge, errors.New("音频文件过大，请控制在 20 MB 以内"))
				return
			}
			fail(c, http.StatusBadRequest, errors.New("请以 multipart/form-data 格式上传音频文件"))
			return
		}
		if c.Request.MultipartForm != nil {
			defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
		}

		file, header, err := c.Request.FormFile("file")
		if err != nil {
			fail(c, http.StatusBadRequest, errors.New("缺少音频文件字段 file"))
			return
		}
		defer file.Close()

		data, err := io.ReadAll(io.LimitReader(file, service.MaxAudioTranscriptionBytes+1))
		if err != nil {
			fail(c, http.StatusBadRequest, errors.New("读取上传音频失败"))
			return
		}
		if len(data) == 0 {
			fail(c, http.StatusBadRequest, errors.New("上传的音频内容为空"))
			return
		}
		if len(data) > service.MaxAudioTranscriptionBytes {
			fail(c, http.StatusRequestEntityTooLarge, errors.New("音频文件过大，请控制在 20 MB 以内"))
			return
		}

		contentType := strings.TrimSpace(header.Header.Get("Content-Type"))
		result, err := svc.TranscribeAudio(c.Request.Context(), user, service.AudioTranscriptionRequest{
			Data:        data,
			Filename:    header.Filename,
			ContentType: contentType,
			Language:    strings.TrimSpace(c.PostForm("language")),
			Prompt:      strings.TrimSpace(c.PostForm("prompt")),
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
}
