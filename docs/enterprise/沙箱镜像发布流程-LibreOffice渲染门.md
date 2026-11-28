# 沙箱镜像发布流程（LibreOffice 渲染门上线指引）

> **编制**：复核者（2026-11-28）
> **背景**：为让技能「交付前自检」能真的看到渲染效果（文字溢出、元素重叠、对比度过低），已在 `docker/Dockerfile.sandbox` 的 runtime 阶段装入 LibreOffice + poppler-utils + 中文字体。
> **本文解决一个问题**：**改 Dockerfile 不等于功能上线。** 默认部署下沙箱是关闭的，且镜像标签是按后端区分的。不做下面这些事，改动等于没做。

---

## 0 先理解现状：为什么改 Dockerfile 不够

三个事实（均已核实代码）：

| # | 事实 | 出处 |
|:--|:--|:--|
| 1 | 沙箱默认**关闭** | `.env.example:702` → `WEKNORA_SANDBOX_DOCKER_ENABLED=false` |
| 2 | 镜像默认指向**上游标签**，不是本地构建产物 | `internal/sandbox/sandbox.go:61` `DefaultDockerImage = "wechatopenai/weknora-sandbox:main"` |
| 3 | 三个后端需要**三个不同标签** | 同上：`main`（Docker）/ `main-cube`（Cube，带 envd）/ `main-desktop`（E2B 桌面） |

**结论**：改完 Dockerfile 后，默认部署仍然用的是上游旧镜像（没有 LibreOffice），且沙箱根本没开。

---

## 1 构建三个 target（不是只建一个）

`docker/Dockerfile.sandbox` 的 stage 结构：

```
runtime（装 LibreOffice + poppler + CJK 字体）
   ├── sandbox     → Docker 后端用           → tag: main
   ├── cube        → Cube 后端用（含 envd）  → tag: main-cube
   └── desktop     → E2B 桌面用（XFCE+VNC）  → tag: main-desktop
```

**Cube 必须单独构建**：Cube 的健康检查打 `GET :49983/health`，只有 `envd` 应答；用普通 `sandbox` 镜像建 Cube 模板会**永远探测失败**（`sandbox.go:68-72` 注释已写明这一点）。

```bash
# 1) Docker 后端主镜像（也是 Cube 的基础层）
docker build -f docker/Dockerfile.sandbox --target sandbox \
  -t wechatopenai/weknora-sandbox:main .

# 2) Cube 后端（多一层 envd，健康检查需要）
docker build -f docker/Dockerfile.sandbox --target cube \
  -t wechatopenai/weknora-sandbox:main-cube .

# 3) 仅当使用 E2B 桌面沙箱时才需要
docker build -f docker/Dockerfile.sandbox --target desktop \
  -t wechatopenai/weknora-sandbox:main-desktop .
```

> **多架构**：生产若需 arm64，加 `--platform linux/amd64,linux/arm64` 并配 `docker buildx`。Dockerfile 已按 `TARGETPLATFORM` 处理，且内含「rootfs 与 TARGETARCH 不一致就报错」的守卫（第 46-53 行）。

---

## 2 验证镜像（四步，缺一不可）

### 2.1 工具存在

```bash
docker run --rm wechatopenai/weknora-sandbox:main \
  sh -c 'soffice --headless --version; pdftotext -v 2>&1 | head -1; fc-list :lang=zh | wc -l'
```

期望：
- `LibreOffice 25.2.x`
- `pdftotext version ...`
- 中文字体数 **≥ 20**（实测 30）

### 2.2 渲染真的能出中文（最关键）

这是唯一能证明「不是豆腐块」的检查：

```bash
docker run --rm -v "$PWD/docs/enterprise/eval:/scripts:ro" \
  wechatopenai/weknora-sandbox:main sh -c '
    pip install --break-system-packages -q python-docx &&
    python3 - <<EOF
from docx import Document
d = Document(); d.add_paragraph("风帆公司考勤管理制度：每年 15 天带薪年假。")
d.save("/tmp/t.docx")
EOF
    soffice --headless -env:UserInstallation=file:///tmp/lo --convert-to pdf --outdir /tmp /tmp/t.docx
    pdftotext /tmp/t.pdf - | head -3
  '
```

