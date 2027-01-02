#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ANDROID_DIR="$ROOT_DIR/android"

MODE="debug"
INIT_KEYSTORE=0
RUN_TESTS=0
INSTALL_APK=0
KEYSTORE_PATH="${DROIDSHADOW_KEYSTORE_PATH:-$HOME/keys/droidshadow-release.jks}"
KEY_ALIAS="${DROIDSHADOW_KEY_ALIAS:-droidshadow}"

usage() {
  cat <<'EOF'
Usage: ./scripts/build_android_apk.sh [options]

Options:
  --debug              Build the debug APK (default)
  --release            Build a signed release APK
  --init-keystore      Generate a new release signing keystore via keytool
  --keystore <path>    Path to the .jks keystore (overrides DROIDSHADOW_KEYSTORE_PATH)
  --alias <name>       Key alias (overrides DROIDSHADOW_KEY_ALIAS)
  --test               Run Android unit tests (testDebugUnitTest) before building
  --install            Install the built APK onto a connected device via adb
  -h, --help           Show this help message

Release signing environment variables:
  DROIDSHADOW_KEYSTORE_PATH      Path to the .jks keystore file (default: $HOME/keys/droidshadow-release.jks)
  DROIDSHADOW_KEYSTORE_PASSWORD  Keystore password (prompted if omitted in TTY)
  DROIDSHADOW_KEY_ALIAS          Key alias inside the keystore (default: droidshadow)
  DROIDSHADOW_KEY_PASSWORD       Key password (defaults to keystore password if omitted)
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --debug)
      MODE="debug"
      shift
      ;;
    --release)
      MODE="release"
      shift
      ;;
    --init-keystore)
      INIT_KEYSTORE=1
      shift
      ;;
    --keystore)
      KEYSTORE_PATH="${2:-}"
      shift 2
      ;;
    --alias)
      KEY_ALIAS="${2:-}"
      shift 2
      ;;
    --test)
      RUN_TESTS=1
      shift
      ;;
    --install)
      INSTALL_APK=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ "$INIT_KEYSTORE" -eq 1 ]]; then
  if ! command -v keytool >/dev/null 2>&1; then
    echo "Error: keytool not found. Please install JDK 17+ first." >&2
    exit 1
  fi
  if [[ -f "$KEYSTORE_PATH" ]]; then
    echo "Error: keystore already exists at $KEYSTORE_PATH (refusing to overwrite)." >&2
    exit 1
  fi
  mkdir -p "$(dirname "$KEYSTORE_PATH")"
  echo "==> Generating release keystore at $KEYSTORE_PATH (alias: $KEY_ALIAS)..."
  keytool -genkeypair -v \
    -keystore "$KEYSTORE_PATH" \
    -keyalg RSA \
    -keysize 2048 \
    -validity 10000 \
    -alias "$KEY_ALIAS"
  echo ""
  echo "==> Keystore created: $KEYSTORE_PATH"
  echo "    Next steps:"
  echo "      1. Build signed release APK: ./scripts/build_android_apk.sh --release"
  echo "      2. (Optional) Export base64 for GitHub Actions secret ANDROID_KEYSTORE_BASE64:"
  if [[ "$(uname -s)" == "Darwin" ]]; then
    echo "         base64 -i \"$KEYSTORE_PATH\" | pbcopy"
  else
    echo "         base64 -w 0 \"$KEYSTORE_PATH\""
  fi
  exit 0
fi

TASKS=()
if [[ "$RUN_TESTS" -eq 1 ]]; then
  TASKS+=("testDebugUnitTest")
fi

if [[ "$MODE" == "release" ]]; then
  if [[ -z "$KEYSTORE_PATH" ]]; then
    echo "Error: --release requires DROIDSHADOW_KEYSTORE_PATH or --keystore <path>." >&2
    exit 1
  fi
  if [[ ! -f "$KEYSTORE_PATH" ]]; then
    echo "Error: keystore file not found: $KEYSTORE_PATH" >&2
    echo "Tip: generate one first with ./scripts/build_android_apk.sh --init-keystore" >&2
    exit 1
  fi
  export DROIDSHADOW_KEYSTORE_PATH="$KEYSTORE_PATH"

  if [[ -z "$KEY_ALIAS" ]]; then
    if [[ -t 0 ]]; then
      read -r -p "Key alias [droidshadow]: " KEY_ALIAS
      KEY_ALIAS="${KEY_ALIAS:-droidshadow}"
    else
      echo "Error: DROIDSHADOW_KEY_ALIAS or --alias is required." >&2
      exit 1
    fi
  fi
  export DROIDSHADOW_KEY_ALIAS="$KEY_ALIAS"

  if [[ -z "${DROIDSHADOW_KEYSTORE_PASSWORD:-}" ]]; then
    if [[ -t 0 ]]; then
      read -r -s -p "Keystore password: " DROIDSHADOW_KEYSTORE_PASSWORD
      echo ""
      export DROIDSHADOW_KEYSTORE_PASSWORD
    else
      echo "Error: DROIDSHADOW_KEYSTORE_PASSWORD is required in non-interactive mode." >&2
      exit 1
    fi
  fi

  if [[ -z "${DROIDSHADOW_KEY_PASSWORD:-}" ]]; then
    export DROIDSHADOW_KEY_PASSWORD="$DROIDSHADOW_KEYSTORE_PASSWORD"
  fi

  TASKS+=("assembleRelease")
else
  TASKS+=("assembleDebug")
fi

echo "==> Building Android Companion APK ($MODE)..."
(
  cd "$ANDROID_DIR"
  ./gradlew "${TASKS[@]}"
)

if [[ "$MODE" == "release" ]]; then
  APK_OUT="$(find "$ANDROID_DIR/app/build/outputs/apk/release" -maxdepth 1 -type f -name 'DroidShadow-*.apk' ! -name '*-unsigned.apk' -print0 | xargs -0 ls -t 2>/dev/null | head -n 1 || true)"
else
  APK_OUT="$(find "$ANDROID_DIR/app/build/outputs/apk/debug" -maxdepth 1 -type f -name 'DroidShadow-*.apk' -print0 | xargs -0 ls -t 2>/dev/null | head -n 1 || true)"
fi

if [[ -z "$APK_OUT" || ! -f "$APK_OUT" ]]; then
  echo "Error: built APK not found in output directory." >&2
  exit 1
fi

echo "==> APK ready: $APK_OUT ($(du -h "$APK_OUT" | awk '{print $1}'))"

if [[ "$INSTALL_APK" -eq 1 ]]; then
  echo "==> Installing APK via adb..."
  adb install -r "$APK_OUT"
fi
