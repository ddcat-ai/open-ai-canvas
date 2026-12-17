package app

import (
	"strings"

	"yingce/backend/internal/model"
)

const videoReplicationFabricPhysics = "服饰物理：布料按材质厚薄、重力和身体接触自然垂坠；走动、转身或风吹时衣摆与头发有惯性延迟和逐渐衰减的摆动，褶皱随受力连续变化，不无风漂浮、不贴成硬壳、不穿透身体，图案随布面透视弯曲而不游走。"

const videoReplicationBackgroundPhysics = "背景融合：按原镜头运动保持新环境的透视、视差和遮挡连续；人物与商品的受光、色温、接触阴影、反射及景深匹配新环境，脚底和商品落点接地；发丝边缘无抠图光晕，不出现背景滑动、主体漂浮或静止贴片。"

// 在最终请求中独立预留这些短规则，避免长台词或逐段描述截掉物理与素材职责。
func videoReplicationVisualContract(videoType string, params VideoReplicationParameters, references []map[string]string) string {
	rules := []string{}
	// 换人 / 换脸放在最前面当硬性要求：原片人物穿着被替换商品、背对镜头或段落较长时，
	// 模型容易只换商品、把原人物原样留下（2026-11-11 wan3.0 三段里中间一段没换人）。
	if rule := videoReplicationPersonSwapRule(videoType, params, references); rule != "" {
		rules = append(rules, rule)
	}
	rules = append(rules, "原片有人时：人物身份按替换清单处理，保留真实皮肤纹理，保持自然呼吸、眨眼和目光落点，眉眼、脸颊、下颌随情绪和说话协调联动；动作有重心、支撑和惯性，手指接触真实，不僵硬、不假笑、不机器人念稿、不蜡像脸；原片无人时不新增人物。")
	if videoReplicationHasTarget(videoType, VideoReplicationTypeProduct) {
		if params.ProductName != "" {
			rules = append(rules, videoReplicationProductNameRule(params.ProductName))
		}
		product := videoReplicationEditImageTokens(references, model.VideoReplicationAssetProductImage)
		if product != "" {
			rules = append(rules, product+" 提供新商品本体；按它的真实比例、结构和材质整体替换原商品，保持抓握、碰撞、遮挡与运动连续，不能只换颜色或标签。")
		}
		if details := videoReplicationEditImageTokens(references, model.VideoReplicationAssetProductDetailImage); details != "" {
			rules = append(rules, details+" 只提供同一新商品的细节和拆解结构，原片的特写、拆装与剖面展示改为对应新部件；不把拆解图当另一件商品，不凭空添加内部结构。")
		}
		if packaging := videoReplicationEditImageTokens(references, model.VideoReplicationAssetPackagingImage); packaging != "" {
			rules = append(rules, packaging+" 只替换原片已出现的对应包装，保持开合、厚度与遮挡；无包装镜头不新增包装，不把包装贴到商品本体。")
		}
	}
	if videoReplicationHasTarget(videoType, VideoReplicationTypeApparel) {
		rules = append(rules, videoReplicationFabricPhysics)
		if !videoReplicationHasTarget(videoType, VideoReplicationTypeProduct) {
			rules = append(rules, videoReplicationProductMaterialRule(
				videoReplicationEditImageTokens(references, model.VideoReplicationAssetApparelImage),
				videoReplicationEditImageTokens(references, model.VideoReplicationAssetProductDetailImage),
				videoReplicationEditImageTokens(references, model.VideoReplicationAssetPackagingImage)))
		}
	}
	if videoReplicationHasTarget(videoType, VideoReplicationTypeBackground) {
		rules = append(rules, videoReplicationBackgroundPhysics)
	}
	return strings.Join(rules, "\n")
}

// videoReplicationPersonTokens 返回换人 / 换脸用的参考图编号（换人优先）与是否只换脸；没有对应参考图时返回空串。
func videoReplicationPersonTokens(videoType string, references []map[string]string) (tokens string, faceOnly bool) {
	if videoReplicationHasTarget(videoType, VideoReplicationTypeModel) {
		if tokens = videoReplicationEditImageTokens(references, model.VideoReplicationAssetModelImage); tokens != "" {
			return tokens, false
		}
	}
	if videoReplicationHasTarget(videoType, VideoReplicationTypeFace) {
		return videoReplicationEditImageTokens(references, model.VideoReplicationAssetFaceImage), true
	}
	return "", false
}

// videoReplicationPersonSwapRule 是换人 / 换脸的硬性要求：每一帧都要换，下文的「主播 / 模特 / 人物」都指换完后的人。
func videoReplicationPersonSwapRule(videoType string, params VideoReplicationParameters, references []map[string]string) string {
	tokens, faceOnly := videoReplicationPersonTokens(videoType, references)
	if tokens == "" {
		return ""
	}
	if faceOnly {
		rule := "换脸（必须执行）：成片每一帧里主要人物的五官、脸型和肤色都按 " + tokens + " 还原，不能保留原视频人物的脸；人物穿着或拿着商品、侧身、背对后转回、近景特写时同样要换。下文提到的主播、模特、人物都指换脸后的人物。"
		if videoType == VideoReplicationTypeFace {
			rule += "只编辑脸部，逐帧保留原片背景、光影、发型和服饰。转头、遮挡后重现、切镜及首尾帧也要跟随原片对应画面。参考图白底仅用于分离人脸，禁止闪现照片、白边、底色或参考图中的场景。"
		}
		return rule
	}
	if params.ReplaceMode == "precise-person" {
		return "换人（必须执行）：只把框选并追踪的人物替换成 " + tokens + " 中的人物。每次出场与遮挡后重现都按参考图还原五官、脸型、发型、肤色和身材；不把旁人当作目标，其他人物保持原样。"
	}
	return "换人（必须执行）：成片每一帧出现的主要人物都必须是 " + tokens + " 中的人物，五官、脸型、发型、肤色和身材按 " + tokens + " 还原，不能保留原视频人物的脸和发型；人物把商品穿在身上、拿在手里、侧身、背对后转回、近景特写时同样要换，不能只换商品不换人。下文提到的主播、模特、人物都指换成 " + tokens + " 后的人物。"
}
