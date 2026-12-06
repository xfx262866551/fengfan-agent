# design：POC 实战攻坚与私有化交付封版（阶段 11）

配套 `requirements.md`（R1–R3，A110–A112）。

### D1 IM 渠道零信任身份桥与实时部门角色解析架构（任务 204）

1. **保持上游兼容与生产默认零信任双轨**：
   - 保留 `IdentityBridge` 原接口（供纯单元测试无侵入注入 stub），新增扩展端口 `ZeroTrustIdentityResolver`（返回 `IdentityResolution{Allowed, UserID, Tenant, Role, DenyReason, ReplyMessage}`）；
   - 当 `Service` 未装配 `IdentityBridge`（`bridge == nil`）或系统设置 `enterprise.im_zero_trust == false` 时，回退既有 `ResolveWithBridge` 行为；生产容器默认装配基于真实仓储（`ExternalIdentityRepository` + `UserRepository` + `TenantMemberRepository` + `TenantRepository` + `SystemSettingService`）的 `ZeroTrustIdentityBridge`，默认强制零信任（`enterprise.im_zero_trust = true`）。
2. **前置拦截点（Fail-Closed Gate）**：
   - 在 `Service.HandleMessage` 获取 `channel` 并通过空消息过滤后、**调用 `resolveSession` / `agentService.GetAgentByID` / `handleCommand` / `qaQueue.Enqueue` 之前**执行零信任裁决；
   - 拒绝时绝不创建孤儿 `sessions` / `channel_sessions` 行、绝不执行 `/search` 知识检索、绝不触发 `prepareIMAttachments` 或 `processDownloadedFileToKnowledgeBase`，仅向 IM 端发送友好提示并记录结构化 `im.access_denied` 审计日志（外部 ID 仅记录长度受限脱敏标识，不记消息正文）。
3. **多部门与根租户机器人路由矩阵**：
   - 平台名归一：`lark -> feishu`、`wxwork -> wecom`；同时兼容精确平台名查询；
   - 先校验 `user != nil && user.IsActive`；
   - 查询 `memberRepo.ListByUser(ctx, userID)` 与对应租户状态，剔除 `tenant.Status == DepartmentStatusDisabled` 的冻结部门（公司根租户 `owner`/`admin` 对根租户本身始终有效）；
   - 选定有效 `(Tenant, TenantRole)`：
     - **直属匹配**：若用户在 `channel.TenantID` 有活跃成员且该租户未停用 → 选 `(channelTenant, member.Role)`；若该部门已停用，仅公司根 `owner`/`admin` 放行，其余拒答 `department_frozen`；
     - **公司根机器人（`channel.TenantID == rootTenant.ID`）**：允许本公司任一活跃子部门在职员工使用，按角色优先级与 `joined_at` 稳定选定员工主活跃部门 `(deptTenant, member.Role)` 作为会话与权限上下文；若渠道绑定了根租户上的共享（非 `private`）自定义智能体，按根租户读取智能体配置但以员工真实 `(deptTenant.ID, userID, member.Role)` 执行会话与检索；
     - **子部门专属机器人（`channel.TenantID != rootTenant.ID`）**：若用户不在该子部门活跃成员内，仅公司根 `owner`/`admin` 可跨部督导访问，其他部门员工一律拒答 `cross_department_channel`。
4. **容器零匿名断言**：
   - 在 `internal/application/service/im_zero_trust_bridge.go` 提供强类型构造函数 `NewEnterpriseIMIdentityBridge(...)`，在 `container.go` 直接以具名接口参数注入 `svc.SetIdentityBridge(...)` 与 `svc.SetAuditLogger(...)`，保持 `container.go` `0` 处匿名接口断言。

### D2 隔离卷全容器私有化演练与 `v1.0.0` 发版设计（任务 205）

1. **外部凭据准入表结构化设计**：
   - 将客户准备项拆分为 5 张独立核对表：①网络/域名/服务器基线；②钉钉/飞书/企微三端应用、SSO 回调与加密卡片回调参数；③OA/ERP 只读数据库最小授权账号与敏感字段屏蔽表；④主备大模型容灾池（Chat/Embedding/Rerank/VLM）参数表；⑤空库首次两段式建管与健康体检勾选项。
2. **零污染干净环境演练方案**：
   - 使用独立 Compose 项目名（`-p fengfan-rehearsal`）与独立端口映射运行 `docker-compose.yml` + `docker-compose.prod.yml`，确保全新空数据卷从 `0` 执行 ParadeDB 初始化脚本、188 版 PostgreSQL 迁移、两段式管理员注册与 `DISABLE_REGISTRATION=true` 封锁、`docreader` gRPC 容器真实解析及全链路问答；验收通过后 `docker compose -p fengfan-rehearsal down -v` 清理演练卷，保持本机 `:18080` 常驻环境零破坏。

### D3 政企复杂中文文档基准集与 `docreader` 四维调优设计（任务 206）

1. **可复现基准集生成（`scripts/docreader-bench/`）**：
   - 通过确定性 Python 生成脚本构造 **27 份**真实二进制 `.pdf` 与 `.docx` 政企样本（9 份跨页/合并单元格财务采购审批表、9 份叠盖红色圆形公章+斜向半透明水印+轻度倾斜噪点的扫描及混合版式公文 PDF、9 份含「章/节/条/款/项」五级编号与附则的长篇制度文档）及配套 `manifest.json` 标准真值（期望表头/跨页键值行、印章覆盖区关键数值、条款编号切分完整性、期望页码与高亮片段）。
2. **`docreader` 四处精准调优**：
   - **跨页续表还原**：识别相邻页尾/页首同列数续表（或带「续表」/重复表头特征的跨页 Markdown 表格），自动合并断表或为无表头续表补齐首行表头，提升表格问答单元行自包含度；
   - **红章水印抑制与混合扫描页回退**：在 `image_preprocess.py` 增加可选/自适应红色印章 HSV 饱和度掩膜去章增强（把压在黑字上的高饱和红章提亮为背景白，保留底层深色笔画）及浅色水印对比度抑制；在 `pdf_parser.py` 对单页文本层极稀少但含大图（扫描页/盖章图片页混排）的页面触发逐页 OCR 兜底；
   - **中文五级条款感知切分**：在 `header_hook.py` / `splitter.py` 扩展中文公文制度层级标题识别（`第[一二三四五六七八九十百零\d]+章`、`第...节`、`第...条`、`（[一二三四五六七八九十]+）`），长条款超 `chunk_size` 续切时自动继承所属 `章 > 节 > 第X条` 上下文前缀，杜绝无主孤立分块；
   - **溯源页码与原位片段定位增强**：优化跨页分块与去章 OCR 文本在 `SourceLocator` 中的页码边界映射与中日韩空白/全半角标点容错匹配，提升复杂版式 Citations 页码与高亮命中率。
