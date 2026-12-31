#!/bin/sh
set -eu

root_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
require_all=false
compare_build=false

while [ "$#" -gt 0 ]; do
  case "$1" in
    --all) require_all=true ;;
    --compare-build) compare_build=true ;;
    *) break ;;
  esac
  shift
done

expected_goos=${1:-}
expected_goarch=${2:-}

if [ "$#" -ne 2 ] || [ -z "$expected_goos" ] || [ -z "$expected_goarch" ]; then
  echo "usage: $0 [--all] [--compare-build] <goos> <goarch>" >&2
  exit 2
fi

case "$expected_goos" in
  linux|darwin|windows) ;;
  *)
    echo "unsupported payment package OS: $expected_goos" >&2
    exit 2
    ;;
esac

case "$expected_goarch" in
  amd64|arm64) ;;
  *)
    echo "unsupported payment package architecture: $expected_goarch" >&2
    exit 2
    ;;
esac

temporary_dir=$(mktemp -d)
trap 'rm -rf "$temporary_dir"' EXIT HUP INT TERM

file_magic() {
  od -An -tx1 -N4 "$1" | tr -d '[:space:]'
}

payment_artifact_name() {
  goos=$1
  goarch=$2
  if [ "$goos" = "windows" ]; then
    printf 'provider-%s-%s.exe\n' "$goos" "$goarch"
  else
    printf 'provider-%s-%s\n' "$goos" "$goarch"
  fi
}

verify_platform_magic() {
  path=$1
  goos=$2
  goarch=$3
  magic=$(file_magic "$path")
  case "$goos" in
    linux)
      if [ "$magic" != "7f454c46" ]; then
        echo "$path is not an ELF executable (magic=$magic)" >&2
        return 1
      fi
      class=$(od -An -tx1 -j4 -N1 "$path" | tr -d '[:space:]')
      byte_order=$(od -An -tx1 -j5 -N1 "$path" | tr -d '[:space:]')
      if [ "$class" != "02" ] || [ "$byte_order" != "01" ]; then
        echo "$path is not a 64-bit little-endian ELF executable" >&2
        return 1
      fi
      expected_machine=3e00
      if [ "$goarch" = "arm64" ]; then
        expected_machine=b700
      fi
      machine=$(od -An -tx1 -j18 -N2 "$path" | tr -d '[:space:]')
      if [ "$machine" != "$expected_machine" ]; then
        echo "$path architecture does not match linux/$goarch (ELF machine=$machine)" >&2
        return 1
      fi
      ;;
    darwin)
      case "$magic" in
        cffaedfe|cefaedfe|feedfacf|feedface|cafebabe|bebafeca) ;;
        *)
          echo "$path is not a Mach-O executable (magic=$magic)" >&2
          return 1
          ;;
      esac
      ;;
    windows)
      mz=$(od -An -tx1 -N2 "$path" | tr -d '[:space:]')
      if [ "$mz" != "4d5a" ]; then
        echo "$path is not a Windows PE executable (magic=$mz)" >&2
        return 1
      fi
      ;;
  esac
}

all_targets="linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"
verify_targets="$expected_goos/$expected_goarch"
if [ "$require_all" = true ]; then
  verify_targets="$all_targets"
  if [ "$expected_goos/$expected_goarch" != "linux/amd64" ]; then
    echo "--all currently expects canonical linux/amd64 as the host verification target" >&2
    exit 2
  fi
fi

set -- backend/provider
for target in $verify_targets; do
  set -- "$@" "backend/$(payment_artifact_name "${target%/*}" "${target#*/}")"
done

smoke_artifact=''
if [ "${PAYMENT_PLUGIN_SMOKE_TEST:-0}" = 1 ]; then
  case "$(uname -s)" in
    Linux) smoke_goos=linux ;;
    Darwin) smoke_goos=darwin ;;
    MINGW*|MSYS*|CYGWIN*) smoke_goos=windows ;;
    *) echo "unsupported smoke test host: $(uname -s)" >&2; exit 1 ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) smoke_goarch=amd64 ;;
    arm64|aarch64) smoke_goarch=arm64 ;;
    *) echo "unsupported smoke test architecture: $(uname -m)" >&2; exit 1 ;;
  esac
  if [ "$require_all" = false ] && [ "$expected_goos/$expected_goarch" != "$smoke_goos/$smoke_goarch" ]; then
    echo "cannot smoke test $expected_goos/$expected_goarch on $smoke_goos/$smoke_goarch" >&2
    exit 1
  fi
  smoke_artifact=$(payment_artifact_name "$smoke_goos" "$smoke_goarch")
fi

for package_id in official-payment-wechat-native official-payment-alipay-page official-payment-xunhupay official-payment-zhifufm official-payment-epay; do
  package_file="$root_dir/$package_id.yingce-plugin"
  extracted="$temporary_dir/$package_id"
  mkdir -p "$extracted"
  unzip -q "$package_file" "$@" -d "$extracted"
  for entry in "$@"; do
    if [ ! -x "$extracted/$entry" ]; then
      echo "$entry in $package_file is not executable" >&2
      exit 1
    fi
    if [ "$compare_build" = true ] && ! cmp -s "$extracted/$entry" "$root_dir/$package_id/$entry"; then
      echo "$entry in $package_file differs from the built executable" >&2
      exit 1
    fi
  done

  backend_dir="$extracted/backend"
  expected_artifact=$(payment_artifact_name "$expected_goos" "$expected_goarch")
  if ! cmp -s "$backend_dir/provider" "$backend_dir/$expected_artifact"; then
    echo "$package_id backend/provider does not match $expected_artifact" >&2
    exit 1
  fi

  for target in $verify_targets; do
    target_goos=${target%/*}
    target_goarch=${target#*/}
    artifact_name=$(payment_artifact_name "$target_goos" "$target_goarch")
    verify_platform_magic "$backend_dir/$artifact_name" "$target_goos" "$target_goarch"
  done

  if [ -n "$smoke_artifact" ]; then
    response=$(printf 'invalid-json\n' | "$backend_dir/$smoke_artifact")
    printf '%s\n' "$response" | grep -F '"code":"invalid_request"' >/dev/null
  fi
done
