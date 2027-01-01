#!/usr/bin/env bash
# Builds the programs of a release into dist/: scripts/release.sh 1.0.0
set -euo pipefail
cd "$(dirname "$0")/.."
version="$1"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p dist
for system in linux darwin windows; do
  for processor in amd64 arm64; do
    name=foldship
    [ "$system" != windows ] || name=foldship.exe
    CGO_ENABLED=0 GOOS=$system GOARCH=$processor go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$work/$name" .
    archive="$PWD/dist/foldship-engine-$system-$processor"
    if [ "$system" = windows ]; then
      (cd "$work" && zip -qj "$archive.zip" "$name" "$OLDPWD/LICENSE")
    else
      tar -czf "$archive.tar.gz" -C "$work" "$name" -C "$PWD" LICENSE
    fi
    rm "$work/$name"
  done
done
cd dist
sha256sum foldship-engine-* > checksums.txt
