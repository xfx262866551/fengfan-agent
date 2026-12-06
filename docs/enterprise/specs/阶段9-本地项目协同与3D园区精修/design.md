# 阶段 9：本地项目深度协同、多楼层大部门扩房与 Blender 3D 沙盘手办精修 — 架构设计

## 1. 设计原则

1. **懒加载红线不变**：所有新增 `.glb` 模型与 Three.js 逻辑严格收敛在 `frontend/src/components/office3d/` 内，确保主包 `0` 处静态 `three` 依赖（`assert-three-lazy.mjs` 守护）。
2. **Blender 单网格线性顶点色标准**：`OfficeAssetLoader.ts` 的 `loadClayModelAsset` 提取首个 Mesh 并按 `normalizeBlenderClayGeometry` 处理（Y-up、法线保留、`COLOR_0` 线性 RGB 顶点色、底部接地 `min.y=0`、最大边归一 `1.0`）。因此所有 Blender 5.3 新资产均在导出前合并为单 Mesh、写入 `Col` 顶点色属性、消除共面重叠面，并通过 `blender-mcp` `look` 渲染视角逐批质检。
3. **零匿名断言与双库迁移对称**：新增后端字段坚持 PG + SQLite 成对迁移，`container.go` 保持 `0` 处匿名接口断言，天气代理内置服务端缓存与固定白名单上游（零客户端可控 URL，根绝 SSRF）。

## 2. 核心设计决策

### D1 浏览器本地项目 IndexedDB 句柄记忆、`@` 本地文件提及与经典侧栏退役（对应 A113）
- **IndexedDB 句柄存储**：在 `frontend/src/utils/localProjectFs.ts` 新增轻量原生 IndexedDB 辅助函数（库名 `weknora_local_project_v1`，表 `handles`，键 `last_root_handle`），仅在浏览器支持 `indexedDB` 与原生 `FileSystemDirectoryHandle` 时保存句柄对象与项目名。`localProject.ts` 初始化时异步读取：若 `queryPermission({ mode: 'readwrite' }) === 'granted'` 则自动恢复挂载；若为 `'prompt'` 则暴露 `reconnectableProjectName` 与 `reconnectSavedFolder()`，用户点击一次即可调用 `requestPermission` 恢复上次工作区。
- **`@` 本地文件提及与有界注入**：`OfficeBottomChatBar.vue` 在 `hasProject` 为真时将 `localProjectStore.entries` 中的非目录且非敏感文件纳入 `@` 候选列表（`kind: 'local_file'`，最多展示前 12 条匹配项）。选中本地文件发送消息时，自动调用 `readProjectFileSlice(handle, path, 1, 120)` 读取前 120 行（上限 6 KB）以安全引用块拼入当轮用户上下文，敏感路径（`isSensitiveCredentialProjectPath`）禁止静默读取。
- **经典侧栏彻底下线**：将 `ui.ts` 中 `classicSidebarVisible` 固定收敛为 `false`（清理 `office_classic_sidebar` 历史键，保留无副作用兼容方法供旧调用点平滑过渡），移除 `GeneralSettings.vue` 的开关行与 `platform/index.vue` 的旧 `<Menu />` 分支，同步更新 `uiClassicSidebar.test.ts`。

### D2 `12 / 24 / 48` 人大部门动态扩房、多楼层 HUD 切换与 8 大建筑空间模板（对应 A114）
- **扩房规格与容量落库**：
  - `TenantOfficeConfig`（`internal/types/office_campus.go`）新增 `Capacity int json:"capacity,omitempty"`，`OfficeZoneRef` 同步透出 `Capacity int json:"capacity,omitempty"`，公司管理员创建/编辑部门时将容量一并写入后端 `office_config`，全员刷新即见一致房间体量。
  - `officeSimEngine.ts` `LAYOUT_SPECS` 新增 `wing-24`（6×4 工位，`22.4m × 17.2m`）、`plaza-36`（6×6 工位，`23.2m × 22.8m`）、`grand-48`（8×6 工位，`28.8m × 23.2m`），`OfficeIsometricStage.ts` 工位入座与漫步路径统一读取 `room.layout.deskSlots` 与 `room.layout.aisleSpots`（彻底替代旧常量 `ROOM_DESK_SLOTS` 6 席上限）。
