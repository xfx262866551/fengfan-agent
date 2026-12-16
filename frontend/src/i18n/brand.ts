// 品牌文案覆盖层（任务89/A48 补遗②）。
//
// 为什么要有这一层：品牌词散在上游 6 个语言包、13+ 个 key 里，改名要全文
// 搜索替换；上游正在拆 i18n 懒加载，混在通用 key 里的品牌词可能在他们的
// 重构中被当成未引用 key 裁掉。这里把所有品牌相关文案收口到本文件：
//   - 上游 locales/*.ts 一个字符都不改（它们继续作为「基线文案」）；
//   - index.ts 组装 messages 时叠加本文件；
//   - 改名只改 BRAND_NAMES，一处生效，全站跟随。
//
// 新增语言或上游新增品牌文案时：在 BRAND_NAMES 与 BRAND_TEMPLATES 补对应
// 条目，brand.test.ts 会拦住漏网（扫描上游语言包里的品牌词，未覆盖即失败）。

export const BRAND_LOCALES = ['zh-CN', 'zh-TW', 'en-US', 'ja-JP', 'ko-KR', 'ru-RU'] as const

export type BrandLocale = (typeof BRAND_LOCALES)[number]

/** 唯一品牌名来源：改名只改这里（6 个语言各自的名字）。 */
export const BRAND_NAMES: Record<BrandLocale, string> = {
  'zh-CN': '风帆',
  'zh-TW': '風帆',
  'en-US': 'Fengfan',
  'ja-JP': '風帆',
  'ko-KR': '펑판',
  'ru-RU': 'Фэнфань',
}

/**
 * 受品牌影响的 i18n key 全集。覆盖上游语言包里所有含品牌/旧产品名的文案，
 * 以及 newUserGuide 里仍写着 WeKnora 的两处（en/ja 已写 Fengfan，中/韩/俄
 * 还是 WeKnora——统一由覆盖层收口）。
 */
export const BRAND_OVERRIDE_PATHS = [
  'app.title',
  'app.description',
  'auth.productName',
  'createChat.title',
  'assistant.title',
  'assistant.help.title',
  'automation.description',
  'automation.addHint',
  'automation.editor.sections.basic.desc',
  'knowledgeEditor.activity.viaAssistant',
  'embedPublish.webhookUrlDesc',
  'newUserGuide.steps.assistant.title',
  'newUserGuide.steps.assistant.desc',
  'newUserGuide.steps.welcome.title',
  'newUserGuide.steps.knowledge.desc',
  // ---- 任务95：清掉 WeKnora 作为产品名的残留（任务89 审计发现的缺口） ----
  // A 类 = 我们的产品在自称。B 类（WeKnora Cloud 等腾讯服务名）、
  // C 类（Tencent/WeKnora 致谢）、D 类（env 前缀/HTTP 头/JWT aud/镜像名）
  // 一律不进这张表，见文件末尾的 WEKNORA_ALLOWED_PATHS。
  'agentStream.hostApproval.titleDenied',
  'assistant.starters.formats',
  'assistant.starters.gettingStarted',
  'assistant.settingsPages.integration-claw.description',
  'assistant.settingsPages.integration-claw.q1',
  'assistant.settingsPages.integration-cli.q1',
  'assistant.settingsPages.integration-mcpserver.description',
  'assistant.settingsPages.integration-mcpserver.q1',
  'integrations.api.hmacSecretDesc',
  'integrations.chrome.steps.port.desc',
  'integrations.chrome.subtitle',
  'integrations.claw.subtitle',
  'integrations.claw.installCtaHint',
  'integrations.claw.title',
  'integrations.cli.title',
  'envVarSettings.description',
  'envVarSettings.host.description',
  'settings.sandbox.cubeDnsServersHelp',
  'settings.sandbox.desktopTemplateProvisioning',
  'settings.sandbox.dockerHostRisk',
  'settings.sandbox.dockerIdleTtlHelp',
  'settings.sandbox.dockerTlsCertPathHelp',
  'settings.sandbox.replaceDesktopTemplateConfirm',
  'settings.sandbox.replaceStandardTemplateConfirm',
  'settings.sandbox.standardTemplateProvisioning',
  'settings.sandbox.templateUntaggedHint',
  'settings.sandbox.weknoraDesktopTemplate',
  'settings.sandbox.weknoraDockerImage',
  'settings.sandbox.weknoraStandardTemplate',
  'settings.sandbox.weknoraTemplateDescription',
  'settings.sandbox.weknoraTemplateOverview',
  'settings.sandbox.weknoraTemplateTitle',
  'settings.sandbox.templateLoadHint',
  'embedPublish.originsHint',
  // ---- 任务182/A93：3D 办公室 HUD 标题（「风帆数字办公室」）----
  // 这里的产品名属于 A 类（产品在自称），必须登记在覆盖表，
  // 不能落进 WEKNORA_ALLOWED_PATHS。
  'officeCollaboration.hud.title',
  // ---- Track B：白名单复审，以下两条实为产品自称（A 类），从 WEKNORA_ALLOWED_PATHS 移入 ----
  // signedFlowDetail 里的 aud=weknora 是小写 JWT 契约值，模板中原样保留。
  'integrations.api.signedFlowDetail',
  // 上游 zh-CN / zh-TW 本句不含品牌，只覆盖 en/ja/ko/ru 四个语言。
  'settings.sandbox.backendDescriptions.docker',
] as const

export type BrandOverridePath = (typeof BRAND_OVERRIDE_PATHS)[number]

/**
 * 故意**不**覆盖的 WeKnora 出现位置：这些地方的 `WeKnora` 不是我们的产品名。
 * 任务95 §2 的分类，加上实施时查证出的第四类（技术标识符）。
 *
 * - B 类 WeKnora Cloud / WeKnoraCloud：腾讯托管服务的名字。改成 {brand}
 *   等于把别人的云服务说成我们的（错误归属）。
 * - C 类 Tencent/WeKnora：MIT 许可证要求的法律致谢。
 * - D 类 技术标识符：改了会让功能失效——
 *   `WEKNORA_*` 是后端读的环境变量前缀（`sandbox.UserModeEnvVar`），
 *   `X-WeKnora-Signature` 是 embed webhook 实际发出的头名
 *   （`service/embed_webhook.go`），`aud=weknora` 是 JWT 校验的硬编码 audience
 *   （`middleware/auth.go:756`），`weknora-app/-ui/-docreader` 是真实镜像名
 *   （docker-compose.yml / Makefile）。这些若真要去品牌化，得连后端与部署
 *   一起改，不在文案层解决。
 *
 * brand.test.ts 用这张表做白名单：凡是不在这里、也没进 BRAND_OVERRIDE_PATHS
 * 的含 WeKnora 文案，测试直接失败。
 */
