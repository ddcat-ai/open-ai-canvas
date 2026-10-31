#!/bin/sh
# Dump the production PostgreSQL database from its Docker container.
# Intended to run from cron on the host; no credentials are written to disk.
set -eu

CONTAINER="${POSTGRES_BACKUP_CONTAINER:-agent-zysl-postgres-1}"
BACKUP_DIR="${POSTGRES_BACKUP_DIR:-/www/agent-zysl-private/backups/postgres}"
RETENTION_DAYS="${POSTGRES_BACKUP_RETENTION_DAYS:-14}"

umask 077
mkdir -p "$BACKUP_DIR"

timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
target="$BACKUP_DIR/postgres-$timestamp.dump"
temporary="$BACKUP_DIR/.postgres-$timestamp.dump.tmp"

cleanup() {
    rm -f "$temporary"
}
trap cleanup EXIT HUP INT TERM

docker exec -i "$CONTAINER" sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > "$temporary"

size="$(wc -c < "$temporary" | tr -d ' ')"
if [ "$size" -lt 1024 ]; then
    echo "postgres backup failed: dump is only ${size} bytes" >&2
    exit 1
fi

mv "$temporary" "$target"
sha256sum "$target" > "$target.sha256"
find "$BACKUP_DIR" -type f \( -name 'postgres-*.dump' -o -name 'postgres-*.dump.sha256' \) -mtime +"$RETENTION_DAYS" -delete

echo "postgres backup ok: $target (${size} bytes)"
