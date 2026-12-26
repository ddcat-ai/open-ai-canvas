package hostupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
}

func (m *Manager) latestRelease(ctx context.Context, sources Sources) (*Release, error) {
	baseURL := "https://api.github.com/repos/" + m.config.Repository + "/releases?per_page=30"
	pageURL := baseURL
	for page := 1; ; page++ {
		releases, hasNext, err := m.githubReleasePage(ctx, pageURL, sources)
		if err != nil {
			return nil, err
		}
		filtered := make([]githubRelease, 0, len(releases))
		for _, release := range releases {
			if !release.Draft && strings.HasPrefix(release.TagName, "v") && IsReleaseVersion(release.TagName) {
				filtered = append(filtered, release)
			}
		}
		if len(filtered) > 0 {
			sort.SliceStable(filtered, func(i, j int) bool { return CompareVersions(filtered[i].TagName, filtered[j].TagName) > 0 })
			latest := filtered[0]
			return &Release{Version: latest.TagName, Name: latest.Name, Body: latest.Body, URL: latest.HTMLURL, PublishedAt: latest.PublishedAt, Prerelease: latest.Prerelease}, nil
		}
		if !hasNext {
			return nil, errors.New("GitHub 尚未发布可用 Release")
		}
		pageURL = fmt.Sprintf("%s&page=%d", baseURL, page+1)
	}
}

func (m *Manager) githubReleasePage(ctx context.Context, pageURL string, sources Sources) ([]githubRelease, bool, error) {
	response, err := m.githubGet(ctx, pageURL, sources, "application/vnd.github+json")
	if err != nil {
		return nil, false, fmt.Errorf("请求 GitHub Release：%w", err)
	}
	defer response.Body.Close()
	var releases []githubRelease
	decoder := json.NewDecoder(io.LimitReader(response.Body, maxReleaseResponseBytes))
	if err := decoder.Decode(&releases); err != nil {
		return nil, false, fmt.Errorf("解析 GitHub Release：%w", err)
	}
	return releases, hasNextGitHubPage(response.Header.Values("Link")), nil
}

func hasNextGitHubPage(linkHeaders []string) bool {
	for _, header := range linkHeaders {
		for _, link := range strings.Split(header, ",") {
			_, parameters, _ := strings.Cut(link, ">")
			for _, parameter := range strings.Split(parameters, ";") {
				if strings.TrimSpace(parameter) == `rel="next"` {
					return true
				}
			}
		}
	}
	return false
}

func (m *Manager) currentVersion() (string, error) {
	values, err := readEnvFile(m.envPath())
	if err != nil {
		return "", err
	}
	version := strings.TrimSpace(values["CANVAS_IMAGE_TAG"])
	if version == "" || version == "latest" {
		return "", errors.New("CANVAS_IMAGE_TAG 必须固定为发布版本，不能使用 latest")
	}
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return version, nil
}