**期望**：输出里能看到 `风帆公司考勤管理制度` 等中文原文。
**若输出为空或乱码** → 中文字体没装好，**必须停下修**，不要带病上线（缺字体时渲染门会把正常文档报成缺陷，比没有检查更糟）。

### 2.3 Cube 模板能探活

```bash
docker run --rm -d -p 49983:49983 --name cube-probe wechatopenai/weknora-sandbox:main-cube
curl -sf http://127.0.0.1:49983/health && echo " envd OK"
docker rm -f cube-probe
```

### 2.4 体积记录

```bash
docker images wechatopenai/weknora-sandbox --format "{{.Tag}} {{.Size}}"
```

**实测基线（2026-11-28，复核者亲手构建验证）**：

| 项 | 值 |
|:--|:--|
| `sandbox` target | **1.7GB**；`soffice` / `pdftotext` / 30 个中文字体；端到端 **5/5 PASS** |
| `cube` target | **1.71GB**；`/usr/bin/envd`（10.4MB）存在，可启动 |
| 改动前基线 | 1.47GB |
| 净增 | **+约 230MB** |
| LibreOffice | 25.2.3.2 |

> **体积构成**（`dpkg-query -W -f='${Installed-Size}'` 实测）：中文字体 89MB、Writer 32MB、Calc 27MB、Impress 2.5MB，其余为 LibreOffice 元包带来的 Base/Draw 及共享库。

> **注意 Docker 显示**：`docker images` 首次构建后可能显示缓存值（如 486MB），以 `docker system df` 或重建后读数为准。共享层会让多个标签显示相同大小。

---

## 3 分发镜像（按部署形态三选一）

| 形态 | 做法 |
|:--|:--|
| **单机自建** | 构建完直接 `docker tag` + 本地使用，无需推送 |
| **私有 registry** | `docker tag ... registry.internal/weknora-sandbox:main` → `docker push`，然后改 `DefaultDockerImage` 或租户配置指向它 |
| **跟随上游发版** | 无需操作——等上游发布含此改动的版本，`UPSTREAM_WEKNORA_VERSION` 跟版即可（前提：本改动已合入上游或我们维护自己的 tag） |

> **注意 `DefaultDockerImage` 写在 Go 常量里**（`internal/sandbox/sandbox.go:61`）。若用私有 registry，需要改代码或通过租户级配置覆盖（见下）。

---

## 4 开启沙箱（否则前面全白做）

### 4.1 全局开关

```bash
# .env 或部署环境
WEKNORA_SANDBOX_DOCKER_ENABLED=true
```

**Docker 后端还需挂载 docker.sock**（`docker-compose.yml` 的 app 服务）：

```yaml
volumes:
  - /var/run/docker.sock:/var/run/docker.sock
```

> 挂 docker.sock 等于把宿主机 Docker 控制权交给 app 进程。**这是本流程最大的一处安全权衡**，生产环境应评估：
> - 优先用 Cube（独立 VM 隔离）或 E2B（云沙箱）后端，而不是 Docker 后端；
> - 若必须用 Docker，app 容器本身应限制权限，且宿主机不得跑其他敏感容器。

### 4.2 租户级配置（每个租户要选镜像）

前端 **设置 → 沙箱**（`frontend/src/views/settings/SandboxSettings.vue`）：

1. 选择沙箱类型（docker / cube / e2b）
2. Docker 类型**必须填镜像名**（`docker.image` 为空时会提示「镜像未配置」并阻止保存，见 `.vue:590-593`）
3. 保存后该租户的会话才会创建沙箱

### 4.3 验证沙箱真的起来了

```bash
# 起服务后，用真实账号发一次需要沙箱的操作（如让 agent 导出 docx）
docker ps --filter "name=weknora" --format "{{.Names}} {{.Status}}"
```

期望看到会话沙箱容器在运行，且里面有 soffice：

```bash
docker exec <sandbox-container> soffice --headless --version
```

---

## 5 上线后验证渲染门真的工作

用默认「智能推理」agent 发一条：

> 帮我写一份本周周报，导出成 Word 文件

