// Package backup creates bounded, encrypted database snapshots without loading
// the database into memory. It never restores or modifies the source database.
package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"filippo.io/age"
)

// MaxArtifactBytes keeps artifacts within the existing single-object upload path.
const MaxArtifactBytes int64 = 4 << 30

var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)
var errSizeLimit = errors.New("数据库备份超过 4 GiB，当前单对象上传不支持，请使用专用备份工具")

type Source struct {
	Driver  string
	DSN     string
	DB      *sql.DB
	DataDir string
}

type Options struct {
	ID                string
	Directory         string
	Recipient         string
	MaxBytesPerSecond int64
	Timeout           time.Duration
}

type Artifact struct {
	Path         string
	Filename     string
	Size         int64
	SHA256       string
	DatabaseType string
}

func driverName(source Source) string {
	switch strings.ToLower(strings.TrimSpace(source.Driver)) {
	case "", "sqlite", "sqlite3":
		return "sqlite"
	case "postgres", "postgresql":
		return "postgres"
	default:
		return ""
	}
}

func Capability(ctx context.Context, source Source) error {
	if source.DB == nil {
		return errors.New("数据库连接不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	switch driverName(source) {
	case "sqlite":
		return sqliteCapability(ctx, source.DB)
	case "postgres":
		_, err := postgresCapability(ctx, source)
		return err
	default:
		return errors.New("当前数据库类型不支持自动备份")
	}
}

func Create(ctx context.Context, source Source, opts Options) (artifact Artifact, err error) {
	if !safeID.MatchString(opts.ID) || strings.TrimSpace(opts.Directory) == "" || strings.TrimSpace(source.DataDir) == "" {
		return artifact, errors.New("备份 ID 或目录无效")
	}
	recipient, err := age.ParseX25519Recipient(opts.Recipient)
	if err != nil {
		return artifact, errors.New("备份恢复公钥无效")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Minute
	}
	if opts.MaxBytesPerSecond <= 0 {
		opts.MaxBytesPerSecond = 8 << 20
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	if err := Capability(ctx, source); err != nil {
		return artifact, err
	}
	directory, err := filepath.Abs(opts.Directory)
	if err != nil {
		return artifact, errors.New("备份目录无效")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return artifact, errors.New("无法创建备份目录")
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return artifact, errors.New("备份目录必须是普通目录")
	}
	if err := os.Chmod(directory, 0o700); err != nil {
		return artifact, errors.New("无法限制备份目录权限")
	}
	if err := preflightSpace(ctx, source, directory); err != nil {
		return artifact, err
	}
	filename := "backup-" + opts.ID + ".zip.age"
	target := filepath.Join(directory, filename)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return artifact, errors.New("该备份文件已存在或无法读取，未覆盖")
	}
	work, err := os.MkdirTemp(directory, ".backup-"+opts.ID+"-")
	if err != nil {
		return artifact, errors.New("无法创建备份临时目录")
	}
	// work is created by this call under the validated directory, never user input.
	defer os.RemoveAll(work)
	snapshot := filepath.Join(work, "database.snapshot")
	switch driverName(source) {
	case "sqlite":
		err = snapshotSQLite(ctx, source.DB, snapshot, opts.MaxBytesPerSecond)
	case "postgres":
		err = snapshotPostgres(ctx, source, snapshot, opts.MaxBytesPerSecond)
	}
	if err != nil {
		return artifact, err
	}
	if info, err := os.Stat(snapshot); err != nil || info.Size() > MaxArtifactBytes {
		return artifact, errors.New("备份副本不可读或超过 4 GiB")
	}
	partial := filepath.Join(work, filename+".partial")
	file, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return artifact, errors.New("无法创建加密备份文件")
	}
	defer file.Close()
	hash := sha256.New()
	limited := &boundedWriter{ctx: ctx, target: io.MultiWriter(file, hash), max: MaxArtifactBytes}
	encrypted, err := age.Encrypt(limited, recipient)
	if err != nil {
		return artifact, errors.New("无法初始化备份加密")
	}
	archive := zip.NewWriter(encrypted)
	keyPath := filepath.Join(source.DataDir, ".settings-key")
	keyInfo, keyErr := os.Lstat(keyPath)
	if keyErr != nil && !errors.Is(keyErr, os.ErrNotExist) {
		return artifact, errors.New("无法读取 .settings-key，停止备份")
	}
	if keyErr == nil && (!keyInfo.Mode().IsRegular() || keyInfo.Size() != 32) {
		return artifact, errors.New(".settings-key 不是有效的 32 字节普通文件，停止备份")
	}
	metadata, _ := json.Marshal(map[string]any{"format": 1, "id": opts.ID, "databaseType": driverName(source), "createdAt": time.Now().UTC(), "encryption": "age-X25519", "scope": "database-and-settings-key", "settingsKeyIncluded": keyErr == nil})
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: "metadata.json", Method: zip.Store})
	if err == nil {
		_, err = entry.Write(metadata)
	}
	if err != nil {
		return artifact, err
	}
	databaseName := "database.dump"
	if driverName(source) == "sqlite" {
		databaseName = "database.sqlite"
	}
	if err := addFile(ctx, archive, snapshot, databaseName, opts.MaxBytesPerSecond); err != nil {
		return artifact, err
	}
	if keyErr == nil {
		if err := addFile(ctx, archive, keyPath, ".settings-key", 0); err != nil {
			return artifact, err
		}
	}
	if err := archive.Close(); err != nil {
		return artifact, err
	}
	if err := encrypted.Close(); err != nil {
		return artifact, err
	}
	if err := file.Sync(); err != nil {
		return artifact, errors.New("备份文件同步失败")
	}
	if err := file.Close(); err != nil {
		return artifact, errors.New("备份文件关闭失败")
	}
	if err := ctx.Err(); err != nil {
		return artifact, err
	}
	// Link publishes atomically without replacing an artifact from another worker.
	if err := os.Link(partial, target); err != nil {
		return artifact, errors.New("无法原子发布备份文件，未覆盖已有备份")
	}
	if err := syncDirectory(directory); err != nil {
		_ = os.Remove(target)
		return artifact, errors.New("无法同步备份目录，备份未发布")
	}
	return Artifact{Path: target, Filename: filename, Size: limited.written, SHA256: hex.EncodeToString(hash.Sum(nil)), DatabaseType: driverName(source)}, nil
}

