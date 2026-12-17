package app

import (
	"fmt"
	"slices"

	"yingce/backend/internal/model"
)

// 只替换本次推理用的资源。素材 ID、主图顺序及项目里可编辑的原照片保持不变。
func (s *Service) videoReplicationFaceAssets(project *model.VideoReplicationProject, params VideoReplicationParameters, assets []model.VideoReplicationAsset) ([]model.VideoReplicationAsset, error) {
	if project.VideoType != VideoReplicationTypeFace {
		return assets, nil
	}
	if !params.FaceConsent {
		return nil, BadAuthRequest("使用人脸照片前，请确认已取得肖像授权")
	}
	prepared := slices.Clone(assets)
	count := 0
	for i, a := range assets {
		if a.Category != model.VideoReplicationAssetFaceImage {
			continue
		}
		count++
		id := params.FaceReferenceIDs[a.ResourceID]
		if id == "" || id == a.ResourceID {
			return nil, BadAuthRequest(fmt.Sprintf("第 %d 张照片缺少白底人脸副本，请重新提交清晰的单人照片", count))
		}
		// 上传键绑定原照片与裁剪版本。不能仅凭前端传回的副本 ID 认定属于这张脸。
		key := normalizedResourceUploadKey([]string{"video-face-white:v1:" + a.ResourceID})
		image, err := s.resourceForUploadKey(project.UserID, key)
		if err != nil {
			return nil, err
		}
		if image == nil || image.ID != id || image.Kind != "image" || image.Status != model.ResourceStatusReady {
			return nil, BadAuthRequest(fmt.Sprintf("第 %d 张照片对应的白底人脸副本不可用，请重新提交照片", count))
		}
		prepared[i].ResourceID = image.ID
		prepared[i].Width, prepared[i].Height = image.Width, image.Height
		prepared[i].MimeType, prepared[i].SizeBytes = image.MimeType, image.Size
	}
	if count == 0 || count != len(params.FaceReferenceIDs) {
		return nil, BadAuthRequest("白底人脸副本与当前照片不一致，请重新提交")
	}
	return prepared, nil
}