预期链路：
1. agent 读 `skill://office-weekly/SKILL.md`
2. 正文产出 → `python-docx` 生成 `.docx`
3. **结构门**：`python-docx` 重开检查四章节
4. **渲染门**：`soffice --convert-to pdf` → `pdftoppm` 转图 → **vision 看图**
5. 返回真实文件路径 + 自检结论

**关键判定**：agent 的回答里应体现「看过渲染结果」（如「已确认版式正常、无文字溢出」），而不只是「已生成文件」。

---

## 6 沙箱未开时的降级行为（必须明确）

**这是最容易出问题的地方**：技能对**所有** sandbox config 都提供（`builtin_skills.go:22`），但沙箱关闭时脚本跑不了。

`internal/agent/tools/read_file.go:274` 已有明确提示：

> "Execution is unavailable: this agent has no sandbox shell. The skill instructions can be read; configuring a shell-capable sandbox is required to run scripts."

**因此技能自检节统一要求**：

> 沙箱不可用时明说「本环境不支持生成文件」，不假装已生成

| 场景 | 结构门（回读） | 渲染门（看图） |
|:--|:--|:--|
| 无沙箱 | ❌ 跑不了 | ❌ 跑不了 |
| 有沙箱 + 旧镜像（无 LO） | ✅ 可用 | ❌ 缺 soffice |
| 有沙箱 + 新镜像 | ✅ 可用 | ✅ 可用 |

**无沙箱时**：技能仍会正常写作并返回 markdown 正文，只是导不出文件。这是可接受的降级，但**必须在回答里说清楚**，不能让用户以为文件已生成。

---

## 7 检查清单（上线前逐条打勾）

- [ ] `sandbox` target 构建成功，`soffice --version` 正常
- [ ] `cube` target 构建成功，`:49983/health` 返回 200
- [ ] 中文 docx → PDF → `pdftotext` 能提取出中文（**不是豆腐块**）
- [ ] 镜像已推送/可用，tag 与 `DefaultDockerImage` 或租户配置一致
- [ ] `WEKNORA_SANDBOX_DOCKER_ENABLED=true`（或选了 cube/e2b 后端）
- [ ] Docker 后端已挂 `docker.sock`（并已评估安全影响）
- [ ] 每个目标租户的沙箱配置已填写镜像名并保存
- [ ] 真实 agent 会话能创建沙箱容器
- [ ] 端到端验证：让 agent 导出 Word，回答里体现「看过渲染结果」
- [ ] 未开沙箱的环境已验证降级提示正确（不假装生成文件）

---

## 8 已知限制

| 限制 | 说明 |
|:--|:--|
| 镜像 +约 230MB | 主要来自中文字体 89MB + LibreOffice 元包 |
| 首次构建约 4-6 分钟 | 100+ 依赖包；后续有层缓存会快 |
| Cube 需单独建模板 | 不能用 `sandbox` 镜像建，envd 缺失会探活失败 |
| Docker 后端挂 sock 有安全代价 | 生产优先 Cube/E2B；若用 Docker 需限制 app 容器权限 |
| LibreOffice 处理外部文档有历史漏洞 | 但本用途只渲染 agent **自己生成**的文档，不处理用户上传文件；且沙箱本身是隔离边界 |
| 渲染门依赖 vision 模型 | 未配视觉模型时，渲染门退化为只做 `pdftotext` 文本检查 |

---

## 9 与上游同步的注意事项

`docker-compose.yml:449-450` 注明该服务「相对上游基准 23ed881 无二开改动，有意沿用上游镜像」。**本次改动打破了这个前提**——我们开始维护自己的沙箱镜像。

影响：
1. 上游沙箱镜像更新时，我们不会自动获得（需重新基于新上游 rebase Dockerfile 再构建）
2. `DefaultDockerImage` 常量若指向我们的 tag，需在同步时留意别被上游覆盖
3. 建议在 `upstream/LOCK` 或 CHANGELOG 里记录「本地沙箱镜像差异：LibreOffice + poppler + CJK 字体」

**降低未来合并成本的做法**：把这段 LibreOffice 安装写成 Dockerfile 里的独立 `RUN` 块（已如此），并与上游改动保持物理隔离——这样上游改动了文件其他部分时，冲突面最小。