export const WEKNORA_ALLOWED_PATHS: ReadonlySet<string> = new Set([
  // --- B：上游腾讯托管服务 ---
  'assistant.settingsPages.weknoracloud.description',
  'assistant.settingsPages.weknoracloud.q1',
  'kbSettings.parser.engines.weknoracloud.desc',
  'kbSettings.parser.engines.weknoracloud.name',
  'settings.weknoraCloud.addModelsDisplayName.chat',
  'settings.weknoraCloud.addModelsDisplayName.embedding',
  'settings.weknoraCloud.addModelsDisplayName.rerank',
  'settings.weknoraCloud.addModelsDisplayName.vllm',
  'settings.weknoraCloud.appIdDesc',
  'settings.weknoraCloud.appSecretDesc',
  'settings.weknoraCloud.credentialConfigured',
  'settings.weknoraCloud.credentialUnconfigured',
  'settings.weknoraCloud.description',
  'settings.weknoraCloud.expired',
  'settings.weknoraCloud.modelHintConfigured',
  'settings.weknoraCloud.modelsSection.descReady',
  'settings.weknoraCloud.title',
  'settings.weknoraCloud.usageSteps',
  'integrations.api.capabilityManageModelsHint',
  // --- C：MIT 致谢 ---
  'system.openSource.customizationDescription',
  'system.openSource.description',
  'system.openSource.licenseDescription',
  // --- D：技术标识符（含**大写** WeKnora 的才是本白名单的职责） ---
  //   - embedPublish.webhookSecretPlaceholder → X-WeKnora-Signature（真实 HTTP 头名）
  // 其余「全小写 weknora」的标识符（aud=weknora、WEKNORA_ 前缀、镜像名、
  // CLI 二进制名、存储前缀、ClawHub 包名）由大小写敏感正则天然放过，
  // 列进来会被「白名单不得失效」那条断言判为死条目。
  // Track B：integrations.api.signedFlowDetail 与
  // settings.sandbox.backendDescriptions.docker 是产品自称，已移入 BRAND_OVERRIDE_PATHS。
  'embedPublish.webhookSecretPlaceholder',
])

/**
 * 品牌相关文案模板。`{brand}` 由 BRAND_NAMES 展开；模板本身不含任何写死的
 * 品牌名，改 BRAND_NAMES 一处即可全量跟随。
 *
 * 任务95：模板允许**按语言缺省**。个别 key 在上游某些语言里根本不存在
 * （或为空串），凭空补一条会造出上游没有的文案——那种情况不覆盖，
 * 由语言包自身决定回退。
 */
