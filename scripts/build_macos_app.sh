#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_VERSION="0.4.1"
OUT_APP="$ROOT_DIR/build/DroidShadow.app"
SKIP_WEB=0
ADB_BIN="${DROIDSHADOW_ADB_BIN:-}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-web)
      SKIP_WEB=1
      shift
      ;;
    --out)
      OUT_APP="$2"
      shift 2
      ;;
    --adb)
      ADB_BIN="$2"
      shift 2
      ;;
    -h|--help)
      echo "Usage: $0 [--skip-web] [--out <path/to/DroidShadow.app>] [--adb <path/to/adb>]"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

if [[ "$SKIP_WEB" -eq 0 ]]; then
  echo "[1/5] Building embedded Web UI..."
  (cd "$ROOT_DIR/web" && npm run build)
else
  echo "[1/5] Skipping Web UI build (--skip-web)"
fi

echo "[2/5] Compiling DroidShadow Go server binary..."
STAGE_APP="${OUT_APP}.staging.$$"
rm -rf "$STAGE_APP"
trap 'rm -rf "$STAGE_APP"' EXIT
mkdir -p "$STAGE_APP/Contents/MacOS" "$STAGE_APP/Contents/Resources"
(cd "$ROOT_DIR/server" && go build -o "$STAGE_APP/Contents/MacOS/droidshadow-bin" ./cmd/droidshadow)

echo "[3/5] Compiling native macOS Menu Bar host..."
swiftc -swift-version 5 -nonlib-dependency-scanner -O -parse-as-library \
  -framework AppKit -framework Foundation \
  "$ROOT_DIR/macos/DroidShadowMenuBar.swift" \
  -o "$STAGE_APP/Contents/MacOS/DroidShadow"

echo "[4/5] Compiling AppIcon.icns..."
if [[ -d "$ROOT_DIR/macos/AppIcon.iconset" ]] && command -v iconutil >/dev/null 2>&1; then
  iconutil -c icns "$ROOT_DIR/macos/AppIcon.iconset" -o "$STAGE_APP/Contents/Resources/AppIcon.icns"
fi

echo "[5/5] Writing macOS app bundle metadata..."
cat > "$STAGE_APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>DroidShadow</string>
  <key>CFBundleExecutable</key>
  <string>DroidShadow</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>io.droidshadow.app</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>DroidShadow</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${APP_VERSION}</string>
  <key>CFBundleVersion</key>
  <string>001</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>LSUIElement</key>
  <true/>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

APK_RELEASE="$ROOT_DIR/android/app/build/outputs/apk/release/DroidShadow-v${APP_VERSION}-release.apk"
if [[ ! -f "$APK_RELEASE" ]]; then
  APK_RELEASE="$(find "$ROOT_DIR/android/app/build/outputs/apk/release" -maxdepth 1 -type f -name 'DroidShadow-*.apk' ! -name '*-unsigned.apk' -print0 2>/dev/null | xargs -0 ls -t 2>/dev/null | head -n 1 || true)"
fi
APK_DEBUG="$ROOT_DIR/android/app/build/outputs/apk/debug/DroidShadow-v${APP_VERSION}-debug.apk"
if [[ ! -f "$APK_DEBUG" ]]; then
  APK_DEBUG="$(find "$ROOT_DIR/android/app/build/outputs/apk/debug" -maxdepth 1 -type f -name 'DroidShadow-*.apk' -print0 2>/dev/null | xargs -0 ls -t 2>/dev/null | head -n 1 || true)"
fi
if [[ -n "$APK_RELEASE" && -f "$APK_RELEASE" ]]; then
  cp "$APK_RELEASE" "$STAGE_APP/Contents/Resources/$(basename "$APK_RELEASE")"
  echo "Bundled signed release companion APK into $OUT_APP/Contents/Resources"
elif [[ -n "$APK_DEBUG" && -f "$APK_DEBUG" ]]; then
  cp "$APK_DEBUG" "$STAGE_APP/Contents/Resources/$(basename "$APK_DEBUG")"
  echo "Bundled debug companion APK into $OUT_APP/Contents/Resources"
fi

if [[ -n "$ADB_BIN" ]]; then
  if [[ ! -f "$ADB_BIN" ]]; then
    echo "Error: --adb binary not found: $ADB_BIN" >&2
    exit 1
  fi
  cp "$ADB_BIN" "$STAGE_APP/Contents/MacOS/adb"
  chmod +x "$STAGE_APP/Contents/MacOS/adb"
  echo "Bundled adb binary into $OUT_APP/Contents/MacOS/adb"
fi

if command -v codesign >/dev/null 2>&1; then
  codesign --force --deep --sign - "$STAGE_APP" >/dev/null 2>&1 || true
fi

mkdir -p "$(dirname "$OUT_APP")"
rm -rf "$OUT_APP"
mv "$STAGE_APP" "$OUT_APP"
trap - EXIT
touch "$OUT_APP"

LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
if [[ -x "$LSREGISTER" ]]; then
  "$LSREGISTER" -f "$OUT_APP" >/dev/null 2>&1 || true
fi

echo "Built $OUT_APP"