- **多楼层显式切换**：`OfficeCollaborationView.vue` 的 `campusWingOptions` 改为：只要存在 `≥2` 个不同楼层（`distinctFloors.length >= 2`）**或**部门总数 `> 6`，立即在 3D/2D 顶部渲染 `全景 / 1F 楼层 / 2F 楼层 / 3F 楼层` 切换胶囊。
- **8 大去 AI 味部门建筑模板**：扩展 `CampusZoneStyle` 为 `executive_oak`、`tech_lab`、`creative_terrazzo`、`media_studio`、`finance_vault`、`ops_command`、`product_atelier`、`hr_bookcafe` 8 种枚举。每种模板在 `OfficeIsometricStage.ts` 与 `Office2DFloorPlan.vue` 中具备独立墙体护墙板/窗扇造型、专属地板地毯色板及由 Blender 5.3 雕刻的专属核心置景模型（`dept-setpiece-*.glb`）。

### D3 Blender 5.3 非对称自然景观沙盘岛、10 款手办级真人模型换装、无遮挡布局与天气代理（对应 A115）
- **非对称自然景观沙盘岛**：
  - 在 Blender 5.3 中重塑 `diorama-pedestal.glb`：上表面保持平整承托各部门建筑与步道，外缘与底盘采用不规则手雕层积岩断层悬崖、高低错落的苔藓岩阶与原木护岸，彻底消除机械矩形感。
  - 四周不再克隆同一花坛，而是按方位布置 4 件完全独立建模的微缩自然故事场景：`landscape-koi-bridge.glb`（锦鲤池木拱桥垂柳）、`landscape-cafe-bikes.glb`（露天遮阳伞咖啡座与通勤单车邮筒）、`landscape-maple-tea.glb`（红枫银杏竹林石茶席）、`landscape-pine-falls.glb`（叠石飞瀑迎客松指路牌），配不规则青石台阶 `diorama-front-stairs.glb`。
- **10 款设计师手办级员工 3D 模型与换装持久化**：
  - 在 Blender 5.3 中采用 Q 版设计师盲盒比例（约 2.2 头身，圆润脸颊、精致五官眼神高光、多层次雕塑感刘海/马尾/卷发/短发、眼镜/耳机/贝雷帽/发带配饰、立体领口口袋鞋靴细节）制作 `avatar-01-hoodie.glb` .. `avatar-10-hanfu.glb` 共 10 款真人模型。
  - `OfficeIsometricStage.ts` 新增 `glbHumanGroup`：当全局皮肤为 `humanoid`（真实员工）时加载员工选定或稳定哈希映射的 `avatar-*.glb` 手办模型；若员工个人显式绑定了某款手办或萌宠 `avatar_variant`（如 `avatar-03-beret` 或 `pet:shiba-inu`），则优先呈现其自定义形象！
  - 双库迁移 `000189_member_avatar_variant`（PG）与 `000093_member_avatar_variant`（SQLite，`expectedSQLiteMigrationVersion = 93`）为 `users` 表新增 `avatar_variant VARCHAR(64) NOT NULL DEFAULT ''`。后端新增 `PUT /api/v1/me/office-avatar`（登录用户本人随时自助换装，校验 18 款合法白名单 ID 或空串重置）并在 `UpdateProfile` 中允许管理员同步设置；`OfficeCollaborationService.Presence` 从 `userRows[m.UserID].AvatarVariant` 填充 `PresenceItem.AvatarVariant` 并调用 `NotifyOrgChanged` 实时刷新全员画面。
- **底部零遮挡与天气代理**：
  - `OfficeCollaborationView.vue` 为 `.office-char-pop` 绑定 `:class="{ 'is-above-chat': chatDockOpen || isUnassigned }"`，开启底部助手栏时 `bottom: 88px`（窄屏自适应 `bottom: 82px`），与 `.office-floating-chat` 留出清晰呼吸间距。
  - 后端新增 `GET /api/v1/office/weather`（`internal/handler/office_weather.go`）：仅按预设城市经纬度（或标准城市枚举，拒绝任意 URL/Host 入参）服务端请求国内高可用天气源（`wttr.in` JSON + `open-meteo` 双源竞速与 15 分钟内存缓存，超时 3.5s 失败即返回节气实时推算兜底，`HTTP 200` 永不报错），前端 `officeRealWeather.ts` 优先走同源 `/api/v1/office/weather`，并在 `.office-env-pill` 内显示实时气温与天气短语（如 `19°C 晴`）。
