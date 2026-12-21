package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/production"
)

func mustIndexDramaSkill(t *testing.T, skill *production.WritingSkill, maxSectionTokens int) *dramaSkillReader {
	t.Helper()
	reader, err := newDramaSkillReader(skill, maxSectionTokens, 100000)
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func dramaSkillTestLoader(skill *production.WritingSkill) func(string) (string, error) {
	return func(path string) (string, error) {
		for _, file := range skill.Files {
			if file.Path == path {
				return file.Content, nil
			}
		}
		return "", fmt.Errorf("找不到技能测试文件 %s", path)
	}
}

func TestDramaSkillReaderCatalogAndSourceOrder(t *testing.T) {
	const entry = "# 入口\r\n问好。\r\n"
	const early = "# 早章\n  raw text\t\n~~~md\n## 围栏内\n~~~\n"
	const late = "## 尾章\n  原文  \n末行\t"
	skill := &production.WritingSkill{Files: []production.WritingSkillFile{
		{Path: "SKILL.md", Content: entry},
		{Path: "references/导演.md", Content: early + late},
	}}
	reader := mustIndexDramaSkill(t, skill, 200)
	load := dramaSkillTestLoader(skill)
	catalog := reader.Catalog()
	if len(reader.Index()) != 3 || catalog != mustIndexDramaSkill(t, skill, 200).Catalog() {
		t.Fatalf("章节或目录顺序不稳定：%s", catalog)
	}
	for _, row := range []string{"1 | SKILL.md L1:1-L2:5", "2 | references/导演.md L1:1-L5:4", "3 | references/导演.md L6:1-L8:3", "尾章 · 原文 末行"} {
		if !strings.Contains(catalog, row) {
			t.Errorf("目录缺少 %q：%s", row, catalog)
		}
	}
	got, err := readDramaSkillSections(reader.Index(), []int{3, 1, 3}, load)
	want := "【SKILL.md L1:1-L2:5】\n" + entry + "\n\n【references/导演.md L6:1-L8:3】\n" + late
	if err != nil || got != want {
		t.Errorf("乱序、重复编号选读：%q，%v", got, err)
	}
	got, err = readDramaSkillSections(reader.Index(), []int{3, 2}, load)
	if err != nil || got != "【references/导演.md L1:1-L8:3】\n"+early+late {
		t.Errorf("连续章节未原样接回：%q，%v", got, err)
	}
	for _, invalid := range [][]int{nil, {}, {0}, {-1}, {1, 4}} {
		if result, err := readDramaSkillSections(reader.Index(), invalid, load); err == nil || result != "" {
			t.Errorf("无效编号 %v 应整体拒绝，实际为 %q，%v", invalid, result, err)
		}
	}
}

func TestDramaSkillReaderSelectsPastSixteenThousandRunes(t *testing.T) {
	const tail = "## 九、对白密度\n让沉默停在观众看懂的那一拍。  \r\n"
	prefix := "---\nname: 语法\n---\n# 开篇\n" + strings.Repeat("按原文设计拍摄动作。\n", 1700)
	if utf8.RuneCountInString(prefix) <= 16000 {
		t.Fatal("样例需要超过旧上限")
	}
	skill := &production.WritingSkill{Files: []production.WritingSkillFile{{Path: "references/对白.md", Content: prefix + tail}}}
	reader := mustIndexDramaSkill(t, skill, 500)
	if catalog := reader.Catalog(); !strings.Contains(catalog, "九、对白密度 · 让沉默停在观众看懂的那一拍。") {
		t.Fatalf("目录未索引末章：%s", catalog)
	}
	for _, section := range reader.Index() {
		if tokens := cloudAgentEstimatedTokens([]byte(skill.Files[0].Content[section.StartByte:section.EndByte])); tokens > 500 {
			t.Fatalf("%s %s-%s 超限：%d", section.Path, section.First, section.Last, tokens)
		}
	}
	got, err := readDramaSkillSections(reader.Index(), []int{len(reader.Index())}, dramaSkillTestLoader(skill))
	if err != nil || !strings.HasSuffix(got, "】\n"+tail) || strings.Contains(got, "按原文设计拍摄动作。") {
		t.Fatalf("末章选读未返回原文：%q，%v", got, err)
	}
}

func TestDramaSkillReaderPagesLongUnicodeLine(t *testing.T) {
	const sourcePath = "notes.txt"
	original := strings.Repeat("甲🎬乙", 64) + "接住情绪"
	skill := &production.WritingSkill{Files: []production.WritingSkillFile{{Path: sourcePath, Content: original}}}
	reader := mustIndexDramaSkill(t, skill, 12)
	catalog := reader.Catalog()
	if !strings.Contains(catalog, "1 | notes.txt L1:1-L1:8 |") || !strings.Contains(catalog, "25 | notes.txt L1:193-L1:196 |") || !strings.Contains(catalog, "tokens | 接住情绪") {
		t.Fatalf("无标题长行缺少分段预览或列号：%s", catalog)
	}
	var ids []int
	for index, section := range reader.Index() {
		body := original[section.StartByte:section.EndByte]
		if !utf8.ValidString(body) || cloudAgentEstimatedTokens([]byte(body)) > 12 {
			t.Fatalf("超出预算或未按 UTF-8 边界切分：%q", body)
		}
		ids = append(ids, index+1)
	}
	got, err := readDramaSkillSections(reader.Index(), ids, dramaSkillTestLoader(skill))
	if err != nil || got != "【notes.txt L1:1-L1:196】\n"+original {
		t.Errorf("读取整行未还原原文：%q，%v", got, err)
	}
}

func TestDramaSkillReaderPricesEncodedWriterSections(t *testing.T) {
	source := strings.Repeat("<&>\n", 60)
	skill := &production.WritingSkill{Files: []production.WritingSkillFile{{Path: "references/表格.md", Content: source}}}
	reader := mustIndexDramaSkill(t, skill, 8)
	for index, section := range reader.Index() {
		if cost := cloudAgentEstimatedTokens([]byte(production.WritingSkillReferenceText(source[section.StartByte:section.EndByte]))); cost > 8 {
			t.Fatalf("page %d encoded text costs %d tokens", index+1, cost)
		}
		selected, err := readDramaSkillSections(reader.Index(), []int{index + 1}, dramaSkillTestLoader(skill))
		if err != nil {
			t.Fatal(err)
		}
		cost := cloudAgentEstimatedTokens([]byte(production.WritingSkillReferenceText(selected + "\n\n")))
		row := fmt.Sprintf("%d | %s %s-%s | %d tokens", index+1, section.Path, section.First, section.Last, cost)
		if !strings.Contains(reader.Catalog(), row) {
			t.Fatalf("catalog missing serialized writer cost %q", row)
		}
	}
}

func TestDramaSkillReaderRestoresOnlySelectedFiles(t *testing.T) {
	const method = "# 第一节\n  保留空格 \t\r\n## 第二节\n跳过\n# 第三节\n按声定时。\n"
	skill := &production.WritingSkill{Files: []production.WritingSkillFile{
		{Path: "SKILL.md", Content: "# 目录\n入口\n"},
		{Path: "references/art.md", Content: method},
		{Path: "references/video.md", Content: "# 结尾\n打板。"},
	}}
	reader := mustIndexDramaSkill(t, skill, 50)
	data, err := json.Marshal(reader.Index())
	if err != nil {
		t.Fatal(err)
	}
	var restored []dramaSkillSectionRef
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	reads := make(map[string]int)
	ids := []int{5, 4, 2, 4}
	got, err := readDramaSkillSections(restored, ids, func(path string) (string, error) {
		reads[path]++
		switch path {
		case "references/art.md":
			return method, nil
		case "references/video.md":
			return skill.Files[2].Content, nil
		default:
			t.Fatalf("恢复时打开了未选文件 %q", path)
			return "", nil
		}
	})
	fresh, freshErr := readDramaSkillSections(reader.Index(), ids, dramaSkillTestLoader(skill))
	if err != nil || freshErr != nil || got != fresh || strings.Contains(got, "第二节") || !strings.Contains(got, "  保留空格 \t\r\n") || !strings.Contains(got, "打板。") {
		t.Errorf("恢复选读发生变化：%q，%v，%v", got, err, freshErr)
	}
	if reads["references/art.md"] != 1 || reads["references/video.md"] != 1 {
		t.Errorf("每个选中文件只应打开一次，实际 %v", reads)
	}
	versionErr := errors.New("文件版本已改变")
	if text, err := readDramaSkillSections(restored, ids, func(string) (string, error) { return "", versionErr }); !errors.Is(err, versionErr) || text != "" {
		t.Errorf("未返回原始快照读取错误：%q，%v", text, err)
	}
	if text, err := readDramaSkillSections(restored, ids, func(string) (string, error) { return "", nil }); err == nil || text != "" {
		t.Errorf("索引超出正文范围应失败，实际 %q，%v", text, err)
	}
}

func TestDramaSkillReaderStopsAtFirstOverBudgetEntry(t *testing.T) {
	skill := &production.WritingSkill{Files: []production.WritingSkillFile{{Path: "references/长文.md", Content: strings.Repeat("中文。", 8)}}}
	full := mustIndexDramaSkill(t, skill, 2)
	exact := cloudAgentEstimatedTokens([]byte(full.Catalog()))
	if reader, err := newDramaSkillReader(skill, 2, exact); err != nil || reader.Catalog() != full.Catalog() {
		t.Fatalf("刚好容纳目录时应完整通过：%v", err)
	}
	if reader, err := newDramaSkillReader(skill, 2, exact-1); reader != nil || err == nil || !strings.Contains(err.Error(), "选择更具体的技能子文件") {
		t.Fatalf("超过一 token 时应返回可操作错误与空目录，获得 %v，%v", reader, err)
	}
	first, _, _ := strings.Cut(full.Catalog(), "\n")
	first += "\n"
	large := production.WritingSkillFile{Path: skill.Files[0].Path, Content: strings.Repeat(skill.Files[0].Content, 50000)}
	bounded := &dramaSkillReader{maxCatalogTokens: cloudAgentEstimatedTokens([]byte(first))}
	if err := bounded.indexFile(large, 2); err == nil || len(bounded.Index()) != 1 || bounded.Catalog() != first {
		t.Fatalf("应在超预算的第二个条目退出，已建立 %d 个条目，错误 %v", len(bounded.Index()), err)
	}
}
