package model

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Billing summaries never persist request text, credentials, or resource URLs.
func BillingUsageSpec(options map[string]any) string {
	allowed := map[string]string{}
	for _, key := range []string{"operation", "size", "quality", "imageResolution", "resolution", "vquality", "videoSeconds", "duration", "aspectRatio"} {
		v, ok := options[key]
		if !ok || v == nil {
			continue
		}
		switch v.(type) {
		case string, float64, int, int64, json.Number:
		default:
			continue
		}
		value := strings.TrimSpace(fmt.Sprint(v))
		if value != "" && len(value) <= 80 {
			allowed[key] = value
		}
	}
	encoded, _ := json.Marshal(allowed)
	return string(encoded)
}

func BillingUsageSpecFromSelector(raw string) string {
	values := map[string]any{}
	_ = json.Unmarshal([]byte(raw), &values)
	return BillingUsageSpec(values)
}
