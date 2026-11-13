#!/bin/bash
# dev-env.sh — Windows 本机开发的构建环境（Go 1.26 便携版 + mingw-w64 CGO 工具链 + sqlite 头 shim）
# 用法: source scripts/dev-env.sh && go build -tags "sqlite_fts5" ./...
# 出处: design.md 4.4；工具链踩坑记录见 tasks.md 记录节
export PATH="/e/tools/go-1.26/go/bin:/e/tools/mingw-16.2/mingw64/bin:$PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOTOOLCHAIN=local
export CGO_ENABLED=1
export CC=gcc
_MD=$(ls -d "$(go env GOMODCACHE 2>/dev/null || echo "$HOME/go/pkg/mod")/github.com/mattn/go-sqlite3@"* 2>/dev/null | head -1)
_REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export CGO_CFLAGS="-I${_REPO_ROOT}/third_party/sqlite-include -I${_MD} -Wno-deprecated-declarations"
export GOFLAGS="${GOFLAGS:-}"
echo "[dev-env] go=$(go version 2>/dev/null | cut -d' ' -f3) cc=$(gcc --version 2>/dev/null | cut -d' ' -f1 | head -1)"
echo "[dev-env] 构建命令示例: go build -tags \"sqlite_fts5\" ./cmd/server ./internal/... ./packages/..."
