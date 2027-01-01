#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
app="$stage/近传.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$stage/AppIcon.iconset"
cp mac/Info.plist "$app/Contents/"
swift mac/icon.swift "$stage/AppIcon.iconset"
iconutil -c icns "$stage/AppIcon.iconset" -o "$app/Contents/Resources/AppIcon.icns"
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$stage/server-$arch" .
  swiftc -O -target "${arch/amd64/x86_64}-apple-macos13.0" mac/main.swift mac/Desktop.swift -o "$stage/menu-$arch"
done
lipo -create "$stage/server-arm64" "$stage/server-amd64" -output "$app/Contents/MacOS/TransferServer"
lipo -create "$stage/menu-arm64" "$stage/menu-amd64" -output "$app/Contents/MacOS/Jinchuan"
codesign --force --sign - "$app/Contents/MacOS/TransferServer"
codesign --force --sign - "$app"
codesign --verify --strict --deep "$app"
ditto "$app" "近传.app"
codesign --verify --strict --deep "近传.app"
ditto -c -k --sequesterRsrc --keepParent "近传.app" "近传-macOS.zip"
