package app

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var skillTextLink = regexp.MustCompile("(?i)\\]\\(<?([^\\r\\n)]+)>?\\)|`([^`\\r\\n]+\\.(?:md|markdown|mdx|txt|csv))`")

func skillTextReferences(from, body string, files map[string]bool, extraExtensions ...string) []string {
	var result []string
	seen := map[string]bool{}
	for len(body) > 0 {
		match := skillTextLink.FindStringSubmatchIndex(body)
		if match == nil {
			break
		}
		start, end := match[2], match[3]
		inline := start < 0
		if inline {
			start, end = match[4], match[5]
		}
		raw := strings.Trim(strings.TrimSpace(body[start:end]), "<>")
		body = body[match[1]:]
		if strings.Contains(raw, ":") || strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") {
			continue
		}
		raw, _, _ = strings.Cut(raw, "#")
		raw, _, _ = strings.Cut(raw, "?")
		raw, _, _ = strings.Cut(raw, " \"")
		raw = strings.ReplaceAll(strings.Trim(raw, "<>"), "\\", "/")
		resolved := path.Join(path.Dir(from), raw)
		if resolved == ".." || strings.HasPrefix(resolved, "../") {
			continue
		}
		if inline && !files[resolved] {
			resolved = path.Clean(raw)
			if !files[resolved] {
				continue
			}
		}
		ext := strings.ToLower(path.Ext(raw))
		if ext != ".md" && ext != ".markdown" && ext != ".txt" && !slices.Contains(extraExtensions, ext) {
			continue
		}
		if !seen[resolved] {
			seen[resolved] = true
			result = append(result, resolved)
		}
	}
	return result
}
