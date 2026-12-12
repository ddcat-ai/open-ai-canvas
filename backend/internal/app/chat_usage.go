package app

import (
	"encoding/json"
	"math"
	"strings"

	"yingce/backend/internal/model"
)

func isChatUsage(log *model.ApiCallLog) bool {
	if log.Capability != "text" {
		return false
	}
	path, _, _ := strings.Cut(log.Path, "?")
	return log.ProtocolProviderID == "chat-completion" || strings.HasSuffix(strings.TrimRight(path, "/"), "/chat/completions")
}

// Some gateways serialize both Chat and Responses usage, filling the unused
// pair with zeros. Select one complete pair, never the maximum of each field.
// The reasoning count is already part of completion_tokens.
func applyChatUsage(log *model.ApiCallLog, u map[string]any) {
	if len(u) == 0 {
		return
	}
	const max = int64(math.MaxInt64)
	count := func(m map[string]any, key string) (int64, bool) {
		switch v := m[key].(type) {
		case json.Number:
			n, e := v.Int64()
			return n, e == nil && n >= 0
		case int64:
			return v, v >= 0
		case float64:
			return int64(v), v >= 0 && v < 1<<63 && math.Trunc(v) == v
		}
		return 0, false
	}
	total, hasTotal := count(u, "total_tokens")
	if u["total_tokens"] != nil && !hasTotal {
		return
	}
	pair := func(a, b string) (int64, int64, bool) {
		i, ok := count(u, a)
		o, ok2 := count(u, b)
		if !ok || !ok2 || i > max-o || i+o == 0 || (hasTotal && total != i+o) {
			return 0, 0, false
		}
		return i, o, true
	}
	i, o, canonical := pair("prompt_tokens", "completion_tokens")
	if !canonical {
		var ok bool
		i, o, ok = pair("input_tokens", "output_tokens")
		if !ok {
			return
		}
	}
	// Do not add cache hits to the prompt. They identify discounted input.
	// Reject inconsistent usage so the existing billing review path handles it.
	prompt, _ := u["prompt_tokens_details"].(map[string]any)
	input, _ := u["input_tokens_details"].(map[string]any)
	primary, secondary := prompt, input
	if !canonical {
		primary, secondary = input, prompt
	}
	valid := true
	firstPositive := func(m map[string]any, keys ...string) int64 {
		for _, k := range keys {
			if m[k] == nil {
				continue
			}
			n, ok := count(m, k)
			if !ok {
				valid = false
				return 0
			}
			if n > 0 {
				return n
			}
		}
		return 0
	}
	hit := firstPositive(primary, "cached_tokens", "cache_read_input_tokens")
	if hit == 0 {
		hit = firstPositive(u, "prompt_cache_hit_tokens", "cached_tokens", "cache_read_input_tokens")
	}
	if hit == 0 {
		hit = firstPositive(secondary, "cached_tokens", "cache_read_input_tokens")
	}
	write := firstPositive(primary, "cache_creation_input_tokens", "cache_write_tokens")
	if write == 0 {
		write = firstPositive(u, "cache_creation_input_tokens", "cache_write_tokens")
	}
	if write == 0 {
		write = firstPositive(secondary, "cache_creation_input_tokens", "cache_write_tokens")
	}
	if !valid || hit > i || write > i-hit {
		return
	}
	if miss, ok := count(u, "prompt_cache_miss_tokens"); u["prompt_cache_miss_tokens"] != nil && (!ok || miss != i-hit) {
		return
	}
	log.InputTokens, log.OutputTokens = i, o
	log.CachedTokens, log.CacheWriteTokens = hit, write
	log.UsageAvailable = true
}
