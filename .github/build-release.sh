#!/usr/bin/env bash
# Builds the release archives and SHA256SUMS: build-release.sh TAG OUTPUT_DIR
set -euo pipefail

tag=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${target%/*}
  arch=${target#*/}
  name="cron-explain_${tag}_${os}_${arch}"
  bin=cron-explain
  if [ "$os" = windows ]; then bin=cron-explain.exe; fi
  mkdir "$work/$name"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$work/$name/$bin" ./cmd/cron-explain
  cp README.md LICENSE "$work/$name/"
  if [ "$os" = windows ]; then
    (cd "$work" && zip -qr "$out/$name.zip" "$name")
  else
    tar -C "$work" -czf "$out/$name.tar.gz" "$name"
  fi
done

cd "$out"
if command -v sha256sum >/dev/null; then
  sha256sum cron-explain_* >SHA256SUMS
else
  shasum -a 256 cron-explain_* >SHA256SUMS
fi
