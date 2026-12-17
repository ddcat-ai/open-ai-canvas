package contract

import (
	"encoding/json"
	"errors"
	"sync"
)

// ContractVersion 是契约版本号：adapter 必须声明它实现的版本，宿主据此判断兼容性。
const ContractVersion = 1

// ToolDescriptor 描述一个可被 Agent 调用的工具（宿主形状，不抄 runtime 原生 API）。
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// SessionHandle 是会话句柄：transport 决定如何恢复，nativeId 是 runtime 侧标识，
// resumeCursor 是宿主侧的续接游标（照 Orca provider-handle 的三段式）。
type SessionHandle struct {
	Transport    string `json:"transport"`
	NativeID     string `json:"nativeId"`
	ResumeCursor string `json:"resumeCursor,omitempty"`
}

// ErrStaleFence 表示写入代数陈旧。
var ErrStaleFence = errors.New("stale fence generation")

// Fence 是单调代数：拒绝陈旧写。
//
// 每次写入必须携带当前代数；代数低于已见最大值时 Write 返回 ErrStaleFence，
// 不覆盖已见最大值。零值可用，NewFence 只是显式构造。
//
// 并发安全：所有读写都在同一把互斥锁内完成，Next 的自增与 Current 的读取
// 都是原子临界区，因此并发 Next 不会发出重复代数，Current 也不会读到中间态。
type Fence struct {
	mu      sync.Mutex
	current uint64
}

// NewFence 返回一个已见最大代数为 0 的 Fence。
func NewFence() *Fence {
	return &Fence{}
}

// Next 返回下一个代数（单调递增），并把它记为已见最大值。
func (f *Fence) Next() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.current++
	return f.current
}

// Write 在代数不陈旧时接受，返回 nil；代数陈旧（< 已见最大值）返回
// ErrStaleFence，且不修改已见最大值。
func (f *Fence) Write(generation uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if generation < f.current {
		return ErrStaleFence
	}
	f.current = generation
	return nil
}

// Current 返回已见最大代数。
func (f *Fence) Current() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current
}

// Adapter 是 runtime adapter 的契约面。
//
// 第一版只做事件 + handle + fence（tombstone / 方向游标在 deferred）：
// Adapter 声明版本并投影事件，会话句柄由 SessionHandle 承载、代数由 Fence 承载。
type Adapter interface {
	// Name 是 adapter 标识（注册表 key）。
	Name() string
	// ContractVersion 返回实现的契约版本。
	ContractVersion() int
	// Project 把 runtime 原生事件投影成契约事件；无法识别的事件返回 ok=false（宿主走兜底）。
	Project(raw json.RawMessage) (Event, bool)
}
