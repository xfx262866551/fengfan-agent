# 交付单：Windows 检出导致 Docker 镜像构建失败（CRLF 未归一）

> **编制**：复核者（2026-11-24，真构建验证中发现）
> **性质**：构建链路缺陷，阻塞「在本机出镜像部署到服务器」
> **触发条件**：在 Windows 上检出仓库并执行 `docker build`（默认 `core.autocrlf=true`）

## 0 现象

`docker build` 在 builder 阶段执行 `scripts/copy-licenses.sh` 时失败：

```
Invalid source checksum for github.com/go-sql-driver/mysql
```

退出码非 0，构建中止于 `builder 11/14`（层序号随 Dockerfile 变动，勿依赖）。

## 1 根因（四步实证，无推测）

| # | 事实 | 取证命令 |
|:--|:--|:--|
| 1 | 仓库提交版是 LF，干净 | `git show HEAD:licenses/sources/modules.tsv \| od -c \| tail -3` → 末字节 `\n`，无 `\r` |
| 2 | 工作区被转成 CRLF | `od -c licenses/sources/modules.tsv \| tail -3` → 末字节 `\r \n` |
| 3 | git 确认索引/工作区不一致 | `git ls-files --eol licenses/sources/modules.tsv` → `i/lf  w/crlf  attr/` |
| 4 | CRLF 使校验字段多一个字符 | 容器内复现：`checksum` 长度 **65**，末字节 `\r`；`scripts/check-license-bundle.sh:20` 要求 `^[0-9a-f]{64}$` → 不匹配 |

`.gitattributes` 现有 LF 规则只覆盖 `*.sh`、`*.go`、`cli/acceptance/testdata/**/*.json`，**没有 `*.tsv`**。Windows 检出时 `core.autocrlf=true` 把该文件转成 CRLF，`COPY . .` 原样带入 Linux 容器，bash 的 `read` 不会剥离 `\r`（只剥离 `\n`），于是最后一个字段变成 64 位 hex + `\r`。

## 2 精确改动

### 2.1 主改：`.gitattributes` 补 TSV 规则

在第 7 行 `cli/acceptance/testdata/**/*.json text eol=lf` 附近追加：

```gitattributes
# License manifests are parsed line-by-line by check-license-bundle.sh, whose
# 64-hex checksum test breaks if a Windows checkout rewrites them to CRLF.
*.tsv text eol=lf
```

### 2.2 归一化已入库的文件

```bash
git add --renormalize licenses/sources/modules.tsv
git status --porcelain   # 预期无输出或仅该文件，且 diff 为空
```

> `--renormalize` 会把工作区文件按新规则转回 LF 后入索引；由于提交版本就是 LF，**预期不产生 diff**，只修正索引中的行尾标记。

### 2.3 负对照（必须验）

- `git ls-files --eol licenses/sources/modules.tsv` 应变为 `i/lf w/lf attr/text`
- 在 Git Bash 执行 `od -c licenses/sources/modules.tsv | tail -1`，末字节必须是 `\n` 而非 `\r \n`

## 3 影响面排查（本次实测数据）

全仓 `git ls-files --eol` 中 `i/lf w/crlf` 的文件共 **2269 个**——这是 Windows 检出的正常现象，绝大多数无害（Go/Node 工具链容忍 CRLF）。

**需要关注的只是「会被 Linux 侧 shell 脚本按行解析、且进入镜像」的文件。** 本次仅确认 `licenses/sources/modules.tsv` 一处命中。请顺带核查以下同类风险面，有则一并收口，无则记录结论：

| 检查项 | 位置 |
|:--|:--|
| 许可证清单 | `licenses/sources/modules.tsv`（已确认） |
| 入口/运维脚本按行读的配置 | `scripts/docker-entrypoint.sh` 及其 source 的文件 |
| 迁移/种子脚本按行读的数据 | `migrations/`、`scripts/seed-*.sql` |
| 镜像内被 `test -s` 或 diff 校验的文本 | `licenses/`、`THIRD_PARTY_NOTICES.md` |

> 不要全局给所有文件加 `text eol=lf`——那会让二进制资产（图片、字体）的行尾属性失真，应保持现状按需扩展。

## 4 验收

| # | 验收条 | 怎么验 |
|:--|:--|:--|
| ① | `.gitattributes` 含 `*.tsv text eol=lf` | `grep` |
| ② | 该文件索引与工作区均为 LF | `git ls-files --eol` + `od -c` |
| ③ | 全新克隆（模拟 Linux CI）与 Windows 检出，该文件字节一致 | 两处 `sha256sum` 相同 |
| ④ | **在 Windows 本机执行 `docker build`，能过 `copy-licenses.sh`** | 真构建（这是本任务的硬证据，必须做） |
| ⑤ | `python scripts/verify-enterprise.py` 全绿 | 门禁 |
| ⑥ | `python scripts/check-trace.py` 退出码 0 | 门禁 |

## 5 防坑注意

- **不要用「提交时统一转 LF」糊弄**：若只在某个人的机器上 `dos2unix` 后提交，别人 clone 出来照样是 CRLF（因为 `core.autocrlf` 在客户端生效）。必须走 `.gitattributes`，它在服务端强制，与客户端配置无关。
- **不要改 `check-license-bundle.sh` 去容忍 `\r`**：那是把症状堵住，清单文件在别处（如 `awk -F'\t'`）仍会出错。归一行尾才是根治。
- `*.sh text eol=lf` 已存在且有效，说明团队认可这个模式，本条只是补齐遗漏的类型。

## 6 提交

- 提交信息：`fix(build): .gitattributes 补 *.tsv 行尾归一，修复 Windows 检出导致 Docker 构建失败（任务161/A79）`
- 登记位置：`docs/enterprise/需求追踪矩阵.md`；`docs/enterprise/specs/` 对应阶段 tasks.md
