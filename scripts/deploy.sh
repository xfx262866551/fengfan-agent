#!/usr/bin/env bash
#
# 一条命令完成首次部署：生成密钥 → 写 .env → 启动 → 健康检查。
#
# 目标是让「git clone + ./scripts/deploy.sh」等价于上游的一键部署，不需要
# 手工 openssl 或理解各个变量。幂等：已有 .env 的值一律不覆盖，可重复执行。
#
# 用法:
#   ./scripts/deploy.sh                    # 生产加固模式（默认，优先拉 GHCR 镜像）
#   ./scripts/deploy.sh --dev              # 开发模式（端口 80/8080，开放注册）
#   ./scripts/deploy.sh --prepare-only     # 只生成 .env，不启动容器
#   ./scripts/deploy.sh --admin you@corp.com
#   ./scripts/deploy.sh --build            # 强制本地源码构建，不碰 GHCR
#
# 退出码: 0 成功 / 1 前置检查失败 / 2 启动失败 / 3 健康检查超时

set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
ENV_FILE="$PROJECT_ROOT/.env"
ENV_TEMPLATE="$PROJECT_ROOT/.env.example"

GREEN='\033[0;32m'; YELLOW='\033[1;33m'; RED='\033[0;31m'; BLUE='\033[0;34m'; NC='\033[0m'
log_info()    { printf "%b\n" "${BLUE}[INFO]${NC} $*"; }
log_success() { printf "%b\n" "${GREEN}[ OK ]${NC} $*"; }
log_warn()    { printf "%b\n" "${YELLOW}[WARN]${NC} $*"; }
log_error()   { printf "%b\n" "${RED}[FAIL]${NC} $*"; }

MODE="prod"
PREPARE_ONLY=0
DO_BUILD=0
ADMIN_EMAIL=""
ADMIN_PASSWORD=""
HEALTH_TIMEOUT="${HEALTH_TIMEOUT:-300}"

usage() { sed -n '2,20p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
    case "$1" in
        --dev)           MODE="dev"; shift ;;
        --prod)          MODE="prod"; shift ;;
        --prepare-only)  PREPARE_ONLY=1; shift ;;
        --build)         DO_BUILD=1; shift ;;
        --pull)          DO_BUILD=0; shift ;;   # 默认就是优先拉取，保留参数以兼容旧用法
        --admin)         ADMIN_EMAIL="${2:-}"; shift 2 ;;
        --admin-password) ADMIN_PASSWORD="${2:-}"; shift 2 ;;
        --health-timeout) HEALTH_TIMEOUT="${2:-300}"; shift 2 ;;
        -h|--help)       usage; exit 0 ;;
        *) log_error "未知参数: $1"; usage; exit 1 ;;
    esac
done

# ---------------------------------------------------------------------------
# 1. 前置检查
# ---------------------------------------------------------------------------
preflight() {
    log_info "检查运行环境..."

    if [ ! -f "$ENV_TEMPLATE" ]; then
        log_error "找不到 $ENV_TEMPLATE，请在仓库根目录运行本脚本"
        exit 1
    fi

    if ! command -v docker >/dev/null 2>&1; then
        log_error "未安装 docker。请先安装 Docker Engine 24+：https://docs.docker.com/engine/install/"
        exit 1
    fi

    if docker compose version >/dev/null 2>&1; then
        DC=(docker compose)
    elif command -v docker-compose >/dev/null 2>&1; then
        DC=(docker-compose)
        log_warn "检测到 docker-compose v1，建议升级到 Docker Compose v2"
    else
        log_error "未找到 Docker Compose（docker compose 或 docker-compose）"
        exit 1
    fi

    if ! docker info >/dev/null 2>&1; then
        log_error "无法连接 Docker daemon。请确认服务已启动，且当前用户有权访问 /var/run/docker.sock"
        log_info  "  Linux 常见做法: sudo usermod -aG docker \$USER && newgrp docker"
        exit 1
    fi

    log_success "Docker 环境正常（${DC[*]}）"
}

