package model

import (
	"encoding/json"
	"strings"
)

// CanonicalSKUSelector stores selector values as strings so an API number and its
// textual equivalent cannot create two price rows for the same purchasable SKU.
func CanonicalSKUSelector(raw map[string]string) (map[string]string, string, error) {
	selector := make(map[string]string, len(raw))
	for rawKey, rawValue := range raw {
		key := strings.TrimSpace(rawKey)
		value := strings.TrimSpace(rawValue)
		if key == "" || value == "" {
			continue
		}
		selector[key] = value
	}
	encoded, err := json.Marshal(selector)
	if err != nil {
		return nil, "", err
	}
	return selector, string(encoded), nil
}

// DecodeSKUSelector 解析价格档选择器；损坏的 JSON 必须返回错误，不能静默变成空选择器后
// 被当作默认档参与计价。
func DecodeSKUSelector(raw string) (map[string]string, error) {
	selector := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return selector, nil
	}
	if err := json.Unmarshal([]byte(raw), &selector); err != nil {
		return nil, err
	}
	if selector == nil {
		selector = map[string]string{}
	}
	return selector, nil
}
