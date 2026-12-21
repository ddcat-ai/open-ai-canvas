package backup

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Must match database.postgresSchemaMigrationLockID: export and schema changes
// cannot overlap even though pg_dump runs in its own read-only connection.
const migrationLockID int64 = 73123910420260830

var pgVersionPattern = regexp.MustCompile(`PostgreSQL\)\s+(\d+)`)

func postgresCapability(ctx context.Context, source Source) (string, error) {
	if _, err := postgresEnvironment(source.DSN); err != nil {
		return "", err
	}
	var version int
	if err := source.DB.QueryRowContext(ctx, "SHOW server_version_num").Scan(&version); err != nil {
		return "", errors.New("无法读取 PostgreSQL 版本")
	}
	major := version / 10000
	for _, candidate := range []string{"pg_dump17", "/usr/libexec/postgresql17/pg_dump", "/usr/lib/postgresql/17/bin/pg_dump", "pg_dump"} {
		binary, err := exec.LookPath(candidate)
		if err != nil {
			continue
		}
		checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		command := exec.CommandContext(checkCtx, binary, "--version")
		command.WaitDelay = time.Second
		output, err := command.Output()
		cancel()
		match := pgVersionPattern.FindSubmatch(output)
		if err == nil && len(match) == 2 {
			clientMajor, _ := strconv.Atoi(string(match[1]))
			if clientMajor >= major {
				return binary, nil
			}
		}
	}
	return "", fmt.Errorf("缺少兼容的 pg_dump，请安装 PostgreSQL %d 或更新版本客户端（镜像内置 17）", major)
}

func snapshotPostgres(ctx context.Context, source Source, filename string, rate int64) error {
	binary, err := postgresCapability(ctx, source)
	if err != nil {
		return err
	}
	environment, err := postgresEnvironment(source.DSN)
	if err != nil {
		return err
	}
	connection, err := source.DB.Conn(ctx)
	if err != nil {
		return errors.New("无法获取 PostgreSQL 备份协调连接")
	}
	defer connection.Close()
	var acquired bool
	if err := connection.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", migrationLockID).Scan(&acquired); err != nil || !acquired {
		return errors.New("数据库结构迁移正在运行或协调锁不可用，请稍后备份")
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var released bool
		if err := connection.QueryRowContext(unlockCtx, "SELECT pg_advisory_unlock($1)", migrationLockID).Scan(&released); err != nil || !released {
			// Never return a connection with a session lock to the application pool.
			_ = connection.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("无法创建 PostgreSQL 备份文件")
	}
	defer file.Close()
	writer := &boundedWriter{ctx: ctx, target: file, max: MaxArtifactBytes, rate: rate}
	command := exec.CommandContext(ctx, binary, "--format=custom", "--compress=0", "--lock-wait-timeout=2s", "--no-password")
	command.Env = environment
	command.Stdout = writer
	// pg_dump diagnostics may contain connection strings, usernames or SQL data.
	command.Stderr = io.Discard
	command.WaitDelay = 2 * time.Second
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if writer.failure != nil {
			return writer.failure
		}
		return errors.New("PostgreSQL 导出失败，请检查客户端版本、数据库权限和锁等待情况")
	}
	if writer.written < 5 {
		return errors.New("PostgreSQL 导出结果为空或不完整")
	}
	if err := file.Sync(); err != nil {
		return errors.New("PostgreSQL 备份同步失败")
	}
	if err := file.Close(); err != nil {
		return errors.New("PostgreSQL 备份关闭失败")
	}
	restore := filepath.Join(filepath.Dir(binary), strings.Replace(filepath.Base(binary), "pg_dump", "pg_restore", 1))
	checkCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	check := exec.CommandContext(checkCtx, restore, "--list", filename)
	check.Stdout, check.Stderr = io.Discard, io.Discard
	check.Env = environment
	check.WaitDelay = 2 * time.Second
	if err := check.Run(); err != nil {
		return errors.New("PostgreSQL 备份目录校验失败，请检查同版本 pg_restore 是否可用")
	}
	return nil
}

