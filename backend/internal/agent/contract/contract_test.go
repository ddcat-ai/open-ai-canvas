package contract

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

// fakeAdapter 是只用于编译期断言与兜底语义的假 adapter，声明契约版本 1。
// 它不碰数据库、不碰真实 runtime。
type fakeAdapter struct{}

// 编译期断言：fakeAdapter 满足 Adapter。
var _ Adapter = fakeAdapter{}

func (fakeAdapter) Name() string { return "fake" }

func (fakeAdapter) ContractVersion() int { return ContractVersion }

func (fakeAdapter) Project(raw json.RawMessage) (Event, bool) {
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return Event{}, false
	}
	switch EventKind(probe.Type) {
	case EventMessageStart, EventMessageDelta, EventMessageEnd:
		return Event{Kind: EventKind(probe.Type), Payload: raw}, true
	default:
		return Event{}, false
	}
}

// 1. 事件词表完整性：治理层 8 类 + 协议层 3 类 + approval_wait 共 12 个 kind，
// 逐一断言常量值。用切片比对，任何一处漏改（改名 / 改值 / 增删）都会失败。
func TestContractEventKindVocabulary(t *testing.T) {
	got := []EventKind{
		EventMessageStart,
		EventMessageDelta,
		EventMessageEnd,
		EventSessionSnapshot,
		EventToolValidationFailed,
		EventCompactionStart,
		EventCompactionEnd,
		EventError,
		EventSettled,
		EventRuntimeError,
		EventBridgeError,
		EventApprovalWait,
	}
	want := []string{
		"message_start",
		"message_delta",
		"message_end",
		"session_snapshot",
		"tool_validation_failed",
		"compaction_start",
		"compaction_end",
		"error",
		"settled",
		"runtime_error",
		"bridge_error",
		"approval_wait",
	}
	if len(got) != 12 {
		t.Fatalf("event kind count = %d, want 12 (治理层 8 + 协议层 3 + approval_wait)", len(got))
	}
	if len(got) != len(want) {
		t.Fatalf("got %d kinds, want %d expected values", len(got), len(want))
	}
	seen := make(map[EventKind]bool, len(got))
	for i, kind := range got {
		if string(kind) != want[i] {
			t.Errorf("kind[%d] = %q, want %q", i, kind, want[i])
		}
		if seen[kind] {
			t.Errorf("kind %q declared twice", kind)
		}
		seen[kind] = true
	}
}

// 2. Event 的 JSON 往返：kind 与 payload 保真；Payload 为空时 omitempty 生效。
func TestContractEventJSONRoundTrip(t *testing.T) {
	original := Event{
		Kind:    EventToolValidationFailed,
		Message: "tool rejected",
		Payload: json.RawMessage(`{"tool":"shell","reason":"denied"}`),
	}
	body, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("json.Marshal(Event) error = %v", err)
	}
	var decoded Event
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(Event) error = %v", err)
	}
	if decoded.Kind != original.Kind {
		t.Errorf("round-trip Kind = %q, want %q", decoded.Kind, original.Kind)
	}
	if decoded.Message != original.Message {
		t.Errorf("round-trip Message = %q, want %q", decoded.Message, original.Message)
	}
	if string(decoded.Payload) != string(original.Payload) {
		t.Errorf("round-trip Payload = %s, want %s", decoded.Payload, original.Payload)
	}
	var payload map[string]string
	if err := json.Unmarshal(decoded.Payload, &payload); err != nil {
		t.Fatalf("decode round-tripped payload: %v", err)
	}
	if payload["tool"] != "shell" || payload["reason"] != "denied" {
		t.Errorf("round-tripped payload = %v, want tool=shell reason=denied", payload)
	}

	// Payload / Message 为空时 omitempty 生效，只留 kind。
	bare, err := json.Marshal(Event{Kind: EventSettled})
	if err != nil {
		t.Fatalf("json.Marshal(bare Event) error = %v", err)
	}
	if string(bare) != `{"event":"settled"}` {
		t.Errorf("bare Event JSON = %s, want %s", bare, `{"event":"settled"}`)
	}
}

// 3. Fence 单调与拒绝陈旧。
func TestContractFenceMonotonicAndRejectsStale(t *testing.T) {
	f := NewFence()
	if got := f.Current(); got != 0 {
		t.Fatalf("fresh fence Current() = %d, want 0", got)
	}

	first := f.Next()
	second := f.Next()
	if first != 1 || second != 2 {
		t.Fatalf("Next() = %d, %d; want 1, 2", first, second)
	}
	if second <= first {
		t.Errorf("Next() not strictly increasing: %d then %d", first, second)
	}

	// 反例：若 Fence.Write 不做代数校验（直接 f.current = generation 并返回 nil），
	// 这里的 errors.Is(err, ErrStaleFence) 断言会失败，且陈旧代数会把 Current()
	// 从 2 静默回退成 1，紧接着的 "stale Write 不改变 Current()" 断言也会失败——
	// 本用例就是靠这两条断言拦住"陈旧写被接受"的实现。
	before := f.Current()
	if err := f.Write(first); !errors.Is(err, ErrStaleFence) {
		t.Fatalf("Write(stale=%d) error = %v, want ErrStaleFence", first, err)
	}
	if got := f.Current(); got != before {
		t.Errorf("stale Write changed Current(): %d -> %d, want unchanged %d", before, got, before)
	}

	// 新代数：接受且 Current() 更新。
	if err := f.Write(7); err != nil {
		t.Fatalf("Write(7) error = %v, want nil", err)
	}
	if got := f.Current(); got != 7 {
		t.Errorf("Current() after Write(7) = %d, want 7", got)
	}

	// 等于已见最大值：不算陈旧（陈旧 = 严格小于）。
	if err := f.Write(7); err != nil {
		t.Fatalf("Write(7) again error = %v, want nil", err)
	}
	// 低于已见最大值：陈旧。
	if err := f.Write(6); !errors.Is(err, ErrStaleFence) {
		t.Fatalf("Write(6) error = %v, want ErrStaleFence", err)
	}
	if got := f.Current(); got != 7 {
		t.Errorf("Current() after rejected Write(6) = %d, want 7", got)
	}
}