func (m *Manager) prepareTargetCompose(targetVersion string, sources Sources) (string, error) {
	url := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", m.config.Repository, targetVersion, m.config.ComposeFile)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	response, err := m.githubGet(ctx, url, sources, "")
	if err != nil {
		return "", fmt.Errorf("下载目标 Compose：%w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("目标 Compose 文件为空")
	}
	if len(data) > 2<<20 {
		return "", errors.New("目标 Compose 文件超过允许大小")
	}
	path := filepath.Join(m.config.StateDir, "compose-"+strings.TrimPrefix(targetVersion, "v")+".next.yml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", fmt.Errorf("保存目标 Compose：%w", err)
	}
	return path, nil
}

func (m *Manager) preflight(composePath, targetVersion string, sources Sources) error {
	if _, err := os.Stat(m.composePath()); err != nil {
		return fmt.Errorf("读取当前 Compose：%w", err)
	}
	if _, err := os.Stat(m.envPath()); err != nil {
		return fmt.Errorf("读取部署环境：%w", err)
	}
	if m.config.SelfUpdate {
		if strings.TrimSpace(m.config.BinaryPath) == "" {
			return errors.New("检查 Host Updater 安装目录：二进制路径为空")
		}
		if err := checkWritableDirectory(filepath.Dir(m.config.BinaryPath)); err != nil {
			return fmt.Errorf("检查 Host Updater 安装目录：%w", err)
		}
	}
	if err := checkBackupDiskSpace(m.config.BackupDir); err != nil {
		return err
	}
	if err := m.composeWithImages(composePath, targetVersion, sources.images(m.config.Repository, targetVersion), 2*time.Minute, nil, "config", "--quiet"); err != nil {
		return fmt.Errorf("目标 Compose 校验失败：%w", err)
	}
	current, err := m.currentVersion()
	if err != nil {
		return err
	}
	if err := m.checkHealthOnce(m.healthURL(), current); err != nil {
		return fmt.Errorf("当前运行版本与部署配置不一致或服务未就绪：%w", err)
	}
	return nil
}

func checkWritableDirectory(directory string) error {
	directory = strings.TrimSpace(directory)
	if directory == "" {
		return errors.New("Host Updater 二进制路径为空")
	}
	temporary, err := os.CreateTemp(directory, ".updater-write-test-*")
	if err != nil {
		return err
	}
	name := temporary.Name()
	if closeErr := temporary.Close(); closeErr != nil {
		_ = os.Remove(name)
		return closeErr
	}
	if removeErr := os.Remove(name); removeErr != nil {
		return removeErr
	}
	return nil
}

func (m *Manager) prepareUpdaterBinary(targetVersion string, sources Sources) (string, error) {
	if !m.config.SelfUpdate {
		return "", nil
	}
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return "", fmt.Errorf("Host Updater 自更新不支持 %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if strings.TrimSpace(m.config.BinaryPath) == "" {
		return "", errors.New("未配置 Host Updater 二进制路径")
	}
	baseURL := fmt.Sprintf("https://github.com/%s/releases/download/%s/", m.config.Repository, targetVersion)
	asset := "open-ai-canvas-host-updater-linux-" + runtime.GOARCH
	checksums, err := m.downloadReleaseAsset(baseURL+"SHA256SUMS", 1<<20, sources)
	if err != nil {
		return "", fmt.Errorf("下载 Host Updater 校验清单：%w", err)
	}
	expected, err := releaseChecksum(checksums, asset)
	if err != nil {
		return "", err
	}
	binary, err := m.downloadReleaseAsset(baseURL+asset, 128<<20, sources)
	if err != nil {
		return "", fmt.Errorf("下载目标 Host Updater：%w", err)
	}
	hash := sha256.Sum256(binary)
	actual := hex.EncodeToString(hash[:])
	if actual != expected {
		return "", fmt.Errorf("Host Updater 校验失败：期望 %s，实际 %s", expected, actual)
	}
	path := filepath.Join(m.config.StateDir, asset+"-"+strings.TrimPrefix(targetVersion, "v")+".next")
	if err := os.WriteFile(path, binary, 0o700); err != nil {
		return "", err
	}
	return path, nil
}

func (m *Manager) downloadReleaseAsset(url string, limit int64, sources Sources) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	response, err := m.githubGet(ctx, url, sources, "")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	reader := io.LimitReader(response.Body, limit+1)
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("Release 资产超过允许大小")
	}
	return data, nil
}

func releaseChecksum(data []byte, asset string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != asset {
			continue
		}
		digest, err := hex.DecodeString(fields[0])
		if err == nil && len(digest) == sha256.Size {
			return strings.ToLower(fields[0]), nil
		}
		break
	}
	return "", fmt.Errorf("目标 Release 的 SHA256SUMS 缺少有效的 %s 校验值", asset)
}

