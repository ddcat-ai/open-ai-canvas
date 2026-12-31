package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// decodeStrictJSON 按上限读取请求体，拒绝未知字段和多个拼接的 JSON 对象。
func decodeStrictJSON(c *gin.Context, dest any, maxBytes int64) error {
	if maxBytes > 0 {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("请求必须只包含一个 JSON 对象")
	}
	return nil
}

// failBind 统一请求体解析失败的响应。解码错误会带上 Go 结构体字段名和类型，
// 不能直接作为 msg 回显给客户端。
func failBind(c *gin.Context, err error) {
	logHandlerError(c, http.StatusBadRequest, err)
	writeFailure(c, http.StatusBadRequest, http.StatusBadRequest, service.ReasonForStatus(http.StatusBadRequest), "请求参数格式无效")
}
