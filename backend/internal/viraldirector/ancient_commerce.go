package viraldirector

func AncientCommerceKnowledge() string {
	body, err := knowledge.ReadFile("skills/styles/ancient-absurd-commerce.md")
	if err != nil {
		panic(err)
	}
	return string(body)
}

func AncientCommerceApplicationOverrides() string {
	return `
【影策执行适配，优先于本卡默认参数与展示格式】
商品、时长、比例、媒介、声音和生成数量严格来自已确认需求；缺商品时要求补充，不默认替换成钢材，不默认改成30秒或16:9。
保留页面现有候选方案→选定剧本→视频生成流程，输出应用要求的JSON；将本卡的空间、人物、商品、声音、镜头与连续性要求填入实际字段，不输出另一套Markdown模板。
每条候选和每次生成只编译一种明确视角，默认第三人称电影版。用户明确选POV时才采用小贩眼睛视角。需要两版时提供两个独立可选择方案，共享事件、台词与时间轴；未经用户选择不额外提交第二个视频或加倍计费。
0–3秒叫卖、同款库存和异常反应同时建立商品钩子。30秒保留叫卖→错愕→群体传染→荒唐反转→立即执行→交易收尾六段因果；每段内部用1–2.5秒动作镜和0.5–1秒反应插镜，绝不是6段长镜。15秒压缩为一个主要反转，45/60秒增加有因果的动作，不拉长停顿。30秒最多两个主要反转。
在characters建立人物身份与造型状态，shots.cast逐镜绑定；群演分层反应，主要出镜人物分别锁脸，不复制同一张脸。包装、库存区域、进出通道与道具持有状态跨镜连续。
`
}
