//go:build cgo

package backup

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"
)

func sqliteCapability(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return errors.New("SQLite 连接不可用")
	}
	defer conn.Close()
	return conn.Raw(func(raw any) error {
		if _, ok := raw.(*sqlite3.SQLiteConn); !ok {
			return errors.New("SQLite 在线备份需要当前应用使用的 sqlite3 驱动")
		}
		return nil
	})
}

func snapshotSQLite(ctx context.Context, source *sql.DB, filename string, rate int64) error {
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.New("无法创建 SQLite 备份副本")
	}
	if err := file.Close(); err != nil {
		return err
	}
	uriPath := filepath.ToSlash(filename)
	if filepath.VolumeName(filename) != "" && !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	address := &url.URL{Scheme: "file", Path: uriPath}
	query := url.Values{"_journal_mode": {"DELETE"}, "_busy_timeout": {"0"}}
	address.RawQuery = query.Encode()
	destination, err := sql.Open("sqlite3", address.String())
	if err != nil {
		return errors.New("无法打开 SQLite 备份副本")
	}
	defer destination.Close()
	destination.SetMaxOpenConns(1)
	if err := copySQLitePages(ctx, source, destination, rate); err != nil {
		return err
	}
	var check string
	if err := destination.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check); err != nil || check != "ok" {
		return errors.New("SQLite 备份副本完整性检查未通过")
	}
	return destination.Close()
}

func copySQLitePages(ctx context.Context, source, destination *sql.DB, rate int64) error {
	src, err := source.Conn(ctx)
	if err != nil {
		return errors.New("无法获取 SQLite 备份连接")
	}
	defer src.Close()
	var pageSize int64
	if err := src.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil || pageSize <= 0 {
		return errors.New("无法读取 SQLite 页大小")
	}
	dst, err := destination.Conn(ctx)
	if err != nil {
		return errors.New("无法获取 SQLite 副本连接")
	}
	defer dst.Close()
	return src.Raw(func(rawSource any) error {
		sourceConn, ok := rawSource.(*sqlite3.SQLiteConn)
		if !ok {
			return errors.New("SQLite 驱动不支持在线备份")
		}
		return dst.Raw(func(rawDestination any) error {
			destinationConn, ok := rawDestination.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("SQLite 副本驱动不支持在线备份")
			}
			copier, err := destinationConn.Backup("main", sourceConn, "main")
			if err != nil {
				return errors.New("无法开始 SQLite 在线备份")
			}
			finished := false
			defer func() {
				if !finished {
					_ = copier.Finish()
				}
			}()
			lastProgress, previousRemaining := time.Now(), -1
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				started := time.Now()
				done, err := copier.Step(64)
				if err != nil {
					return errors.New("SQLite 在线备份失败")
				}
				if int64(copier.PageCount()) > MaxArtifactBytes/pageSize {
					return errSizeLimit
				}
				if done {
					finished = true
					if err := copier.Finish(); err != nil {
						return errors.New("SQLite 在线备份未能完成")
					}
					return nil
				}
				remaining := copier.Remaining()
				if previousRemaining < 0 || remaining < previousRemaining {
					lastProgress = time.Now()
				}
				previousRemaining = remaining
				if time.Since(lastProgress) > 30*time.Second {
					return errors.New("SQLite 持续繁忙，备份 30 秒无进展，请在低峰期重试")
				}
				// Step releases SQLite locks between calls, allowing normal writes.
				delay := 10 * time.Millisecond
				if rate > 0 {
					delay = max(delay, time.Duration(float64(64*pageSize)/float64(rate)*float64(time.Second))-time.Since(started))
				}
				if err := waitContext(ctx, delay); err != nil {
					return err
				}
			}
		})
	})
}
