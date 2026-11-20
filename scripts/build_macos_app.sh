#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_APP="$ROOT_DIR/build/DriodShadow.app"
SKIP_WEB=0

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
    -h|--help)
      echo "Usage: $0 [--skip-web] [--out <path/to/DriodShadow.app>]"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 1
      ;;
  esac
done

if [[ "$SKIP_WEB" -eq 0 ]]; then
  echo "[1/3] Building embedded Web UI..."
  (cd "$ROOT_DIR/web" && npm run build)
else
  echo "[1/3] Skipping Web UI build (--skip-web)"
fi

echo "[2/3] Compiling DriodShadow Go binary..."
rm -rf "$OUT_APP"
mkdir -p "$OUT_APP/Contents/MacOS" "$OUT_APP/Contents/Resources"
(cd "$ROOT_DIR/server" && go build -o "$OUT_APP/Contents/MacOS/driodshadow-bin" ./cmd/driodshadow)

echo "[3/3] Writing macOS app bundle metadata and launcher..."
cat > "$OUT_APP/Contents/MacOS/DriodShadow" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
export PATH="/opt/homebrew/bin:/usr/local/bin:${PATH:-/usr/bin:/bin:/usr/sbin:/sbin}"
LOG_DIR="$HOME/Library/Logs"
mkdir -p "$LOG_DIR"
exec "$DIR/driodshadow-bin" desktop >>"$LOG_DIR/DriodShadow.log" 2>&1
EOF
chmod +x "$OUT_APP/Contents/MacOS/DriodShadow"

cat > "$OUT_APP/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>DriodShadow</string>
  <key>CFBundleExecutable</key>
  <string>DriodShadow</string>
  <key>CFBundleIdentifier</key>
  <string>io.driodshadow.app</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>DriodShadow</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>0.3.0</string>
  <key>CFBundleVersion</key>
  <string>3</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>LSUIElement</key>
  <true/>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

if command -v codesign >/dev/null 2>&1; then
  codesign --force --deep --sign - "$OUT_APP" >/dev/null 2>&1 || true
fi

echo "Built $OUT_APP"