// restartSelf 安排 Host Updater 自身重启。用 systemd-run 的瞬时定时器把重启交给
// systemd：直接调用 systemctl restart 时本进程会在命令执行期间被停掉，失败原因无法
// 返回给调用方，也会被丢弃。
func (m *Manager) restartSelf() error {
	time.Sleep(time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	args := []string{
		"--on-active=1s", "--collect",
		"--unit", "open-ai-canvas-updater-self-restart",
		"systemctl", "restart", m.config.ServiceName,
	}
	if err := m.runner.Run(ctx, "systemd-run", args, nil, io.Discard, &stderr); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return fmt.Errorf("调度 Host Updater 重启失败：%s：%w", detail, err)
		}
		return fmt.Errorf("调度 Host Updater 重启失败：%w", err)
	}
	return nil
}

// restartUpdaterAfterSelfUpdate 在替换二进制并记录成功后重启自己。重启调度失败时
// 还原旧二进制并转入人工介入：新文件已经在磁盘上而进程还是旧的，不能让状态显示成功。
func (m *Manager) restartUpdaterAfterSelfUpdate(previousBinary string) {
	if err := m.restartSelf(); err != nil {
		restoreErr := error(nil)
		if previousBinary != "" {
			if replaceErr := replaceFile(previousBinary, m.config.BinaryPath, 0o755); replaceErr != nil {
				restoreErr = fmt.Errorf("恢复旧 Host Updater 二进制：%w", replaceErr)
			}
		}
		m.mu.Lock()
		m.restartPending = false
		now := time.Now().UTC()
		m.state.Operation.Phase = PhaseManualIntervention
		m.state.Operation.FinishedAt = &now
		m.state.Operation.Error = "应用已更新，但 Host Updater 重启失败：" + safeOperationError(errors.Join(err, restoreErr))
		m.appendLogLocked(PhaseManualIntervention, "Host Updater 重启未成功，已恢复旧更新器二进制，请人工重启服务")
		m.saveStateLockedOrLog("restart_self_failed")
		m.mu.Unlock()
	}
}

// snapshotUpdaterBinary 在替换前把当前二进制复制到 StateDir/host-updater.previous，
// 自更新失败时可以还原；返回空路径表示当前没有可保留的旧文件（首次安装）。
func (m *Manager) snapshotUpdaterBinary() (string, error) {
	source := strings.TrimSpace(m.config.BinaryPath)
	if source == "" {
		return "", errors.New("未配置 Host Updater 二进制路径")
	}
	if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("读取 Host Updater 二进制：%w", err)
	}
	target := filepath.Join(m.config.StateDir, "host-updater.previous")
	if err := replaceFile(source, target, 0o700); err != nil {
		return "", fmt.Errorf("保留旧 Host Updater 二进制：%w", err)
	}
	return target, nil
}

type deploymentImages struct {
	backend string
	web     string
	agent   string
}

func immutableImageRefs(repository, version string) deploymentImages {
	owner := strings.SplitN(repository, "/", 2)[0]
	tag := strings.TrimPrefix(version, "v")
	return deploymentImages{
		backend: "ghcr.io/" + owner + "/open-ai-canvas-backend:" + tag,
		web:     "ghcr.io/" + owner + "/open-ai-canvas-web:" + tag,
		agent:   "ghcr.io/" + owner + "/open-ai-canvas-yingce-agent:" + tag,
	}
}

func (m *Manager) compose(composePath, imageTag string, timeout time.Duration, stdout io.Writer, arguments ...string) error {
	return m.composeWithImages(composePath, imageTag, deploymentImages{}, timeout, stdout, arguments...)
}

