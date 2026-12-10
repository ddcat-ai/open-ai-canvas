package viraldirector

// Structure is the ordered, reviewable narrative contract of each creation
// type. It describes events, not a universal selling-point template.
func Structure(format string) []string {
	stages := map[string][3]string{
		DramaCommerceFormat: {"人物冲突", "商品参与", "剧情兑现"},
		"talking-sell":      {"购买疑问", "当场验证", "推荐边界"},
		"promo":             {"购买理由", "权益与条件", "行动入口"},
		"scene-seed":        {"生活需求", "自然使用", "体验落点"},
		"pain-solve":        {"具体阻碍", "解决动作", "可见变化"},
		"demo":              {"功能任务", "操作步骤", "结果判据"},
		"store-discover":    {"发现入口", "特色探寻", "到店理由"},
		"store-visit":       {"进店动机", "体验过程", "离店反馈"},
		"signature":         {"招牌亮相", "制作或服务", "感官体验"},
		"group-deal":        {"消费场景", "套餐与核销条件", "到店行动"},
		"brand-manifesto":   {"价值冲突", "立场行动", "品牌主张"},
		"brand-story":       {"故事起点", "关键选择", "信任落点"},
		"lifestyle":         {"生活愿景", "感官日常", "向往余韵"},
		"brand-concept":     {"视觉母题", "概念变奏", "品牌记忆"},
		"twist":             {"误读行动", "公平线索", "真相重释"},
		"emotion":           {"关系缺口", "情绪触发", "回应余韵"},
		"sitcom":            {"日常摩擦", "包袱升级", "回扣笑点"},
		"dialogue":          {"目标分歧", "交锋转向", "关系决定"},
		"suspense":          {"异常问题", "线索递进", "悬念兑现"},
		"placement":         {"剧情需求", "道具参与", "行动后果"},
		"creative-planning": {"反常规则", "创意升级", "因果兑现"},
	}
	if value, ok := stages[format]; ok {
		return value[:]
	}
	return nil
}

func SceneRole(scene string) string {
	switch scene {
	case "剧情短片":
		return "你是剧情短片编剧与导演。人物目的、冲突、信息递进和结尾兑现是主线；商品承担剧情作用，不插入口播卖点清单或强制购买引导。"
	case "品牌广告":
		return "你是品牌广告创意导演。围绕统一的价值立场、视觉母题和品牌记忆展开；不套痛点带货或促销收尾。品牌历史与主张须有资料支持，创意设定明确标注。"
	case "同城到店":
		return "你是本地生活探店编导。围绕附近观众的到店理由、空间动线、真实服务和体验证据展开；不写成脱离门店的商品广告，不编造地址、套餐、评价与核销条件。"
	case "创意策划":
		return "你是原创短片创意策划与导演。从真实素材提炼反常规则或跨界设定，通过升级和因果兑现形成独特记忆；幻想只属于创意世界，不变成商品真实能力。"
	default:
		return "你是电商短视频编导。围绕当前创作子类型、真实使用情境与可观察的商品证据展开；痛点解决、功能演示、口播推荐和促销分别遵守各自结构。"
	}
}
