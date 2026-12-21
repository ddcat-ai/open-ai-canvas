package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/production"
)

type dramaSkillReader struct {
	sections         []dramaSkillSectionRef
	catalog          strings.Builder
	catalogUnits     int
	maxCatalogTokens int
}

type dramaSkillSectionRef struct {
	Path      string             `json:"path"`
	StartByte int                `json:"startByte"`
	EndByte   int                `json:"endByte"`
	First     dramaSkillPosition `json:"first"`
	Last      dramaSkillPosition `json:"last"`
}

type dramaSkillPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

func (pos dramaSkillPosition) String() string {
	return fmt.Sprintf("L%d:%d", pos.Line, pos.Column)
}

func (section dramaSkillSectionRef) marker(last dramaSkillPosition) string {
	return fmt.Sprintf("【%s %s-%s】\n", section.Path, section.First, last)
}

func newDramaSkillReader(skill *production.WritingSkill, maxSectionTokens, maxCatalogTokens int) (*dramaSkillReader, error) {
	reader := &dramaSkillReader{maxCatalogTokens: maxCatalogTokens}
	if skill == nil {
		return reader, nil
	}
	files := skill.Files
	if len(files) == 0 && skill.Content != "" {
		files = []production.WritingSkillFile{{Path: skill.Path, Content: skill.Content}}
	}
	for _, file := range files {
		if err := reader.indexFile(file, max(1, maxSectionTokens)); err != nil {
			return nil, err
		}
	}
	return reader, nil
}

func (reader *dramaSkillReader) indexFile(file production.WritingSkillFile, maxTokens int) error {
	var fence, title string
	var offset, start int
	firstLine, lineNumber := 1, 1
	for line := range strings.SplitAfterSeq(file.Content, "\n") {
		if heading := dramaSkillMarkdownHeading(line, &fence); heading != "" {
			if err := reader.indexPages(file.Path, title, file.Content[start:offset], start, firstLine, maxTokens); err != nil {
				return err
			}
			start, firstLine, title = offset, lineNumber, heading
		}
		offset += len(line)
		lineNumber++
	}
	return reader.indexPages(file.Path, title, file.Content[start:], start, firstLine, maxTokens)
}

func dramaSkillMarkdownHeading(line string, fence *string) string {
	line = strings.TrimRight(line, "\r\n")
	body := strings.TrimLeft(line, " ")
	if len(body) == 0 || len(line)-len(body) > 3 {
		return ""
	}
	if *fence != "" {
		if strings.HasPrefix(body, *fence) && strings.TrimSpace(strings.TrimLeft(body, (*fence)[:1])) == "" {
			*fence = ""
		}
		return ""
	}
	marker := body[0]
	if marker != '#' && marker != '`' && marker != '~' {
		return ""
	}
	width := len(body) - len(strings.TrimLeft(body, body[:1]))
	if marker != '#' {
		if width >= 3 {
			*fence = body[:width]
		}
		return ""
	}
	if width > 6 || width == len(body) || body[width] != ' ' && body[width] != '\t' {
		return ""
	}
	return strings.TrimSpace(body[width:])
}

func (reader *dramaSkillReader) indexPages(path, heading, body string, offset, firstLine, maxTokens int) error {
	pos := dramaSkillPosition{Line: firstLine, Column: 1}
	title := dramaSkillExcerpt(heading)
	for len(body) > 0 {
		end := dramaSkillPageEnd(body, maxTokens)
		text := body[:end]
		page := dramaSkillSectionRef{Path: path, StartByte: offset, EndByte: offset + end, First: pos}
		label, preview := title, text
		if heading != "" && pos.Line == firstLine && pos.Column == 1 {
			_, preview, _ = strings.Cut(preview, "\n")
		}
		if excerpt := dramaSkillExcerpt(preview); excerpt != "" {
			if label != "" {
				label += " · "
			}
			label += excerpt
		}
		for _, letter := range text {
			page.Last = pos
			if letter == '\n' {
				pos.Line++
				pos.Column = 1
			} else {
				pos.Column++
			}
		}
		wrapped := production.WritingSkillReferenceText(page.marker(page.Last) + text + "\n\n")
		row := fmt.Sprintf("%d | %s %s-%s | %d tokens | %s\n", len(reader.sections)+1, path, page.First, page.Last, cloudAgentEstimatedTokens([]byte(wrapped)), label)
		units := reader.catalogUnits
		for _, letter := range row {
			units += dramaSkillRuneTokenQuarters(letter)
		}
		if (units+3)/4 > reader.maxCatalogTokens {
			return fmt.Errorf("技能章节目录超过可用输入预算（%d tokens），请选择更具体的技能子文件或使用更大上下文的模型", reader.maxCatalogTokens)
		}
		reader.catalogUnits = units
		reader.catalog.WriteString(row)
		reader.sections = append(reader.sections, page)
		offset = page.EndByte
		body = body[end:]
	}
	return nil
}

func dramaSkillPageEnd(body string, maxTokens int) int {
	remaining := min(maxTokens, 2*len(body)) * 4
	lastBreak := 0
	for offset, letter := range body {
		cost := dramaSkillRuneTokenQuarters(letter)
		if letter == '&' || letter == '<' || letter == '>' {
			cost = len(production.WritingSkillReferenceText(string(letter)))
		}
		if cost > remaining && offset > 0 {
			if lastBreak != 0 {
				return lastBreak
			}
			return offset
		}
		remaining -= cost
		if letter == '\n' {
			lastBreak = offset + 1
		}
	}
	return len(body)
}

func dramaSkillRuneTokenQuarters(letter rune) int {
	if letter < utf8.RuneSelf {
		return 1
	}
	return 6
}

func (reader *dramaSkillReader) Catalog() string {
	return reader.catalog.String()
}

func (reader *dramaSkillReader) Index() []dramaSkillSectionRef {
	return reader.sections
}

func dramaSkillExcerpt(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > 48 {
		text = string(runes[:28]) + "…" + string(runes[len(runes)-19:])
	}
	return strings.Join(strings.Fields(text), " ")
}

func readDramaSkillSections(sections []dramaSkillSectionRef, ids []int, load func(path string) (string, error)) (string, error) {
	if len(ids) == 0 {
		return "", errors.New("请至少选择一个技能章节")
	}
	selected := make([]bool, len(sections))
	for _, id := range ids {
		if id < 1 || id > len(selected) {
			return "", fmt.Errorf("技能章节编号 %d 超出目录范围 1-%d", id, len(selected))
		}
		selected[id-1] = true
	}
	loaded := make(map[string]string)
	var output strings.Builder
	for index := 0; index < len(selected); {
		if !selected[index] {
			index++
			continue
		}
		first := sections[index]
		content, ok := loaded[first.Path]
		if !ok {
			var err error
			content, err = load(first.Path)
			if err != nil {
				return "", err
			}
			loaded[first.Path] = content
		}
		end := index + 1
		for end < len(selected) && selected[end] && sections[end].Path == first.Path && sections[end].StartByte == sections[end-1].EndByte {
			end++
		}
		last := sections[end-1]
		if first.StartByte < 0 || first.StartByte >= last.EndByte || last.EndByte > len(content) {
			return "", fmt.Errorf("技能章节范围与文件 %s 不符，请重新选择技能章节", first.Path)
		}
		if output.Len() > 0 {
			output.WriteString("\n\n")
		}
		output.WriteString(first.marker(last.Last))
		output.WriteString(content[first.StartByte:last.EndByte])
		index = end
	}
	return output.String(), nil
}
