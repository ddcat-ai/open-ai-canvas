package production

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 台词核对：从原文提取应当逐字保留的台词，再与镜头台词逐句比对，找出被删掉或改写的台词。
// 只比较文字与数字，忽略标点、空白和镜头间的拆分，所以按标点拆到多个镜头的长句仍算保留。

var storyboardMetaKeys = map[string]bool{
	"场景": true, "场": true, "场次": true, "时间": true, "地点": true, "人物": true, "角色": true, "出场": true, "出场人物": true,
	"景别": true, "运镜": true, "镜头": true, "镜号": true, "画面": true, "动作": true, "时长": true, "备注": true, "字幕": true,
	"音效": true, "音乐": true, "bgm": true, "转场": true, "道具": true, "服装": true, "环境": true, "光线": true, "内景": true,
	"外景": true, "标题": true, "梗概": true, "简介": true, "剧情": true, "钩子": true, "悬念": true, "主题": true, "机位": true,
	"构图": true, "特效": true, "提示词": true, "说明": true, "注": true, "集数": true, "本集": true, "第一幕": true, "幕": true,
}

func isStoryboardMetaKey(name string) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	if storyboardMetaKeys[key] {
		return true
	}
	// “第3场”“第1集”“镜头5”“画面接到暖灯下”这类编号标题或视听说明不是说话人。
	for _, prefix := range []string{"第", "镜头", "场景", "画面", "字幕", "音效", "转场", "特效"} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func isLikelyNarrativeColon(prefix, spoken string) bool {
	if isStoryboardMetaKey(prefix) {
		return true
	}
	opening, _ := utf8.DecodeRuneInString(spoken)
	if _, quoted := quotePairs[opening]; quoted {
		return false
	}
	if IsNarrator(prefix) {
		return false
	}
	// 未加引号且冒号前含 6 个及以上汉字的通常是画面/动作引导句（如“光幕同步显示短字段：…”），而非角色名。
	han := 0
	for _, r := range prefix {
		if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	return han >= 6
}

var (
	parenthetical = regexp.MustCompile(`（[^）]*）|\([^)]*\)`)
	listMarker    = regexp.MustCompile(`^\s*(?:[-*•△▲]+|\d+[.、)）])\s*`)
	novelQuotes   = regexp.MustCompile(`“([^”]+)”|「([^」]+)」|『([^』]+)』|"([^"]+)"`)
)

// dialogueKey 只保留文字与数字，用于忽略标点和拆分差异的比较。
func dialogueKey(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var quotePairs = map[rune]rune{'“': '”', '「': '」', '『': '』', '"': '"'}

type DialogueLine struct {
	Speaker string
	Text    string
}

func CheckAdaptedDialogueSources(chapters []string, shots []ScriptShot) (int, []string) {
	selected := 0
	var missing []string
	for index, shot := range shots {
		if strings.TrimSpace(shot.Dialogue) == "" {
			continue
		}
		selected++
		quote := strings.TrimSpace(shot.SourceQuote)
		found := false
		if dialogueKey(quote) != "" && utf8.RuneCountInString(quote) <= 300 {
			for _, chapter := range chapters {
				if strings.Contains(chapter, quote) {
					found = true
					break
				}
			}
		}
		if !found {
			missing = append(missing, fmt.Sprintf("第%d镜 %s：%s", index+1, shot.Speaker, shot.Dialogue))
		}
	}
	return selected, missing
}

func novelSpeaker(label string, characters *CastIndex) string {
	label = strings.TrimSpace(label)
	for _, verb := range []string{"说道", "问道", "答道", "喊道", "回道", "说", "问", "答", "喊", "道", ""} {
		if name, ok := strings.CutSuffix(label, verb); ok {
			if IsNarrator(name) {
				return "旁白"
			}
			if id, found := characters.Lookup(name); found {
				return id
			}
		}
	}
	return ""
}

func novelPassages(chapters []string, characters *CastIndex) []DialogueLine {
	var passages []DialogueLine
	add := func(speaker, text string) {
		if key := dialogueKey(text); key != "" {
			passages = append(passages, DialogueLine{Speaker: speaker, Text: key})
		}
	}
	addNarration := func(text string) {
		for _, paragraph := range strings.Split(text, "\n") {
			if match := speakerPrefix.FindStringSubmatch(paragraph); match != nil {
				if speaker := novelSpeaker(match[1], characters); speaker != "" {
					add(speaker, match[2])
					continue
				}
			}
			add("旁白", paragraph)
		}
	}
	for _, chapter := range chapters {
		position := 0
		for _, quote := range novelQuotes.FindAllStringIndex(chapter, -1) {
			prefix := chapter[position:quote[0]]
			addNarration(prefix)
			label := strings.TrimRight(strings.TrimSpace(prefix), "：:,，")
			if last := strings.LastIndexAny(label, "\n。？！；，,.!?;"); last >= 0 {
				_, width := utf8.DecodeRuneInString(label[last:])
				label = label[last+width:]
			}
			add(novelSpeaker(label, characters), chapter[quote[0]:quote[1]])
			position = quote[1]
		}
		addNarration(chapter[position:])
	}
	return passages
}

func CheckNovelDialogue(chapters []string, shots []DialogueLine, characters *CastIndex) (int, []string) {
	passages := novelPassages(chapters, characters)
	selected := 0
	missing := []string{}
	for _, shot := range shots {
		words := dialogueKey(shot.Text)
		if words == "" {
			continue
		}
		selected++
		speaker := novelSpeaker(shot.Speaker, characters)
		matched := false
		for index, passage := range passages {
			if passage.Speaker != "" && passage.Speaker != speaker {
				continue
			}
			before, after, found := strings.Cut(passage.Text, words)
			if found {
				passages[index].Text = before
				if after != "" {
					passages = append(passages, DialogueLine{Speaker: passage.Speaker, Text: after})
				}
				matched = true
				break
			}
		}
		if !matched {
			missing = append(missing, strings.TrimPrefix(shot.Speaker+"："+shot.Text, "："))
		}
	}
	return selected, missing
}

// quotedLines 返回引号内的话。不足 4 个字且不带句读的引号多是专有名词或强调（所谓的“天才”），不算台词。
func quotedLines(text string) []DialogueLine {
	var lines []DialogueLine
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		closing, ok := quotePairs[runes[i]]
		if !ok {
			continue
		}
		end := -1
		for j := i + 1; j < len(runes) && j-i < 600; j++ {
			if runes[j] == closing {
				end = j
				break
			}
		}
		if end < 0 {
			continue
		}
		content := strings.TrimSpace(string(runes[i+1 : end]))
		nextIdx := end + 1
		i = end
		key := dialogueKey(content)
		if len([]rune(key)) < 2 {
			continue
		}
		hasPunct := strings.ContainsAny(content, "，。！？…!?,~～、；")
		if len([]rune(key)) < 4 && !hasPunct {
			continue
		}
		// 叙述句中不带句读的短引号紧接“的”，多为回指前文或定语修饰（如：刚才那句“我怕什么”的气势），不算新台词。
		if !hasPunct && len([]rune(key)) <= 8 && nextIdx < len(runes) && runes[nextIdx] == '的' {
			continue
		}
		lines = append(lines, DialogueLine{Text: content})
	}
	return lines
}

// SourceDialogueLines 保留原文台词的顺序、出现次数和明确标注的说话人。
func SourceDialogueLines(text string, format string) ([]DialogueLine, error) {
	format = NormalizeSourceFormat(format)
	if format == SourceNovel {
		return quotedLines(text), nil
	}
	var lines []DialogueLine
	if format == SourceStoryboard {
		shots, err := ParseStoryboardSource(text)
		if err != nil {
			return nil, err
		}
		if shots != nil {
			for _, shot := range shots {
				if dialogueKey(shot.Dialogue) != "" {
					speaker := shot.Speaker
					if shot.speakerInferred {
						speaker = ""
					}
					lines = append(lines, DialogueLine{Speaker: speaker, Text: shot.Dialogue})
				}
			}
			return lines, nil
		}
	}
	paragraphs := strings.Split(text, "\n")
	unlabelled := 0
	for index := 0; index < len(paragraphs); index++ {
		match := speakerPrefix.FindStringSubmatch(listMarker.ReplaceAllString(strings.TrimSpace(paragraphs[index]), ""))
		if match == nil || isLikelyNarrativeColon(match[1], strings.TrimSpace(match[2])) {
			continue
		}
		lines = append(lines, quotedLines(strings.Join(paragraphs[unlabelled:index], "\n"))...)
		spoken := strings.TrimSpace(match[2])
		opening, width := utf8.DecodeRuneInString(spoken)
		if closing, quoted := quotePairs[opening]; quoted && !strings.ContainsRune(spoken[width:], closing) {
			for next := index + 1; next < len(paragraphs); next++ {
				if speakerPrefix.MatchString(strings.TrimSpace(paragraphs[next])) {
					break
				}
				if strings.ContainsRune(paragraphs[next], closing) {
					spoken += "\n" + strings.Join(paragraphs[index+1:next+1], "\n")
					index = next
					break
				}
			}
		}
		unlabelled = index + 1
		content := trimQuotes(parenthetical.ReplaceAllString(spoken, ""))
		if dialogueKey(content) != "" {
			lines = append(lines, DialogueLine{Speaker: match[1], Text: content})
		}
	}
	return append(lines, quotedLines(strings.Join(paragraphs[unlabelled:], "\n"))...), nil
}

// MissingDialogue 按原文顺序消耗镜头中的台词，同一说话人的连续镜头可共同匹配一句。
func MissingDialogue(source, shots []DialogueLine, characters *CastIndex) []string {
	speakerKey := func(name string) string {
		if IsNarrator(name) {
			return "旁白"
		}
		if id, ok := characters.LookupSpeaker(name); ok {
			return id
		}
		return NormalizeName(name)
	}
	var runs []DialogueLine
	var currentSpeaker string
	var words strings.Builder
	finishRun := func() {
		if words.Len() > 0 {
			runs = append(runs, DialogueLine{Speaker: currentSpeaker, Text: words.String()})
			words.Reset()
		}
	}
	for _, shot := range shots {
		speaker, text := speakerKey(shot.Speaker), dialogueKey(shot.Text)
		if currentSpeaker != speaker || text == "" {
			finishRun()
		}
		currentSpeaker = speaker
		words.WriteString(text)
	}
	finishRun()
	missing := []string{}
	for _, line := range source {
		speaker, text := speakerKey(line.Speaker), dialogueKey(line.Text)
		matched := false
		for index, run := range runs {
			if speaker != "" && run.Speaker != speaker {
				continue
			}
			if offset := strings.Index(run.Text, text); offset >= 0 {
				runs = runs[index:]
				runs[0].Text = run.Text[offset+len(text):]
				matched = true
				break
			}
		}
		if !matched {
			label := line.Text
			if line.Speaker != "" {
				label = line.Speaker + "：" + label
			}
			missing = append(missing, label)
		}
	}
	return missing
}
