#!/usr/bin/env bash
# Prepara in «dist/» l'app per Mac (in uno zip) e un file solo per Linux. Per usarli non si installa niente.
# Per costruire servono Go e, per l'app, gli strumenti di Apple.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
VER=$(cat VERSIONE)
costruisci() { CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -X main.versione=$VER" -o "$1" ./app; }
mkdir -p dist
for a in amd64 arm64; do GOOS=linux GOARCH=$a costruisci "dist/unifimultimirror-linux-$a"; done
if [ "$(uname)" = Darwin ]; then
  APP=dist/UnifiMultimirror.app
  rm -rf "$APP" dist/UnifiMultimirror-mac.zip
  mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
  T=$(mktemp -d "${TMPDIR:-/tmp}/mirror.XXXXXX"); trap 'rm -rf "$T"' EXIT
  mkdir "$T/i.iconset"; swift mac/icona.swift "$T/i.iconset"
  iconutil -c icns "$T/i.iconset" -o "$APP/Contents/Resources/icona.icns"
  # un'app sola per i Mac Apple e per quelli Intel
  for a in arm64 x86_64; do
    swiftc -O -target "$a-apple-macos13.0" -o "$T/finestra-$a" mac/App.swift
    GOOS=darwin GOARCH=${a/x86_64/amd64} costruisci "$T/motore-$a"
  done
  lipo -create -output "$APP/Contents/MacOS/UnifiMultimirror" "$T"/finestra-*
  lipo -create -output "$APP/Contents/MacOS/engine" "$T"/motore-*
  cat > "$APP/Contents/Info.plist" <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>UnifiMultimirror</string><key>CFBundleIdentifier</key><string>io.github.grandir66.unifimultimirror</string>
<key>CFBundleExecutable</key><string>UnifiMultimirror</string><key>CFBundleIconFile</key><string>icona</string>
<key>CFBundlePackageType</key><string>APPL</string><key>CFBundleShortVersionString</key><string>$VER</string>
<key>NSLocalNetworkUsageDescription</key><string>Serve per collegarsi agli switch e per sentire i MikroTik della rete.</string>
<key>LSMinimumSystemVersion</key><string>13.0</string><key>NSHighResolutionCapable</key><true/>
<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
</dict></plist>
P
  codesign --force --sign - "$APP/Contents/MacOS/engine"
  codesign --force --sign - "$APP"
  codesign --verify --deep --strict "$APP"
  ditto -c -k --keepParent "$APP" dist/UnifiMultimirror-mac.zip
fi
ls -lh dist
