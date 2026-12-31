package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	contentRepository = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$`)
	contentVersion    = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}(\.\d+)?$`)
)

type contentLock struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Repository    string `json:"repository"`
	File          string `json:"file"`
	SHA256        string `json:"sha256"`
	SizeBytes     int64  `json:"sizeBytes"`
}

func validContentRepository(name string) bool {
	return contentRepository.MatchString(name) && !strings.HasSuffix(name, "/.") && !strings.HasSuffix(name, "/..")
}

func downloadContent(client *http.Client, url string, limit int64, output io.Writer) (int64, error) {
	response, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("下载 %s 返回 HTTP %d", url, response.StatusCode)
	}
	if response.ContentLength > limit {
		return 0, fmt.Errorf("%s 超过大小限制", url)
	}
	count, err := io.Copy(output, io.LimitReader(response.Body, limit+1))
	if count > limit {
		return 0, fmt.Errorf("%s 超过大小限制", url)
	}
	return count, err
}

func updateFromGitHub(html, channel string) error {
	if !validContentRepository(channel) {
		return errors.New("灵感内容仓库名无效")
	}
	client := &http.Client{Timeout: 90 * time.Second}
	var manifest bytes.Buffer
	if _, err := downloadContent(client, "https://raw.githubusercontent.com/"+channel+"/HEAD/web/inspiration-content.lock.json", 64<<10, &manifest); err != nil {
		return err
	}
	var lock contentLock
	if err := json.Unmarshal(manifest.Bytes(), &lock); err != nil {
		return err
	}
	if lock.SchemaVersion != 1 || lock.File != "inspiration-content-v1.zip" || !validContentRepository(lock.Repository) || !contentVersion.MatchString(lock.Version) || !digestName.MatchString(lock.SHA256) || lock.SizeBytes <= 0 || lock.SizeBytes > maxPackageBytes {
		return errors.New("灵感更新清单无效")
	}
	current, err := (publication{root: filepath.Join(html, ".canvas-inspirations")}).reference("current")
	if err != nil {
		return err
	}
	if current == lock.SHA256 {
		fmt.Printf("当前已安装灵感内容 %s\n", lock.Version)
		return nil
	}
	archive, err := os.CreateTemp("", "inspiration-content-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	url := fmt.Sprintf("https://github.com/%s/releases/download/inspirations-v1-%s/%s", lock.Repository, lock.Version, lock.File)
	count, err := downloadContent(client, url, lock.SizeBytes, archive)
	if err != nil {
		return err
	}
	if count != lock.SizeBytes {
		return errors.New("灵感内容包大小与清单不符")
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := run([]string{"install", html, lock.SHA256}, archive); err != nil {
		return err
	}
	fmt.Printf("已安装灵感内容 %s\n", lock.Version)
	return nil
}
