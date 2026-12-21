package app

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var cloudAgentMediaMention = regexp.MustCompile(`@(图片|视频|音频)[0-9]+`)
var cloudAgentSlotAtStart = regexp.MustCompile(`^@(角色|图片|视频|音频)[0-9]+`)

func cloudAgentNormalizeReferenceMentions(prompt string, refs map[string]any) (string, error) {
	charSlots := map[string]string{}
	byName := map[string][]string{}
	for _, kind := range []struct{ field, label string }{
		{"referenceImages", "图片"}, {"referenceVideos", "视频"}, {"referenceAudios", "音频"},
	} {
		for index, ref := range creationMaps(refs[kind.field]) {
			token := fmt.Sprintf("@%s%d", kind.label, index+1)
			if stringValue(ref["storageKey"]) == "" {
				continue
			}
			if kind.field == "referenceImages" && stringValue(ref["canvasReferenceKind"]) == "character" {
				charSlots[fmt.Sprintf("@角色%d", index+1)] = token
			}
			if name := strings.TrimSpace(stringValue(ref["name"])); name != "" {
				byName["@"+name] = append(byName["@"+name], token)
			}
		}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Slice(names, func(left, right int) bool { return len(names[left]) > len(names[right]) })
	var result strings.Builder
	for {
		start := strings.IndexByte(prompt, '@')
		if start < 0 {
			result.WriteString(prompt)
			return result.String(), nil
		}
		result.WriteString(prompt[:start])
		prompt = prompt[start:]
		alias := cloudAgentSlotAtStart.FindString(prompt)
		token := alias
		switch {
		case strings.HasPrefix(alias, "@角色"):
			token = charSlots[alias]
			if token == "" {
				return "", cloudAgentFieldError("prompt", "invalid_reference", alias+" 未绑定角色图，请按 referenceNodeIds 中图片的实际顺序选择角色槽位")
			}
		case alias == "":
			alias, token = "@", "@"
			for _, name := range names {
				if strings.HasPrefix(prompt, name) {
					slots := byName[name]
					if len(slots) != 1 {
						return "", cloudAgentFieldErrorWithAllowed("prompt", "ambiguous_reference", name+" 对应多份素材，请使用明确的素材编号", slots)
					}
					alias, token = name, slots[0]
					break
				}
			}
		}
		result.WriteString(token)
		prompt = prompt[len(alias):]
		if token != alias && len(prompt) > 0 && prompt[0] >= '0' && prompt[0] <= '9' {
			result.WriteByte(' ')
		}
	}
}

func cloudAgentMediaComposerPrompt(prompt string, refs map[string]any) string {
	labels := map[string]string{}
	for _, kind := range []struct{ field, label string }{
		{"referenceImages", "图片"}, {"referenceVideos", "视频"}, {"referenceAudios", "音频"},
	} {
		for index, ref := range creationMaps(refs[kind.field]) {
			if stringValue(ref["storageKey"]) == "" {
				continue
			}
			label := kind.label
			if kind.field == "referenceImages" && stringValue(ref["canvasReferenceKind"]) == "character" {
				label = "角色"
			}
			// 显示时保留角色类型，编号仍等于实际图片数组的位置。
			labels[fmt.Sprintf("@%s%d", kind.label, index+1)] = fmt.Sprintf("@%s%d", label, index+1)
		}
	}
	return cloudAgentMediaMention.ReplaceAllStringFunc(prompt, func(token string) string {
		if label := labels[token]; label != "" {
			return label
		}
		return token
	})
}

// Slot labels follow each media array's order, matching the canvas editor and
// provider inputs. Text source edges do not consume a media slot.
func cloudAgentMediaReferencePrompt(prompt string, refs map[string]any) (string, error) {
	prompt, err := cloudAgentNormalizeReferenceMentions(prompt, refs)
	if err != nil {
		return "", err
	}
	type reference struct{ token, title string }
	references := []reference{}
	available := map[string]bool{}
	for _, kind := range []struct{ field, label string }{
		{"referenceImages", "图片"}, {"referenceVideos", "视频"}, {"referenceAudios", "音频"},
	} {
		for index, ref := range creationMaps(refs[kind.field]) {
			token := fmt.Sprintf("@%s%d", kind.label, index+1)
			available[token] = true
			// Transient annotation images have no canvas node to render as a chip.
			if stringValue(ref["storageKey"]) == "" {
				continue
			}
			title := strings.Join(strings.Fields(stringValue(ref["name"])), " ")
			title = strings.ReplaceAll(title, "@", "＠")
			if title == "" {
				title = kind.label + "参考"
			}
			references = append(references, reference{token, title})
		}
	}
	mentioned := map[string]bool{}
	for _, token := range cloudAgentMediaMention.FindAllString(prompt, -1) {
		if !available[token] {
			return "", BadAuthRequest(fmt.Sprintf("提示词中的 %s 没有对应的参考素材；请按 referenceNodeIds 中各媒体类型的顺序修正引用", token))
		}
		mentioned[token] = true
	}
	missing := []string{}
	for _, ref := range references {
		if !mentioned[ref.token] {
			missing = append(missing, ref.title+"："+ref.token)
		}
	}
	if len(missing) > 0 {
		prompt += "\n\n【资产参考】\n" + strings.Join(missing, "\n")
	}
	if count := utf8.RuneCountInString(prompt); count > 16000 {
		return "", BadAuthRequest(fmt.Sprintf("补齐素材引用后的提示词共%d字符，超过16000字符上限；请缩短提示词后重试，不会自动截断", count))
	}
	return prompt, nil
}
