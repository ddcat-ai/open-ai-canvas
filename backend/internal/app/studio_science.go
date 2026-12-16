package app

import "strings"

const scienceCommerceID = "science-commerce"

func scienceCommerceFocus(c viralStudioChoices, name, category string) string {
	if c.Style != scienceCommerceID && c.Skill != scienceCommerceID {
		return ""
	}
	return "\n本品科普切入点（仅采用素材支持的细节，识别有误时以实物为准）：" + studioProductEvidence(name, category)
}
func studioProductFocus(c viralStudioChoices, name, category string) string {
	if focus := scienceCommerceFocus(c, name, category); focus != "" {
		return focus
	}
	if c == (viralStudioChoices{}) {
		return ""
	}
	return "\n仅作商品取证参考，按素材选取，不改所选类型、视角和出场时机：" + studioProductEvidence(name, category)
}
func studioProductEvidence(name, category string) string {
	// Match the product before broader marketplace categories, e.g. a toy car.
	for _, field := range []string{name, category} {
		for _, rule := range []struct{ terms, focus string }{
			{"洗发|洗头|洗髮|香波", "洗发水：示意发丝表面的油污如何随揉洗、冲水被带走，不用泡沫量证明清洁力，不承诺生发或治疗。"},
			{"玩具|积木|拼图|毛绒|娃娃|玩偶|遥控车|早教|挂件", "玩具：从真实玩法选连接、运动或触感。跟拍手如何操作与玩具如何响应，挂件标出固定点与自然摆动，禁止凭空添加机关或智力功效。"},
			{"服装|服饰|衣服|衬衫|短袖|外套|裤|裙|羽绒|卫衣|针织|T恤|鞋靴|内衣", "穿搭：微距观察面料纹理和剪裁，抬臂或走动时标出褶皱与活动余量，不推定成分、保暖或防晒等级。"},
			{"美妆|个护|护肤|面霜|口红|彩妆|乳液|洁面", "个护：放大表面纹理，用同光线下的涂抹、铺展或清洗解释步骤，不推断皮下变化。"},
			{"食品|饮料|零食|益生菌|鱼油|代餐|生鲜|粮油|餐饮|保健", "食品：从标签、切面或冲调过程解释配料与质地，不模拟人体疗效或虚构吸收率。"},
			{"数码|家电|电器|耳机|吹风|净水|手机|电脑|音响|相机", "数码家电：根据已知功能选气流、声波或过滤路径之一，用实操对应示意，不假设降噪等功能。"},
			{"代步车|三轮车|电动车|自行车|轮椅", "出行工具：先核对轮数、车型和可见结构。有冲突不报轮数。用停车状态的上下车、放物或握持等有依据的细节表现日常价值。禁止追逐逃生、摔倒后跳车、行驶中取物。未经证实不演示按键、倒车、减震、坡度、速度、续航或承重。"},
			{"炒锅|铁锅|锅具|厨房用具|炊具", "厨具：展示锅身形状、握持、连接处与正常烹调。赠品只说明搭配，不用刮擦、干烧等未经证实的测试证明性能。"},
			{"家居|日用|清洁|洗衣|家具|厨具|工学椅|收纳", "家居：结合用途展示接触面、受力分布、空间利用或污渍分离，不伪造热成像与除菌数据。"},
			{"运动|户外|健身|篮球|球拍", "运动：跟拍握持、接触点与运动轨迹，解释姿势和使用方法。"},
			{"宠物|猫砂|猫粮|狗粮", "宠物：从尺寸、颗粒、使用路径或清理过程切入，不宣称治疗作用。"},
		} {
			for _, term := range strings.Split(rule.terms, "|") {
				if strings.Contains(field, term) {
					return rule.focus
				}
			}
		}
	}
	return "根据实物自主判别品类，按用途选取一个可见的结构、材质、操作步骤或服务流程。放大关键细节，说明动作与结果的关系，未知机制用实际操作代替。"
}
