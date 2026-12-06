#!/usr/bin/env bash
set -euo pipefail
umask 077
bundle=$(cd "$(dirname "$0")" && pwd)
cd /opt/newapi
exec 9>.video-release.lock
flock -n 9
[[ $(uname -m) == x86_64 ]]
([[ -f compose.yml ]] && cd "$bundle" && sha256sum -c SHA256SUMS)
current=$(docker compose ps -q app)
[[ -n $current ]]
[[ $(docker inspect -f '{{ index .Config.Labels "com.docker.compose.project.config_files" }}' "$current") == /opt/newapi/compose.yml ]]
version=v1.0.0-rc.52+yingce.video.3
running_version() {
    docker exec "$1" wget -qO- http://127.0.0.1:3000/api/status | python3 -c 'import json,sys; response=json.load(sys.stdin); assert response["success"]; print(response["data"]["version"])'
}
current_version=$(running_version "$current")
if [[ $current_version == "$version" ]]; then
    echo "Video extension is already running ($version)."
    exit 0
fi
[[ $current_version == v1.0.0-rc.52 || $current_version == v1.0.0-rc.52+yingce.video.[12] ]]
release=$(date -u +%Y%m%dT%H%M%SZ)-$$
base=newapi-video-base:$release
image=newapi-video:rc52-$release
if [[ $current_version != v1.0.0-rc.52 ]]; then
    parent=$(docker image inspect -f '{{.Parent}}' "$(docker inspect -f '{{.Image}}' "$current")")
    docker tag "$parent" "$base"
else
    docker tag "$(docker inspect -f '{{.Image}}' "$current")" "$base"
fi
docker build --pull=false --network=none --build-arg "BASE=$base" -t "$image" "$bundle"
docker run --rm --network none --entrypoint /new-api -v "$bundle/fixtures.json:/checks/fixtures.json:ro" -v "$bundle/plugin.js:/checks/plugin.js:ro" "$image" plugin test /checks/plugin.js --fixture /checks/fixtures.json
backup=/opt/newapi/archive/compose-before-video-$release.yml
mkdir -p archive
cp -p compose.yml "$backup"
staged=$(mktemp /opt/newapi/.compose-video-XXXXXX)
trap 'rm -f "$staged"' EXIT
python3 - "$image" "$staged" <<'PY'
from pathlib import Path
import re, sys
text = Path('compose.yml').read_text()
block = re.search(r'(?ms)^  app:\s*\n(?P<body>.*?)(?=^  [\w.-]+:\s*(?:#.*)?$|^\S|\Z)', text)
if not block:
    raise SystemExit('Cannot locate app service in compose.yml')
body, count = re.subn(r'(?m)^    image:[^\n]*$', '    image: '+sys.argv[1], block['body'])
if count != 1:
    raise SystemExit('Cannot uniquely locate app image in compose.yml')
Path(sys.argv[2]).write_text(text[:block.start('body')] + body + text[block.end('body'):])
PY
docker compose -f "$staged" config -q
mv "$staged" compose.yml
if docker compose up -d --no-deps --pull never --wait --wait-timeout 120 app && [[ $(running_version "$(docker compose ps -q app)") == "$version" ]] && curl --noproxy '*' -fsS --retry 3 --max-time 12 --resolve api.yingce.tv:443:127.0.0.1 https://api.yingce.tv/api/status | python3 -c 'import sys,json; r=json.load(sys.stdin); assert r["success"] and r["data"]["version"]==sys.argv[1]' "$version"; then
    printf 'Deployed %s. Previous compose: %s\n' "$version" "$backup"
else
    cp -p "$backup" compose.yml
    docker compose up -d --no-deps --pull never --wait --wait-timeout 120 app
    echo 'Deployment check failed. Previous compose restored.' >&2
    exit 1
fi
