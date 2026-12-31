// M077 回归测试：站点地图生成失败等内部错误不得把原始错误信息返回客户端。
package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAuditM077FailInternalHidesErrorMessage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	failInternal(c, http.StatusInternalServerError, errors.New("xml: internal detail secret"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "internal detail secret") {
		t.Fatalf("internal error leaked: %s", body)
	}
	if !strings.Contains(body, internalErrorMessage) {
		t.Fatalf("response missing generic message: %s", body)
	}
}
