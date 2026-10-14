#!/usr/bin/env bash
set -Eeuo pipefail

SOURCE_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
PYTHON_BIN="${PYTHON_BIN:-python3}"
COMMAND="${1:-help}"
[[ $# -eq 0 ]] || shift
PROJECT=""
ENV_FILE=""
PUBLIC_URL=""
COMPOSE_FILE="$SOURCE_DIR/docker-compose.server.yml"

fail() { printf 'Custom server deployment: %s\n' "$1" >&2; exit 1; }
usage() {
    printf '%s\n' \
        'Usage: bash scripts/server-source.sh <init|check|build|up|ps> --project <name> --env-file <private-path>' \
        'Optional: --compose-file docker-compose.server.legacy.yml for mt-backend/mt-web upgrades.' \
        'init additionally requires --public-url https://your-domain.' \
        'init/up are for a new installation; existing deployments use server-upgrade.sh.' \
        'Requirements: Linux, Docker Engine + Compose v2, Python 3; OpenSSL for init.' \
        'Official Host Updater is disabled. No git pull or remote source installation is performed.'
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --project) [[ $# -ge 2 ]] || fail "Missing project"; PROJECT="$2"; shift 2 ;;
        --env-file) [[ $# -ge 2 ]] || fail "Missing env file"; ENV_FILE="$2"; shift 2 ;;
        --public-url) [[ $# -ge 2 ]] || fail "Missing public URL"; PUBLIC_URL="$2"; shift 2 ;;
        --compose-file) [[ $# -ge 2 ]] || fail "Missing Compose file"; COMPOSE_FILE="$2"; shift 2 ;;
        --help|-h) usage; exit 0 ;;
        *) fail "Unknown argument" ;;
    esac
done
if [[ "$COMMAND" == help || "$COMMAND" == --help || "$COMMAND" == -h ]]; then
    usage
    exit 0
fi
case "$COMMAND" in init|check|build|up|ps) ;; *) fail "Unknown command" ;; esac
[[ "$PROJECT" =~ ^[a-z0-9][a-z0-9_-]*$ ]] || fail "Pass --project explicitly using the existing Compose project name"
[[ -n "$ENV_FILE" ]] || fail "Pass --env-file explicitly; no default env is loaded"
[[ "$ENV_FILE" == /* ]] || ENV_FILE="$PWD/$ENV_FILE"
[[ -d "$(dirname -- "$ENV_FILE")" ]] || fail "The private env parent directory must already exist"
ENV_FILE="$(cd -- "$(dirname -- "$ENV_FILE")" && pwd)/$(basename -- "$ENV_FILE")"
MARKER="${ENV_FILE}.new-install"
command -v "$PYTHON_BIN" >/dev/null 2>&1 || fail "Python 3 is required for structured configuration checks"
command -v docker >/dev/null 2>&1 || fail "Docker Engine and Compose v2 are required"
docker compose version >/dev/null 2>&1 || fail "Docker Compose v2 is required"
[[ -f "$SOURCE_DIR/SOURCE_RELEASE.json" ]] || fail "The custom SOURCE_RELEASE.json manifest is missing"
[[ "$COMPOSE_FILE" == /* ]] || COMPOSE_FILE="$SOURCE_DIR/$COMPOSE_FILE"
[[ -f "$COMPOSE_FILE" && ! -L "$COMPOSE_FILE" ]] || fail "Custom server Compose is missing or is a symbolic link"
COMPOSE_FILE="$(cd -- "$(dirname -- "$COMPOSE_FILE")" && pwd)/$(basename -- "$COMPOSE_FILE")"
case "$COMPOSE_FILE" in
    "$SOURCE_DIR/docker-compose.server.yml"|"$SOURCE_DIR/docker-compose.server.legacy.yml") ;;
    *) fail "Choose a reviewed server Compose from this custom source release" ;;
esac

compose() {
    docker compose --project-directory "$SOURCE_DIR" --project-name "$PROJECT" \
        --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

require_engine() {
    [[ "$(uname -s)" == Linux ]] || fail "Run this operation on the Linux server"
    docker info --format '{{.ServerVersion}}' >/dev/null 2>&1 || fail "Docker Engine is unavailable"
}

check_environment() {
    [[ -f "$ENV_FILE" && ! -L "$ENV_FILE" ]] || fail "The explicit private env file is missing or is a symbolic link"
    if [[ "$(uname -s)" == Linux ]]; then
        case "$(stat -c '%a' "$ENV_FILE")" in
            400|600) ;;
            *) fail "Restrict the private env file with chmod 600 before continuing" ;;
        esac
    fi
    compose config --quiet
    compose config --format json | "$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" config --project "$PROJECT"
}

init_environment() {
    require_engine
    command -v openssl >/dev/null 2>&1 || fail "OpenSSL is required to generate random credentials"
    [[ ! -e "$ENV_FILE" && ! -e "$MARKER" ]] || fail "init never replaces an existing env or installation marker"
    [[ ! -e "$SOURCE_DIR/.env" ]] || fail "Existing source .env detected; use the upgrade inspection workflow"
    local existing_containers existing_volumes volume database_password agent_token version
    existing_containers="$(docker ps -aq --filter "label=com.docker.compose.project=$PROJECT")"
    existing_volumes="$(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT")"
    [[ -z "$existing_containers" && -z "$existing_volumes" ]] || fail "Project already has containers or data volumes; use server-upgrade.sh"
    for volume in backend-data postgres-data redis-data web-data; do
        if docker volume inspect "${PROJECT}_${volume}" >/dev/null 2>&1; then
            fail "An existing project data volume was found; init refuses to create new database credentials"
        fi
    done
    PUBLIC_URL="$("$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" url --url "$PUBLIC_URL")"
    version="$("$PYTHON_BIN" -c 'import json,sys; print(json.load(open(sys.argv[1], encoding="utf-8"))["version"])' "$SOURCE_DIR/SOURCE_RELEASE.json")"
    database_password="$(openssl rand -hex 32)"
    agent_token="$(openssl rand -hex 32)"
    umask 077
    # Credentials are written only into the private operator-supplied env file.
    (
        set -o noclobber
        printf '%s\n' \
            'POSTGRES_DB=open_ai_canvas' \
            'POSTGRES_USER=open_ai_canvas' \
            "POSTGRES_PASSWORD=$database_password" \
            "DATABASE_URL=postgresql://open_ai_canvas:$database_password@postgres:5432/open_ai_canvas?sslmode=disable" \
            "YINGCE_AGENT_TOKEN=$agent_token" \
            'CANVAS_POSTGRES_IMAGE=postgres:17-alpine' \
            'CANVAS_REDIS_IMAGE=redis:7.4-alpine' \
            'CANVAS_DATA_PATH=backend-data' \
            'CANVAS_POSTGRES_DATA_PATH=postgres-data' \
            'CANVAS_REDIS_DATA_PATH=redis-data' \
            'CANVAS_WEB_DATA_PATH=web-data' \
            'CANVAS_HTTP_BIND=127.0.0.1' \
            'CANVAS_HTTP_PORT=3000' \
            "CANVAS_PUBLIC_BASE_URL=$PUBLIC_URL" \
            "CANVAS_CORS_ORIGINS=$PUBLIC_URL" \
            'CANVAS_REGISTRATION_ENABLED=false' \
            'CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS=' \
            "CANVAS_BUILD_VERSION=$version" > "$ENV_FILE"
        printf '%s\n' "$PROJECT" > "$MARKER"
    )
    printf 'Created a private env for a new project. Credentials were not printed.\n'
    check_environment
    check_new_install_volumes fresh
}

check_new_install_volumes() {
    local mode="$1" volume_list name key owner volume_key
    volume_list="$(compose config --format json | "$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" new-volume-names --project "$PROJECT")"
    while read -r name key; do
        if docker volume inspect "$name" >/dev/null 2>&1; then
            [[ "$mode" != fresh ]] || fail "A resolved data volume already exists; use the upgrade workflow"
            owner="$(docker volume inspect --format '{{index .Labels "com.docker.compose.project"}}' "$name")"
            volume_key="$(docker volume inspect --format '{{index .Labels "com.docker.compose.volume"}}' "$name")"
            [[ "$owner" == "$PROJECT" && "$volume_key" == "$key" ]] || fail "A data volume belongs to another deployment; use the upgrade workflow"
        fi
    done <<< "$volume_list"
}

stamp_build() {
    CANVAS_BUILD_VERSION="$("$PYTHON_BIN" "$SOURCE_DIR/scripts/server-release-info.py" version)"
    CANVAS_BUILD_COMMIT="$("$PYTHON_BIN" "$SOURCE_DIR/scripts/server-release-info.py" commit)"
    CANVAS_BUILD_TIME="${CANVAS_BUILD_TIME:-$(date -u '+%Y-%m-%dT%H:%M:%SZ')}"
    export CANVAS_BUILD_VERSION CANVAS_BUILD_COMMIT CANVAS_BUILD_TIME
}

check_custom_images() {
    local image version revision expected expected_revision image_id image_list
    expected="$("$PYTHON_BIN" "$SOURCE_DIR/scripts/server-release-info.py" version)"
    expected_revision="$("$PYTHON_BIN" "$SOURCE_DIR/scripts/server-release-info.py" commit)"
    image_list="$(compose config --format json | "$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" images --project "$PROJECT")"
    while IFS= read -r image; do
        version="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' -- "$image")"
        [[ "$version" == "$expected" ]] || fail "A custom image has missing or mismatched release metadata; run the custom build command first"
        revision="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' -- "$image")"
        [[ "$revision" == "$expected_revision" ]] || fail "A custom image was built from a different source commit"
        image_id="$(docker image inspect --format '{{.Id}}' -- "$image")"
        printf 'Custom release %s: %s (%s)\n' "$version" "$image" "$image_id"
    done <<< "$image_list"
}

build_images() {
    require_engine
    stamp_build
    check_environment
    local service_list services=()
    service_list="$(compose config --format json | "$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" build-services --project "$PROJECT")"
    mapfile -t services <<< "$service_list"
    compose build "${services[@]}"
    check_custom_images
    printf 'Custom images built. Runtime/database validation is still required.\n'
}

start_new_project() {
    require_engine
    [[ -f "$MARKER" && ! -L "$MARKER" ]] || fail "up is limited to init-created new installations; use server-upgrade.sh for an existing server"
    [[ "$(< "$MARKER")" == "$PROJECT" ]] || fail "New-install marker belongs to a different project"
    check_environment
    check_custom_images
    check_new_install_volumes owned
    compose up -d --no-build --wait --wait-timeout 180 postgres redis yingce-agent
    local schema_status
    schema_status="$(compose run --rm --no-deps migrate status)"
    printf '%s\n' "$schema_status" | "$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" schema
    local service_list services=()
    service_list="$(compose config --format json | "$PYTHON_BIN" "$SOURCE_DIR/scripts/server-config-check.py" build-services --project "$PROJECT")"
    mapfile -t services <<< "$service_list"
    compose run --rm --no-deps --entrypoint sh "${services[0]}" -ec \
        'test -w /data; if test -e /data/.settings-key; then test -r /data/.settings-key; fi; command -v ffmpeg >/dev/null; command -v ffprobe >/dev/null'
    # Database state was checked first; a failure here leaves backend/web stopped.
    compose run --rm --no-deps migrate up
    compose run --rm --no-deps migrate verify
    compose up -d --no-build --wait --wait-timeout 600
    compose ps
    printf 'Services started. Complete login, upload, SSE and business checks through the HTTPS proxy.\n'
}

case "$COMMAND" in
    init) init_environment ;;
    check) check_environment ;;
    build) build_images ;;
    up) start_new_project ;;
    ps) check_environment; compose ps ;;
esac
