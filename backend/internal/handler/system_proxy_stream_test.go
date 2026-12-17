package handler

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

func TestSystemProxyEventStreamFlushesBeforeUpstreamCompletes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-release
		_, _ = io.WriteString(w, "data: second\n\n")
	}))
	defer upstream.Close()

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Get(upstream.URL)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		context, _ := gin.CreateTestContext(w)
		context.Request = r
		_, _ = streamSystemProxyResponse(context, resp, 1<<20)
	}))
	defer proxy.Close()

	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get(proxy.URL)
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	if response.Header.Get("X-Accel-Buffering") != "no" {
		close(release)
		_ = response.Body.Close()
		t.Fatalf("X-Accel-Buffering = %q", response.Header.Get("X-Accel-Buffering"))
	}
	line, err := bufio.NewReader(response.Body).ReadString('\n')
	if err != nil {
		close(release)
		_ = response.Body.Close()
		t.Fatal(err)
	}
	if line != "data: first\n" {
		close(release)
		_ = response.Body.Close()
		t.Fatalf("first streamed line = %q", line)
	}
	close(release)
	_ = response.Body.Close()
}

func TestSystemProxyEventStreamEnforcesResponseLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(http.MethodPost, "/api/ai/system/channel/responses", nil)
	upstream := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: too large\n\n")),
	}

	captured, err := streamSystemProxyResponse(context, upstream, 4)
	if !errors.Is(err, errSystemProxyResponseTooLarge) {
		t.Fatalf("error = %v", err)
	}
	if len(captured) != 0 || response.Body.Len() != 0 {
		t.Fatalf("captured = %q, response = %q", captured, response.Body.String())
	}
}

// brokenUpstreamBody 模拟上游在吐出一段内容后断开连接。
type brokenUpstreamBody struct {
	chunk string
	err   error
	sent  bool
}

func (b *brokenUpstreamBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, b.chunk), nil
	}
	return 0, b.err
}

func (b *brokenUpstreamBody) Close() error { return nil }

// brokenClientWriter 模拟客户端断开：写回响应失败。
type brokenClientWriter struct {
	gin.ResponseWriter
}

func (w *brokenClientWriter) Write([]byte) (int, error) {
	return 0, errors.New("客户端连接已断开")
}

// systemProxyBillingFixture 构造只迁移计费订单表的 service，用纯 Go 的 sqlite 驱动。
func systemProxyBillingFixture(t *testing.T) (*service.Service, *gorm.DB) {
	t.Helper()
	dir := t.TempDir()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "-") + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := db.AutoMigrate(&model.BillingOrder{}); err != nil {
		t.Fatalf("迁移测试表失败：%v", err)
	}
	svc := service.New(repository.New(db), dir)
	t.Cleanup(func() {
		svc.Close()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return svc, db
}

// TestSystemProxyUncertainReasonCodes 断言系统渠道失败给出可区分的机器可读原因码，
// 并且不确定的计费订单仍然留在待核对态：只区分原因，不改终态。
func TestSystemProxyUncertainReasonCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 流式路径：上游中途断开 —— 上游侧真的不确定。
	upstream := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       &brokenUpstreamBody{chunk: "data: first\n\n", err: errors.New("upstream reset")},
	}
	upstreamContext, _ := gin.CreateTestContext(httptest.NewRecorder())
	upstreamContext.Request = httptest.NewRequest(http.MethodPost, "/api/ai/system/channel-1/responses", nil)
	_, upstreamErr := streamSystemProxyResponse(upstreamContext, upstream, 1<<20)
	if !errors.Is(upstreamErr, errSystemProxyUpstreamReadFailed) {
		t.Fatalf("上游读失败必须可区分：err=%v", upstreamErr)
	}
	upstreamNote := systemProxyReadFailureNote(upstreamErr)

	// 流式路径：写回客户端失败 —— 宿主侧问题，原因码必须与上游读失败不同。
	writeContext, _ := gin.CreateTestContext(httptest.NewRecorder())
	writeContext.Request = httptest.NewRequest(http.MethodPost, "/api/ai/system/channel-1/responses", nil)
	writeContext.Writer = &brokenClientWriter{ResponseWriter: writeContext.Writer}
	writeUpstream := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader("data: first\n\n")),
	}
	_, writeErr := streamSystemProxyResponse(writeContext, writeUpstream, 1<<20)
	if !errors.Is(writeErr, errSystemProxyClientWriteFailed) {
		t.Fatalf("客户端写失败必须可区分：err=%v", writeErr)
	}
	writeNote := systemProxyReadFailureNote(writeErr)

	// 非流式路径：响应体超过上限。
	largeNote := systemProxyResponseTooLargeNote()

	if upstreamNote == writeNote || upstreamNote == largeNote || writeNote == largeNote {
		t.Fatalf("不同失败必须给出不同原因码：upstream=%q write=%q large=%q", upstreamNote, writeNote, largeNote)
	}
	if !strings.Contains(upstreamNote, systemProxyReasonUpstreamRead) {
		t.Fatalf("上游读失败缺少原因码：%q", upstreamNote)
	}
	if !strings.Contains(writeNote, systemProxyReasonClientWrite) {
		t.Fatalf("客户端写失败缺少原因码：%q", writeNote)
	}
	if !strings.Contains(largeNote, systemProxyReasonResponseTooLarge) {
		t.Fatalf("超限缺少原因码：%q", largeNote)
	}

	// 两笔计费订单：一条走流式读失败、一条走非流式超限。
	// 两笔都必须留在待核对态，只是原因码可区分。
	svc, db := systemProxyBillingFixture(t)
	streamedOrder := "order-streamed"
	plainOrder := "order-plain"
	for _, id := range []string{streamedOrder, plainOrder} {
		order := model.BillingOrder{ID: id, UserID: "user-1", IdempotencyKey: id, Status: model.BillingStatusRunning}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("写入计费订单失败：%v", err)
		}
	}
	if err := svc.MarkBillingUncertain(streamedOrder, upstreamNote); err != nil {
		t.Fatalf("标记待核对失败：%v", err)
	}
	if err := svc.MarkBillingUncertain(plainOrder, largeNote); err != nil {
		t.Fatalf("标记待核对失败：%v", err)
	}
	orders := map[string]model.BillingOrder{}
	for _, id := range []string{streamedOrder, plainOrder} {
		var order model.BillingOrder
		if err := db.First(&order, "id = ?", id).Error; err != nil {
			t.Fatalf("读取计费订单失败：%v", err)
		}
		if order.Status != model.BillingStatusUncertain {
			t.Fatalf("不确定的订单必须留在待核对态：%+v", order)
		}
		orders[id] = order
	}
	if !strings.Contains(orders[streamedOrder].Error, systemProxyReasonUpstreamRead) {
		t.Fatalf("流式订单缺少原因码：%q", orders[streamedOrder].Error)
	}
	if !strings.Contains(orders[plainOrder].Error, systemProxyReasonResponseTooLarge) {
		t.Fatalf("非流式订单缺少原因码：%q", orders[plainOrder].Error)
	}
	if orders[streamedOrder].Error == orders[plainOrder].Error {
		t.Fatalf("两笔订单的原因码必须可区分：%q", orders[streamedOrder].Error)
	}
}