func (m *Manager) composeWithImages(composePath, imageTag string, images deploymentImages, timeout time.Duration, stdout io.Writer, arguments ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	envFile := m.envPath()
	if images.backend != "" {
		var err error
		envFile, err = m.writeComposeEnvOverride(images)
		if err != nil {
			return fmt.Errorf("准备目标 Compose 环境：%w", err)
		}
		defer os.Remove(envFile)
	}
	args := []string{"compose", "--project-name", composeProjectName(m.config.InstallDir), "--env-file", envFile, "-f", composePath}
	args = append(args, arguments...)
	var stderr bytes.Buffer
	if stdout == nil {
		stdout = io.Discard
	}
	environment := []string{"CANVAS_IMAGE_TAG=" + strings.TrimPrefix(imageTag, "v")}
	// Shell 环境优先于 --env-file，必须显式覆盖，防止已导出的旧镜像绕过所选来源。
	values, err := readEnvFile(envFile)
	if err != nil {
		return err
	}
	for _, key := range []string{"CANVAS_BACKEND_IMAGE", "CANVAS_WEB_IMAGE", "CANVAS_YINGCE_AGENT_IMAGE"} {
		if value := values[key]; value != "" {
			environment = append(environment, key+"="+value)
		}
	}
	err = m.runner.Run(ctx, "docker", args, environment, stdout, &stderr)
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if len(message) > 1000 {
			message = message[len(message)-1000:]
		}
		if message != "" {
			return fmt.Errorf("docker compose %s：%s", strings.Join(arguments, " "), message)
		}
		return fmt.Errorf("docker compose %s：%w", strings.Join(arguments, " "), err)
	}
	return nil
}

func composeProjectName(installDir string) string {
	name := filepath.Base(filepath.Clean(installDir))
	if name == "." || name == string(filepath.Separator) || name == "" {
		return "open-ai-canvas"
	}
	var builder strings.Builder
	for _, char := range strings.ToLower(name) {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			builder.WriteRune(char)
		}
	}
	if result := strings.Trim(builder.String(), "-_ "); result != "" {
		return result
	}
	return "open-ai-canvas"
}

func (m *Manager) writeComposeEnvOverride(images deploymentImages) (string, error) {
	data, err := os.ReadFile(m.envPath())
	if err != nil {
		return "", err
	}
	path := filepath.Join(m.config.StateDir, ".compose-env-override-"+randomID())
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	cleanup := func() { _ = os.Remove(path) }
	if err := setEnvValue(path, "CANVAS_BACKEND_IMAGE", images.backend); err != nil {
		cleanup()
		return "", err
	}
	if err := setEnvValue(path, "CANVAS_WEB_IMAGE", images.web); err != nil {
		cleanup()
		return "", err
	}
	if err := setEnvValue(path, "CANVAS_YINGCE_AGENT_IMAGE", images.agent); err != nil {
		cleanup()
		return "", err
	}
	return path, nil
}

func (m *Manager) verifyImages(images deploymentImages) (deploymentImages, error) {
	refs := []string{images.backend, images.web, images.agent}
	digests := make([]string, 0, len(refs))
	for _, image := range refs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		var output bytes.Buffer
		var stderr bytes.Buffer
		err := m.runner.Run(ctx, "docker", []string{"image", "inspect", image, "--format", "{{json .RepoDigests}}"}, nil, &output, &stderr)
		cancel()
		if err != nil {
			return deploymentImages{}, fmt.Errorf("校验目标镜像摘要失败：%s", strings.TrimSpace(stderr.String()))
		}
		var repositoryDigests []string
		if err := json.Unmarshal(output.Bytes(), &repositoryDigests); err != nil {
			return deploymentImages{}, fmt.Errorf("解析目标镜像摘要失败：%w", err)
		}
		repository := strings.Split(image, ":")[0]
		var digest string
		for _, candidate := range repositoryDigests {
			if strings.HasPrefix(candidate, repository+"@sha256:") {
				decoded, err := hex.DecodeString(strings.TrimPrefix(candidate, repository+"@sha256:"))
				if err != nil || len(decoded) != sha256.Size {
					continue
				}
				digest = candidate
				break
			}
		}
		if digest == "" {
			return deploymentImages{}, fmt.Errorf("目标镜像 %s 未包含仓库摘要", image)
		}
		digests = append(digests, digest)
	}
	return deploymentImages{backend: digests[0], web: digests[1], agent: digests[2]}, nil
}

