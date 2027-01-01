#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p "其他平台"
for t in windows/amd64 linux/amd64 linux/arm64; do
  name="其他平台/jinchuan-${t%/*}-${t#*/}"
  if [[ $t == windows/* ]]; then name="$name.exe"; fi
  CGO_ENABLED=0 GOOS="${t%/*}" GOARCH="${t#*/}" go build -trimpath -ldflags="-s -w" -o "$name" .
done
