#!/bin/sh
set -eu

if [ "$#" -ne 0 ]; then
    echo 'Usage: canvas-inspiration-update' >&2
    exit 2
fi
exec canvas-inspiration-store update "${CANVAS_WEB_HTML_DIR:-/usr/share/nginx/html}" "$(cat /opt/canvas-inspiration-repository)"
