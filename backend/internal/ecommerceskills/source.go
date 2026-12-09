package ecommerceskills

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

func methodDigest(content []byte) string {
	// Windows 检出可能把嵌入文件写成 CRLF；哈希以 LF 为准，归一化后再摘要。
	normalized := []byte(strings.ReplaceAll(string(content), "\r\n", "\n"))
	sum := sha256.Sum256(normalized)
	return hex.EncodeToString(sum[:])
}

func (skill ManagedSkill) AcceptsLicense(content []byte) bool {
	return methodDigest(content) == skill.licenseHash
}

func (skill ManagedSkill) WithSource(content []byte, commit string) (ManagedSkill, error) {
	if len(commit) != 40 || len(content) > 32000 || !utf8.Valid(content) {
		return skill, fmt.Errorf("%s 的来源版本或 Markdown 正文无效", skill.ID)
	}
	if _, err := hex.DecodeString(commit); err != nil {
		return skill, fmt.Errorf("%s 的来源提交无效", skill.ID)
	}
	headings := make(map[string]string)
	document := strings.ReplaceAll(string(content), "\r\n", "\n")
	for _, section := range strings.Split("\n"+document, "\n## ")[1:] {
		heading, body, _ := strings.Cut(section, "\n")
		headings[strings.TrimSpace(heading)] = strings.TrimSpace(body)
	}
	var excerpts []string
	for _, heading := range skill.sections {
		body := headings[heading]
		if body == "" {
			return skill, fmt.Errorf("%s 的上游方法缺少章节「%s」", skill.ID, heading)
		}
		excerpts = append(excerpts, "### "+heading+"\n"+body)
	}
	skill.Instructions = fmt.Sprintf("# %s\n\n%s\n\n## 输入\n%s\n\n## 策划步骤\n%s\n\n## 交付物\n%s\n\n## 图片要求\n%s\n\n## 核对\n%s\n\n## 上游方法节选\n按本轮商品、平台和实际张数选用以下方法。示例仅说明构图，所有商品声明、规格、优惠必须来自当前资料。\n%s", skill.Name, skill.Description, skill.Input, skill.Method, skill.Output, skill.ImageRule, skill.Review, strings.Join(excerpts, "\n\n"))
	skill.SourceCommit, skill.SourceSHA256 = commit, methodDigest(content)
	skill.Version, skill.ContentHash = "2.0.0+"+commit[:12], methodDigest([]byte(skill.Instructions))
	return skill, nil
}
