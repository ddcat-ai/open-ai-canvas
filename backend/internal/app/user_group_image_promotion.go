package app

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// 空串兼容旧分组，JSON null 显式关闭活动。
func decodeFreeImagePromotion(raw []byte) (*model.UserGroupFreeImagePromotion, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var promotion model.UserGroupFreeImagePromotion
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid(raw) || decoder.Decode(&promotion) != nil {
		return nil, BadAuthRequest("限时免费生图配置格式无效，时间请使用带时区的 RFC3339 格式")
	}
	if promotion.StartsAt.IsZero() || promotion.EndsAt.IsZero() || !promotion.EndsAt.After(promotion.StartsAt) {
		return nil, BadAuthRequest("免费生图必须设置起止时间，结束时间须晚于开始时间")
	}
	if count := len(promotion.LogicalModelIDs) + len(promotion.ChannelModelIDs); count == 0 || count > maxUserGroupOverrides {
		return nil, BadAuthRequest("免费生图活动须选择 1 至 500 个图像模型")
	}
	for _, ids := range []*[]string{&promotion.LogicalModelIDs, &promotion.ChannelModelIDs} {
		if *ids == nil {
			*ids = []string{}
		}
		seen := make(map[string]bool, len(*ids))
		for i, id := range *ids {
			id = strings.TrimSpace(id)
			if id == "" || len(id) > 36 || seen[id] {
				return nil, BadAuthRequest("免费生图的模型 ID 无效或重复")
			}
			seen[id] = true
			(*ids)[i] = id
		}
		sort.Strings(*ids)
	}
	promotion.StartsAt = promotion.StartsAt.UTC()
	promotion.EndsAt = promotion.EndsAt.UTC()
	return &promotion, nil
}

func (s *Service) encodeFreeImagePromotion(raw json.RawMessage) (string, error) {
	promotion, err := decodeFreeImagePromotion(raw)
	if err != nil {
		return "", err
	}
	if promotion == nil {
		return "null", nil
	}
	count, err := s.repo.CountGroupPromotionModels(promotion.LogicalModelIDs, promotion.ChannelModelIDs)
	if err != nil {
		return "", err
	}
	if count != int64(len(promotion.LogicalModelIDs)+len(promotion.ChannelModelIDs)) {
		return "", BadAuthRequest("免费生图活动只能选择现有系统图像渠道模型或未归档的图像逻辑模型")
	}
	encoded, err := json.Marshal(promotion)
	return string(encoded), err
}

func (a *userGroupAccess) imagePromotionAt(logicalModelID, channelModelID string, at time.Time) (bool, *time.Time) {
	if a == nil || a.userID == "" || a.group == nil || a.group.freeImagePromotion == nil {
		return false, nil
	}
	p := a.group.freeImagePromotion
	if (logicalModelID == "") == (channelModelID == "") {
		return false, nil
	}
	id, ids := logicalModelID, p.LogicalModelIDs
	if channelModelID != "" {
		id, ids = channelModelID, p.ChannelModelIDs
	}
	i := sort.SearchStrings(ids, id)
	if i == len(ids) || ids[i] != id || !at.Before(p.EndsAt) {
		return false, nil
	}
	if at.Before(p.StartsAt) {
		start := p.StartsAt
		return false, &start
	}
	end := p.EndsAt
	return true, &end
}