const BRAND_TEMPLATES: Record<BrandLocale, Partial<Record<BrandOverridePath, string>>> = {
  'zh-CN': {
    'officeCollaboration.hud.title': '{brand}数字办公室',
    'app.title': '{brand}',
    'app.description': '{brand}：大语言模型驱动的企业知识问答、智能体与文档工作流平台。',
    'auth.productName': '{brand}',
    'createChat.title': 'Hi，我是{brand}，让你的知识触手可及',
    'assistant.title': '{brand}助手',
    'assistant.help.title': '{brand}助手能做什么',
    'automation.description': '让{brand}助手按计划以你的身份执行任务，结果和待审批事项会通知你。',
    'automation.addHint': '也可以直接让{brand}助手帮你创建',
    'automation.editor.sections.basic.desc':
      '任务由{brand}助手执行。需要其他智能体时，请在任务中写明委派对象和工作。',
    'knowledgeEditor.activity.viaAssistant': '经{brand}助手',
    'embedPublish.webhookUrlDesc':
      '可选。访客发消息与助手回复完成时，{brand}会向该 HTTPS 地址 POST 事件（message_sent / message_received）。',
    'newUserGuide.steps.assistant.title': '统一 {brand} AI 助手与指令舱',
    'newUserGuide.steps.assistant.desc':
      '底部输入框可随时向{brand}助手提问、{\'@\'}点名同事 / AI 员工 / 知识库或输入 / 触发业务指令；点右侧「对话窗」可展开完整多轮会话。',
    'newUserGuide.steps.welcome.title': '欢迎入驻 {brand} 数字办公室',
    'newUserGuide.steps.knowledge.desc':
      '知识库是一切的起点：上传文档、网页或 FAQ，{brand} 会自动解析并建立索引。点击这里进入知识库。',
    'agentStream.hostApproval.titleDenied': '{brand} 想要访问以下目录',
    'assistant.starters.formats': '{brand} 支持哪些文档格式？',
    'assistant.starters.gettingStarted': '第一次使用 {brand}，应该先配置什么？',
    'assistant.settingsPages.integration-claw.description': '我可以说明怎样把 {brand} 接到 Claw，以及需要安装哪个技能。',
    'assistant.settingsPages.integration-claw.q1': '怎样把 {brand} 接到 Claw？',
    'assistant.settingsPages.integration-cli.q1': '怎样安装并登录 {brand} CLI？',
    'assistant.settingsPages.integration-mcpserver.description': '我可以说明怎样把 {brand} 作为 MCP 服务提供出去，以及会暴露哪些工具。',
    'assistant.settingsPages.integration-mcpserver.q1': '怎样把 {brand} 作为 MCP 服务提供出去？',
    'integrations.api.hmacSecretDesc': '与 {brand} 保存的同一份密钥；仅用于后端签发 JWT，不要作为请求头发送。',
    'integrations.chrome.steps.port.desc': '使用 {brand} 桌面版时，在 API 信息中设置固定端口（如 37841），避免每次启动后地址变化导致插件断连。',
    'integrations.chrome.subtitle': '配合 {brand} 自建服务使用：在任意网页侧边栏提问、剪藏内容、Markdown 速记，将浏览中的知识沉淀到你的知识库。',
    'integrations.claw.subtitle': '通过 {brand} REST API 导入文档并执行混合检索（向量 + 关键词）。适用于上传文件/URL/Markdown 到知识库、跨库检索与浏览知识内容。',
    'integrations.claw.installCtaHint': '安装 {brand} Skill · 将在新标签页打开',
    'integrations.claw.title': '{brand} Skill',
    'integrations.cli.title': '{brand} CLI',
    'envVarSettings.description': '给技能和沙箱用的个人密钥，不是 {brand} 的系统或部署配置。',
    'envVarSettings.host.description': '给本机技能用的个人密钥，不是 {brand} 的系统或部署配置。',
    'settings.sandbox.cubeDnsServersHelp': '可选。写入 {brand} 标准模板的 nameserver（须为 IP）。留空则使用集群默认（常见 119.29.29.29）。私网或云上 UDP 53 出不去时，填 Cube 宿主机 /etc/resolv.conf 里能用的地址，并避开 10/8、172.16/12、192.168/16。已有标准模板需在模板卡片上点「重建」才会生效。',
    'settings.sandbox.desktopTemplateProvisioning': '已开始在集群中创建 {brand} 桌面模板，请稍后刷新查看状态',
    'settings.sandbox.dockerHostRisk': '留空或 unix:// 会使用 {brand} 所在机器的 Docker 守护进程，权限等同该机 root，只适合私有化单机。多套空间共用同一主机时请改用 Cube 或 E2B。远程 tcp:// 必须填写 TLS 证书目录。',
    'settings.sandbox.dockerIdleTtlHelp': 'Docker 守护进程本身没有空闲超时。容器多久没有执行任何命令就会被 {brand} 回收，会话继续时重建。留空按 1800 秒。',
    'settings.sandbox.dockerTlsCertPathHelp': '{brand} 所在主机上包含 ca.pem、cert.pem、key.pem 的目录。远程守护进程必填，证书不入库，由部署方挂载。',
    'settings.sandbox.replaceDesktopTemplateConfirm': '将用当前配置（含 DNS）重建 {brand} 桌面模板。新模板就绪前不会删除仍可启动的旧桌面模板，也不会删除标准（CLI）模板。',
    'settings.sandbox.replaceStandardTemplateConfirm': '将用当前配置（含 DNS）重建 {brand} 标准模板。新模板就绪前不会删除仍可启动的旧模板。',
    'settings.sandbox.standardTemplateProvisioning': '已开始在集群中创建 {brand} 标准模板，请稍后刷新查看状态',
    'settings.sandbox.templateUntaggedHint': '构建已完成，但没有构建带 default 标签，创建沙箱时无法解析。请在 E2B 删除该模板，刷新后 {brand} 会重新构建。',
    'settings.sandbox.weknoraDesktopTemplate': '{brand} 桌面模板',
    'settings.sandbox.weknoraDockerImage': '{brand} 标准镜像',
    'settings.sandbox.weknoraStandardTemplate': '{brand} 标准模板',
    'settings.sandbox.weknoraTemplateDescription': '包含 {brand} 技能所需的 Python、Node.js、CLI 工具、工作目录和非 root 执行用户。',
    'settings.sandbox.weknoraTemplateOverview': '{brand} 负责提供标准运行环境。连接集群后会自动发现模板，缺少标准模板时自动创建。',
    'settings.sandbox.weknoraTemplateTitle': '{brand} 标准模板',
    'embedPublish.originsHint': '填写允许嵌入的宿主网站来源（A），不是 {brand} 地址（B）。每行一个完整 Origin，如 https://shop.example.com；至少一项，支持 *.example.com 子域通配',
    'integrations.api.signedFlowDetail': 'HMAC 密钥仅保存在 {brand} 与你的可信后端，切勿放入请求或下发给浏览器。请求头里传的是用该密钥签出的 JWT 字符串（每次签发或过期后会变），不是密钥本身。JWT 须包含 sub（外部用户 ID）、tenant_id、aud=weknora、exp（有效期不超过 24 小时）。',
  },
  'zh-TW': {
    'officeCollaboration.hud.title': '{brand}數位辦公室',
    'app.title': '{brand}',
    'app.description': '{brand}：大型語言模型驅動的企業知識問答、智慧代理與文件工作流平台。',
    'auth.productName': '{brand}',
    'createChat.title': 'Hi，我是{brand}，讓你的知識觸手可及',
    'assistant.title': '{brand}助手',
    'assistant.help.title': '{brand}助手能做什麼',
    'automation.description': '讓{brand}助手按排程以你的身分執行任務，結果與待審批事項會通知你。',
    'automation.addHint': '也可以直接請{brand}助手幫你建立',
    'automation.editor.sections.basic.desc':
      '任務由{brand}助手執行。需要其他智慧代理時，請在任務中寫明委派對象與工作。',
    'knowledgeEditor.activity.viaAssistant': '經{brand}助手',
    'embedPublish.webhookUrlDesc':
      '可選。訪客發訊息與助手回覆完成時，{brand}會向該 HTTPS 地址 POST 事件（message_sent / message_received）。',
    'newUserGuide.steps.assistant.title': '統一 {brand} AI 助手與指令艙',
    'newUserGuide.steps.assistant.desc':
      '底部輸入框可隨時向{brand}助手提問、{\'@\'}點名同事 / AI 員工 / 知識庫或輸入 / 觸發業務指令；點右側「對話窗」可展開完整多輪會話。',
    'newUserGuide.steps.welcome.title': '歡迎入駐 {brand} 數位辦公室',
    'newUserGuide.steps.knowledge.desc':
      '知識庫是一切的起點：上傳文件、網頁或 FAQ，{brand} 會自動解析並建立索引。點擊這裡進入知識庫。',
    'agentStream.hostApproval.titleDenied': '{brand} 想要存取以下目錄',
    'assistant.starters.formats': '{brand} 支援哪些文件格式？',
    'assistant.starters.gettingStarted': '第一次使用 {brand}，應該先設定什麼？',
    'assistant.settingsPages.integration-claw.description': '我可以說明怎樣把 {brand} 接到 Claw，以及需要安裝哪個技能。',
    'assistant.settingsPages.integration-claw.q1': '怎樣把 {brand} 接到 Claw？',
    'assistant.settingsPages.integration-cli.q1': '怎樣安裝並登入 {brand} CLI？',
    'assistant.settingsPages.integration-mcpserver.description': '我可以說明怎樣把 {brand} 作為 MCP 服務提供出去，以及會暴露哪些工具。',
    'assistant.settingsPages.integration-mcpserver.q1': '怎樣把 {brand} 作為 MCP 服務提供出去？',
    'integrations.api.hmacSecretDesc': '與 {brand} 儲存的同一份金鑰；僅用於後端籤發 JWT，不要作為請求頭髮送。',
    'integrations.chrome.steps.port.desc': '使用 {brand} 桌面版時，在 API 資訊中設定固定連接埠（如 37841），避免每次啟動後地址變化導致外掛斷連。',
    'integrations.chrome.subtitle': '配合 {brand} 自建服務使用：在任意網頁側邊欄提問、剪藏內容、Markdown 速記，將瀏覽中的知識沉澱到你的知識庫。',
    'integrations.claw.subtitle': '透過 {brand} REST API 匯入文件並執行混合檢索（向量 + 關鍵字）。適用於上傳檔案/URL/Markdown 到知識庫、跨庫檢索與瀏覽知識內容。',
    'integrations.claw.installCtaHint': '安裝 {brand} Skill · 將在新分頁打開',
    'integrations.claw.title': '{brand} Skill',
    'integrations.cli.title': '{brand} CLI',
    'envVarSettings.description': '給技能和沙箱用的個人金鑰，不是 {brand} 的系統或部署設定。',
    'envVarSettings.host.description': '給本機技能用的個人金鑰，不是 {brand} 的系統或部署設定。',
    'settings.sandbox.cubeDnsServersHelp': '可選。寫入 {brand} 標準模板的 nameserver（須為 IP）。留空則使用叢集預設（常見 119.29.29.29）。私網或雲上 UDP 53 出不去時，填 Cube 宿主機 /etc/resolv.conf 裡能用的地址，並避開 10/8、172.16/12、192.168/16。已有標準模板需在模板卡片上點「重建」才會生效。',
    'settings.sandbox.desktopTemplateProvisioning': '已開始在叢集中建立 {brand} 桌面模板，請稍後重新整理查看狀態',
    'settings.sandbox.dockerHostRisk': '留空或 unix:// 會使用 {brand} 所在機器的 Docker 守護行程，權限等同該機 root，只適合私有化單機。多套空間共用同一主機時請改用 Cube 或 E2B。遠程 tcp:// 必須填寫 TLS 證書目錄。',
    'settings.sandbox.dockerIdleTtlHelp': 'Docker 守護行程本身沒有空閒超時。容器多久沒有執行任何命令就會被 {brand} 回收，會話繼續時重建。留空按 1800 秒。',
    'settings.sandbox.dockerTlsCertPathHelp': '{brand} 所在主機上包含 ca.pem、cert.pem、key.pem 的目錄。遠程守護行程必填，證書不入庫，由部署方掛載。',
    'settings.sandbox.replaceDesktopTemplateConfirm': '將用當前設定（含 DNS）重建 {brand} 桌面模板。新模板就緒前不會刪除仍可啟動的舊桌面模板，也不會刪除標準（CLI）模板。',
    'settings.sandbox.replaceStandardTemplateConfirm': '將用當前設定（含 DNS）重建 {brand} 標準模板。新模板就緒前不會刪除仍可啟動的舊模板。',
    'settings.sandbox.standardTemplateProvisioning': '已開始在叢集中建立 {brand} 標準模板，請稍後重新整理查看狀態',
    'settings.sandbox.templateUntaggedHint': '建構已完成，但沒有建構帶 default 標籤，建立沙箱時無法解析。請在 E2B 刪除該模板，重新整理後 {brand} 會重新建構。',
    'settings.sandbox.weknoraDesktopTemplate': '{brand} 桌面模板',
    'settings.sandbox.weknoraDockerImage': '{brand} 標準映像',
    'settings.sandbox.weknoraStandardTemplate': '{brand} 標準模板',
    'settings.sandbox.weknoraTemplateDescription': '包含 {brand} 技能所需的 Python、Node.js、CLI 工具、工作目錄和非 root 執行使用者。',
    'settings.sandbox.weknoraTemplateOverview': '{brand} 負責提供標準運行環境。連結叢集後會自動發現模板，缺少標準模板時自動建立。',
    'settings.sandbox.weknoraTemplateTitle': '{brand} 標準模板',
    'embedPublish.originsHint': '填寫允許內嵌的宿主網站來源（A），不是 {brand} 地址（B）。每行一個完整 Origin，如 https://shop.example.com；至少一項，支持 *.example.com 子域通配',
    'integrations.api.signedFlowDetail': 'HMAC 金鑰僅儲存在 {brand} 與你的可信後端，切勿放入請求或下發給瀏覽器。請求頭裡傳的是用該金鑰籤出的 JWT 字符串（每次籤發或過期後會變），不是金鑰本身。JWT 須包含 sub（外部使用者 ID）、tenant_id、aud=weknora、exp（有效期不超過 24 小時）。',
  },
  'en-US': {
    'officeCollaboration.hud.title': '{brand} Digital Office',
    'app.title': '{brand}',
    'app.description': '{brand}: an LLM-powered enterprise platform for knowledge Q&A, agents and document workflows.',
    'auth.productName': '{brand}',
    'createChat.title': 'Hi, I am {brand} — your knowledge, within reach',
    'assistant.title': '{brand} Assistant',
    'assistant.help.title': 'What the {brand} assistant can do',
    'automation.description':
      'Have the {brand} assistant run tasks on a schedule as you. You are notified of results and pending approvals.',
    'automation.addHint': 'Or ask the {brand} assistant to set one up',
    'automation.editor.sections.basic.desc':
      'The {brand} assistant runs each task. To delegate work, name the agents and their assignments in the task.',
    'knowledgeEditor.activity.viaAssistant': 'Via {brand} Assistant',
    'embedPublish.webhookUrlDesc':
      'Optional. {brand} POSTs message_sent / message_received events to this HTTPS endpoint.',
    'newUserGuide.steps.assistant.title': 'Unified {brand} AI Command Bar',
    'newUserGuide.steps.assistant.desc':
      'Ask {brand} Assistant anything below, {\'@\'}mention colleagues, AI seats or knowledge bases, or type / for quick actions.',
    'newUserGuide.steps.welcome.title': 'Welcome to {brand} Digital Office',
    'newUserGuide.steps.knowledge.desc':
      'Everything starts here: upload documents, web pages or FAQs and {brand} parses and indexes them automatically. Click here to open knowledge bases.',
    'agentStream.hostApproval.titleDenied': '{brand} wants to access the following directory',
    'assistant.starters.formats': 'Which document formats does {brand} support?',
    'assistant.starters.gettingStarted': 'What should I set up first in {brand}?',
    'assistant.settingsPages.integration-claw.description': 'I can explain how to connect {brand} to Claw, and which skill to install.',
    'assistant.settingsPages.integration-claw.q1': 'How do I connect {brand} to Claw?',
    'assistant.settingsPages.integration-cli.q1': 'How do I install and sign in to the {brand} CLI?',
    'assistant.settingsPages.integration-mcpserver.description': 'I can explain how to expose {brand} as an MCP server, and which tools it offers.',
    'assistant.settingsPages.integration-mcpserver.q1': 'How do I offer {brand} as an MCP server?',
    'integrations.api.hmacSecretDesc': 'Same secret stored in {brand}; used only on your backend to sign JWTs—never send it as a request header.',
    'integrations.chrome.steps.port.desc': 'On {brand} Desktop, set a fixed API port (e.g. 37841) in API Info so the URL stays stable across restarts.',
    'integrations.chrome.subtitle': 'For self-hosted {brand}: ask questions in a sidebar, clip web pages, and save Markdown notes into your knowledge bases while you browse.',
    'integrations.claw.subtitle': 'Import documents and run hybrid retrieval (vector + keyword) via the {brand} REST API—for uploads, URL imports, Markdown entries, and cross-KB search.',
    'integrations.claw.installCtaHint': 'Install {brand} Skill · opens in a new tab',
    'integrations.claw.title': '{brand} Skill',
    'integrations.cli.title': '{brand} CLI',
    'envVarSettings.description': 'Personal keys for skills and sandboxes, not {brand} system or deployment settings.',
    'envVarSettings.host.description': 'Personal keys for skills on this computer, not {brand} system or deployment settings.',
    'settings.sandbox.cubeDnsServersHelp': 'Optional. Nameserver IPs written into the {brand} standard template. Leave empty to use the cluster default (commonly 119.29.29.29). If UDP/53 to public resolvers is blocked, use reachable addresses from the Cube host\'s /etc/resolv.conf, excluding 10/8, 172.16/12, and 192.168/16. Existing standard templates take effect only after Rebuild on the template card.',
    'settings.sandbox.desktopTemplateProvisioning': 'The {brand} desktop template is being created. Refresh shortly to see its status.',
    'settings.sandbox.dockerHostRisk': 'Empty or unix:// uses the Docker daemon on the {brand} host, which is equivalent to root on that machine. Use this only for a private single-node install. Prefer Cube or E2B when multiple workspaces share a host. Remote tcp:// endpoints require a TLS certificate directory.',
    'settings.sandbox.dockerIdleTtlHelp': 'The Docker daemon has no idle timeout of its own. A container that runs no command for this long is reclaimed by {brand} and rebuilt when the session continues. Empty means 1800 seconds.',
    'settings.sandbox.dockerTlsCertPathHelp': 'Directory on the {brand} host holding ca.pem, cert.pem and key.pem. Required for a remote daemon; certificates are mounted by the deployment, never stored here.',
    'settings.sandbox.replaceDesktopTemplateConfirm': 'Rebuild the {brand} desktop template with the current settings, including DNS. The previous spawnable desktop template is not deleted until the replacement is ready. The CLI template is left untouched.',
    'settings.sandbox.replaceStandardTemplateConfirm': 'Rebuild the {brand} standard template with the current settings, including DNS. The previous spawnable template is not deleted until the replacement is ready.',
    'settings.sandbox.standardTemplateProvisioning': 'The {brand} standard template is being created. Refresh shortly to see its status.',
    'settings.sandbox.templateUntaggedHint': 'The builds finished but none carries the default tag, so sandbox creation cannot resolve this template. Delete it in E2B and refresh; {brand} will rebuild it.',
    'settings.sandbox.weknoraDesktopTemplate': '{brand} desktop template',
    'settings.sandbox.weknoraDockerImage': '{brand} standard image',
    'settings.sandbox.weknoraStandardTemplate': '{brand} standard template',
    'settings.sandbox.weknoraTemplateDescription': 'Includes the Python, Node.js, CLI tools, workspace path, and non-root execution user expected by {brand} skills.',
    'settings.sandbox.weknoraTemplateOverview': '{brand} provides the standard runtime. Templates are discovered after connecting and the standard one is created when missing.',
    'settings.sandbox.weknoraTemplateTitle': '{brand} standard template',
    'settings.sandbox.templateLoadHint': 'Enter the cluster connection and refresh. Missing {brand} CLI templates are built from the official Hub image. Desktop templates are larger; create them from the row below. After changing DNS or the image, rebuild from that card.',
    'embedPublish.originsHint': 'Enter the host websites allowed to embed this channel (A), not the {brand} address (B). One full origin per line, e.g. https://shop.example.com; at least one required. Supports *.example.com.',
    'integrations.api.signedFlowDetail': 'Keep the HMAC secret only on {brand} and your trusted backend—never put it in requests or ship it to browsers. The request header carries the JWT string signed with that secret (it changes on each issuance or after expiry), not the secret itself. JWT must include sub (external user ID), tenant_id, aud=weknora, and exp (max 24h lifetime).',
    'settings.sandbox.backendDescriptions.docker': 'Keep a long-lived container per session on this {brand} host; scripts and files stay in that container',
  },
  'ja-JP': {
    'officeCollaboration.hud.title': '{brand} デジタルオフィス',
    'app.title': '{brand}',
    'app.description':
      '{brand}：大規模言語モデルを活用した企業向けの知識问答、エージェント、ドキュメントワークフロープラットフォーム。',
    'auth.productName': '{brand}',
    'createChat.title': 'こんにちは、{brand}です。あなたのナレッジを、すぐそばに',
    'assistant.title': '{brand}アシスタント',
    'assistant.help.title': '{brand}アシスタントにできること',
    'automation.description':
      '{brand}アシスタントがあなたに代わって定期的にタスクを実行します。結果と承認待ちの操作を通知します。',
    'automation.addHint': '{brand}アシスタントに作成を頼むこともできます',
    'automation.editor.sections.basic.desc':
      '{brand}アシスタントがタスクを実行します。他のエージェントに委任する場合は、タスクに委任先と作業内容を記載してください。',
    'knowledgeEditor.activity.viaAssistant': '{brand}アシスタント経由',
    'embedPublish.webhookUrlDesc':
      '任意。{brand}がmessage_sent / message_receivedイベントをこのHTTPSエンドポイントにPOSTします。',
    'newUserGuide.steps.assistant.title': '統合 {brand} AI コマンドバー',
    'newUserGuide.steps.assistant.desc':
      '下部の入力欄からいつでも{brand}アシスタントに質問でき、{\'@\'}で同僚・AI社員・ナレッジベースを指定したり / で業務コマンドを実行できます。',
    'newUserGuide.steps.welcome.title': '{brand} デジタルオフィスへようこそ',
    'newUserGuide.steps.knowledge.desc':
      'すべてはここから始まります。ドキュメント、Webページ、FAQをアップロードすると、{brand}が自動で解析してインデックスを作成します。ここをクリックしてナレッジベースを開いてください。',
    'agentStream.hostApproval.titleDenied': '{brand} が次のディレクトリへのアクセスを求めています',
    'assistant.starters.formats': '{brand} はどのドキュメント形式に対応していますか？',
    'assistant.starters.gettingStarted': '{brand} を初めて使う場合、何から設定すればよいですか？',
    'assistant.settingsPages.integration-claw.description': 'I can explain how to connect {brand} to Claw, and which skill to install.',
    'assistant.settingsPages.integration-claw.q1': 'How do I connect {brand} to Claw?',
    'assistant.settingsPages.integration-cli.q1': 'How do I install and sign in to the {brand} CLI?',
    'assistant.settingsPages.integration-mcpserver.description': 'I can explain how to expose {brand} as an MCP server, and which tools it offers.',
    'assistant.settingsPages.integration-mcpserver.q1': 'How do I offer {brand} as an MCP server?',
    'integrations.api.hmacSecretDesc': '{brand}に保存されているものと同じシークレットです。JWTの署名のためバックエンドでのみ使用し、リクエストヘッダーとして送信しないでください。',
    'integrations.chrome.steps.port.desc': '{brand}デスクトップ版では、API情報で固定ポート（例: 37841）を設定すると、再起動してもURLが変わりません。',
    'integrations.chrome.subtitle': 'セルフホスト版{brand}向け: ブラウジング中にサイドバーで質問したり、Webページをクリップしたり、Markdownメモをナレッジベースに保存したりできます。',
    'integrations.claw.subtitle': '{brand} REST API経由でドキュメントをインポートし、ハイブリッド検索（ベクトル＋キーワード）を実行します。ファイルのアップロード、URLインポート、Markdownでの登録、ナレッジベース横断検索に対応します。',
    'integrations.claw.installCtaHint': '{brand} Skillをインストール · 新しいタブで開きます',
    'integrations.claw.title': '{brand} Skill',
    'integrations.cli.title': '{brand} CLI',
    'envVarSettings.description': 'スキルとサンドボックスで使う個人用のキーです。{brand}のシステム設定やデプロイ設定ではありません。',
    'envVarSettings.host.description': 'このコンピューター上のスキルで使う個人用のキーです。{brand}のシステム設定やデプロイ設定ではありません。',
    'settings.sandbox.cubeDnsServersHelp': '任意。{brand}標準テンプレートに書き込まれるネームサーバのIPです。空欄の場合はクラスタのデフォルト（通常は119.29.29.29）を使用します。パブリックリゾルバへのUDP/53がブロックされている場合は、Cubeホストの/etc/resolv.confから到達可能なアドレス（10/8、172.16/12、192.168/16を除く）を指定してください。既存の標準テンプレートには、テンプレートカードで「再構築」を実行した後にのみ反映されます。',
    'settings.sandbox.desktopTemplateProvisioning': '{brand}デスクトップテンプレートを作成しています。しばらくしてから更新してステータスを確認してください。',
    'settings.sandbox.dockerHostRisk': '空欄またはunix://を指定すると{brand}ホストのDockerデーモンを使用します。これはそのマシンのroot権限に相当します。単一ノードのプライベート環境でのみ使用してください。複数のワークスペースがホストを共有する場合はCubeまたはE2Bを推奨します。リモートのtcp://エンドポイントにはTLS証明書ディレクトリが必要です。',
    'settings.sandbox.dockerIdleTtlHelp': 'Dockerデーモン自体にはアイドルタイムアウトがありません。この時間コマンドが実行されなかったコンテナは{brand}が回収し、セッションが続く場合は再作成します。空欄の場合は1800秒です。',
    'settings.sandbox.dockerTlsCertPathHelp': '{brand}ホスト上でca.pem、cert.pem、key.pemを格納しているディレクトリです。リモートデーモンでは必須です。証明書はデプロイ側でマウントされ、ここには保存されません。',
    'settings.sandbox.replaceDesktopTemplateConfirm': 'DNSを含む現在の設定で{brand}デスクトップテンプレートを再構築します。既存の起動可能なデスクトップテンプレートは、新しいテンプレートの準備が整うまで削除されません。CLIテンプレートは変更しません。',
    'settings.sandbox.replaceStandardTemplateConfirm': 'DNSを含む現在の設定で{brand}標準テンプレートを再構築します。既存の起動可能なテンプレートは、新しいテンプレートの準備が整うまで削除されません。',
    'settings.sandbox.standardTemplateProvisioning': '{brand}標準テンプレートを作成しています。しばらくしてから更新してステータスを確認してください。',
    'settings.sandbox.templateUntaggedHint': 'ビルドは完了しましたが、デフォルトタグが付いたものがないため、サンドボックス作成時にこのテンプレートを解決できません。E2Bで削除して更新すると、{brand}が再構築します。',
    'settings.sandbox.weknoraDesktopTemplate': '{brand}デスクトップテンプレート',
    'settings.sandbox.weknoraDockerImage': '{brand}標準イメージ',
    'settings.sandbox.weknoraStandardTemplate': '{brand}標準テンプレート',
    'settings.sandbox.weknoraTemplateDescription': '{brand}のスキルが必要とするPython、Node.js、CLIツール、ワークスペースパス、非root実行ユーザが含まれます。',
    'settings.sandbox.weknoraTemplateOverview': '{brand}が標準ランタイムを提供します。テンプレートは接続後に検出され、存在しない場合は標準テンプレートが作成されます。',
    'settings.sandbox.weknoraTemplateTitle': '{brand}標準テンプレート',
    'embedPublish.originsHint': '{brand} の URL（B）ではなく、埋め込みを許可するホストサイト（A）を入力します。1 行に 1 つの Origin（例: https://shop.example.com）。1 件以上必須。*.example.com に対応。',
    'integrations.api.signedFlowDetail': 'HMACシークレットは{brand}と信頼できる自社バックエンドにのみ保存し、リクエストに含めたりブラウザに配布したりしないでください。リクエストヘッダーで送るのは、そのシークレットで署名したJWT文字列（発行ごと、または有効期限切れ後に変わります）であり、シークレット自体ではありません。JWTにはsub（外部ユーザID）、tenant_id、aud=weknora、exp（有効期間は最大24時間）を含める必要があります。',
    'settings.sandbox.backendDescriptions.docker': 'この{brand}ホスト上でセッションごとに長時間稼働するコンテナを保持します。スクリプトとファイルはそのコンテナ内に残ります',
  },
  'ko-KR': {
    'officeCollaboration.hud.title': '{brand} 디지털 오피스',
    'app.title': '{brand}',
    'app.description': '{brand}: 대규모 언어 모델 기반의 기업 지식 Q&A, 에이전트, 문서 워크플로 플랫폼.',
    'auth.productName': '{brand}',
    'createChat.title': '안녕하세요, {brand}입니다 — 당신의 지식을 손끝에',
    'assistant.title': '{brand} 어시스턴트',
    'assistant.help.title': '{brand} 어시스턴트가 할 수 있는 일',
    'automation.description':
      '{brand} 도우미가 예약된 시간에 사용자를 대신해 작업을 실행합니다. 결과와 승인 대기 항목을 알려드립니다.',
    'automation.addHint': '{brand} 어시스턴트에게 만들어 달라고 할 수도 있습니다',
    'automation.editor.sections.basic.desc':
      '{brand} 도우미가 작업을 실행합니다. 다른 에이전트에 위임하려면 작업에 에이전트와 맡길 일을 명시하세요.',
    'knowledgeEditor.activity.viaAssistant': '{brand} 어시스턴트 경유',
    'embedPublish.webhookUrlDesc':
      'Optional. {brand} POSTs message_sent / message_received events to this HTTPS endpoint.',
    'newUserGuide.steps.assistant.title': '통합 {brand} AI 명령 바',
    'newUserGuide.steps.assistant.desc':
      '하단 입력창에서 언제든 {brand} 어시스턴트에게 질문하고 {\'@\'}로 동료·AI 직원·지식 베이스를 호출하거나 /로 업무 명령을 실행할 수 있습니다.',
    'newUserGuide.steps.welcome.title': '{brand} 디지털 오피스에 오신 것을 환영합니다',
    'newUserGuide.steps.knowledge.desc':
      '모든 것의 시작점입니다. 문서, 웹페이지, FAQ를 업로드하면 {brand}에서 자동으로 분석하고 색인합니다. 여기를 클릭해 지식 베이스로 이동하세요.',
    'agentStream.hostApproval.titleDenied': '{brand}가 다음 디렉터리에 접근하려고 합니다',
    'assistant.starters.formats': '{brand}는 어떤 문서 형식을 지원하나요?',
    'assistant.starters.gettingStarted': '{brand}를 처음 사용할 때 무엇부터 설정해야 하나요?',
    'assistant.settingsPages.integration-claw.description': 'I can explain how to connect {brand} to Claw, and which skill to install.',
    'assistant.settingsPages.integration-claw.q1': 'How do I connect {brand} to Claw?',
    'assistant.settingsPages.integration-cli.q1': 'How do I install and sign in to the {brand} CLI?',
    'assistant.settingsPages.integration-mcpserver.description': 'I can explain how to expose {brand} as an MCP server, and which tools it offers.',
    'assistant.settingsPages.integration-mcpserver.q1': 'How do I offer {brand} as an MCP server?',
    'integrations.api.hmacSecretDesc': '{brand}에 저장된 것과 동일한 secret. 백엔드에서 JWT 서명에만 사용하며 요청 헤더로 보내지 않습니다.',
    'integrations.chrome.steps.port.desc': '{brand} 데스크톱에서는 API 정보에서 고정 포트(예: 37841)를 설정하세요.',
    'integrations.chrome.subtitle': '자체 호스팅 {brand}와 함께: 사이드바에서 질문하고, 웹 페이지를 클리핑하며, Markdown 메모를 지식베이스에 저장하세요.',
    'integrations.claw.subtitle': '{brand} REST API로 문서를 가져오고 하이브리드 검색(벡터+키워드)을 수행합니다. 파일/URL/Markdown 업로드 및 검색에 사용.',
    'integrations.claw.installCtaHint': '{brand} Skill 설치 · 새 탭에서 열림',
    'integrations.claw.title': '{brand} Skill',
    'integrations.cli.title': '{brand} CLI',
    'envVarSettings.description': '스킬과 샌드박스에 쓰는 개인 키이며, {brand} 시스템이나 배포 설정이 아닙니다.',
    'envVarSettings.host.description': '이 컴퓨터의 스킬에 쓰는 개인 키이며, {brand} 시스템이나 배포 설정이 아닙니다.',
    'settings.sandbox.cubeDnsServersHelp': '선택 사항입니다. {brand} 표준 템플릿에 기록되는 nameserver IP입니다. 비워 두면 클러스터 기본값(보통 119.29.29.29)을 사용합니다. 공용 DNS로 UDP/53이 나가지 않으면 Cube 호스트 /etc/resolv.conf에서 도달 가능한 주소를 넣고, 10/8, 172.16/12, 192.168/16은 피하세요. 이미 있는 표준 템플릿은 카드에서 「재구축」을 눌러야 변경이 적용됩니다.',
    'settings.sandbox.desktopTemplateProvisioning': '{brand} 데스크톱 템플릿을 만들고 있습니다. 잠시 후 새로고침해 상태를 확인하세요.',
    'settings.sandbox.dockerHostRisk': '비우거나 unix:// 를 쓰면 {brand}가 있는 머신의 Docker 데몬을 사용하며, 그 권한은 해당 머신의 root와 같습니다. 프라이빗 단일 노드에만 쓰세요. 여러 워크스페이스가 같은 호스트를 쓰는 경우에는 Cube 또는 E2B를 쓰세요. 원격 tcp:// 는 TLS 인증서 디렉터리가 필요합니다.',
    'settings.sandbox.dockerIdleTtlHelp': 'The Docker daemon has no idle timeout of its own. A container that runs no command for this long is reclaimed by {brand} and rebuilt when the session continues. Empty means 1800 seconds.',
    'settings.sandbox.dockerTlsCertPathHelp': 'Directory on the {brand} host holding ca.pem, cert.pem and key.pem. Required for a remote daemon; certificates are mounted by the deployment, never stored here.',
    'settings.sandbox.replaceDesktopTemplateConfirm': '현재 설정(DNS 포함)으로 {brand} 데스크톱 템플릿을 다시 만듭니다. 새 템플릿이 준비되기 전에는 기존에 쓸 수 있는 데스크톱 템플릿을 삭제하지 않으며, CLI 템플릿은 그대로 둡니다.',
    'settings.sandbox.replaceStandardTemplateConfirm': '현재 설정(DNS 포함)으로 {brand} 표준 템플릿을 다시 만듭니다. 새 템플릿이 준비되기 전에는 기존에 쓸 수 있는 템플릿을 삭제하지 않습니다.',
    'settings.sandbox.standardTemplateProvisioning': 'The {brand} standard template is being created. Refresh shortly to see its status.',
    'settings.sandbox.templateUntaggedHint': '빌드는 끝났지만 default 태그가 붙은 빌드가 없어 샌드박스 생성 시 이 템플릿을 찾을 수 없습니다. E2B에서 템플릿을 삭제하고 새로고침하면 {brand}가 다시 빌드합니다.',
    'settings.sandbox.weknoraDesktopTemplate': '{brand} 데스크톱 템플릿',
    'settings.sandbox.weknoraDockerImage': '{brand} standard image',
    'settings.sandbox.weknoraStandardTemplate': '{brand} 표준 템플릿',
    'settings.sandbox.weknoraTemplateDescription': 'Includes the Python, Node.js, CLI tools, workspace path, and non-root execution user expected by {brand} skills.',
    'settings.sandbox.weknoraTemplateOverview': '{brand} provides the standard runtime. Templates are discovered after connecting and the standard one is created when missing.',
    'settings.sandbox.weknoraTemplateTitle': '{brand} standard template',
    'embedPublish.originsHint': '{brand} 주소(B)가 아닌 임베드를 허용할 호스트 웹사이트(A)를 입력하세요. 한 줄에 하나의 Origin(예: https://shop.example.com), 최소 1개. *.example.com 지원.',
    'integrations.api.signedFlowDetail': 'HMAC secret은 {brand}와 신뢰할 수 있는 백엔드에만 보관하세요. 요청에 넣거나 브라우저에 배포하지 마세요. 요청 헤더에는 secret이 아니라 해당 secret으로 서명한 JWT 문자열을 넣습니다(발급마다 또는 만료 후 변경). JWT에는 sub(외부 사용자 ID), tenant_id, aud=weknora, exp(최대 24시간)가 필요합니다.',
    'settings.sandbox.backendDescriptions.docker': '이 {brand} 호스트의 Docker에서 세션마다 장수명 컨테이너를 유지합니다. 스크립트와 파일이 같은 컨테이너에 남습니다',
  },
  'ru-RU': {
    'officeCollaboration.hud.title': 'Цифровой офис {brand}',
    'app.title': '{brand}',
    'app.description':
      '{brand}: корпоративная платформа на базе больших языковых моделей для вопросов и ответов по знаниям, агентов и документооборота.',
    'auth.productName': '{brand}',
    'createChat.title': 'Привет, я {brand} — ваши знания всегда под рукой',
    'assistant.title': 'Ассистент {brand}',
    'assistant.help.title': 'Что умеет помощник {brand}',
    'automation.description':
      'Помощник {brand} выполняет задачи по расписанию от вашего имени. О результатах и ожидающих подтверждениях вы получите уведомление.',
    'automation.addHint': 'Или попросите ассистента {brand} создать её',
    'automation.editor.sections.basic.desc':
      'Задачи выполняет помощник {brand}. Для делегирования укажите в задаче агентов и порученную им работу.',
    'knowledgeEditor.activity.viaAssistant': 'Через ассистента {brand}',
    'embedPublish.webhookUrlDesc':
      'Optional. {brand} POSTs message_sent / message_received events to this HTTPS endpoint.',
    'newUserGuide.steps.assistant.title': 'Единая панель ИИ-помощника {brand}',
    'newUserGuide.steps.assistant.desc':
      'Задавайте вопросы помощнику {brand} внизу, упоминайте коллег, ИИ-сотрудников или базы знаний через {\'@\'} и запускайте команды через /.',
    'newUserGuide.steps.welcome.title': 'Добро пожаловать в цифровой офис {brand}',
    'newUserGuide.steps.knowledge.desc':
      'С этого всё начинается: загружайте документы, веб-страницы или FAQ, и {brand} автоматически разберёт и проиндексирует их. Нажмите здесь, чтобы открыть базы знаний.',
    'agentStream.hostApproval.titleDenied': '{brand} хочет получить доступ к следующему каталогу',
    'assistant.starters.formats': 'Какие форматы документов поддерживает {brand}?',
    'assistant.starters.gettingStarted': 'Что нужно настроить в {brand} в первую очередь?',
    'assistant.settingsPages.integration-claw.description': 'I can explain how to connect {brand} to Claw, and which skill to install.',
    'assistant.settingsPages.integration-claw.q1': 'How do I connect {brand} to Claw?',
    'assistant.settingsPages.integration-cli.q1': 'How do I install and sign in to the {brand} CLI?',
    'assistant.settingsPages.integration-mcpserver.description': 'I can explain how to expose {brand} as an MCP server, and which tools it offers.',
    'assistant.settingsPages.integration-mcpserver.q1': 'How do I offer {brand} as an MCP server?',
    'integrations.api.hmacSecretDesc': 'Тот же secret, что в {brand}; только для подписи JWT на backend — не отправляйте его в заголовке запроса.',
    'integrations.chrome.steps.port.desc': 'В {brand} Desktop задайте фиксированный порт API (например 37841) в API-информации.',
    'integrations.chrome.subtitle': 'Для self-hosted {brand}: вопросы в боковой панели, клиппинг страниц и Markdown-заметки в базы знаний прямо при просмотре.',
    'integrations.claw.subtitle': 'Импорт документов и гибридный поиск (вектор + ключевые слова) через REST API {brand} — загрузки, URL, Markdown и поиск.',
    'integrations.claw.installCtaHint': 'Установка {brand} Skill · откроется в новой вкладке',
    'integrations.claw.title': '{brand} Skill',
    'integrations.cli.title': '{brand} CLI',
    'envVarSettings.description': 'Личные ключи для навыков и песочниц, а не системные или деплой-настройки {brand}.',
    'envVarSettings.host.description': 'Личные ключи для навыков на этом компьютере, а не системные или деплой-настройки {brand}.',
    'settings.sandbox.cubeDnsServersHelp': 'Необязательно. IP nameserver, которые записываются в стандартный шаблон {brand}. Пустое значение оставляет значение кластера по умолчанию (обычно 119.29.29.29). Если UDP/53 до публичных резолверов недоступен, укажите достижимые адреса из /etc/resolv.conf хоста Cube, исключая 10/8, 172.16/12 и 192.168/16. Чтобы изменение вступило в силу, на карточке шаблона нажмите «Пересобрать».',
    'settings.sandbox.desktopTemplateProvisioning': 'Шаблон рабочего стола {brand} создаётся. Обновите список чуть позже, чтобы увидеть статус.',
    'settings.sandbox.dockerHostRisk': 'Пустое значение или unix:// использует демон Docker на машине {brand} — это равносильно root на этой машине. Только для частной одноузловой установки. Если несколько пространств делят один хост, используйте Cube или E2B. Удалённый tcp:// требует каталог TLS-сертификатов.',
    'settings.sandbox.dockerIdleTtlHelp': 'The Docker daemon has no idle timeout of its own. A container that runs no command for this long is reclaimed by {brand} and rebuilt when the session continues. Empty means 1800 seconds.',
    'settings.sandbox.dockerTlsCertPathHelp': 'Directory on the {brand} host holding ca.pem, cert.pem and key.pem. Required for a remote daemon; certificates are mounted by the deployment, never stored here.',
    'settings.sandbox.replaceDesktopTemplateConfirm': 'Шаблон рабочего стола {brand} будет собран заново с текущими настройками, включая DNS. Предыдущий готовый шаблон рабочего стола не удаляется, пока замена не станет готовой к запуску. Шаблон CLI не затрагивается.',
    'settings.sandbox.replaceStandardTemplateConfirm': 'Стандартный шаблон {brand} будет собран заново с текущими настройками, включая DNS. Предыдущий готовый шаблон не удаляется, пока замена не станет готовой к запуску.',
    'settings.sandbox.standardTemplateProvisioning': 'The {brand} standard template is being created. Refresh shortly to see its status.',
    'settings.sandbox.templateUntaggedHint': 'Сборки завершены, но ни одна не имеет тега default, поэтому при создании песочницы шаблон не находится. Удалите его в E2B и обновите список — {brand} пересоберёт шаблон.',
    'settings.sandbox.weknoraDesktopTemplate': 'Шаблон рабочего стола {brand}',
    'settings.sandbox.weknoraDockerImage': '{brand} standard image',
    'settings.sandbox.weknoraStandardTemplate': 'Стандартный шаблон {brand}',
    'settings.sandbox.weknoraTemplateDescription': 'Includes the Python, Node.js, CLI tools, workspace path, and non-root execution user expected by {brand} skills.',
    'settings.sandbox.weknoraTemplateOverview': '{brand} provides the standard runtime. Templates are discovered after connecting and the standard one is created when missing.',
    'settings.sandbox.weknoraTemplateTitle': '{brand} standard template',
    'embedPublish.originsHint': 'Укажите сайты, которым разрешено встраивание (A), а не адрес {brand} (B). Один полный Origin на строку, например https://shop.example.com; минимум один. Поддерживается *.example.com.',
    'integrations.api.signedFlowDetail': 'HMAC secret храните только в {brand} и на доверенном backend — не передавайте в запросах и не отдавайте браузеру. В заголовке запроса передаётся JWT, подписанный этим secret (меняется при каждой выдаче или после истечения), а не сам secret. JWT должен содержать sub (ID внешнего пользователя), tenant_id, aud=weknora и exp (не более 24 ч).',
    'settings.sandbox.backendDescriptions.docker': 'Держит долгоживущий контейнер на каждую сессию на этом хосте {brand}; скрипты и файлы остаются в том же контейнере',
  },
}

