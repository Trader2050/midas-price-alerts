#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_DIR="$ROOT_DIR/bin"
CONFIG_DIR="$ROOT_DIR/config"
DATA_DIR="$ROOT_DIR/data"
CONFIG_FILE="$CONFIG_DIR/config.toml"
ENV_FILE="$CONFIG_DIR/telegram.env"

if ! command -v go >/dev/null 2>&1; then
  echo "Go compiler is required (install Go 1.24 or newer)." >&2
  exit 1
fi

mkdir -p "$BIN_DIR" "$CONFIG_DIR" "$DATA_DIR"

if [ ! -f "$CONFIG_FILE" ]; then
  cp "$ROOT_DIR/config.example.toml" "$CONFIG_FILE"
  echo "Created $CONFIG_FILE from template; review the RPC endpoints and oracle list before running." >&2
fi

generate_env() {
  local token="${TELEGRAM_BOT_TOKEN:-}" channel="${TELEGRAM_CHAT_ID:-}"
  if [ -z "$token" ]; then
    read -rp "Enter TELEGRAM_BOT_TOKEN: " token
  fi
  if [ -z "$channel" ]; then
    read -rp "Enter TELEGRAM_CHAT_ID: " channel
  fi
  cat <<EOT >"$ENV_FILE"
TELEGRAM_BOT_TOKEN=$token
TELEGRAM_CHAT_ID=$channel
EOT
  chmod 600 "$ENV_FILE"
  echo "Saved Telegram credentials to $ENV_FILE" >&2
}

if [ ! -f "$ENV_FILE" ]; then
  generate_env
else
  echo "Found existing $ENV_FILE" >&2
fi

GOFLAGS="${GOFLAGS:-}" CGO_ENABLED="${CGO_ENABLED:-0}" go build -ldflags "-s -w" -o "$BIN_DIR/midas" "$ROOT_DIR/cmd/midas"
GOFLAGS="${GOFLAGS:-}" CGO_ENABLED="${CGO_ENABLED:-0}" go build -ldflags "-s -w" -o "$BIN_DIR/scanblock" "$ROOT_DIR/cmd/scanblock"
GOFLAGS="${GOFLAGS:-}" CGO_ENABLED="${CGO_ENABLED:-0}" go build -ldflags "-s -w" -o "$BIN_DIR/sendalert" "$ROOT_DIR/cmd/sendalert"

echo "Build complete. Binaries are in $BIN_DIR" >&2
echo "Run ./scripts/run.sh to start the scanner in the foreground." >&2
