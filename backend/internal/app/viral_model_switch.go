package app

import (
	"strings"

	"yingce/backend/internal/model"
)

// The model family is derived from the server catalog, never the submitted label.
func viralCatalogModelFamily(item model.ChannelModel) string {
	family := videoReplicationModelFamily(VideoReplicationParameters{Model: item.ModelKey + " " + item.ProviderModelKey, ModelLabel: item.DisplayName})
	if family == "" {
		return "unknown:" + strings.ToLower(firstNonEmpty(item.ProviderModelKey, item.ModelKey))
	}
	return family
}

func (s *Service) viralResolvedModel(userID string, p VideoReplicationParameters) (EcommerceAgentModelRef, string, error) {
	provider, err := s.resolveVideoReplicationProvider(userID, EcommerceAgentModelRef{LogicalModelID: p.LogicalModelID, ChannelID: p.ChannelID, ModelKey: p.Model}, "video")
	if err != nil {
		return EcommerceAgentModelRef{}, "", err
	}
	item, err := s.repo.ChannelModelByKey(provider.ChannelID, providerChannelModelKey(provider))
	if err != nil {
		return EcommerceAgentModelRef{}, "", err
	}
	return EcommerceAgentModelRef{LogicalModelID: p.LogicalModelID, ChannelModelID: item.ID, ChannelID: item.ChannelID, ModelKey: item.ModelKey}, viralCatalogModelFamily(*item), nil
}

func validateViralModelFamily(analysis *ViralPlanAnalysis, inputs *ViralScriptInputs, family string) error {
	if analysis == nil || analysis.ModelFamily == "" || (inputs != nil && inputs.ModelFamily == "") {
		return BadAuthRequest("这份草稿缺少识别模型记录，请重新分析素材并生成脚本")
	}
	// Recognition facts belong to the source materials. Model-specific duration,
	// reference syntax and execution budgets are rebuilt at preparation time.
	return nil
}

// Price every actual upstream duration with the ordinary task admission and
// billing contract. Client estimates are display hints and never become prices.
func (s *Service) quoteViralVideo(userID string, params VideoReplicationParameters, shots []VideoReplicationShot, images, voices []model.VideoReplicationAsset, videos ...model.VideoReplicationAsset) (float64, error) {
	enabled, err := s.FeatureEnabled(FeatureCredits)
	if err != nil || !enabled {
		return 0, err
	}
	refs := viralTaskReferences(images, voices, videos)
	amount := int64(0)
	for i, shot := range shots {
		resolved, err := s.workbenchDomain().ResolveTask(userID, viralVideoTask(params, shot.Prompt, shot.DurationSec, refs))
		if err != nil {
			return 0, err
		}
		config, err := s.resolveWorkbenchProviderConfig(userID, WorkbenchKindVideo, resolved.Operation, resolved.Model, resolved.LogicalModelID, resolved.ChannelID, resolved.Parameters, resolved.Input)
		if err != nil {
			return 0, err
		}
		resolved.Input["config"] = config
		normalized, err := normalizeTaskInput(resolved.Input)
		if err != nil {
			return 0, err
		}
		intent := ModelRequestIntentFromTaskInput(normalized, resolved.TaskType, resolved.Operation)
		if len(videos) > 0 {
			intent.ReferenceVideoDurationsMs = nil
			for _, v := range videos {
				intent.ReferenceVideoDurationsMs = append(intent.ReferenceVideoDurationsMs, v.DurationMs)
			}
		}
		if i > 0 && viralTailFrameFits(len(shots), len(images), params.MaxReferenceImages, len(voices)+len(videos), params.MaxReferenceTotal) {
			intent.Inputs["image"]++ // previous segment's tail frame
		}
		var quote *LogicalModelQuote
		if params.LogicalModelID != "" {
			quote, err = s.QuoteLogicalModel(userID, params.LogicalModelID, intent)
		} else {
			quote, err = s.QuoteChannelModel(userID, ChannelModelQuoteRequest{ChannelID: params.ChannelID, ModelKey: params.Model, Intent: intent})
		}
		if err != nil {
			return 0, err
		}
		amount += quote.AmountMicrocredits
	}
	return float64(amount) / float64(CreditScale), nil
}

// Script cuts describe retained footage, while segment seconds describe billed generation.
func viralScriptSegmentCuts(segments []int, target int) []int {
	cuts := viralSegmentCuts(segments)
	for i := range cuts {
		cuts[i] = min(cuts[i], target)
	}
	return cuts
}
