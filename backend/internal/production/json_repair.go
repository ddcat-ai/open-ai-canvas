package production

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

var (
	thinkBlockPattern   = regexp.MustCompile(`(?is)<think>.*?</think>`)
	leadingThinkPattern = regexp.MustCompile(`(?is)^\s*<think>.*$`)
	codeFencePattern    = regexp.MustCompile("(?s)```(?:json|JSON|javascript|js)?\\s*\\n?(.*?)```")
)

// ExtractAndRepairJSON 从模型原始输出中提取并尽可能修复为合法 JSON 对象。
// 按严格程度逐级降级：
// 1. 剥离 <think> 思考块与 Markdown 代码围栏，优先取最后一个合法 JSON 对象块；
// 2. 在正文中按括号平衡扫描候选对象（避免外部说明文字里的单个花括号破坏截取）；
// 3. 对候选对象执行确定性语法修复（注释、尾逗号、未转义换行、缺逗号、截断闭合）。
func ExtractAndRepairJSON(raw string) (string, bool) {
	cleaned := stripModelReasoning(raw)
	if cleaned == "" {
		return "", false
	}

	candidates := collectJSONCandidates(cleaned)
	// 第一遍：优先直接命中最严格的合法 JSON 对象。
	for _, candidate := range candidates {
		trimmed := strings.TrimSpace(candidate)
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") && json.Valid([]byte(trimmed)) {
			return trimmed, true
		}
	}
	// 第二遍：对每个候选执行确定性修复。
	for _, candidate := range candidates {
		if repaired, ok := RepairJSONObject(candidate); ok {
			return repaired, true
		}
	}
	return "", false
}

func stripModelReasoning(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	// 去掉 UTF-8 BOM。
	text = strings.TrimPrefix(text, "\ufeff")
	text = thinkBlockPattern.ReplaceAllString(text, "")
	// 若模型未闭合 <think> 但后文直接输出了 JSON 对象，保留 JSON 起点的部分。
	if idx := strings.Index(strings.ToLower(text), "<think>"); idx >= 0 {
		if brace := strings.Index(text[idx:], "{"); brace >= 0 {
			text = text[idx+brace:]
		} else {
			text = leadingThinkPattern.ReplaceAllString(text, "")
		}
	}
	return strings.TrimSpace(text)
}

func collectJSONCandidates(text string) []string {
	var candidates []string
	// 1. 收集所有代码块（倒序优先，模型常在末尾输出最终 JSON）。
	matches := codeFencePattern.FindAllStringSubmatch(text, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		body := strings.TrimSpace(matches[i][1])
		if body != "" {
			candidates = append(candidates, body)
		}
	}
	// 2. 扫描正文中的平衡 JSON 对象（倒序优先）。
	balanced := scanBalancedObjects(text)
	for i := len(balanced) - 1; i >= 0; i-- {
		candidates = append(candidates, balanced[i])
	}
	// 3. 兜底：从第一个 '{' 到最后一个 '}'，以及从第一个 '{' 到末尾（兼容被 max_tokens 截断的无 '}' 情况）。
	start := strings.Index(text, "{")
	if start >= 0 {
		end := strings.LastIndex(text, "}")
		if end > start {
			candidates = append(candidates, text[start:end+1])
		}
		candidates = append(candidates, text[start:])
	}
	return candidates
}

// scanBalancedObjects 识别正文中字符串感知的顶层 {...} 片段。
func scanBalancedObjects(text string) []string {
	var results []string
	depth := 0
	inString := false
	escaped := false
	start := -1
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					results = append(results, text[start:i+1])
					start = -1
				}
			}
		}
	}
	return results
}

// RepairJSONObject 对破损或被截断的 JSON 对象执行确定性修复，返回合法 JSON 字符串。
func RepairJSONObject(raw string) (string, bool) {
	start := strings.Index(raw, "{")
	if start < 0 {
		return "", false
	}
	text := strings.TrimSpace(raw[start:])
	if text == "" {
		return "", false
	}
	if json.Valid([]byte(text)) {
		return text, true
	}

	// Step 1: 清洗字符串外注释、修复字符串内未转义控制字符（原始换行/制表符）、单引号键值。
	cleaned := sanitizeJSONSyntax(text)
	if strings.HasPrefix(cleaned, "{") && json.Valid([]byte(cleaned)) {
		return cleaned, true
	}

	// Step 2: 补全缺失逗号、移除尾逗号。
	fixed := fixJSONDelimiters(cleaned)
	if strings.HasPrefix(fixed, "{") && json.Valid([]byte(fixed)) {
		return fixed, true
	}

	// Step 3: 处理被 max_tokens 截断的 JSON，回退到最后一个完整元素并闭合未关闭的括号。
	if truncated, ok := closeTruncatedJSON(fixed); ok && json.Valid([]byte(truncated)) {
		return truncated, true
	}
	return "", false
}