function expandTemplate(template: string, brandName: string): string {
  return template.split('{brand}').join(brandName)
}

function setAtPath(target: Record<string, unknown>, dottedPath: string, value: string): void {
  const parts = dottedPath.split('.')
  let cursor = target
  for (let i = 0; i < parts.length - 1; i += 1) {
    const part = parts[i]
    const existing = cursor[part]
    if (existing == null || typeof existing !== 'object') {
      cursor[part] = {}
    }
    cursor = cursor[part] as Record<string, unknown>
  }
  cursor[parts[parts.length - 1]] = value
}

/**
 * 按给定品牌名生成各语言的覆盖树。抽成函数是为了让「改名只改一处」可被
 * 测试直接断言（传一个改名后的 map 即可验证全量跟随）。
 */
export function buildBrandOverrides(
  names: Record<BrandLocale, string> = BRAND_NAMES,
): Record<BrandLocale, Record<string, unknown>> {
  const result = {} as Record<BrandLocale, Record<string, unknown>>
  for (const locale of BRAND_LOCALES) {
    const overrides: Record<string, unknown> = {}
    const templates = BRAND_TEMPLATES[locale]
    for (const path of BRAND_OVERRIDE_PATHS) {
      // 任务95：模板可缺省。缺这条就不覆盖，让上游语言包自己的值（或它的
      // 回退）生效——凭空造一条翻译比留着旧产品名更难排查。
      const template = templates[path]
      if (template === undefined) continue
      setAtPath(overrides, path, expandTemplate(template, names[locale]))
    }
    result[locale] = overrides
  }
  return result
}