func setDeploymentImages(path, version string, images deploymentImages) error {
	if err := setEnvValue(path, "CANVAS_IMAGE_TAG", strings.TrimPrefix(version, "v")); err != nil {
		return err
	}
	if err := setEnvValue(path, "CANVAS_BACKEND_IMAGE", images.backend); err != nil {
		return err
	}
	if err := setEnvValue(path, "CANVAS_WEB_IMAGE", images.web); err != nil {
		return err
	}
	if err := setEnvValue(path, "CANVAS_YINGCE_AGENT_IMAGE", images.agent); err != nil {
		return err
	}
	return ensureAgentToken(path)
}

func ensureAgentToken(path string) error {
	values, err := readEnvFile(path)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(values["YINGCE_AGENT_TOKEN"])) >= 32 {
		return nil
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return fmt.Errorf("生成 Agent 服务凭证：%w", err)
	}
	return setEnvValue(path, "YINGCE_AGENT_TOKEN", hex.EncodeToString(token))
}

func (m *Manager) createBackup(version string) (Backup, error) {
	now := time.Now().UTC()
	id := "backup-" + now.Format("20060102-150405")
	path := filepath.Join(m.config.BackupDir, id+".zip")
	temporary := path + ".partial"
	file, err := os.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Backup{}, fmt.Errorf("创建备份文件：%w", err)
	}
	removeTemporary := true
	defer func() {
		_ = file.Close()
		if removeTemporary {
			_ = os.Remove(temporary)
		}
	}()
	hasher := sha256.New()
	archive := zip.NewWriter(io.MultiWriter(file, hasher))
	metadata, _ := json.MarshalIndent(map[string]any{"id": id, "version": version, "createdAt": now, "format": 1}, "", "  ")
	if err := writeZipBytes(archive, "metadata.json", metadata); err != nil {
		return Backup{}, err
	}
	databaseEntry, err := archive.CreateHeader(&zip.FileHeader{Name: "database.dump", Method: zip.Store})
	if err != nil {
		return Backup{}, err
	}
	values, err := readEnvFile(m.envPath())
	if err != nil {
		return Backup{}, err
	}
	postgresUser := firstNonEmpty(values["POSTGRES_USER"], "open_ai_canvas")
	postgresDB := firstNonEmpty(values["POSTGRES_DB"], "open_ai_canvas")
	if err := m.compose(m.composePath(), version, m.config.StepTimeout, databaseEntry, "exec", "-T", "postgres", "pg_dump", "-U", postgresUser, "-d", postgresDB, "-Fc"); err != nil {
		return Backup{}, fmt.Errorf("备份 PostgreSQL：%w", err)
	}
	dataEntry, err := archive.CreateHeader(&zip.FileHeader{Name: "backend-data.tar", Method: zip.Store})
	if err != nil {
		return Backup{}, err
	}
	// Backend 已停止；复用旧镜像与原数据卷，只执行 tar，不启动业务或依赖服务。
	if err := m.compose(m.composePath(), version, m.config.StepTimeout, dataEntry, "run", "--rm", "--no-deps", "--pull", "never", "-T", "--user", "root", "--entrypoint", "tar", "backend", "-C", "/data", "--exclude=./database-backups", "-cf", "-", "."); err != nil {
		return Backup{}, fmt.Errorf("备份数据目录：%w", err)
	}
	if err := archive.Close(); err != nil {
		return Backup{}, fmt.Errorf("完成 ZIP 备份：%w", err)
	}
	if err := file.Sync(); err != nil {
		return Backup{}, fmt.Errorf("同步 ZIP 备份：%w", err)
	}
	if err := file.Close(); err != nil {
		return Backup{}, err
	}
	if err := os.Rename(temporary, path); err != nil {
		return Backup{}, fmt.Errorf("提交 ZIP 备份：%w", err)
	}
	removeTemporary = false
	stat, err := os.Stat(path)
	if err != nil {
		_ = os.Remove(path)
		return Backup{}, err
	}
	checksum := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if err := verifyZipBackup(path, checksum); err != nil {
		// 校验失败的最终文件不会被任何状态引用，删除它以免留下无人管理的未校验备份。
		_ = os.Remove(path)
		return Backup{}, err
	}
	return Backup{ID: id, Path: path, Checksum: checksum, Size: stat.Size(), CreatedAt: now, Version: version}, nil
}

