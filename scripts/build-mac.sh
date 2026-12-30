#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
bin=plugins/secret-drop/bin
mkdir -p "$bin"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for arch in arm64 amd64; do
  target=$arch
  if [ "$arch" = amd64 ]; then target=x86_64; fi
  GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w" -o "$tmp/core-$arch" .
  swiftc -O -target "$target-apple-macosx12.0" native/window.swift -o "$tmp/ui-$arch"
done
lipo -create "$tmp/core-arm64" "$tmp/core-amd64" -output "$bin/secret-drop"
lipo -create "$tmp/ui-arm64" "$tmp/ui-amd64" -output "$bin/secret-window"
for f in "$bin/secret-drop" "$bin/secret-window"; do
  codesign --force --sign - "$f"
  codesign --verify "$f"
done