# 检查宿主机端口是否已被占用。
#
# 为什么值得单独做：端口冲突在 compose 里表现为一句底层错误
#   "ports are not available: exposing port TCP 127.0.0.1:8080 -> bind: ..."
# 用户看到的是 TCP/套接字术语，很难联想到「8080 被别的程序占了」。
# 这里提前检查并直接说清楚，顺带提示怎么改。
#
# 注意：Docker Desktop 有时会在容器删除后短暂保留端口转发（com.docker.backend /
# wslrelay），重启 Docker Desktop 即可释放。所以这里只警告、不阻断——
# 也可能是本项目上一次部署的容器还活着，那种情况重跑脚本本身就会处理。
check_ports() {
    local port var name busy=0
    for spec in "APP_PORT:8080:后端" "FRONTEND_PORT:8081:前端"; do
        var="${spec%%:*}"; rest="${spec#*:}"; port="${rest%%:*}"; name="${rest##*:}"
        local want
        want="$(env_get "$var")"
        [ -n "$want" ] || want="$port"

        if command -v ss >/dev/null 2>&1; then
            if ss -ltn 2>/dev/null | awk '{print $4}' | grep -qE "[:.]${want}$"; then
                busy=1
            fi
        elif command -v netstat >/dev/null 2>&1; then
            if netstat -ltn 2>/dev/null | awk '{print $4}' | grep -qE "[:.]${want}$"; then
                busy=1
            fi
        fi

        if [ "$busy" -eq 1 ]; then
            log_warn "端口 ${want}（${name} ${var}）已被占用"
            log_warn "  改 .env 里的 ${var} 换一个端口，或停掉占用该端口的进程"
            log_warn "  Windows/Docker Desktop 常见：删容器后转发未释放，重启 Docker Desktop 即可"
            busy=0
        fi
    done
}

# ---------------------------------------------------------------------------
# 2. 生成密钥（幂等：已有非空值不覆盖）
# ---------------------------------------------------------------------------

