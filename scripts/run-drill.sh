#!/bin/bash
# 本地演练启动脚本（不提交；仅开发机用）。
# 用法: bash scripts/run-drill.sh [extra env assignments...]
# 说明: 默认二进制为 ${TMPDIR:-/tmp}/fengfan-server，可通过 WEKNORA_BIN 覆盖。
#       显式加载 .env —— 服务器进程自己不读 .env（只读进程环境）。
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

if [ ! -f .env ]; then
  echo "缺少 .env（参考 .env.example）" >&2
  exit 1
fi
set -a
# shellcheck disable=SC1091
. ./.env
set +a

# viper.AutomaticEnv + SetEnvKeyReplacer("." -> "_")：server.port 对应 SERVER_PORT。
# （注意不是 PORT —— 曾因用 PORT 导致仍监听 8080 并与旧进程抢端口。）
export SERVER_PORT="${SERVER_PORT:-18080}"
export WEKNORA_WEB_DIR="${WEKNORA_WEB_DIR:-./web}"
export GIN_MODE="${GIN_MODE:-release}"

# 允许命令行追加/覆盖（如 DINGTALK_CALLBACK_TOKEN=... ）
for kv in "$@"; do export "$kv"; done

BIN="${WEKNORA_BIN:-${TMPDIR:-/tmp}/fengfan-server}"
if [ ! -x "$BIN" ]; then
  echo "二进制不存在: $BIN（先 go build -o $BIN ./cmd/server）" >&2
  exit 1
fi
exec "$BIN"