// sanitizeJSONSyntax 移除字符串外 // 与 /* */ 注释，并将字符串内部的原始换行/回车/制表符转义，
// 同时把标准 JSON 不允许的未加引号单引号字符串做安全转换。
func sanitizeJSONSyntax(input string) string {
	var b strings.Builder
	b.Grow(len(input) + 16)
	n := len(input)
	inDouble := false
	inSingle := false
	escaped := false

	for i := 0; i < n; i++ {
		ch := input[i]
		if inDouble {
			if escaped {
				// 修正非法转义（如 \' 或 \中），保留合法 JSON 转义。
				if !strings.ContainsRune(`"\/bfnrtu`, rune(ch)) {
					b.WriteByte('\\')
				}
				b.WriteByte(ch)
				escaped = false
				continue
			}
			switch ch {
			case '\\':
				b.WriteByte(ch)
				escaped = true
			case '"':
				b.WriteByte(ch)
				inDouble = false
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if ch < 0x20 {
					continue
				}
				b.WriteByte(ch)
			}
			continue
		}
		if inSingle {
			if escaped {
				if ch == '\'' {
					b.WriteByte('\'')
				} else if ch == '"' {
					b.WriteString(`\"`)
				} else {
					b.WriteByte('\\')
					b.WriteByte(ch)
				}
				escaped = false
				continue
			}
			switch ch {
			case '\\':
				escaped = true
			case '\'':
				b.WriteByte('"')
				inSingle = false
			case '"':
				b.WriteString(`\"`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if ch < 0x20 {
					continue
				}
				b.WriteByte(ch)
			}
			continue
		}

		// 字符串外部：跳过 // 与 /* */ 注释。
		if ch == '/' && i+1 < n {
			if input[i+1] == '/' {
				i += 2
				for i < n && input[i] != '\n' {
					i++
				}
				if i < n {
					b.WriteByte('\n')
				}
				continue
			}
			if input[i+1] == '*' {
				i += 2
				for i+1 < n && !(input[i] == '*' && input[i+1] == '/') {
					i++
				}
				i++ // skip '/'
				continue
			}
		}

		switch ch {
		case '"':
			inDouble = true
			b.WriteByte(ch)
		case '\'':
			inSingle = true
			b.WriteByte('"')
		default:
			// 将全角逗号/冒号在非字符串区域归一（模型中文语境偶发误用）。
			if ch == 0xEF && i+2 < n && input[i+1] == 0xBC {
				if input[i+2] == 0x8C { // ，
					b.WriteByte(',')
					i += 2
					continue
				}
				if input[i+2] == 0x9A { // ：
					b.WriteByte(':')
					i += 2
					continue
				}
			}
			b.WriteByte(ch)
		}
	}
	return b.String()
}

type jsonLexToken struct {
	kind byte // '{', '}', '[', ']', ':', ',', 'v' (string/number/bool/null/ident)
	raw  string
}

func lexLooseJSON(input string) []jsonLexToken {
	var tokens []jsonLexToken
	n := len(input)
	for i := 0; i < n; {
		ch := input[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}
		if strings.ContainsRune("{}[]:,", rune(ch)) {
			tokens = append(tokens, jsonLexToken{kind: ch, raw: input[i : i+1]})
			i++
			continue
		}
		if ch == '"' {
			start := i
			i++
			escaped := false
			closed := false
			for i < n {
				c := input[i]
				i++
				if escaped {
					escaped = false
					continue
				}
				if c == '\\' {
					escaped = true
					continue
				}
				if c == '"' {
					closed = true
					break
				}
			}
			raw := input[start:i]
			if !closed {
				// 截断的字符串先保留原样，供后续截断恢复处理。
				tokens = append(tokens, jsonLexToken{kind: 'u', raw: raw})
			} else {
				tokens = append(tokens, jsonLexToken{kind: 'v', raw: raw})
			}
			continue
		}
		start := i
		for i < n && !strings.ContainsRune(" \t\r\n{}[]:,\"", rune(input[i])) {
			i++
		}
		raw := input[start:i]
		tokens = append(tokens, jsonLexToken{kind: 'v', raw: raw})
	}
	return tokens
}

// fixJSONDelimiters 移除对象/数组末尾多余逗号，修补相邻值/元素间遗漏的逗号，
// 并为明显未加引号的对象键补上双引号。
func fixJSONDelimiters(input string) string {
	tokens := lexLooseJSON(input)
	if len(tokens) == 0 {
		return input
	}
	var out []jsonLexToken
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		// 移除多余尾逗号（如 ,} 或 ,]）以及连续逗号（,,）。
		if tok.kind == ',' {
			if len(out) == 0 || out[len(out)-1].kind == ',' || out[len(out)-1].kind == '{' || out[len(out)-1].kind == '[' {
				continue
			}
			if i+1 < len(tokens) && (tokens[i+1].kind == '}' || tokens[i+1].kind == ']') {
				continue
			}
		}
		// 如果遇到未加引号的对象键（后接 ':'），补齐双引号。
		if tok.kind == 'v' && !strings.HasPrefix(tok.raw, `"`) && i+1 < len(tokens) && tokens[i+1].kind == ':' && isLikelyIdentifier(tok.raw) {
			tok.raw = `"` + tok.raw + `"`
		}
		// 补全缺失逗号：上一个 token 是值/闭合括号，当前 token 是新值/开括号，且下一个不是 ':' 的异常外均需逗号。
		if len(out) > 0 {
			prev := out[len(out)-1]
			prevEndsValue := prev.kind == 'v' || prev.kind == '}' || prev.kind == ']'
			currStartsValue := tok.kind == 'v' || tok.kind == '{' || tok.kind == '['
			if prevEndsValue && currStartsValue {
				out = append(out, jsonLexToken{kind: ',', raw: ","})
			}
		}
		out = append(out, tok)
	}
	var b strings.Builder
	b.Grow(len(input) + 16)
	for _, tok := range out {
		b.WriteString(tok.raw)
	}
	return b.String()
}