/** 运行期使用的覆盖表（上游语言包 + 本表 => messages）。 */
export const BRAND_OVERRIDES: Record<BrandLocale, Record<string, unknown>> = buildBrandOverrides()

function deepMerge<T extends Record<string, unknown>>(base: T, overrides: Record<string, unknown>): T {
  const merged: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(overrides)) {
    const current = merged[key]
    if (value != null && typeof value === 'object' && !Array.isArray(value)) {
      const currentObject =
        current != null && typeof current === 'object' && !Array.isArray(current)
          ? (current as Record<string, unknown>)
          : {}
      merged[key] = deepMerge(currentObject, value as Record<string, unknown>)
    } else {
      merged[key] = value
    }
  }
  return merged as T
}

/**
 * 把品牌覆盖层叠加到上游语言包上。返回新对象，不修改传入的 locale 模块
 * （上游对象保持原样，便于测试与热更新时对照）。
 */
export function applyBrandOverrides<T extends Record<BrandLocale, Record<string, unknown>>>(
  messages: T,
): T {
  const merged = {} as T
  for (const locale of BRAND_LOCALES) {
    const bundle = messages[locale]
    const overrides = BRAND_OVERRIDES[locale]
    merged[locale] = bundle && overrides ? deepMerge(bundle, overrides) : bundle
  }
  return merged
}
