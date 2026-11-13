#!/bin/bash
# dev-env.sh — Windows 本机开发的构建环境（Go 1.26 便携版 + mingw-w64 CGO 工具链 + sqlite 头 shim）
# 用法: source scripts/dev-env.sh && go build -tags "sqlite_fts5" ./...
# 踩坑: CGO_CFLAGS 里的路径必须用 Windows 形式（cygpath -m）——环境变量不经过 MSYS 转换，
#       /e/... 形式会被 gcc 静默忽略，sqlite3.h 找不到且无报错提示（曾踩）。
export PATH="/e/tools/go-1.26/go/bin:/e/tools/mingw-16.2/mingw64/bin:$PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOTOOLCHAIN=local
export CGO_ENABLED=1
export CC=gcc
_MD=$(ls -d "$(go env GOMODCACHE 2>/dev/null || echo "$HOME/go/pkg/mod")/github.com/mattn/go-sqlite3@"* 2>/dev/null | head -1)
_REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
_SHIM=$(cygpath -m "${_REPO_ROOT}/third_party/sqlite-include" 2>/dev/null || echo "${_REPO_ROOT}/third_party/sqlite-include")
_MATTN=$(cygpath -m "${_MD}" 2>/dev/null || echo "${_MD}")
export CGO_CFLAGS="-I${_SHIM} -I${_MATTN} -Wno-deprecated-declarations"
echo "[dev-env] go=$(go version 2>/dev/null | awk '{print $3}') cc=$(gcc -dumpversion 2>/dev/null)"
echo "[dev-env] CGO_CFLAGS=${CGO_CFLAGS}"
echo "[dev-env] 构建示例: go build -tags \"sqlite_fts5\" ./cmd/server ./internal/... ./packages/..."