func writeZipBytes(writer *zip.Writer, name string, data []byte) error {
	entry, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = entry.Write(data)
	return err
}

func verifyZipBackup(path, expected string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	actual := "sha256:" + hex.EncodeToString(hasher.Sum(nil))
	if actual != expected {
		return fmt.Errorf("ZIP 备份校验失败：期望 %s，实际 %s", expected, actual)
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("ZIP 备份无法打开：%w", err)
	}
	defer archive.Close()
	required := map[string]bool{"metadata.json": false, "database.dump": false, "backend-data.tar": false}
	for _, entry := range archive.File {
		if _, ok := required[entry.Name]; ok && entry.UncompressedSize64 > 0 {
			required[entry.Name] = true
		}
	}
	for name, present := range required {
		if !present {
			return fmt.Errorf("ZIP 备份缺少有效文件 %s", name)
		}
	}
	return nil
}

func (m *Manager) restoreDatabase(backup Backup) error {
	if err := verifyZipBackup(backup.Path, backup.Checksum); err != nil {
		return fmt.Errorf("拒绝恢复未通过校验的备份：%w", err)
	}
	archive, err := zip.OpenReader(backup.Path)
	if err != nil {
		return err
	}
	defer archive.Close()
	var dump *zip.File
	for _, entry := range archive.File {
		if entry.Name == "database.dump" {
			dump = entry
			break
		}
	}
	if dump == nil {
		return errors.New("备份中不存在 database.dump")
	}
	// dropdb 之后备份就是唯一的数据来源，损坏时必须在这里停下。
	if err := validateDatabaseDump(dump); err != nil {
		return fmt.Errorf("拒绝恢复不可读的备份数据库：%w", err)
	}
	reader, err := dump.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	values, err := readEnvFile(m.envPath())
	if err != nil {
		return err
	}
	postgresUser := firstNonEmpty(values["POSTGRES_USER"], "open_ai_canvas")
	postgresDB := firstNonEmpty(values["POSTGRES_DB"], "open_ai_canvas")
	if postgresDB == "postgres" || strings.HasPrefix(postgresDB, "template") {
		return fmt.Errorf("拒绝覆盖 PostgreSQL 系统数据库 %q", postgresDB)
	}
	if err := m.compose(m.composePath(), backup.Version, 5*time.Minute, nil, "exec", "-T", "postgres", "dropdb", "-U", postgresUser, "--if-exists", "--force", postgresDB); err != nil {
		return fmt.Errorf("删除待恢复数据库：%w", err)
	}
	if err := m.compose(m.composePath(), backup.Version, 5*time.Minute, nil, "exec", "-T", "postgres", "createdb", "-U", postgresUser, "-O", postgresUser, postgresDB); err != nil {
		return fmt.Errorf("重建待恢复数据库：%w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), m.config.StepTimeout)
	defer cancel()
	args := []string{"compose", "--project-name", composeProjectName(m.config.InstallDir), "--env-file", m.envPath(), "-f", m.composePath(), "exec", "-T", "postgres", "pg_restore", "-U", postgresUser, "-d", postgresDB, "--no-owner", "--no-privileges"}
	var stderr bytes.Buffer
	command := execCommandWithInput{runner: m.runner, input: reader}
	if err := command.Run(ctx, "docker", args, []string{"CANVAS_IMAGE_TAG=" + strings.TrimPrefix(backup.Version, "v")}, io.Discard, &stderr); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return fmt.Errorf("恢复 PostgreSQL：%s：%w", detail, err)
		}
		return fmt.Errorf("恢复 PostgreSQL：%w", err)
	}
	return nil
}

const pgDumpCustomHeader = "PGDMP"

