#!/usr/bin/env bash
# 便捷封装：加载 dev-env 后执行任意 go 命令（任务192/A103 起用于本地校验）。
set -euo pipefail
cd /e/My_Agent/weknora-agent/weknora-dev
# shellcheck disable=SC1091
source scripts/dev-env.sh >/dev/null
exec go "$@"
