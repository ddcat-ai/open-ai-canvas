package handler

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/service"
)

var comparisonDownloadID = regexp.MustCompile("^[a-f0-9]{32}$")

// Attachment form submissions cannot set the expected-user header. Check the
// matching form field against the session before opening either private file.
func videoComparisonDownload(svc *service.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		id, native := c.GetQuery("downloadId")
		if native {
			if !comparisonDownloadID.MatchString(id) {
				fail(c, http.StatusBadRequest, errors.New("下载标识无效，请重试"))
				return
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
			if c.GetHeader("Sec-Fetch-Site") == "cross-site" || c.ContentType() != "application/x-www-form-urlencoded" || c.PostForm("expectedUser") != user.ID {
				failService(c, service.Forbidden("账号已切换，请重新加载后重试"))
				return
			}
		}
		controller := http.NewResponseController(c.Writer)
		err = svc.StreamVideoReplicationComparison(c.Request.Context(), user.ID, c.Param("id"), c.Param("outputId"), func(name string) io.Writer {
			c.Header("Content-Disposition", comparisonAttachment(name))
			c.Header("Content-Type", "video/mp4")
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("X-Accel-Buffering", "no")
			if native {
				// A short-lived, non-secret signal for this tab's download only.
				secure := c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https")
				http.SetCookie(c.Writer, &http.Cookie{Name: "comparison_" + id, Value: "1", Path: "/", Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: 60})
			}
			return &comparisonHTTPWriter{dst: c.Writer, controller: controller}
		})
		if err == nil {
			return
		}
		if c.Writer.Written() {
			// Reset a truncated transfer. A normal return would make the
			// browser report a partially encoded MP4 as a complete download.
			abortComparisonTransfer(controller)
		}
		failService(c, err)
	}
}

func comparisonAttachment(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("\\/:*?\"<>|", r) {
			return '-'
		}
		return r
	}, name)
	return mime.FormatMediaType("attachment", map[string]string{"filename": name})
}

type comparisonHTTPWriter struct {
	dst        io.Writer
	controller *http.ResponseController
	nextFlush  time.Time
}

func (w *comparisonHTTPWriter) Write(p []byte) (int, error) {
	now := time.Now()
	flush := !now.Before(w.nextFlush)
	if flush {
		// Bound time spent on a stalled client, keeping the export slot available.
		_ = w.controller.SetWriteDeadline(now.Add(30 * time.Second))
	}
	n, err := w.dst.Write(p)
	if err == nil && flush {
		err = w.controller.Flush()
		w.nextFlush = now.Add(100 * time.Millisecond)
	}
	return n, err
}

// Gin treats http.ErrAbortHandler as an already broken pipe. Force the
// transport to stop writing before Gin can finish the last chunk normally.
func abortComparisonTransfer(controller *http.ResponseController) {
	_ = controller.SetWriteDeadline(time.Now().Add(-time.Second))
	panic(http.ErrAbortHandler)
}
