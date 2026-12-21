#!/usr/bin/env sh
set -eu

VERSION="${1:-2.0.0-alpha.1}"
APP_PATH="${2:-yingce-bridge-desktop/src-tauri/target/release/bundle/macos/Yingce Bridge.app}"
OUT_DIR="${3:-.local/tmp/bridge-build}"
DMG_NAME="Yingce-Bridge_${VERSION}_aarch64.dmg"
STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "$STAGE_DIR"' EXIT

if [ ! -d "$APP_PATH" ]; then
  echo "未找到 App Bundle: $APP_PATH" >&2
  exit 1
fi

# Ad-hoc sign when no commercial Developer ID certificate is configured (required on Apple Silicon).
if [ -z "${APPLE_SIGNING_IDENTITY:-}" ]; then
  echo "未配置商业签名证书，执行本地 ad-hoc 签名…"
  codesign --force --deep --sign - "$APP_PATH"
fi

codesign --verify --deep --strict "$APP_PATH"

mkdir -p "$OUT_DIR"
cp -R "$APP_PATH" "$STAGE_DIR/Yingce Bridge.app"
ln -s /Applications "$STAGE_DIR/Applications"

OUT_DMG="${OUT_DIR}/${DMG_NAME}"
rm -f "$OUT_DMG"
# Pure hdiutil avoids Finder AppleScript (-1712 timeout) in headless/CI environments.
hdiutil create -volname "Yingce Bridge" -srcfolder "$STAGE_DIR" -ov -format UDZO "$OUT_DMG"
shasum -a 256 "$OUT_DMG" > "${OUT_DMG}.sha256"
echo "DMG 已生成: $OUT_DMG"
cat "${OUT_DMG}.sha256"
