package model

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
)

type PublishedVideo struct {
	ID     string             `json:"id"`
	Alias  string             `json:"alias"`
	Unit   string             `json:"unit"`
	Prices map[string]float64 `json:"prices"`
}

func PublishedVideos(channel *Channel) ([]PublishedVideo, error) {
	config := struct{ Catalog string }{}
	if raw := channel.GetOtherSettings().PluginConfig; len(raw) > 0 {
		if err := common.Unmarshal(raw, &config); err != nil {
			return nil, err
		}
	}
	rows := []PublishedVideo{}
	if config.Catalog != "" {
		if err := common.UnmarshalJsonStr(config.Catalog, &rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func publishedVideoPrices(abilities []AbilityWithChannel) map[string]PublishedVideo {
	channels := map[int]map[string]bool{}
	for _, ability := range abilities {
		if ability.ChannelType != constant.ChannelTypeTaskPlugin {
			continue
		}
		if channels[ability.ChannelId] == nil {
			channels[ability.ChannelId] = map[string]bool{}
		}
		channels[ability.ChannelId][ability.Model] = true
	}
	result := map[string]PublishedVideo{}
	if len(channels) == 0 {
		return result
	}
	var records []Channel
	if err := DB.Select("id", "setting", "settings").Where("id IN ?", slices.Collect(maps.Keys(channels))).Find(&records).Error; err != nil {
		common.SysLog(fmt.Sprintf("load video channel prices: %v", err))
		return result
	}
	for _, channel := range records {
		if channel.GetSetting().TaskPluginKey != "yingce-video" {
			continue
		}
		rows, err := PublishedVideos(&channel)
		if err != nil {
			common.SysLog(fmt.Sprintf("load video catalog for channel %d: %v", channel.Id, err))
			continue
		}
		for _, row := range rows {
			if channels[channel.Id][row.Alias] && len(row.Prices) > 0 {
				result[row.Alias] = row
			}
		}
	}
	return result
}

func (row PublishedVideo) displayPricing(pricing *Pricing) {
	field, unit := "video_count", "count"
	if row.Unit == "second" {
		field, unit = "seconds", "second"
	}
	labels := slices.Sorted(maps.Keys(row.Prices))
	schema := map[string]jsplugin.UsageFieldSchema{field: {Type: "number", Unit: unit}}
	selector := "resolution"
	if slices.ContainsFunc(labels, func(label string) bool { return strings.Contains(label, "·") }) {
		selector = "billing_tier"
	}
	if len(labels) > 1 || labels[0] != "base" {
		schema[selector] = jsplugin.UsageFieldSchema{Enum: labels}
	}
	branches := make([]string, 0, len(labels))
	for index, label := range labels {
		price := strconv.FormatFloat(row.Prices[label], 'f', -1, 64)
		expr := fmt.Sprintf(`tier(%q, u(%q) * %s)`, label, field, price)
		if index < len(labels)-1 {
			expr = fmt.Sprintf(`u(%q) == %q ? %s`, selector, label, expr)
		}
		branches = append(branches, expr)
	}
	pricing.BillingMode = "tiered_expr"
	pricing.BillingExpr = strings.Join(branches, " : ")
	pricing.BillingUsageSchema = schema
	pricing.BillingUsageExamples = nil
}