// 3b. Fence 并发安全：50 个 goroutine 各 Next() 一次。
func TestContractFenceConcurrentNext(t *testing.T) {
	const workers = 50
	f := NewFence()
	var wg sync.WaitGroup
	wg.Add(workers)
	handed := make([]uint64, workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			handed[idx] = f.Next()
		}(i)
	}
	wg.Wait()

	if got := f.Current(); got < workers {
		t.Errorf("Current() = %d after %d concurrent Next(), want >= %d", got, workers, workers)
	}
	unique := make(map[uint64]bool, workers)
	for _, generation := range handed {
		if unique[generation] {
			t.Errorf("Next() handed out duplicate generation %d", generation)
		}
		unique[generation] = true
	}
	if len(unique) != workers {
		t.Errorf("unique generations = %d, want %d", len(unique), workers)
	}
}

// 4. 契约版本与 Adapter 接口满足。
func TestContractVersionAndAdapter(t *testing.T) {
	if ContractVersion != 1 {
		t.Fatalf("ContractVersion = %d, want 1", ContractVersion)
	}
	// 接口满足由文件级 var _ Adapter = fakeAdapter{} 编译期保证；这里再走一遍运行期。
	var adapter Adapter = fakeAdapter{}
	if got := adapter.ContractVersion(); got != ContractVersion {
		t.Errorf("fake adapter ContractVersion() = %d, want %d", got, ContractVersion)
	}
	if adapter.Name() == "" {
		t.Error("fake adapter Name() = \"\", want a registry key")
	}
}

// 5. Project 的兜底语义：无法识别的 raw 返回 ok=false，宿主据此走兜底而不 panic。
func TestContractProjectFallback(t *testing.T) {
	adapter := fakeAdapter{}
	unknown := []string{
		`{"type":"totally_unknown"}`,
		`{"type":123}`,
		`{"type":"approval_wait"}`,
		`not json at all`,
		``,
	}
	for _, raw := range unknown {
		event, ok := adapter.Project(json.RawMessage(raw))
		if ok {
			t.Errorf("Project(%q) ok = true, want false", raw)
		}
		if event.Kind != "" || event.Payload != nil {
			t.Errorf("Project(%q) = %+v, want zero Event", raw, event)
		}
	}

	event, ok := adapter.Project(json.RawMessage(`{"type":"message_delta","text":"hi"}`))
	if !ok {
		t.Fatal("Project(message_delta) ok = false, want true")
	}
	if event.Kind != EventMessageDelta {
		t.Errorf("Project(message_delta) Kind = %q, want %q", event.Kind, EventMessageDelta)
	}
}

// 6. 宿主形状的 DTO 往返：ToolDescriptor / SessionHandle 的 JSON 标签保真。
func TestContractDescriptorAndHandleShape(t *testing.T) {
	tool := ToolDescriptor{
		Name:        "read_file",
		Description: "read a file",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}
	toolBody, err := json.Marshal(tool)
	if err != nil {
		t.Fatalf("json.Marshal(ToolDescriptor) error = %v", err)
	}
	var decodedTool ToolDescriptor
	if err := json.Unmarshal(toolBody, &decodedTool); err != nil {
		t.Fatalf("json.Unmarshal(ToolDescriptor) error = %v", err)
	}
	if decodedTool.Name != tool.Name || decodedTool.Description != tool.Description {
		t.Errorf("round-trip ToolDescriptor = %+v, want %+v", decodedTool, tool)
	}
	if string(decodedTool.InputSchema) != string(tool.InputSchema) {
		t.Errorf("round-trip InputSchema = %s, want %s", decodedTool.InputSchema, tool.InputSchema)
	}

	handle := SessionHandle{Transport: "pi", NativeID: "sess-1", ResumeCursor: "42"}
	handleBody, err := json.Marshal(handle)
	if err != nil {
		t.Fatalf("json.Marshal(SessionHandle) error = %v", err)
	}
	want := `{"transport":"pi","nativeId":"sess-1","resumeCursor":"42"}`
	if string(handleBody) != want {
		t.Errorf("SessionHandle JSON = %s, want %s", handleBody, want)
	}
	bare, err := json.Marshal(SessionHandle{Transport: "pi", NativeID: "sess-1"})
	if err != nil {
		t.Fatalf("json.Marshal(bare SessionHandle) error = %v", err)
	}
	if string(bare) != `{"transport":"pi","nativeId":"sess-1"}` {
		t.Errorf("bare SessionHandle JSON = %s, want resumeCursor omitted", bare)
	}
}
