#!/usr/bin/env bash
# 安装 swag CLI（生成 Swagger 文档用；任务192/A103）。
set -euo pipefail
cd /e/My_Agent/weknora-agent/weknora-dev

# shellcheck disable=SC1091
source scripts/dev-env.sh

go install github.com/swaggo/swag/cmd/swag@latest
GOPATH_BIN="$(go env GOPATH)/bin"
echo "[install-swag] installed to $GOPATH_BIN"
export PATH="$GOPATH_BIN:$PATH"
swag --version
