package app

import (
	"encoding/json"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvastransfer"
	"yingce/backend/internal/model"
)

func (s *Service) canvasTransferAssets(userID string, ids []string) (map[string]canvastransfer.Asset, error) {
	result := map[string]canvastransfer.Asset{}
	assets, err := s.repo.AssetsForUserIDs(userID, ids)
	if err != nil {
		return nil, err
	}
	for _, asset := range assets {
		if asset.Category == model.AssetCategoryArk {
			return nil, Forbidden("供应商私有素材不能直接转交")
		}
		var payload canvastransfer.Document
		if err := json.Unmarshal(canvas.ClientAssetPayload(asset), &payload); err != nil {
			return nil, err
		}
		clean := canvastransfer.Sanitize(payload).(map[string]any)
		canvastransfer.NormalizeLocators(clean)
		result[asset.ID] = canvastransfer.Asset{ID: asset.ID, Payload: clean}
	}
	return result, nil
}

func (s *Service) canvasTransferVersions(userID string, assetIDs, ids []string) (map[string][]canvastransfer.Version, error) {
	result := map[string][]canvastransfer.Version{}
	versions, err := s.repo.TransferVersionsForUserIDs(userID, assetIDs, ids)
	if err != nil {
		return nil, err
	}
	// 后续查询仅使用已核对归属的版本，未选中的历史版本不读取表现或音色。
	authorized := make([]string, 0, len(versions))
	for _, version := range versions {
		authorized = append(authorized, version.ID)
	}
	representations, err := s.repo.AssetRepresentationsByVersionIDs(authorized)
	if err != nil {
		return nil, err
	}
	voices, err := s.repo.TransferVoiceBindingsByVersionIDs(authorized)
	if err != nil {
		return nil, err
	}
	byVersion := map[string][]canvastransfer.Representation{}
	for _, representation := range representations {
		var metadata canvastransfer.Document
		if representation.MetadataJSON != "" {
			if err := json.Unmarshal([]byte(representation.MetadataJSON), &metadata); err != nil {
				return nil, err
			}
		}
		if metadata != nil {
			metadata = canvastransfer.Sanitize(metadata).(map[string]any)
		}
		byVersion[representation.AssetVersionID] = append(byVersion[representation.AssetVersionID], canvastransfer.Representation{ResourceID: representation.ResourceID, MediaType: representation.MediaType, Role: representation.Role, Metadata: metadata})
	}
	voiceByVersion := map[string]string{}
	for _, voice := range voices {
		voiceByVersion[voice.AssetVersionID] = voice.VoiceProfileID
	}
	for _, version := range versions {
		var definition any
		if err := json.Unmarshal([]byte(version.DefinitionJSON), &definition); err != nil {
			return nil, err
		}
		clean := canvastransfer.Sanitize(definition)
		canvastransfer.NormalizeLocators(clean)
		raw, err := json.Marshal(clean)
		if err != nil {
			return nil, err
		}
		result[version.AssetID] = append(result[version.AssetID], canvastransfer.Version{ID: version.ID, Number: version.Version, Status: string(version.Status), Definition: raw, Prompt: version.Prompt, Representations: byVersion[version.ID], VoiceProfileID: voiceByVersion[version.ID]})
	}
	return result, nil
}