# 读取 .env 中某个键的当前值（只做字面量匹配，不 source）
env_get() {
    local key="$1" line val
    [ -f "$ENV_FILE" ] || { printf ''; return; }
    while IFS= read -r line || [ -n "$line" ]; do
        line="${line%$'\r'}"
        case "$line" in
            "$key"=*) val="${line#*=}" ;;
            "export $key"=*) val="${line#export "$key"=}" ;;
            *) continue ;;
        esac
        # 去掉首尾空白与成对引号
        val="${val#"${val%%[![:space:]]*}"}"
        val="${val%"${val##*[![:space:]]}"}"
        case "$val" in
            \"*\") val="${val#\"}"; val="${val%\"}" ;;
            \'*\') val="${val#\'}"; val="${val%\'}" ;;
        esac
        printf '%s' "$val"
        return
    done < "$ENV_FILE"
}

# 设置 .env 中的键值：存在则替换，不存在则追加。不做 sed 转义，避免密码里的
# / & \ 等字符破坏表达式（这正是 .env.example 历史上踩过的坑）。
env_set() {
    local key="$1" value="$2" tmp
    tmp="$(mktemp "${ENV_FILE}.XXXXXX")"
    if grep -qE "^[[:space:]]*(export[[:space:]]+)?${key}=" "$ENV_FILE" 2>/dev/null; then
        # 用 awk 按前缀替换，值走变量传递，避免任何正则/替换字符解释
        KEY="$key" VALUE="$value" awk '
            BEGIN { k = ENVIRON["KEY"]; v = ENVIRON["VALUE"]; done = 0 }
            {
                line = $0
                sub(/\r$/, "", line)
                if (!done && (line ~ ("^[[:space:]]*(export[[:space:]]+)?" k "="))) {
                    print k "=" v
                    done = 1
                    next
                }
                print line
            }
        ' "$ENV_FILE" > "$tmp"
    else
        cat "$ENV_FILE" > "$tmp"
        printf '%s=%s\n' "$key" "$value" >> "$tmp"
    fi
    # 保持 600：文件里有全部密钥
    chmod 600 "$tmp" 2>/dev/null || true
    mv "$tmp" "$ENV_FILE"
}

# 生成 $1 字节的随机密钥，输出为 hex（长度恒为 2*$1，无 shell/DSN 特殊字符）。
#
# 为什么统一用 hex 而不是 base64：
#   - base64 字母表含 / + =，需要 tr 过滤，过滤后长度随内容浮动（实测 30/31 字节不等），
#     而 SYSTEM_AES_KEY 要求恰好 32 字节、DB_PASSWORD 进 DSN 还要 URL 编码；
#   - hex 长度确定、无特殊字符，直接可写 .env、可进 DSN、可进 URL。
#   - 熵足够：32 hex 字符 = 128 bit，48 = 192 bit，64 = 256 bit。
gen_secret() {
    local n="$1"
    if command -v openssl >/dev/null 2>&1; then
        openssl rand -hex "$n"
    else
        # 无 openssl 时的回退（精简镜像里可能没有）：/dev/urandom + od
        od -An -tx1 -N"$n" /dev/urandom | tr -d ' \n'
    fi
}

# 生成满足复杂度要求（大小写+数字+特殊字符）的初始超管密码。
# 20 位，四类字符各取若干，避开 $ ` \ " ' 等 shell 敏感字符，避免贴进终端时被展开。
# 用 awk 做确定性打散，不依赖 shuf（GNU coreutils 专有，macOS 默认没有）。
gen_admin_password() {
    local upper lower digit special body
    upper=$(LC_ALL=C tr -dc 'A-Z' < /dev/urandom | head -c 4)
    lower=$(LC_ALL=C tr -dc 'a-z' < /dev/urandom | head -c 6)
    digit=$(LC_ALL=C tr -dc '0-9' < /dev/urandom | head -c 4)
    special=$(LC_ALL=C tr -dc '@#%^&*_-' < /dev/urandom | head -c 2)
    body="${upper}${lower}${digit}${special}"
    printf '%s' "$body" | awk '
        BEGIN { srand(); }
        { n = length($0); for (i = 1; i <= n; i++) a[i] = substr($0, i, 1);
          for (i = n; i > 1; i--) { j = int(rand() * i) + 1; t = a[i]; a[i] = a[j]; a[j] = t }
          for (i = 1; i <= n; i++) printf "%s", a[i] }
    '
}

# 把 .env 权限收紧到 600。在 Linux/macOS 上生效；Windows/Git Bash 会静默失败
# （NTFS 不映射 POSIX 位）。失败只警告一次，不中断——这在开发机上属正常情况。
env_perms_warned=0
tighten_env_perms() {
    [ -f "$ENV_FILE" ] || return 0
    chmod 600 "$ENV_FILE" 2>/dev/null || true
    if [ "$env_perms_warned" -eq 0 ] && [ -z "$(find "$ENV_FILE" -maxdepth 0 -perm 600 2>/dev/null)" ]; then
        env_perms_warned=1
        log_warn "当前文件系统不支持 POSIX 权限位（Windows/Git Bash 常见）。"
        log_warn "  生产服务器上请确认: chmod 600 $ENV_FILE"
    fi
}

prepare_env() {
    if [ ! -f "$ENV_FILE" ]; then
        log_info "从模板创建 .env"
        cp "$ENV_TEMPLATE" "$ENV_FILE"
    else
        log_info ".env 已存在，仅补齐空值（已有值不覆盖）"
    fi

    local changed=0

    # --- 5 个必填密钥 ---
    # 全部用 hex 生成，长度确定且无特殊字符：
    #   DB_PASSWORD / REDIS_PASSWORD  48 hex = 192 bit（进 DSN，避免 URL 编码问题）
    #   JWT_SECRET                    64 hex = 256 bit
    #   SYSTEM_AES_KEY                32 hex = 128 bit，且必须恰好 32 字节
    #   GRPC_AUTH_TOKEN               64 hex = 256 bit
    # 注意：这里刻意不用关联数组（bash 4+ 语法），macOS 自带 bash 3.2 会直接报错。
    local key bytes val
    for key in DB_PASSWORD:24 REDIS_PASSWORD:24 JWT_SECRET:32 SYSTEM_AES_KEY:16 GRPC_AUTH_TOKEN:32; do
        val="$(env_get "${key%%:*}")"
        if [ -n "$val" ]; then
            continue
        fi
        bytes="${key##*:}"
        key="${key%%:*}"
        val="$(gen_secret "$bytes")"
        env_set "$key" "$val"
        log_success "生成 $key（$(( ${#val} )) hex 字符 = $(( bytes * 8 )) bit）"
        changed=1
    done

    # --- 初始超管 ---
    if [ -n "$ADMIN_EMAIL" ]; then
        env_set WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL "$ADMIN_EMAIL"
        log_success "初始超管邮箱: $ADMIN_EMAIL"
        changed=1
    elif [ -z "$(env_get WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL)" ]; then
        # 默认值：让首次启动就能登录，而不是留空导致没人能进后台
        env_set WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL "admin@fengfan.local"
        log_warn "未指定 --admin，初始超管邮箱使用默认 admin@fengfan.local（登录后请尽快改）"
        changed=1
    fi

    # 密码留空 = 由服务端 CSPRNG 生成并写入容器内 600 文件，绝不进日志/环境变量回显。
    # 仅当用户显式传了 --admin-password 才写入 .env。
    if [ -n "$ADMIN_PASSWORD" ]; then
        env_set WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD "$ADMIN_PASSWORD"
        log_warn "已按 --admin-password 写入超管密码到 .env（文件权限 600）"
        changed=1
    fi

    # --- 模式相关 ---
    if [ "$MODE" = "dev" ]; then
        env_set GIN_MODE "debug"
        env_set DISABLE_REGISTRATION "false"
        log_info "开发模式：GIN_MODE=debug，开放注册"
    else
        # 生产模式：把 --dev 遗留的开发态值改回生产值（D-1）。
        #
        # 这里以前是空的，注释还写着"由 docker-compose.prod.yml 强制"——但那份
        # 文件当时用的是 ${DISABLE_REGISTRATION:-true} 软默认，.env 里的值仍然
        # 优先。于是"先试 --dev、再部署生产"这个最常见的上手顺序，会让公网实例
        # 开放自助注册。叠加文件现在已写死，这里再兜一层：.env 是用户会翻看的
        # 地方，留着 false 会让人以为生产真的开了注册。
        local drift=0
        if [ "$(env_get GIN_MODE)" = "debug" ]; then
            env_set GIN_MODE "release"
            drift=1
        fi
        if [ "$(env_get DISABLE_REGISTRATION)" = "false" ]; then
            env_set DISABLE_REGISTRATION "true"
            drift=1
        fi
        if [ "$(env_get LOG_LEVEL)" = "debug" ]; then
            env_set LOG_LEVEL "info"
            drift=1
        fi
        # 前端端口：生产反代示例固定转发到 127.0.0.1:8081，而 .env.example 历史上
        # 写过 FRONTEND_PORT=80。两个值一起错时部署脚本的自检也读同一个变量，
        # 会"检查通过但 UI 502"，所以这里把遗留的 80 改回生产默认（D-2）。
        if [ "$(env_get FRONTEND_PORT)" = "80" ]; then
            env_set FRONTEND_PORT "8081"
            drift=1
        fi
        if [ "$drift" -eq 1 ]; then
            changed=1
            log_warn "检测到 .env 残留开发态配置（GIN_MODE/DISABLE_REGISTRATION/LOG_LEVEL），已改回生产值"
        fi
    fi

    if [ "$changed" -eq 1 ]; then
        log_success ".env 已更新"
        tighten_env_perms
    else
        log_info ".env 无需改动"
    fi
}

# ---------------------------------------------------------------------------
# 3. 启动
# ---------------------------------------------------------------------------
compose_args() {
    COMPOSE=( "${DC[@]}" -f "$PROJECT_ROOT/docker-compose.yml" )
    if [ "$MODE" = "prod" ]; then
        COMPOSE+=( -f "$PROJECT_ROOT/docker-compose.prod.yml" )
    fi
}

# 清理「已停止但名字仍被占用」的容器。
#
# 为什么需要：docker-compose.yml 给服务写死了 container_name（fengfan-postgres 等），
# 这是为了让日志/文档里的容器名稳定。代价是 compose 若在创建阶段中途失败
# （构建超时、依赖拉不到、被 Ctrl-C），会留下 status=created 的空壳容器，
# 下一次 up 直接报 "container name is already in use" —— 用户重跑脚本也修不好，
# 看起来像部署坏了。这里在启动前把这些残留清掉。
#
# 判据用 compose 的 project label，而不是按名字硬匹配：这样既不会误删同名但
# 属于别的 compose 项目的容器，也自动覆盖将来新增的服务。
# 只删非运行态（created/exited/dead）；running/paused 一律不碰。
cleanup_stale_containers() {
    local project stale
    project="$( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" config 2>/dev/null \
                | awk '/^name:/ { print $2; exit }' )"
    [ -n "$project" ] || project="$(basename "$PROJECT_ROOT" | tr '[:upper:]' '[:lower:]' | tr -d '_-')"

    stale="$(docker ps -a --filter "label=com.docker.compose.project=${project}" \
                --format '{{.Names}}\t{{.State}}' 2>/dev/null \
                | awk -F'\t' '$2 == "created" || $2 == "exited" || $2 == "dead" { print $1 }')"
    [ -n "$stale" ] || return 0

    local name
    for name in $stale; do
        if docker rm -f "$name" >/dev/null 2>&1; then
            log_warn "清理残留容器 $name"
        fi
    done
}

