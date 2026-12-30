package handler

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// parseLimitQuery 解析可选的 limit 查询参数。显式传入非法值必须报错，
// 不能静默回退到默认值，否则客户端无法发现自己的分页协议错误。
func parseLimitQuery(c *gin.Context, defaultValue, maxValue int) (int, error) {
	raw, present := c.GetQuery("limit")
	if !present {
		return defaultValue, nil
	}
	limit, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || limit < 1 || limit > maxValue {
		return 0, errors.New("limit 必须是 1–" + strconv.Itoa(maxValue) + " 之间的整数")
	}
	return limit, nil
}
