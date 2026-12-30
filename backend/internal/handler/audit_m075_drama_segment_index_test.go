// M075 回归测试：剧情段序号校验统一走 dramaSegmentIndex，错误消息保持一致。
package handler

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAuditM075DramaSegmentIndex(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		raw      string
		wantOK   bool
		wantVal  int
		wantText string
	}{
		{"3", true, 3, ""},
		{"0", true, 0, ""},
		{"abc", false, 0, "剧情段序号无效"},
		{"-1", false, 0, "剧情段序号无效"},
		{"", false, 0, "剧情段序号无效"},
	}
	for _, tc := range cases {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Params = gin.Params{{Key: "index", Value: tc.raw}}
		got, err := dramaSegmentIndex(c)
		if tc.wantOK {
			if err != nil || got != tc.wantVal {
				t.Fatalf("index %q: got (%d, %v), want (%d, nil)", tc.raw, got, err, tc.wantVal)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.wantText) {
			t.Fatalf("index %q: got (%d, %v), want error containing %q", tc.raw, got, err, tc.wantText)
		}
	}
}