start_stack() {
    compose_args
    local up_args=( up -d )

    cleanup_stale_containers
    # 镜像来源策略。
    #
    #   - 默认：优先用预构建镜像（GHCR）。启动前先拉取或校验应用镜像，本地已有的 latest
    #     会被更新；拉不到时自动回退到源码构建（见下方 fallback）。
    #   - --build：强制本地源码构建，完全不碰 GHCR。
    #
    # 何时必须用 --build：分支上改过代码但还没打成 release tag。GHCR 上的
    # 镜像来自最近一次 tag 对应的提交，而 image label 里的 org.opencontainers.image.revision
    # 会写明是哪个 commit——如果它不等于当前 HEAD，那么即使拉取成功，跑的也是
    # 旧代码。这是最容易误判的情况：部署"成功"了，但改的东西根本没上线。
    # 验证方法：docker image inspect <镜像> --format '{{index .Config.Labels "org.opencontainers.image.revision"}}'
    #
    # 注意：GHCR 上的包当前为公开，匿名 manifest 请求返回 200。包改为私有时，
    # 未登录拉取返回 404 而不是 401，容易被误读成"镜像不存在"。
    if [ "$DO_BUILD" -eq 1 ]; then
        export FENGFAN_IMAGE_REGISTRY=""
        export FENGFAN_PULL_POLICY="missing"
        up_args+=( --build )

        # 把当前 commit 编进镜像（Dockerfile 会写成 ENV COMMIT_ID），
        # 这样部署完成后 print_summary 能验证跑的就是这个 HEAD，
        # 也能在「系统信息」页看到实际运行的版本。不传的话镜像无版本标记，
        # 一旦哪天回退到拉取镜像就再也分不清跑的是哪版代码。
        local cur_commit
        cur_commit="$(cd "$PROJECT_ROOT" && git rev-parse HEAD 2>/dev/null || echo '')"
        if [ -n "$cur_commit" ]; then
            export COMMIT_ID_ARG="$cur_commit"
            export BUILD_TIME_ARG="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
            log_info "强制本地源码构建（--build），镜像来自当前分支代码"
            log_info "  HEAD: ${cur_commit:0:7}"
        else
            log_info "强制本地源码构建（--build），镜像来自当前分支代码"
            log_warn "  未能读取 git commit（不在 git 仓库内？），镜像将不带版本标记"
        fi
        log_info "  首次构建需编译 Go + 前端 + Python 依赖（含 Rust 工具链），约 20–40 分钟"
    else
        # 导出的变量会覆盖 compose 对 .env 的读取，所以必须先读出 .env 的值再导出；
        # 否则用户写在 .env 里的私有仓库或加速站前缀会被默认值盖掉。
        local registry version
        registry="${FENGFAN_IMAGE_REGISTRY:-$(env_get FENGFAN_IMAGE_REGISTRY)}"
        version="${FENGFAN_VERSION:-$(env_get FENGFAN_VERSION)}"
        export FENGFAN_IMAGE_REGISTRY="${registry:-ghcr.io/xfx262866551/}"
        export FENGFAN_VERSION="${version:-latest}"
        export FENGFAN_PULL_POLICY="${FENGFAN_PULL_POLICY:-missing}"
        log_info "镜像来源：${FENGFAN_IMAGE_REGISTRY}fengfan-*:${FENGFAN_VERSION}"
        log_info "  本地缺失时会从镜像仓库拉取（pull_policy=${FENGFAN_PULL_POLICY}）"
        log_warn "  注意：GHCR 镜像对应的是它的 release tag，未必等于当前分支 HEAD"
        log_warn "  改过代码但没发版时请用 --build，否则部署的是旧代码"
        log_info "  GHCR 包为公开，可匿名拉取；包改为私有时需先 docker login ghcr.io（未登录返回 404，不是 401）"

        # 生产叠加对三个应用服务设 pull_policy=build，单独执行 `compose pull` 会把它们标为 Skipped；
        # 而 missing 策略在本地已有 latest 时不会重新拉取，升级会继续运行旧镜像。启动前显式拉取一次，
        # 失败不中断：本地已有镜像时仍可启动。
        log_info "拉取或校验应用镜像..."
        if ! ( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" pull app frontend docreader ); then
            log_warn "应用镜像拉取失败，将使用本地已有镜像启动"
        fi
    fi

    log_info "启动容器..."
    local up_log
    up_log="$(mktemp)"
    if ( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" "${up_args[@]}" 2>&1 | tee "$up_log"; exit "${PIPESTATUS[0]}" ); then
        rm -f "$up_log"
        log_success "容器已启动"
        return 0
    fi

    # grep 无匹配时返回 1，pipefail 下会让 set -e 终止脚本，这里只取输出。
    local unhealthy
    unhealthy="$( { grep -oE 'container [A-Za-z0-9_.-]+ is unhealthy' "$up_log" || true; } | awk '{print $2}' | sort -u | tr '\n' ' ')"
    rm -f "$up_log"
    if [ "$DO_BUILD" -eq 0 ] && [ -n "${unhealthy// /}" ]; then
        wait_unhealthy_dependencies "$unhealthy" || exit 2
        return 0
    fi

    # 拉取失败的回退：GHCR 不可达 / 未登录 / 包被删时，退回本地构建，
    # 避免用户卡在一个「镜像拉不下来」的死局里。
    if [ "$DO_BUILD" -eq 0 ]; then
        log_warn "镜像拉取或启动失败，回退到本地源码构建（约 20–40 分钟）"
        export FENGFAN_IMAGE_REGISTRY=""
        compose_args
        if ! ( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" up -d --build ); then
            log_error "本地构建也失败了。查看日志："
            log_info "  ${COMPOSE[*]} logs --tail=80"
            exit 2
        fi
        log_success "容器已启动（本地构建）"
        return 0
    fi
    log_error "容器启动失败。查看日志："
    log_info "  ${COMPOSE[*]} logs --tail=80"
    exit 2
}

# 依赖服务未在健康检查期限内就绪，典型情形是首次启动时数据库初始化超出
# start_period。容器带 restart 策略仍在运行并会自行恢复，等它转为 healthy 后重新 up
# 即可；回退到源码构建与这类失败无关，只会把用户带进一次长时间的编译。
wait_unhealthy_dependencies() {
    local names="$1" name deadline
    deadline=$(( $(date +%s) + HEALTH_TIMEOUT ))
    log_warn "依赖服务未在健康检查期限内就绪：${names}"
    log_warn "  等待其恢复后重新启动（最长 ${HEALTH_TIMEOUT}s）"

    for name in $names; do
        while [ "$(docker inspect --format '{{.State.Health.Status}}' "$name" 2>/dev/null | tr -d '\r')" != "healthy" ]; do
            if [ "$(date +%s)" -ge "$deadline" ]; then
                log_error "容器 $name 在 ${HEALTH_TIMEOUT}s 内未恢复为 healthy。最近日志："
                docker logs --tail=60 "$name" 2>&1 || true
                return 2
            fi
            sleep 10
        done
    done

    log_info "依赖服务已就绪，重新启动容器..."
    if ! ( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" up -d ); then
        log_error "容器启动失败。查看日志："
        log_info "  ${COMPOSE[*]} logs --tail=80"
        return 2
    fi
    log_success "容器已启动"
}

# ---------------------------------------------------------------------------
# 4. 健康检查
# ---------------------------------------------------------------------------
wait_healthy() {
    compose_args
    local port deadline svc
    if [ "$MODE" = "prod" ]; then
        port="$(env_get FRONTEND_PORT)"; port="${port:-8081}"
    else
        port="$(env_get FRONTEND_PORT)"; port="${port:-80}"
    fi

    log_info "等待服务就绪（最长 ${HEALTH_TIMEOUT}s）..."
    deadline=$(( $(date +%s) + HEALTH_TIMEOUT ))

    # 1) 等 app 容器自身 healthy（迁移 + 启动完成）
    while [ "$(date +%s)" -lt "$deadline" ]; do
        svc="$( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" ps --format '{{.Service}} {{.Health}}' 2>/dev/null | awk '$1=="app"{print $2}' )"
        case "$svc" in
            healthy) break ;;
            unhealthy)
                log_error "app 容器进入 unhealthy。最近日志："
                ( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" logs --tail=60 app ) || true
                exit 3
                ;;
        esac
        sleep 5
    done

    if [ "$(date +%s)" -ge "$deadline" ]; then
        log_error "等待 app 健康检查超时（${HEALTH_TIMEOUT}s）。最近日志："
        ( cd "$PROJECT_ROOT" && "${COMPOSE[@]}" logs --tail=60 app ) || true
        exit 3
    fi

    # 2) 等前端 HTTP 可访问
    local url="http://127.0.0.1:${port}/"
    while [ "$(date +%s)" -lt "$deadline" ]; do
        if curl -fsS -o /dev/null --max-time 5 "$url" 2>/dev/null; then
            log_success "前端可访问: $url"
            return 0
        fi
        sleep 3
    done
    log_warn "前端在 ${HEALTH_TIMEOUT}s 内未响应，但 app 已 healthy。请手动检查: $url"
    return 0
}

print_summary() {
    local port front_url app_port
    if [ "$MODE" = "prod" ]; then
        port="$(env_get FRONTEND_PORT)"; port="${port:-8081}"
        app_port="$(env_get APP_PORT)"; app_port="${app_port:-8080}"
        front_url="http://127.0.0.1:${port}"
    else
        port="$(env_get FRONTEND_PORT)"; port="${port:-80}"
        app_port="$(env_get APP_PORT)"; app_port="${app_port:-8080}"
        front_url="http://127.0.0.1:${port}"
    fi

    local email
    email="$(env_get WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL)"

    # 报告实际部署的代码版本，和当前分支对比。
    # 为什么必须做这件事：拉取预构建镜像时，镜像可能是某个旧 tag 编译的。
    # 部署会"成功"、健康检查会通过、页面能打开，但跑的其实是旧代码 ——
    # 改过的功能不生效，排查起来极浪费时间。这里把两者的 commit 摆出来，
    # 不一致就明确警告，让判断有依据而不是靠猜。
    #
    # 版本信息可能记录在两处，取决于镜像怎么构建的：
    #   - CI 构建（docker/metadata-action）：org.opencontainers.image.revision label
    #   - 本地构建：Dockerfile 把 COMMIT_ID_ARG 写进 ENV COMMIT_ID
    # 两处都查，取到哪个用哪个。
    local image_ref image_rev head_rev
    head_rev="$(cd "$PROJECT_ROOT" && git rev-parse --short=7 HEAD 2>/dev/null || echo '')"
    image_ref="$(cd "$PROJECT_ROOT" && "${COMPOSE[@]}" config 2>/dev/null \
        | awk '/image: .*fengfan-app/ { print $2; exit }')"
    image_rev=""
    if [ -n "$image_ref" ]; then
        image_rev="$(docker image inspect "$image_ref" \
            --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' 2>/dev/null | cut -c1-7)"
        if [ -z "$image_rev" ]; then
            image_rev="$(docker image inspect "$image_ref" \
                --format '{{range .Config.Env}}{{println .}}{{end}}' 2>/dev/null \
                | awk -F= '/^COMMIT_ID=/{ print $2; exit }' | cut -c1-7)"
        fi
    fi

    echo
    log_success "部署完成"
    echo
    echo "  前端地址   : $front_url"
    echo "  后端健康   : http://127.0.0.1:${app_port}/health/ready"
    if [ "$DO_BUILD" -eq 1 ]; then
        echo "  代码版本   : 本地源码构建，即当前 HEAD ${head_rev:-unknown}"
    elif [ -n "$image_rev" ] && [ -n "$head_rev" ]; then
        if [ "$image_rev" = "${head_rev:0:7}" ]; then
            echo "  代码版本   : $image_rev（与当前 HEAD 一致）"
        else
            echo "  代码版本   : 镜像 $image_rev ≠ 当前 HEAD ${head_rev:0:7}"
            log_warn "部署的镜像不是当前分支代码！改动的功能不会生效。"
            log_warn "  当前代码尚未发版时：请重新运行: ./scripts/deploy.sh --build"
            log_warn "  已发布新版本时：检查上方是否出现「应用镜像拉取失败」，确认镜像仓库可达后重新运行本脚本"
        fi
    elif [ -z "$image_rev" ]; then
        echo "  代码版本   : 镜像未带版本标记（无法与 HEAD 比对）"
        log_warn "无法确认部署的是否为当前 HEAD ${head_rev:0:7} 的代码。"
        log_warn "  要确保跑的是当前代码，请用: ./scripts/deploy.sh --build"
    fi
    echo "  登录邮箱   : ${email:-<未配置>}"
    if [ -z "$ADMIN_PASSWORD" ]; then
        echo "  登录密码   : 见容器内 /data/files/.bootstrap_admin_credentials"
        echo "               读取命令: ${COMPOSE[*]} exec app cat /data/files/.bootstrap_admin_credentials"
        echo "               （只在首次空库启动时生成；拿到后请立即修改并删除该文件）"
    else
        echo "  登录密码   : 你通过 --admin-password 指定的值"
    fi
    echo
    if [ "$MODE" = "prod" ]; then
        echo "  生产模式端口仅绑定 127.0.0.1。公网访问需要宿主机反代终结 HTTPS，"
        echo "  示例配置见 deploy/nginx-ssl.conf.example 与 deploy/Caddyfile.example。"
        echo
    fi
    echo "  ⚠️  SYSTEM_AES_KEY 是唯一不可恢复的密钥：数据库里所有第三方凭据都用它加密，"
    echo "      丢失后无法解密，备份也救不回。请立即离线备份 .env 中的这一行。"
    echo
    echo "  常用命令:"
    echo "    ${COMPOSE[*]} ps"
    echo "    ${COMPOSE[*]} logs -f app"
    echo "    ${COMPOSE[*]} down"
    echo
}

main() {
    preflight
    prepare_env

    if [ "$PREPARE_ONLY" -eq 1 ]; then
        log_success "--prepare-only：.env 已就绪，未启动容器"
        exit 0
    fi

    check_ports
    start_stack
    wait_healthy
    print_summary
}

main "$@"
