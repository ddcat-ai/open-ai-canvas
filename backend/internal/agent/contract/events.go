package contract

import "encoding/json"

// EventKind 是契约层的事件种类：治理层 8 类 + 协议层 3 个 stdout 语义，
// 外加审批等待，共 12 个。
//
// 词表与两处实现对齐，改动需三处同步：
//   - internal/app/cloud_agent_pi_bridge.go 的 cloudAgentPiEvent（治理层 8 类）
//   - internal/agent/runtime/runtime.go 的 ReadOutput（协议层 3 个 stdout 语义）
//   - 本文件与 contract_test.go 的 TestContractEventKindVocabulary
type EventKind string

const (
	// 治理层 8 类，由 cloudAgentPiEvent 消费。
	EventMessageStart         EventKind = "message_start"
	EventMessageDelta         EventKind = "message_delta"
	EventMessageEnd           EventKind = "message_end"
	EventSessionSnapshot      EventKind = "session_snapshot"
	EventToolValidationFailed EventKind = "tool_validation_failed"
	EventCompactionStart      EventKind = "compaction_start"
	EventCompactionEnd        EventKind = "compaction_end"
	EventError                EventKind = "error"

	// 协议层 3 个 stdout 语义，由 ReadOutput 消费。
	EventSettled      EventKind = "settled"
	EventRuntimeError EventKind = "runtime_error"
	EventBridgeError  EventKind = "bridge_error"

	// EventApprovalWait 是审批等待。
	//
	// ReadOutput 当前只认上面 3 个 stdout 语义，不认它。契约层仍把它保留为
	// 独立 kind（审批等待不是错误，与 bridge_error 语义不同），投影方式由
	// adapter 在协议边界决定：映射到 EventBridgeError，或由后续票在
	// ReadOutput 增补该语义（预审 W2）。契约层不替 adapter 做这个决定。
	EventApprovalWait EventKind = "approval_wait"
)

// Event 是语言无关的运行时事件：kind + 载荷。
//
// 载荷用 json.RawMessage——契约层不解释各 runtime 的原生字段，由 adapter 投影。
type Event struct {
	Kind    EventKind       `json:"event"`
	Message string          `json:"message,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}
