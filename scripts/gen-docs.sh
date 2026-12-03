#!/usr/bin/env bash
# 生成 Swagger 文档（任务192/A103：@x-agent 注解变更后必须重新生成 docs/）。
set -euo pipefail
cd /e/My_Agent/weknora-agent/weknora-dev

# shellcheck disable=SC1091
source scripts/dev-env.sh

# swag 由 `go install github.com/swaggo/swag/cmd/swag@latest` 装到 GOPATH/bin，
# 不在默认 PATH 里。go env GOPATH 在 Windows 下返回 `C:\Users\...\go`，
# 反斜杠路径塞进 PATH 不可解析，需转成 MSYS 形式（/c/Users/.../go/bin）。
GOPATH_BIN="$(go env GOPATH)/bin"
case "$GOPATH_BIN" in
  [A-Za-z]:\\*|[A-Za-z]:/*)
    drive="$(printf '%s' "$GOPATH_BIN" | cut -c1 | tr 'A-Z' 'a-z')"
    rest="$(printf '%s' "$GOPATH_BIN" | cut -c3- | tr '\\' '/')"
    GOPATH_BIN="/$drive$rest"
    ;;
esac
export PATH="$GOPATH_BIN:$PATH"
command -v swag >/dev/null 2>&1 || {
  echo "[gen-docs] swag 未安装，请先运行: go install github.com/swaggo/swag/cmd/swag@latest" >&2
  exit 1
}

swag init -g ./cmd/server/main.go -o ./docs --parseDependency --parseInternal \
  --exclude ./internal/localsandbox --overridesFile ./docs/swag.overrides
echo "[gen-docs] done"
