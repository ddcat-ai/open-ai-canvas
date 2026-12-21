package skills

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type WritingSkillReader struct {
	VersionID string
	Paths     []string
	service   *Service
	snapshot  *skillPackageSnapshot
	files     map[string]model.SkillFile
}

func (s *Service) OpenWritingSkill(userID, skillID, expectedVersion string) (*WritingSkillReader, error) {
	skill, err := s.visibleSkill(userID, skillID)
	if err != nil {
		return nil, err
	}
	versionID := expectedVersion
	if versionID == "" || strings.HasPrefix(versionID, "legacy:") {
		versionID = skill.CurrentVersionID
	}
	snapshot, err := s.skillPackageManifest(skill, versionID)
	if err != nil {
		return nil, err
	}
	if snapshot.legacy {
		versionID = "legacy:" + snapshot.version.ContentHash
	}
	if expectedVersion != "" && expectedVersion != versionID {
		return nil, writingVersionUnavailable()
	}
	reader := &WritingSkillReader{VersionID: versionID, service: s, snapshot: snapshot, files: make(map[string]model.SkillFile)}
	for _, file := range snapshot.files {
		if (file.Kind == "markdown" || file.Kind == "text") && !strings.HasPrefix(file.Path, "scripts/tests/") {
			reader.Paths = append(reader.Paths, file.Path)
			reader.files[file.Path] = file
		}
	}
	return reader, nil
}

func writingVersionUnavailable() error {
	err := kernel.NewAppError(http.StatusConflict, "本次写作使用的技能版本已不可读取，请重新执行该制作步骤")
	err.Reason = kernel.ReasonSkillVersionConflict
	return err
}

func (reader *WritingSkillReader) ReadText(filePath string) (string, error) {
	file, ok := reader.files[filePath]
	if !ok {
		return "", kernel.BadAuthRequest("技能写作文件不存在或不可选：" + filePath)
	}
	content, err := reader.service.readSkillPackageSnapshotEntry(reader.snapshot, filePath)
	if err != nil {
		return "", fmt.Errorf("%s：%w", filePath, err)
	}
	if err := verifySkillFileContents(reader.snapshot.skill.ID, file, content); err != nil {
		return "", err
	}
	if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 || len(bytes.TrimSpace(content)) == 0 {
		return "", kernel.BadAuthRequest("技能文件 " + filePath + " 不是 UTF-8 文本或为空")
	}
	return string(content), nil
}
