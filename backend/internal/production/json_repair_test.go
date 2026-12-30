package production

import (
	"encoding/json"
	"testing"
)

func TestExtractAndRepairJSONHandlesCommonLLMFaults(t *testing.T) {
	cases := []struct {
		name  string
		input string
		check func(t *testing.T, obj map[string]any)
	}{
		{
			name:  "think block and prose with stray brace",
			input: "<think>先分析一下角色 {主角}</think>\n好的，这是分镜：\n```json\n{\"shots\":[{\"scene\":\"客厅\",\"dialogue\":\"你好\",}],}\n```\n说明：{完}",
			check: func(t *testing.T, obj map[string]any) {
				shots, ok := obj["shots"].([]any)
				if !ok || len(shots) != 1 {
					t.Fatalf("unexpected shots: %#v", obj)
				}
			},
		},
		{
			name:  "unescaped newline and comments and single quotes",
			input: "{\n  // 主角\n  'logline': '一段\n跨行卖点',\n  characters: [{'name': '林晚', 'appearance': '黑衣'}]\n}",
			check: func(t *testing.T, obj map[string]any) {
				if obj["logline"] != "一段\n跨行卖点" {
					t.Fatalf("logline = %#v", obj["logline"])
				}
				chars, _ := obj["characters"].([]any)
				if len(chars) != 1 {
					t.Fatalf("characters = %#v", obj["characters"])
				}
			},
		},
		{
			name:  "missing comma between objects",
			input: `{"shots":[{"scene":"A","action":"走"}{"scene":"B","action":"跑"}]}`,
			check: func(t *testing.T, obj map[string]any) {
				shots, _ := obj["shots"].([]any)
				if len(shots) != 2 {
					t.Fatalf("shots = %#v", shots)
				}
			},
		},
		{
			name:  "truncated array output recovers complete items",
			input: `{"shots":[{"scene":"客厅","action":"林晚推门"},{"scene":"卧室","action":"顾言抬头"},{"scene":"走廊","action":"突然停电，半截没写完`,
			check: func(t *testing.T, obj map[string]any) {
				shots, _ := obj["shots"].([]any)
				if len(shots) != 2 {
					t.Fatalf("expected 2 recovered shots, got %#v", shots)
				}
			},
		},
		{
			name:  "multiple code blocks picks last valid json block",
			input: "示例：\n```json\n{\"example\":true}\n```\n正式输出：\n```json\n{\"episodes\":[{\"title\":\"第一集\",\"chapters\":[1]}]}\n```",
			check: func(t *testing.T, obj map[string]any) {
				eps, _ := obj["episodes"].([]any)
				if len(eps) != 1 {
					t.Fatalf("episodes = %#v", obj)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ExtractAndRepairJSON(tc.input)
			if !ok {
				t.Fatalf("expected repair success for %s", tc.name)
			}
			var decoded map[string]any
			if err := json.Unmarshal([]byte(got), &decoded); err != nil {
				t.Fatalf("repaired json invalid: %v\n%s", err, got)
			}
			tc.check(t, decoded)
		})
	}
}
