package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Keep wire-format variations out of stored grades. Named scores are always
// placed in rubric order, never in JSON or Go map iteration order.
type studioScores []int

var studioCriteria = [][]string{
	{"黄金三秒", "黄金三秒吸引力", "黄金3秒"},
	{"剧情精彩", "剧情精彩程度", "剧情精彩度"},
	{"持续观看", "持续观看动力"},
	{"原创", "原创性", "创意与原创性"},
	{"自然植入", "商品融入自然度", "产品融入自然度"},
	{"商品真实", "商品真实性", "产品真实性"},
	{"可拍性", "视频生成可执行性"},
	{"结尾", "结尾记忆点"},
}

func studioScoreIndex(key string) int {
	key = strings.Join(strings.Fields(key), "")
	key = strings.NewReplacer("（", "(", "）", ")").Replace(key)
	for i, names := range studioCriteria {
		max := strconv.Itoa(studioWeights[i])
		for _, name := range names {
			if !strings.HasPrefix(key, name) {
				continue
			}
			switch strings.TrimPrefix(key, name) {
			case "", max, max + "分", "(" + max + ")", "(" + max + "分)":
				return i
			}
		}
	}
	return -1
}

func (s *studioScores) UnmarshalJSON(raw []byte) error {
	// ecommerceCoerce ignores decoder errors. Commit only fully checked scores.
	*s = nil
	invalid := errors.New("剧情评分维度或分值无效")
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	var values []any
	switch v := value.(type) {
	case []any:
		values = v
	case map[string]any:
		if len(v) != len(studioWeights) {
			return invalid
		}
		values = make([]any, len(studioWeights))
		for name, n := range v {
			i := studioScoreIndex(name)
			if i < 0 || values[i] != nil || n == nil {
				return invalid
			}
			values[i] = n
		}
	default:
		return invalid
	}
	if len(values) != len(studioWeights) {
		return invalid
	}
	result := make(studioScores, len(values))
	for i, v := range values {
		switch n := v.(type) {
		case float64:
			if n < 0 || n > float64(studioWeights[i]) || n != float64(int(n)) {
				return invalid
			}
			result[i] = int(n)
		case string:
			x, err := strconv.Atoi(strings.TrimSpace(n))
			if err != nil || x < 0 || x > studioWeights[i] {
				return invalid
			}
			result[i] = x
		default:
			return invalid
		}
	}
	*s = result
	return nil
}