func addFile(ctx context.Context, archive *zip.Writer, filename, name string, rate int64) error {
	file, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("读取备份项 %s 失败", name)
	}
	defer file.Close()
	header := &zip.FileHeader{Name: name, Method: zip.Store}
	header.SetMode(0o600)
	entry, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	writer := &boundedWriter{ctx: ctx, target: entry, max: MaxArtifactBytes, rate: rate}
	_, err = io.CopyBuffer(writer, struct{ io.Reader }{file}, make([]byte, 64<<10))
	return err
}

type boundedWriter struct {
	ctx     context.Context
	target  io.Writer
	max     int64
	rate    int64
	written int64
	next    time.Time
	failure error
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(len(data)) > w.max-w.written {
		w.failure = errSizeLimit
		return 0, errSizeLimit
	}
	if w.rate > 0 {
		if err := waitContext(w.ctx, time.Until(w.next)); err != nil {
			return 0, err
		}
		w.next = time.Now().Add(time.Duration(float64(len(data)) / float64(w.rate) * float64(time.Second)))
	}
	n, err := w.target.Write(data)
	w.written += int64(n)
	return n, err
}

func preflightSpace(ctx context.Context, source Source, directory string) error {
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var estimated int64
	if driverName(source) == "sqlite" {
		var pages, pageSize int64
		if source.DB.QueryRowContext(queryCtx, "PRAGMA page_count").Scan(&pages) != nil || source.DB.QueryRowContext(queryCtx, "PRAGMA page_size").Scan(&pageSize) != nil || pages < 0 || pageSize <= 0 {
			return errors.New("无法估算 SQLite 备份空间")
		}
		if pages > MaxArtifactBytes/pageSize {
			return errSizeLimit
		}
		estimated = pages * pageSize
	} else {
		if source.DB.QueryRowContext(queryCtx, "SELECT pg_database_size(current_database())").Scan(&estimated) != nil || estimated < 0 {
			return errors.New("无法估算 PostgreSQL 备份空间")
		}
		estimated = min(estimated, MaxArtifactBytes)
	}
	available, err := availableBytes(directory)
	if err != nil {
		return errors.New("无法检查备份目录可用空间")
	}
	required := uint64(estimated*2 + 512<<20)
	if available < required {
		return fmt.Errorf("备份磁盘空间不足：预计至少需要 %d MiB，可用 %d MiB", required>>20, available>>20)
	}
	return nil
}

func waitContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
