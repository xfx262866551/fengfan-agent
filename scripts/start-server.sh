#!/usr/bin/env bash
# 阶段 1d / 任务71（A63）：本机 Windows 服务启动脚本。
#
# 关键点：
#   1. 必须显式加载仓库 .env；不加载会因 DB_DRIVER 为空报
#      "unsupported database driver"（2026-11-17 16:37 实际踩过）。
#   2. 日志使用 >> 追加，不覆盖旧日志；旧日志是进程消失后唯一现场。
#   3. 启动前后写 start/health 记录，便于事后判断是启动失败还是运行中被杀。
#
# 注意：本脚本用 nohup 脱离当前 shell，但 Windows Job Object 仍可能把
# 子进程一起回收。需要跨会话长期存活时，按 runbook 用任务计划程序
# （schtasks）运行本脚本，不要直接从临时终端启动。

set -euo pipefail

SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROJECT_ROOT="$( cd "$SCRIPT_DIR/.." && pwd )"
cd "$PROJECT_ROOT"

if [[ ! -f .env ]]; then
  echo "[start-server] missing .env in $PROJECT_ROOT" >&2
  exit 1
fi

# 显式加载 .env（工作目录已是仓库根）。
set -a
# shellcheck disable=SC1091
. ./.env
set +a

PORT="${SERVER_PORT:-18080}"
RUN_TMP="${TMPDIR:-/tmp}"
BIN="${WEKNORA_SERVER_BIN:-${RUN_TMP}/fengfan-server}"
LOG="${WEKNORA_SERVER_LOG:-${RUN_TMP}/fengfan-server.log}"
# 启动/健康标记单独写一个文件：服务进程启动后会独占写入自己的日志，
# 从 shell 再追加可能拿不到句柄（2026-11-17 实测 health 标记丢失）。
META="${WEKNORA_SERVER_META:-${RUN_TMP}/fengfan-server.supervisor.log}"
WEB_DIR="${WEKNORA_WEB_DIR:-$PROJECT_ROOT/web}"

log_meta() {
  echo "[start-server] $(date '+%Y-%m-%d %H:%M:%S') $*" >>"$META"
}

export SERVER_PORT="$PORT"
export GIN_MODE="${GIN_MODE:-release}"
export WEKNORA_WEB_DIR="$WEB_DIR"

if [[ ! -x "$BIN" ]]; then
  echo "[start-server] binary not executable: $BIN" >&2
  exit 1
fi

if curl -fsS -m 3 "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1; then
  echo "[start-server] already healthy on :${PORT}"
  log_meta "already-healthy port=$PORT"
  exit 0
fi

log_meta "starting bin=$BIN port=$PORT web=$WEB_DIR"
nohup "$BIN" >>"$LOG" 2>&1 &
pid=$!
log_meta "pid=$pid"

for _ in $(seq 1 30); do
  if curl -fsS -m 2 "http://127.0.0.1:${PORT}/health" >/dev/null 2>&1; then
    echo "[start-server] healthy on :${PORT} (pid $pid)"
    log_meta "health=ok pid=$pid"
    exit 0
  fi
  sleep 1
done

echo "[start-server] health check failed after 30s; see $LOG and $META" >&2
log_meta "health=FAILED pid=$pid"
exit 1
