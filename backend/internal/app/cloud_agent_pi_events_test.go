package app

import "testing"

// 运行时契约事件 → 前端时间线事件的翻译判据。
//
// 这条接线在真实端到端跑通之前一直是断的：运行时发 message_delta / message_end，
// 前端时间线只渲染 assistant_delta / assistant_message（web/src/lib/canvas/cloud-agent-events.ts）。
// 桥接层把运行时词汇原样广播出去时，事件照常落库、运行照常 completed，但 UI 一个字都不显示——
// 单元测试与事件种类序列断言都看不出来，只有真跑一次才暴露。
//
// 反例（写给后续改动人）：
//   - 若把广播类型改回 message_delta / message_end，TestAgentTimelineEventTranslatesRuntimeVocabulary 失败。
//   - 若收尾事件不再要求 messageId，TestAgentTimelineEventSkipsUnfinalizableEnd 失败：
//     前端会按 eventId 新开一条气泡，与流式气泡重复。
//   - 若把 delta 的载荷字段名从 text 改回 delta，前端取不到正文（它读 payload.text）。

func TestAgentTimelineEventTranslatesRuntimeVocabulary(t *testing.T) {
	kind, payload, ok := agentTimelineEvent("message_delta", map[string]any{
		"delta":     "链路通了",
		"messageId": "msg-1",
	})
	if !ok {
		t.Fatal("message_delta 有正文时必须产出事件")
	}
	if kind != "assistant_delta" {
		t.Fatalf("增量事件类型 = %q, want assistant_delta（前端只渲染这个）", kind)
	}
	if payload["text"] != "链路通了" {
		t.Fatalf("增量正文 = %v, want 链路通了（前端读 payload.text）", payload["text"])
	}
	if payload["messageId"] != "msg-1" {
		t.Fatalf("增量 messageId = %v, want msg-1", payload["messageId"])
	}

	kind, payload, ok = agentTimelineEvent("message_end", map[string]any{
		"role":      "assistant",
		"messageId": "msg-1",
		"message": map[string]any{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "text", "text": "链路"},
				map[string]any{"type": "text", "text": "通了"},
			},
		},
	})
	if !ok {
		t.Fatal("message_end 有助手正文时必须产出事件")
	}
	if kind != "assistant_message" {
		t.Fatalf("收尾事件类型 = %q, want assistant_message", kind)
	}
	if payload["text"] != "链路通了" {
		t.Fatalf("收尾正文 = %v, want 链路通了（多段 content 要按顺序拼）", payload["text"])
	}
	if payload["messageId"] != "msg-1" {
		t.Fatalf("收尾 messageId = %v, want msg-1（必须与 delta 流一致，否则前端新开重复气泡）", payload["messageId"])
	}
}

func TestAgentTimelineEventSkipsUnfinalizableEnd(t *testing.T) {
	cases := map[string]map[string]any{
		"非助手角色": {
			"role":      "user",
			"messageId": "msg-1",
			"message":   map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "hi"}}},
		},
		"缺 messageId": {
			"role":    "assistant",
			"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "hi"}}},
		},
		"缺 message": {
			"role":      "assistant",
			"messageId": "msg-1",
		},
		"content 不是数组": {
			"role":      "assistant",
			"messageId": "msg-1",
			"message":   map[string]any{"role": "assistant", "content": "hi"},
		},
		"空正文": {
			"role":      "assistant",
			"messageId": "msg-1",
			"message":   map[string]any{"role": "assistant", "content": []any{}},
		},
	}
	for name, data := range cases {
		if kind, payload, ok := agentTimelineEvent("message_end", data); ok {
			t.Fatalf("%s 不该产出事件，却得到 %s %v", name, kind, payload)
		}
	}
}

func TestAgentTimelineEventSkipsEmptyDeltaAndUnknownKinds(t *testing.T) {
	if kind, _, ok := agentTimelineEvent("message_delta", map[string]any{"delta": "", "messageId": "msg-1"}); ok {
		t.Fatalf("空增量不该产出事件（前端会开空气泡），却得到 %s", kind)
	}
	if kind, _, ok := agentTimelineEvent("message_delta", map[string]any{"messageId": "msg-1"}); ok {
		t.Fatalf("缺 delta 不该产出事件，却得到 %s", kind)
	}
	// 治理层其余事件（message_start 等）不需要时间线事件：前端没有对应渲染。
	for _, kind := range []string{"message_start", "session_snapshot", "settled", "runtime_error"} {
		if got, _, ok := agentTimelineEvent(kind, map[string]any{"messageId": "msg-1"}); ok {
			t.Fatalf("%s 不该产出时间线事件，却得到 %s", kind, got)
		}
	}
}
