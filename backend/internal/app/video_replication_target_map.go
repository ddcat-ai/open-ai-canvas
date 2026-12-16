package app

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Old saved storyboards sometimes ended halfway through the source, losing the new action.
func replicationTargetAction(adaptation string) string {
	action := strings.TrimSpace(adaptation)
	if strings.HasPrefix(action, "原片「") {
		_, action, _ = strings.Cut(action, "」→")
	}
	return strings.TrimSpace(action)
}

var replicationSourceTimes = regexp.MustCompile(`[0-9]+(?:[.][0-9]+)?\s*[秒sS]?\s*[-~～至到—–]\s*[0-9]+(?:[.][0-9]+)?\s*[秒sS]`)

// These are evidence fragments, not inferred boxes, counts, or instructions to draw the original.
// Keep neighbouring positions, quantities and visibility states together within each cut.
var replicationLocationEvidence = regexp.MustCompile(
	`前景|近景|远景|背景|前排|后排|中间|中央|中心|角落|边缘|同框|[左右][上下]角?|[左右][侧边手]|斜?[上下前后]方|[上下]半部|头顶|双手|手中|手持|手里|掌心|指间|嘴边|口中|叼咬|悬挂|身上|脚下|水中|水面|地面|地板|[桌台墙柜]面|货架|盘中|盘内|碗中|袋内|盒内|箱内|盒盖|内衬|开箱|拆封|包装[盒袋]?|[纸礼]盒|纸箱|[盒瓶袋箱]身|盒顶面|盒面|标签|插画|印刷|标识|介绍卡|参数表|[Ll][Oo][Gg][Oo]|` +
		`(?:产品|商品|本体|内容物)?(?:未露出|未出现|未出镜|不可见|看不到|未见)|(?:完全|部分|半)?(?:遮挡|遮住|挡住)|仅露出?|重现|再次出现|出画|入画|画外|虚化|倒影|镜中|镜面|反射|框选|未选中|未框选|` +
		`(?:仅|共|各|第)?[零一二三四五六七八九十两多几0-9]+[个件只台盒袋瓶包枚款份块支套排组]`)

var replicationEffectEvidence = regexp.MustCompile(`投影光束|投影束|投影区|投影图案|投射|投影|光束|出光区|发光|亮光|光晕|光斑|点亮|喷雾|水雾|烟雾|蒸汽|水柱|水流|气泡|泡沫|拖影|尾迹`)
var replicationNegatedEffect = regexp.MustCompile(`(?:无|未|不|没有|未见|看不到|无法确认|无法判断|不确定|疑似|可能)[^，。；、,;]{0,5}$`)
var replicationRemovalEvidence = regexp.MustCompile(`(?:需|须|应|必须)?(?:移除|去掉|清除|删除)(?:的)?(?:旧|原)?(?:部件|配件|组件|结构|图案|效果|元素|标识)[:：]`)
var replicationPartEvidence = regexp.MustCompile(`按钮|开关|触角|底脚|轮脚|镜头|格栅|面板|机身|外壳|盖子|喷头|图案|图文|文字|轮廓|部件|配件`)

func replicationLocationSummary(text string) string {
	var evidence []string
	seen := map[string]bool{}
	add := func(value string) {
		if value != "" && !seen[value] {
			evidence = append(evidence, value)
			seen[value] = true
		}
	}
	// Keep a global removal list separate from the last cut.
	body, removal := text, ""
	if sep := replicationRemovalEvidence.FindStringIndex(text); sep != nil {
		body, removal = text[:sep[0]], text[sep[1]:]
	}
	var effects []string
	for _, clause := range strings.FieldsFunc(body, func(r rune) bool { return strings.ContainsRune("。；，、,;\n（）", r) }) {
		if strings.Contains(clause, "未框选") || strings.Contains(clause, "未选中") || strings.Contains(clause, "不替换") {
			continue
		}
		// Bystanders may be standing behind a product. Their own positions are not additional product locations.
		if strings.Contains(clause, "注视") || strings.Contains(clause, "观看") {
			continue
		}
		add(strings.Join(replicationLocationEvidence.FindAllString(clause, -1), ""))
		for _, idx := range replicationEffectEvidence.FindAllStringIndex(clause, -1) {
			prefix, term, suffix := clause[:idx[0]], clause[idx[0]:idx[1]], clause[idx[1]:]
			if term == "投影" && (strings.HasPrefix(suffix, "灯") || strings.HasPrefix(suffix, "仪") || strings.HasPrefix(suffix, "机")) {
				continue
			}
			if replicationNegatedEffect.MatchString(prefix) {
				continue
			}
			if !seen[term] {
				effects = append(effects, term)
				seen[term] = true
			}
		}
	}
	if len(effects) > 0 {
		add("保留演示并按新品重绘（" + strings.Join(effects, "、") + "）")
	}
	if removal != "" {
		var terms []string
		for _, p := range []*regexp.Regexp{replicationLocationEvidence, replicationPartEvidence} {
			for _, term := range p.FindAllString(removal, -1) {
				if !seen["remove:"+term] {
					terms = append(terms, term)
					seen["remove:"+term] = true
				}
			}
		}
		if len(terms) > 0 {
			add("全段清除旧品痕迹（" + strings.Join(terms, "、") + "）")
		}
	}
	return strings.Join(evidence, "、")
}

func replicationSourceLocations(raw string) string {
	times := replicationSourceTimes.FindAllStringIndex(raw, -1)
	if len(times) == 0 && utf8.RuneCountInString(raw) <= 180 {
		return raw
	}
	var locations []string
	if len(times) == 0 {
		if summary := replicationLocationSummary(raw); summary != "" {
			return summary
		}
		return "逐镜按原片确认原位，未见目标时不新增"
	}
	if lead := replicationLocationSummary(raw[:times[0][0]]); lead != "" {
		locations = append(locations, lead)
	}
	for i, t := range times {
		end := len(raw)
		if i+1 < len(times) {
			end = times[i+1][0]
		}
		interval := raw[t[0]:t[1]]
		if summary := replicationLocationSummary(raw[t[1]:end]); summary != "" {
			interval += "（" + summary + "）"
		}
		locations = append(locations, interval)
	}
	return "按镜核对原位线索：" + strings.Join(locations, "；") + "。只在选中目标原位替换，按原数量和遮挡关系逐一对应，不在旁边另加新品。"
}
