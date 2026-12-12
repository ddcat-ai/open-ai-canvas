package app

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestChatUsagePairs(t *testing.T) {
	for _, v := range []struct {
		name, fields string
		i, o, h, w   int64
	}{
		{"dual", `"input_tokens":0,"output_tokens":0,"prompt_tokens":83,"completion_tokens":183,"completion_tokens_details":{"reasoning_tokens":181},"total_tokens":266`, 83, 183, 0, 0},
		{"fallback", `"input_tokens":4,"output_tokens":7,"prompt_tokens":0,"completion_tokens":0,"total_tokens":11`, 4, 7, 0, 0},
		{"canonical", `"prompt_tokens":4,"completion_tokens":6,"input_tokens":3,"output_tokens":7,"total_tokens":10`, 4, 6, 0, 0},
		{"total decides", `"prompt_tokens":4,"completion_tokens":7,"input_tokens":3,"output_tokens":7,"total_tokens":10`, 3, 7, 0, 0},
		{"real zero", `"prompt_tokens":4,"completion_tokens":0,"input_tokens":0,"output_tokens":55,"total_tokens":4`, 4, 0, 0, 0},
		{"cache", `"prompt_tokens":50,"completion_tokens":10,"prompt_cache_hit_tokens":42,"prompt_cache_miss_tokens":8,"cached_tokens":0,"completion_tokens_details":{"reasoning_tokens":8}`, 50, 10, 42, 0},
		{"write", `"prompt_tokens":50,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":16,"cache_write_tokens":12},"input_tokens_details":{"cached_tokens":0}`, 50, 10, 16, 12},
		{"empty", `"prompt_tokens":0,"completion_tokens":0`, 0, 0, 0, 0},
		{"negative", `"prompt_tokens":-1,"completion_tokens":6`, 0, 0, 0, 0},
		{"decimal", `"prompt_tokens":4.5,"completion_tokens":6`, 0, 0, 0, 0},
		{"partial", `"prompt_tokens":4,"output_tokens":7`, 0, 0, 0, 0},
		{"overflow", `"prompt_tokens":9223372036854775807,"completion_tokens":1`, 0, 0, 0, 0},
		{"bad total", `"prompt_tokens":5,"completion_tokens":6,"total_tokens":2`, 0, 0, 0, 0},
		{"bad cache", `"prompt_tokens":5,"completion_tokens":6,"prompt_cache_hit_tokens":7`, 0, 0, 0, 0},
		{"bad miss", `"prompt_tokens":5,"completion_tokens":6,"prompt_cache_hit_tokens":2,"prompt_cache_miss_tokens":2`, 0, 0, 0, 0},
	} {
		t.Run(v.name, func(t *testing.T) {
			for _, stream := range []bool{false, true} {
				l := model.ApiCallLog{Capability: "text", Path: "/v1/chat/completions"}
				b := `{"usage":{` + v.fields + `}}`
				if stream {
					l.Path = "/alt"
					l.ProtocolProviderID = "chat-completion"
					b = "data: {\"usage\":null}\n\ndata: " + b + "\n\ndata: [DONE]\n\n"
				}
				(&Service{}).EnrichAPICallLog(&l, []byte(b))
				if l.UsageAvailable != (v.i+v.o > 0) || l.InputTokens != v.i || l.OutputTokens != v.o || l.CachedTokens != v.h || l.CacheWriteTokens != v.w {
					t.Errorf("stream %t: %t %d %d %d %d", stream, l.UsageAvailable, l.InputTokens, l.OutputTokens, l.CachedTokens, l.CacheWriteTokens)
				}
			}
		})
	}
	l := model.ApiCallLog{Capability: "text", Path: "/v1/responses"}
	(&Service{}).EnrichAPICallLog(&l, []byte(`{"usage":{"input_tokens":5,"output_tokens":7,"prompt_tokens":10,"completion_tokens":2}}`))
	if l.InputTokens != 5 || l.OutputTokens != 7 {
		t.Fatal("Responses changed")
	}
}
