package builtin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

type CuratedSkill struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Repo        string `json:"repo"`
	Ref         string `json:"ref"`
	Subdir      string `json:"subdir"`
	Commit      string `json:"commit"`
	License     string `json:"license"`
}

var curatedKey = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,35}$`)
var curatedRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var curatedCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
var curatedLegalName = regexp.MustCompile(`(?i)^(LICENSE|NOTICE|COPYING|THIRD_PARTY_NOTICES)(\.(md|txt))?$`)

var readCuratedSkills = sync.OnceValues(func() ([]CuratedSkill, error) {
	data, err := FS.ReadFile("curated/manifest.json")
	if err != nil {
		return nil, err
	}
	var entries []CuratedSkill
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("行业技能清单为空")
	}
	keys := make(map[string]bool, len(entries))
	sources := make(map[string]bool, len(entries))
	for _, entry := range entries {
		source := entry.Repo + "@" + entry.Ref + "/" + entry.Subdir
		if !curatedKey.MatchString(entry.Key) || keys[entry.Key] || sources[source] {
			return nil, fmt.Errorf("行业技能标识无效或来源重复 %q (%s)", entry.Key, source)
		}
		if !curatedRepo.MatchString(entry.Repo) || strings.TrimSpace(entry.Ref) == "" || (entry.Subdir != "" && (!fs.ValidPath(entry.Subdir) || entry.Subdir == ".")) || !curatedCommit.MatchString(entry.Commit) || strings.TrimSpace(entry.License) == "" {
			return nil, fmt.Errorf("行业技能 %s 的 GitHub 来源或许可无效", entry.Key)
		}
		if entry.Category != "drama" && entry.Category != "ecommerce" || strings.TrimSpace(entry.Name) == "" || utf8.RuneCountInString(entry.Name) > 80 || strings.TrimSpace(entry.Description) == "" || utf8.RuneCountInString(entry.Description) > 500 {
			return nil, fmt.Errorf("行业技能 %s 的名称、简介或分类无效", entry.Key)
		}
		keys[entry.Key], sources[source] = true, true
	}
	return entries, nil
})

func CuratedSkills() ([]CuratedSkill, error) {
	entries, err := readCuratedSkills()
	return slices.Clone(entries), err
}

func ReviewedCuratedLegalFileNames(key string, upstreamRootFiles []string) ([]string, error) {
	entries, err := FS.ReadDir("curated/packages/" + key)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && curatedLegalName.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	if !slices.Contains(names, "LICENSE") {
		return nil, fmt.Errorf("技能 %s 的发行快照缺少 LICENSE，需要重新审核", key)
	}
	for _, name := range upstreamRootFiles {
		if curatedLegalName.MatchString(name) && !slices.Contains(names, name) {
			return nil, fmt.Errorf("GitHub 根目录新增许可文件 %s，需要重新审核", name)
		}
	}
	for _, name := range names {
		if !slices.Contains(upstreamRootFiles, name) {
			return nil, fmt.Errorf("GitHub 根目录缺少许可文件 %s，需要重新审核", name)
		}
	}
	return names, nil
}

func ValidateCuratedLicense(key string, data []byte) error {
	return ValidateCuratedLegalFile(key, "LICENSE", data)
}

func ValidateCuratedLegalFile(key, name string, data []byte) error {
	expected, err := FS.ReadFile("curated/packages/" + key + "/" + name)
	if err != nil {
		return err
	}
	canonical := func(text []byte) []byte {
		return bytes.TrimSpace(bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n")))
	}
	if len(expected) == 0 || !bytes.Equal(canonical(data), canonical(expected)) {
		return fmt.Errorf("技能 %s 的许可文件 %s 已变化，需要重新审核", key, name)
	}
	return nil
}