// validateDatabaseDump 在删除现有数据库之前确认 database.dump 可读：pg_dump -Fc 归档
// 以 "PGDMP" 开头，并且整个条目必须能完整读出（zip 读取器在结尾校验 CRC）。
func validateDatabaseDump(dump *zip.File) error {
	if dump.UncompressedSize64 < uint64(len(pgDumpCustomHeader)) {
		return errors.New("备份中的 database.dump 为空或过小")
	}
	reader, err := dump.Open()
	if err != nil {
		return fmt.Errorf("打开备份数据库：%w", err)
	}
	defer reader.Close()
	header := make([]byte, len(pgDumpCustomHeader))
	if _, err := io.ReadFull(reader, header); err != nil {
		return fmt.Errorf("读取备份数据库头：%w", err)
	}
	if string(header) != pgDumpCustomHeader {
		return errors.New("备份中的 database.dump 不是 pg_dump 自定义格式归档")
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return fmt.Errorf("备份数据库无法完整读取：%w", err)
	}
	return nil
}

type execCommandWithInput struct {
	runner commandRunner
	input  io.Reader
}

func (c execCommandWithInput) Run(ctx context.Context, name string, args, environment []string, stdout, stderr io.Writer) error {
	runner, ok := c.runner.(execRunner)
	if !ok {
		return errors.New("当前命令执行器不支持标准输入")
	}
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = runner.dir
	command.Env = append(os.Environ(), environment...)
	command.Stdin = c.input
	command.Stdout = stdout
	command.Stderr = stderr
	return command.Run()
}

func (m *Manager) verifyHealthy(targetVersion string) error {
	healthURL := m.healthURL()
	deadline := time.Now().Add(10 * time.Minute)
	stableSince := time.Time{}
	for time.Now().Before(deadline) {
		if err := m.checkHealthOnce(healthURL, targetVersion); err != nil {
			stableSince = time.Time{}
		} else if stableSince.IsZero() {
			stableSince = time.Now()
		} else if time.Since(stableSince) >= m.config.StableWindow {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("目标版本 %s 未在健康检查窗口内稳定就绪", targetVersion)
}

func (m *Manager) healthURL() string {
	if configured := strings.TrimSpace(m.config.HealthURL); configured != "" {
		return configured
	}
	values, err := readEnvFile(m.envPath())
	if err != nil {
		return "http://127.0.0.1:3000/api/health/ready"
	}
	return "http://127.0.0.1:" + firstNonEmpty(values["CANVAS_HTTP_PORT"], "3000") + "/api/health/ready"
}

func (m *Manager) checkHealthOnce(healthURL, targetVersion string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// healthURL 可能来自 .env 的 CANVAS_HTTP_PORT，端口非法时这里会返回 nil 请求，
	// 继续调用 Do(nil) 会在后台 goroutine 里 panic 掉整个更新器。
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return fmt.Errorf("构造健康检查请求：%w", err)
	}
	response, err := m.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("健康接口返回 HTTP %d", response.StatusCode)
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			Build struct {
				Version string `json:"version"`
			} `json:"build"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 256<<10)).Decode(&payload); err != nil {
		return err
	}
	if payload.Code != 0 {
		return errors.New("健康接口业务状态异常")
	}
	if IsReleaseVersion(targetVersion) && payload.Data.Build.Version != "" && CompareVersions(payload.Data.Build.Version, targetVersion) != 0 {
		return fmt.Errorf("运行版本仍为 %s，期望 %s", payload.Data.Build.Version, targetVersion)
	}
	return nil
}

func readEnvFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s：%w", path, err)
	}
	values := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), "\"")
		}
	}
	return values, nil
}

func setEnvValue(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	found := false
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, key+"=") {
			lines[index] = key + "=" + value
			found = true
		}
	}
	if !found {
		lines = append(lines, key+"="+value)
	}
	stat, err := os.Stat(path)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".env-*.tmp")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(stat.Mode().Perm()); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryName, path)
}

func replaceFile(source, target string, mode os.FileMode) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if mode == 0 {
		if stat, statErr := os.Stat(target); statErr == nil {
			mode = stat.Mode().Perm()
		} else {
			mode = 0o600
		}
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".compose-*.tmp")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(mode); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryName, target)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
