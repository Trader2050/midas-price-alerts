#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_PATH="$ROOT_DIR/bin/midas"
CONFIG_FILE="${CONFIG_PATH:-$ROOT_DIR/config/config.toml}"
ENV_FILE="${TELEGRAM_ENV_FILE:-$ROOT_DIR/config/telegram.env}"

if [ ! -x "$BIN_PATH" ]; then
  echo "Binary not found at $BIN_PATH. Run scripts/install_native.sh first." >&2
  exit 1
fi

if [ ! -f "$CONFIG_FILE" ]; then
  echo "Config file $CONFIG_FILE is missing." >&2
  exit 1
fi

if [ -f "$ENV_FILE" ]; then
  # shellcheck disable=SC1090
  set -a
  source "$ENV_FILE"
  set +a
else
  echo "Telegram credential file $ENV_FILE not found; continuing without Telegram alerts." >&2
fi

exec "$BIN_PATH" --config "$CONFIG_FILE" "$@"