func postgresEnvironment(dsn string) ([]string, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("PostgreSQL 备份缺少数据库连接配置")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("PostgreSQL 连接配置无法解析")
	}
	values, err := connectionParameters(dsn)
	if err != nil {
		return nil, err
	}
	for _, fallback := range config.Fallbacks {
		if fallback.Host != config.Host || fallback.Port != config.Port {
			return nil, errors.New("自动备份暂不支持多主机 PostgreSQL 连接串，请使用固定数据库入口")
		}
	}
	// pgx and libpq share these TLS options; preserve their original values so
	// exporting never silently weakens certificate verification or loses mTLS.
	mapping := map[string]string{
		"sslmode": "PGSSLMODE", "sslrootcert": "PGSSLROOTCERT", "sslcert": "PGSSLCERT", "sslkey": "PGSSLKEY",
		"sslpassword": "PGSSLPASSWORD", "sslcrl": "PGSSLCRL", "sslcrldir": "PGSSLCRLDIR", "sslnegotiation": "PGSSLNEGOTIATION",
		"channel_binding": "PGCHANNELBINDING", "target_session_attrs": "PGTARGETSESSIONATTRS",
	}
	for parameter, variable := range mapping {
		if _, exists := values[parameter]; !exists {
			values[parameter] = os.Getenv(variable)
		}
	}
	if values["service"] != "" || os.Getenv("PGSERVICE") != "" {
		return nil, errors.New("自动备份暂不支持 pg_service 配置，请使用明确的数据库连接串")
	}
	if values["sslmode"] == "" {
		values["sslmode"] = "prefer"
	}
	environment := make([]string, 0, len(os.Environ())+16)
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		if !strings.HasPrefix(strings.ToUpper(name), "PG") && !strings.EqualFold(name, "DATABASE_URL") {
			environment = append(environment, value)
		}
	}
	environment = append(environment, "PGHOST="+config.Host, "PGPORT="+strconv.Itoa(int(config.Port)), "PGDATABASE="+config.Database,
		"PGUSER="+config.User, "PGPASSWORD="+config.Password, "PGCONNECT_TIMEOUT=5", "PGAPPNAME=yingce-database-backup", "PGOPTIONS=-c default_transaction_read_only=on")
	for parameter, variable := range mapping {
		if value := values[parameter]; value != "" {
			environment = append(environment, variable+"="+value)
		}
	}
	return environment, nil
}

// Only extract libpq connection options after pgx has validated the DSN. Values
// remain environment variables, never shell text or process command arguments.
func connectionParameters(dsn string) (map[string]string, error) {
	values := make(map[string]string)
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return nil, errors.New("PostgreSQL 连接配置无效")
		}
		for key, items := range parsed.Query() {
			if len(items) > 0 {
				values[key] = items[len(items)-1]
			}
		}
		return values, nil
	}
	for rest := strings.TrimSpace(dsn); rest != ""; rest = strings.TrimSpace(rest) {
		index := strings.IndexByte(rest, '=')
		if index < 1 {
			return nil, errors.New("PostgreSQL 连接参数无效")
		}
		key := strings.TrimSpace(rest[:index])
		rest = strings.TrimLeft(rest[index+1:], " \t\r\n")
		quoted := strings.HasPrefix(rest, "'")
		if quoted {
			rest = rest[1:]
		}
		var value strings.Builder
		for len(rest) > 0 {
			char := rest[0]
			rest = rest[1:]
			if char == '\\' && len(rest) > 0 {
				value.WriteByte(rest[0])
				rest = rest[1:]
				continue
			}
			if (quoted && char == '\'') || (!quoted && strings.ContainsRune(" \t\r\n", rune(char))) {
				break
			}
			value.WriteByte(char)
		}
		values[key] = value.String()
	}
	return values, nil
}