func isLikelyIdentifier(raw string) bool {
	if raw == "" || raw == "true" || raw == "false" || raw == "null" {
		return false
	}
	for idx, r := range raw {
		if idx == 0 && !(unicode.IsLetter(r) || r == '_' || r == '$') {
			return false
		}
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '$') {
			return false
		}
	}
	return true
}

// closeTruncatedJSON 尝试恢复因 max_tokens 截断而缺少尾部括号的 JSON：
// 只保留已闭合的完整元素，丢弃末尾残缺字段/元素，并补全外层括号栈。
func closeTruncatedJSON(input string) (string, bool) {
	tokens := lexLooseJSON(input)
	if len(tokens) < 2 || tokens[0].kind != '{' {
		return "", false
	}
	// 记录每个“安全切点”：完成一个完整值或完整数组元素后的 token 索引。
	type frame struct {
		open byte
	}
	var stack []frame
	lastSafeLen := -1
	var lastSafeStack []frame

	// 从头遍历，跳过末尾截断产生的未闭合字符串 token ('u')。
	limit := len(tokens)
	for i := 0; i < limit; i++ {
		tok := tokens[i]
		if tok.kind == 'u' {
			break
		}
		switch tok.kind {
		case '{', '[':
			stack = append(stack, frame{open: tok.kind})
		case '}':
			if len(stack) == 0 || stack[len(stack)-1].open != '{' {
				return "", false
			}
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				// 闭合一个子对象后，是极佳的截断恢复点。
				lastSafeLen = i + 1
				lastSafeStack = append([]frame(nil), stack...)
			}
		case ']':
			if len(stack) == 0 || stack[len(stack)-1].open != '[' {
				return "", false
			}
			stack = stack[:len(stack)-1]
			if len(stack) > 0 {
				lastSafeLen = i + 1
				lastSafeStack = append([]frame(nil), stack...)
			}
		case 'v':
			// 在对象中刚写完 key:value（前一个是 ':'）或在数组中写完一个完整值。
			if i > 0 && tokens[i-1].kind == ':' && len(stack) > 0 && stack[len(stack)-1].open == '{' {
				// 确保不是被截断了一半的数字或关键字。
				if json.Valid([]byte(tok.raw)) {
					lastSafeLen = i + 1
					lastSafeStack = append([]frame(nil), stack...)
				}
			} else if len(stack) > 0 && stack[len(stack)-1].open == '[' && json.Valid([]byte(tok.raw)) {
				lastSafeLen = i + 1
				lastSafeStack = append([]frame(nil), stack...)
			}
		}
	}

	if lastSafeLen <= 1 {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < lastSafeLen; i++ {
		b.WriteString(tokens[i].raw)
	}
	for i := len(lastSafeStack) - 1; i >= 0; i-- {
		if lastSafeStack[i].open == '{' {
			b.WriteByte('}')
		} else {
			b.WriteByte(']')
		}
	}
	candidate := b.String()
	if !json.Valid([]byte(candidate)) {
		return "", false
	}
	return candidate, true
}
