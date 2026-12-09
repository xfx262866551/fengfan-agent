// 办公室 3D 数据/引擎模块 + 控制台卡片目录 六语言文案层（零上游 locales/*.ts 冲突）。
import type { BrandLocale } from './brand.ts'
import { BRAND_NAMES } from './brand.ts'
import { normalizeBrandLocale, resolveActiveLocale } from './localProjectCopy.ts'

// ---------------------------------------------------------------------------
// 1. Avatar catalog
// ---------------------------------------------------------------------------
export interface AvatarCatalogEntry {
  label: string
  subtitle: string
  badge: string
}

export interface AvatarCatalogCopy {
  avatars: Record<string, AvatarCatalogEntry>
}

// ---------------------------------------------------------------------------
// 2. Campus zone styles
// ---------------------------------------------------------------------------
export interface ZoneStyleEntry {
  label: string
  subtitle: string
  archBadge: string
}

export interface ZoneStyleCopy {
  styles: Record<string, ZoneStyleEntry>
}

// ---------------------------------------------------------------------------
// 3. Employee status meta
// ---------------------------------------------------------------------------
export interface StatusMetaCopy {
  working: string
  break: string
  meeting: string
  offline: string
}

// ---------------------------------------------------------------------------
// 4. Room layout tier labels
// ---------------------------------------------------------------------------
export interface TierLabelCopy {
  'compact-4': string
  'standard-6': string
  'standard-8': string
  'expanded-12': string
  'hall-16': string
  'hall-20': string
  'wing-24': string
  'plaza-36': string
  'grand-48': string
}

// ---------------------------------------------------------------------------
// 5. Sim engine misc strings
// ---------------------------------------------------------------------------
export interface SimEngineCopy {
  statusLabels: StatusMetaCopy
  tierLabels: TierLabelCopy
  loadLabels: {
    normal: string
    empty: string
    overCapacity: string
    full: string
    busy: string
  }
  deptDescriptions: {
    hq: string
    tech: string
    marketing: string
    design: string
    general: string
  }
  defaultDeptFallback: string
  deptIndexFallback: string
  roleAIAutomation: string
  roleAIAgent: string
  roleMember: string
  nameAIFallback: string
  nameMemberFallback: string
  errorDeptNameEmpty: string
  errorEmpNameEmpty: string
  errorNoDept: string
  searchAITag: string
}

// ---------------------------------------------------------------------------
// 6. Console catalog cards
// ---------------------------------------------------------------------------
export interface ConsoleCardCopy {
  fallbackLabel: string
  capabilityTip: string
  detailTip: string
  fallbackRoleLabel: string
  fallbackPrompt: string
}

export interface ConsoleGroupCopy {
  title: string
  hint: string
}

export interface ConsoleCatalogCopy {
  cards: Record<string, ConsoleCardCopy>
  groups: Record<string, ConsoleGroupCopy>
}

// ---------------------------------------------------------------------------
// 7. Campus builder + texture factory
// ---------------------------------------------------------------------------
export interface CampusBuilderCopy {
  hqBadge: string
  deptInitialFallback: string
  plaqueLabel: string
}

// ---------------------------------------------------------------------------
// 8. Monitor screen fun-screen labels
// ---------------------------------------------------------------------------
export interface MonitorScreenCopy {
  rainPianoNowPlaying: string
  rainPianoTitle: string
  pourOverTag: string
  pourOverTitle: string
  jigsawTitle: string
  jigsawSubtitle: string
}

// ---------------------------------------------------------------------------
// Combined type
// ---------------------------------------------------------------------------
export interface OfficeCatalogCopy {
  avatar: AvatarCatalogCopy
  zoneStyle: ZoneStyleCopy
  sim: SimEngineCopy
  console: ConsoleCatalogCopy
  builder: CampusBuilderCopy
  monitor: MonitorScreenCopy
}

// ===== zh-CN =====
const ZH_CN: OfficeCatalogCopy = {
  avatar: {
    avatars: {
      'avatar-01-hoodie': { label: '极客卫衣·阿哲', subtitle: '松石绿卫衣 · 颈挂监听耳机', badge: '手办' },
      'avatar-02-beret': { label: '艺廊贝雷·苏苏', subtitle: '复古红贝雷 · 焦糖针织大衣', badge: '手办' },
      'avatar-03-blazer': { label: '领航西装·林总', subtitle: '金丝圆镜 · 藏青定制西装', badge: '手办' },
      'avatar-04-ponytail': { label: '活力马尾·小鹿', subtitle: '高束马尾 · 暖杏学院针织背心', badge: '手办' },
      'avatar-05-glasses': { label: '数据极客·陈博', subtitle: '黑框眼镜 · 蓝挂绳工牌青衫', badge: '手办' },
      'avatar-06-twinbuns': { label: '甜酷丸子·桃子', subtitle: '双丸子头 · 香芋紫开衫斜挎包', badge: '手办' },
      'avatar-07-turtleneck': { label: '极简建筑·陆工', subtitle: '银灰偏分 · 橄榄绿工装高领', badge: '手办' },
      'avatar-08-cardigan': { label: '温柔长发·知夏', subtitle: '珍珠发夹 · 蔷薇粉长发开衫', badge: '手办' },
      'avatar-09-street': { label: '潮流工装·凯文', subtitle: '砖红针织冷帽 · 琥珀棒球夹克', badge: '手办' },
      'avatar-10-hanfu': { label: '新中式雅韵·清欢', subtitle: '碧玉发簪 · 青瓷立领马面裙', badge: '手办' },
      'pet:shiba-inu': { label: '元气柴犬', subtitle: '暖橘卷尾萌宠形象', badge: '萌宠' },
      'pet:orange-cat': { label: '暖阳橘猫', subtitle: '圆润大橘猫咪形象', badge: '萌宠' },
      'pet:corgi': { label: '短腿柯基', subtitle: '焦糖白胸立耳柯基', badge: '萌宠' },
      'pet:red-panda': { label: '治愈小熊猫', subtitle: '红棕条纹大尾巴小熊猫', badge: '萌宠' },
      'pet:panda': { label: '憨态国宝熊猫', subtitle: '黑白圆滚竹林团子', badge: '萌宠' },
      'pet:capybara': { label: '佛系卡皮巴拉', subtitle: '头顶柑橘情绪稳定水豚', badge: '萌宠' },
      'pet:husky': { label: '睿智哈士奇', subtitle: '灰白双色蓝眼二哈', badge: '萌宠' },
      'pet:lop-rabbit': { label: '垂耳奶油兔', subtitle: '软糯长垂耳小兔', badge: '萌宠' },
      'pet:raccoon': { label: '机灵小浣熊', subtitle: '黑眼圈干脆面君', badge: '萌宠' },
    },
  },
  zoneStyle: {
    styles: {
      executive_oak: { label: '总裁茶席决策厅', subtitle: '深焙胡桃木地坪 · 中式木格栅圆月窗与朱砂功夫茶台', archBadge: '胡桃茶阁' },
      tech_lab: { label: '极客双联机柜研发舱', subtitle: '深灰防静电网格地坪 · 冰青导光沟槽与双联发光算力机柜', archBadge: '算力机房' },
      creative_terrazzo: { label: '天窗画架设计工坊', subtitle: '彩石水磨石地面 · 双拱形高窗、色卡画廊与双色拼圆毯', archBadge: '水磨艺廊' },
      media_studio: { label: '柔光灯摄影新媒体舱', subtitle: '深炭声学摄影棚 · L 型纯白无影幕布、黑桁架聚光灯与 ON AIR 灯牌', archBadge: '无影影棚' },
      finance_vault: { label: '复古银行灯法务财务室', subtitle: '桃花心木护墙板 · 英伦墨绿金线格纹毯与黄铜绿罩银行灯', archBadge: '英伦金库' },
      ops_command: { label: '弧形大屏指挥运营中心', subtitle: '深海战术雷达甲板 · 跨墙三联弧形巨幕与悬浮环形指挥光环', archBadge: '战术巨幕' },
      product_atelier: { label: '阶梯路演产品共创室', subtitle: '北欧人字拼白桦木 · 巨幅彩色便签看板墙与双层路演阶梯看台', archBadge: '路演共创' },
      hr_bookcafe: { label: '原木书吧人力文化室', subtitle: '鼠尾草棋盘花砖 · 三联拱形满墙书龛、木花架垂藤与意式咖啡岛', archBadge: '绿植书吧' },
    },
  },
  sim: {
    statusLabels: { working: '工作中', break: '待命休息', meeting: '协作审批', offline: '离线' },
    tierLabels: {
      'compact-4': '4席精品间',
      'standard-6': '6席标准间',
      'standard-8': '8席标准间',
      'expanded-12': '12席扩编厅',
      'hall-16': '16席旗舰厅',
      'hall-20': '20席事业部大厅',
      'wing-24': '24席大部门翼厅',
      'plaza-36': '36席中心枢纽厅',
      'grand-48': '48席旗舰大平层',
    },
    loadLabels: { normal: '运转正常', empty: '待入驻', overCapacity: '超编运行', full: '满编运行', busy: '高负荷' },
    deptDescriptions: {
      hq: '统筹企业战略决策、跨部门资源协同与核心经营管理',
      tech: '负责核心产品架构研发、智能体工程化与技术攻坚',
      marketing: '负责品牌视觉传播、市场增长策略与客户渠道拓展',
      design: '负责产品交互体验设计、3D 视觉资产与品牌美学规范',
      general: '负责日常业务流转、跨团队高效协作与专项任务推进',
    },
    defaultDeptFallback: '本部门办公区',
    deptIndexFallback: '部门 {idx}',
    roleAIAutomation: 'AI 流程自动化员工',
    roleAIAgent: 'AI 智能体数字员工',
    roleMember: '部门成员',
    nameAIFallback: 'AI 数字员工',
    nameMemberFallback: '成员',
    errorDeptNameEmpty: '部门名称不能为空',
    errorEmpNameEmpty: '员工姓名不能为空',
    errorNoDept: '请先选择有效部门',
    searchAITag: 'ai 数字员工 智能体 自动化',
  },
  console: {
    cards: {
      'knowledge-bases': { fallbackLabel: '知识库', capabilityTip: '沉淀制度与业务资料，问答自动溯源', detailTip: '上传与管理公司/部门/个人文档库，助手回答时自动引用原文段落与页码，支持跨部门申请借调。', fallbackRoleLabel: '成员', fallbackPrompt: '请列出当前我可访问的知识库与共享知识库概况，并告诉我如何快速检索制度或上传文档' },
      agents: { fallbackLabel: '智能体', capabilityTip: '定制专属岗位助手并派驻部门工位', detailTip: '配置具备特定提示词、知识库范围与工具权限的岗位智能体，可设为部门共享并派驻到 3D 办公室工位。', fallbackRoleLabel: '成员', fallbackPrompt: '请列出当前工作区可用的内置与自定义智能体清单，并简要说明各自擅长的办公场景' },
      'document-workflows': { fallbackLabel: '文档工作流', capabilityTip: '按国标起草公文报告并在线送审', detailTip: '支持通知、请示、纪要等标准公文 AI 拟稿、版式校验、多级流转审批与归档入库。', fallbackRoleLabel: '成员', fallbackPrompt: '请查询当前工作区的公文工作流列表，汇总待审批和起草中的公文状态' },
      'my-collaboration': { fallbackLabel: '我的协同与批示', capabilityTip: '查收回复上级工作批示与交办事项', detailTip: '集中处理收到的工作批示、催办提醒与任务交办，一键标记已读、填写回执或交由助手拟写进展汇报。', fallbackRoleLabel: '成员', fallbackPrompt: '请查看我的统一待办与收到的工作批示收件箱，汇总当前需要我跟进回复的事项' },
      automations: { fallbackLabel: '自动化', capabilityTip: '配置定时巡检、周报汇总与触发流', detailTip: '按 Cron 计划或事件自动执行日报汇总、数据巡检与通知推送，支持人工确认门禁与办公室工位可视化运行。', fallbackRoleLabel: '管理员', fallbackPrompt: '请列出我当前的定时自动化任务及待处理事项，并汇总各任务的启停与运行概况' },
      workflows: { fallbackLabel: '工作流编排', capabilityTip: '拖拽编排多节点 Agent DAG、人工审批与子智能体协同', detailTip: '通过可视化画布串联大模型、知识库检索、外部库问数、条件分支、人工审批断点、Webhook 与子智能体协同节点，支持 SSE 实时追踪。', fallbackRoleLabel: '成员', fallbackPrompt: '请查询当前工作区的可视化工作流编排列表，汇总各工作流的发布状态与触发方式' },
      artifacts: { fallbackLabel: '产物', capabilityTip: '浏览下载会话生成的海报、表格与文档', detailTip: '统一归档你在对话中生成的品牌宣传海报、Word/PDF 公文草稿、图表与分析报告，支持在线预览与二次编辑。', fallbackRoleLabel: '成员', fallbackPrompt: '请列出我最近在对话中生成的产物文件清单，并提供打开产物库入口' },
      toolbox: { fallbackLabel: '工具箱', capabilityTip: '管理本地浏览器连接、内置技能包与 MCP 服务', detailTip: '连接本地浏览器供助手协同操作，管理员可同时启停企业技能包（Skills）与外部 MCP 工具服务。', fallbackRoleLabel: '成员', fallbackPrompt: '看看工具箱里有哪些技能和 MCP 服务' },
      operations: { fallbackLabel: '运营统计', capabilityTip: '洞察团队问答活跃度、采纳率与效能', detailTip: '按部门与时间段查看知识问答频次、公文流转效率、模型调用趋势及成员活跃概况。', fallbackRoleLabel: '部门管理员', fallbackPrompt: '看一下本周的运营统计概况' },
      'external-data-sources': { fallbackLabel: '数据中台', capabilityTip: '只读直连 OA/ERP 业务库实现自然语言问数', detailTip: '安全接入企业外部数据库与业务只读视图，支持在对话中直接用大白话查询经营指标、库存与审批台账。', fallbackRoleLabel: '公司管理员', fallbackPrompt: '数据中台现在接了哪些库' },
      'knowledge-quality': { fallbackLabel: '知识质量治理', capabilityTip: '体检过期制度、零命中冷门文档与负反馈', detailTip: '自动识别长期未被检索、即将过期或被员工点踩的知识条目，闭环提升企业知识库准确率。', fallbackRoleLabel: '公司管理员', fallbackPrompt: '列出最近没人搜到的文档' },
      health: { fallbackLabel: '平台健康体检', capabilityTip: '实时巡检模型池、存储队列与依赖状态', detailTip: '一览数据库、向量引擎、模型池节点健康度与后台解析队列负载，异常项支持一键自检诊断。', fallbackRoleLabel: '公司管理员', fallbackPrompt: '平台现在健康吗，有没有异常' },
      audit: { fallbackLabel: '审计日志', capabilityTip: '审阅全公司操作审计流水、导出与保留清理', detailTip: '追踪知识库借调、公文审批、人员离职调岗、模型配置及敏感操作留痕，支持 CSV/JSONL 合规导出。', fallbackRoleLabel: '管理员 / 审计员', fallbackPrompt: '请查看最近的平台审计日志概况，汇总关键管理与安全事件' },
      organizations: { fallbackLabel: '部门管理', capabilityTip: '管理公司部门架构、管理者任命与跨部门借调审批', detailTip: '配置公司-部门两级组织架构、工位归属、部门管理者权限及知识库借调与入部审批。', fallbackRoleLabel: '部门管理员', fallbackPrompt: '列出公司现在的部门与人数' },
      settings: { fallbackLabel: '系统设置', capabilityTip: '配置模型池、预算配额、IM 同步与个人偏好', detailTip: '集中管理大模型接入密钥、租户 Token 配额、企微/飞书/钉钉组织同步、安全审计与个人账号设置。', fallbackRoleLabel: '成员', fallbackPrompt: '我可以在系统设置里配置什么' },
    },
    groups: {
      workspace: { title: '日常办公与知识创作', hint: '查制度、写公文、回复批示与管理生成产物' },
      automation: { title: '智能连接与流程自动化', hint: '定时自动巡检、外部业务库问数与技能扩展' },
      governance: { title: '企业运营与系统治理', hint: '团队效能统计、知识体检、组织与系统全局设置' },
    },
  },
  builder: {
    hqBadge: 'HQ 总部',
    deptInitialFallback: '部',
    plaqueLabel: `${BRAND_NAMES['zh-CN']} · 陶土工坊`,
  },
  monitor: {
    rainPianoNowPlaying: '正在播放 · Lo-Fi',
    rainPianoTitle: '雨声钢琴',
    pourOverTag: '☕ 下午茶时光',
    pourOverTitle: '手冲拿铁',
    jigsawTitle: '消消乐',
    jigsawSubtitle: '休闲三连消',
  },
}

// ===== en-US =====
const EN_US: OfficeCatalogCopy = {
  avatar: {
    avatars: {
      'avatar-01-hoodie': { label: 'Geek Hoodie Zhe', subtitle: 'Teal hoodie with studio headphones', badge: 'Figure' },
      'avatar-02-beret': { label: 'Gallery Beret Susu', subtitle: 'Vintage red beret and caramel knit coat', badge: 'Figure' },
      'avatar-03-blazer': { label: 'Navigator Blazer Lin', subtitle: 'Gold round glasses and navy tailored suit', badge: 'Figure' },
      'avatar-04-ponytail': { label: 'Vibrant Ponytail Deer', subtitle: 'High ponytail and warm apricot knit vest', badge: 'Figure' },
      'avatar-05-glasses': { label: 'Data Geek Chen', subtitle: 'Black glasses with blue lanyard badge shirt', badge: 'Figure' },
      'avatar-06-twinbuns': { label: 'Sweet Buns Peach', subtitle: 'Twin buns and taro purple crossbody cardigan', badge: 'Figure' },
      'avatar-07-turtleneck': { label: 'Minimal Architect Lu', subtitle: 'Silver part hair and olive utility turtleneck', badge: 'Figure' },
      'avatar-08-cardigan': { label: 'Gentle Long-Hair Xia', subtitle: 'Pearl clip with rose pink long-hair cardigan', badge: 'Figure' },
      'avatar-09-street': { label: 'Street Worker Kevin', subtitle: 'Brick-red beanie and amber varsity jacket', badge: 'Figure' },
      'avatar-10-hanfu': { label: 'Neo-Chinese Qinghuan', subtitle: 'Jade hairpin and celadon mamianqun ensemble', badge: 'Figure' },
      'pet:shiba-inu': { label: 'Spirited Shiba', subtitle: 'Warm orange curly-tail companion', badge: 'Pet' },
      'pet:orange-cat': { label: 'Sunny Ginger Cat', subtitle: 'Round plump ginger kitty companion', badge: 'Pet' },
      'pet:corgi': { label: 'Stumpy Corgi', subtitle: 'Caramel white-chest upright-ear corgi', badge: 'Pet' },
      'pet:red-panda': { label: 'Healing Red Panda', subtitle: 'Red-brown striped fluffy-tail red panda', badge: 'Pet' },
      'pet:panda': { label: 'Cuddly Panda', subtitle: 'Black-and-white bamboo grove roly-poly', badge: 'Pet' },
      'pet:capybara': { label: 'Zen Capybara', subtitle: 'Orange-topped chill capybara', badge: 'Pet' },
      'pet:husky': { label: 'Wise Husky', subtitle: 'Grey-white blue-eyed husky', badge: 'Pet' },
      'pet:lop-rabbit': { label: 'Lop-Ear Cream Bunny', subtitle: 'Soft floppy-ear little rabbit', badge: 'Pet' },
      'pet:raccoon': { label: 'Clever Raccoon', subtitle: 'Masked bandit snack buddy', badge: 'Pet' },
    },
  },
  zoneStyle: {
    styles: {
      executive_oak: { label: 'Executive Tea Hall', subtitle: 'Dark walnut floor with Chinese lattice moon window and vermilion tea table', archBadge: 'Walnut Parlor' },
      tech_lab: { label: 'Dual-Rack R&D Bay', subtitle: 'Dark anti-static grid floor with ice-blue light channels and dual glowing server racks', archBadge: 'Server Bay' },
      creative_terrazzo: { label: 'Skylight Easel Studio', subtitle: 'Colorful terrazzo floor with double-arch windows, swatch gallery and round rug', archBadge: 'Terrazzo Gallery' },
      media_studio: { label: 'Softbox Media Stage', subtitle: 'Deep-charcoal sound stage with L-shaped cyc wall, truss spots and ON AIR sign', archBadge: 'Cyc Stage' },
      finance_vault: { label: 'Banker Lamp Finance Room', subtitle: 'Mahogany wainscoting with green tartan rug and brass banker lamp', archBadge: 'British Vault' },
      ops_command: { label: 'Arc-Screen Ops Center', subtitle: 'Deep-sea tactical deck with triple curved mega-screens and floating command ring', archBadge: 'Tactical Screen' },
      product_atelier: { label: 'Tiered Demo Product Lab', subtitle: 'Nordic herringbone birch floor with colorful sticky-note wall and tiered podium', archBadge: 'Demo Stage' },
      hr_bookcafe: { label: 'Book-Cafe HR Room', subtitle: 'Sage checkerboard tile with triple-arch bookcase wall, hanging vines and espresso island', archBadge: 'Green Bookbar' },
    },
  },
  sim: {
    statusLabels: { working: 'Working', break: 'Standby', meeting: 'Collaborating', offline: 'Offline' },
    tierLabels: {
      'compact-4': '4-Seat Compact',
      'standard-6': '6-Seat Standard',
      'standard-8': '8-Seat Standard',
      'expanded-12': '12-Seat Expanded',
      'hall-16': '16-Seat Hall',
      'hall-20': '20-Seat Division Hall',
      'wing-24': '24-Seat Wing Hall',
      'plaza-36': '36-Seat Hub Plaza',
      'grand-48': '48-Seat Grand Floor',
    },
    loadLabels: { normal: 'Running Normally', empty: 'Vacant', overCapacity: 'Over Capacity', full: 'At Capacity', busy: 'High Load' },
    deptDescriptions: {
      hq: 'Strategic decision-making, cross-department coordination and core operations',
      tech: 'Core product architecture R&D, agent engineering and technical challenges',
      marketing: 'Brand communication, market growth strategy and customer channel expansion',
      design: 'Product interaction design, 3D visual assets and brand aesthetics standards',
      general: 'Daily operations, cross-team collaboration and special task execution',
    },
    defaultDeptFallback: 'Department Workspace',
    deptIndexFallback: 'Department {idx}',
    roleAIAutomation: 'AI Process Automation Worker',
    roleAIAgent: 'AI Agent Digital Worker',
    roleMember: 'Department Member',
    nameAIFallback: 'AI Digital Worker',
    nameMemberFallback: 'Member',
    errorDeptNameEmpty: 'Department name cannot be empty',
    errorEmpNameEmpty: 'Employee name cannot be empty',
    errorNoDept: 'Please select a valid department first',
    searchAITag: 'ai digital worker agent automation',
  },
  console: {
    cards: {
      'knowledge-bases': { fallbackLabel: 'Knowledge Base', capabilityTip: 'Build institutional and business knowledge with auto-sourced Q&A', detailTip: 'Upload and manage company / department / personal document libraries. The assistant auto-cites original paragraphs and page numbers, with cross-department borrowing support.', fallbackRoleLabel: 'Member', fallbackPrompt: 'List my accessible knowledge bases and shared libraries, and explain how to quickly search policies or upload documents' },
      agents: { fallbackLabel: 'Agents', capabilityTip: 'Create role-specific assistants and assign them to department desks', detailTip: 'Configure agents with specific prompts, knowledge scope and tool permissions. They can be shared across departments and placed at 3D office desks.', fallbackRoleLabel: 'Member', fallbackPrompt: 'List built-in and custom agents available in this workspace, with a brief overview of each' },
      'document-workflows': { fallbackLabel: 'Document Workflows', capabilityTip: 'Draft official documents and submit for online review', detailTip: 'Supports standard document AI drafting, format validation, multi-level approval and archive filing.', fallbackRoleLabel: 'Member', fallbackPrompt: 'Query the document workflow list and summarize pending and in-progress document status' },
      'my-collaboration': { fallbackLabel: 'My Collaboration', capabilityTip: 'Receive and reply to work directives and assigned tasks', detailTip: 'Handle work directives, reminders and task assignments centrally. Mark as read, write receipts, or let the assistant draft progress reports.', fallbackRoleLabel: 'Member', fallbackPrompt: 'Check my unified to-do list and received work directives, summarize items needing my follow-up' },
      automations: { fallbackLabel: 'Automations', capabilityTip: 'Set up scheduled inspections, weekly summaries and triggered flows', detailTip: 'Auto-execute daily summaries, data inspections and push notifications by cron or event, with manual gates and office desk visualization.', fallbackRoleLabel: 'Admin', fallbackPrompt: 'List my scheduled automation tasks and pending items, summarize start/stop status of each' },
      workflows: { fallbackLabel: 'Workflow Orchestration', capabilityTip: 'Drag-and-drop multi-node Agent DAG with approval and sub-agent collaboration', detailTip: 'Visually connect LLM, knowledge retrieval, external DB query, condition branches, human approval gates, webhooks and sub-agent nodes with real-time SSE tracking.', fallbackRoleLabel: 'Member', fallbackPrompt: 'Query the visual workflow orchestration list, summarize publish status and trigger methods' },
      artifacts: { fallbackLabel: 'Artifacts', capabilityTip: 'Browse and download generated posters, tables and documents', detailTip: 'Centrally archive generated brand posters, Word/PDF drafts, charts and reports from conversations, with online preview and re-editing.', fallbackRoleLabel: 'Member', fallbackPrompt: 'List my recently generated artifact files and provide an entry to the artifact library' },
      toolbox: { fallbackLabel: 'Toolbox', capabilityTip: 'Manage local browser connections, skill packs and MCP services', detailTip: 'Connect local browser for assistant co-operation. Admins can toggle enterprise skill packs and external MCP tool services.', fallbackRoleLabel: 'Member', fallbackPrompt: 'Show me available skills and MCP services in the toolbox' },
      operations: { fallbackLabel: 'Operations', capabilityTip: 'Insight into team Q&A activity, adoption rates and efficiency', detailTip: 'View knowledge Q&A frequency, document workflow efficiency, model usage trends and member activity by department and time range.', fallbackRoleLabel: 'Dept Admin', fallbackPrompt: 'Show me this week operational statistics overview' },
      'external-data-sources': { fallbackLabel: 'Data Hub', capabilityTip: 'Read-only connect OA/ERP databases for natural language queries', detailTip: 'Safely connect external business databases and read-only views to query metrics, inventory and audit ledgers in plain language.', fallbackRoleLabel: 'Company Admin', fallbackPrompt: 'Which databases are connected to the Data Hub now' },
      'knowledge-quality': { fallbackLabel: 'Knowledge Quality', capabilityTip: 'Audit expired policies, zero-hit documents and negative feedback', detailTip: 'Automatically identify long-unsearched, expiring or down-voted knowledge entries to improve knowledge base accuracy.', fallbackRoleLabel: 'Company Admin', fallbackPrompt: 'List documents nobody has found recently' },
      health: { fallbackLabel: 'Platform Health', capabilityTip: 'Real-time inspection of model pool, storage queues and dependencies', detailTip: 'Overview database, vector engine, model pool node health and background parsing queue load, with one-click diagnostics.', fallbackRoleLabel: 'Company Admin', fallbackPrompt: 'Is the platform healthy? Any anomalies?' },
      audit: { fallbackLabel: 'Audit Log', capabilityTip: 'Review company-wide operation audit trails with export and retention', detailTip: 'Track knowledge borrowing, document approval, personnel changes, model config and sensitive operations, with CSV/JSONL compliance export.', fallbackRoleLabel: 'Admin / Auditor', fallbackPrompt: 'Review the latest platform audit log overview and summarize key management and security events' },
      organizations: { fallbackLabel: 'Department Management', capabilityTip: 'Manage department structure, manager appointments and cross-dept approvals', detailTip: 'Configure company-department org structure, seat assignments, department manager permissions, and knowledge borrowing and join approvals.', fallbackRoleLabel: 'Dept Admin', fallbackPrompt: 'List current company departments and headcounts' },
      settings: { fallbackLabel: 'System Settings', capabilityTip: 'Configure model pool, budget quotas, IM sync and personal preferences', detailTip: 'Manage LLM API keys, tenant token quotas, WeCom/Feishu/DingTalk org sync, security audit and personal account settings.', fallbackRoleLabel: 'Member', fallbackPrompt: 'What can I configure in System Settings' },
    },
    groups: {
      workspace: { title: 'Daily Office & Knowledge Creation', hint: 'Search policies, draft documents, reply to directives and manage artifacts' },
      automation: { title: 'Smart Connections & Process Automation', hint: 'Scheduled inspections, external data queries and skill extensions' },
      governance: { title: 'Enterprise Operations & System Governance', hint: 'Team efficiency stats, knowledge audit, org management and global settings' },
    },
  },
  builder: {
    hqBadge: 'HQ',
    deptInitialFallback: 'D',
    plaqueLabel: `${BRAND_NAMES['en-US']} Clay Workshop`,
  },
  monitor: {
    rainPianoNowPlaying: 'Now Playing \u00b7 Lo-Fi',
    rainPianoTitle: 'Rain Piano',
    pourOverTag: '\u2615 Afternoon Tea',
    pourOverTitle: 'Pour-Over Latte',
    jigsawTitle: 'Match 3',
    jigsawSubtitle: 'Casual Gem Crush',
  },
}

// Overlay helper (same pattern as officeWorkspaceCopy.ts)
function patchCatalog(
  base: OfficeCatalogCopy,
  patch: {
    avatar?: Partial<Record<string, Partial<AvatarCatalogEntry>>>
    zoneStyle?: Partial<Record<string, Partial<ZoneStyleEntry>>>
    sim?: Partial<OfficeCatalogCopy['sim']>
    console?: { cards?: Partial<Record<string, Partial<ConsoleCardCopy>>>; groups?: Partial<Record<string, Partial<ConsoleGroupCopy>>> }
    builder?: Partial<CampusBuilderCopy>
    monitor?: Partial<MonitorScreenCopy>
  },
): OfficeCatalogCopy {
  const avatars = { ...base.avatar.avatars }
  if (patch.avatar) {
    for (const [k, v] of Object.entries(patch.avatar)) {
      if (v && avatars[k]) avatars[k] = { ...avatars[k]!, ...v }
    }
  }
  const styles = { ...base.zoneStyle.styles }
  if (patch.zoneStyle) {
    for (const [k, v] of Object.entries(patch.zoneStyle)) {
      if (v && styles[k]) styles[k] = { ...styles[k]!, ...v }
    }
  }
  const sim: OfficeCatalogCopy['sim'] = {
    ...base.sim,
    ...(patch.sim || {}),
    statusLabels: { ...base.sim.statusLabels, ...(patch.sim?.statusLabels || {}) },
    tierLabels: { ...base.sim.tierLabels, ...(patch.sim?.tierLabels || {}) },
    loadLabels: { ...base.sim.loadLabels, ...(patch.sim?.loadLabels || {}) },
    deptDescriptions: { ...base.sim.deptDescriptions, ...(patch.sim?.deptDescriptions || {}) },
  }
  const cards = { ...base.console.cards }
  if (patch.console?.cards) {
    for (const [k, v] of Object.entries(patch.console.cards)) {
      if (v && cards[k]) cards[k] = { ...cards[k]!, ...v }
    }
  }
  const groups = { ...base.console.groups }
  if (patch.console?.groups) {
    for (const [k, v] of Object.entries(patch.console.groups)) {
      if (v && groups[k]) groups[k] = { ...groups[k]!, ...v }
    }
  }
  return {
    avatar: { avatars },
    zoneStyle: { styles },
    sim,
    console: { cards, groups },
    builder: { ...base.builder, ...(patch.builder || {}) },
    monitor: { ...base.monitor, ...(patch.monitor || {}) },
  }
}

// ===== zh-TW =====
const ZH_TW: OfficeCatalogCopy = patchCatalog(ZH_CN, {
  avatar: {
    'avatar-01-hoodie': { label: '極客衛衣·阿哲', subtitle: '松石綠衛衣 · 頸掛監聽耳機', badge: '手辦' },
    'avatar-02-beret': { label: '藝廊貝雷·蘇蘇', subtitle: '復古紅貝雷 · 焦糖針織大衣', badge: '手辦' },
    'avatar-03-blazer': { label: '領航西裝·林總', subtitle: '金絲圓鏡 · 藏青定製西裝', badge: '手辦' },
    'avatar-04-ponytail': { label: '活力馬尾·小鹿', subtitle: '高束馬尾 · 暖杏學院針織背心', badge: '手辦' },
    'avatar-05-glasses': { label: '數據極客·陳博', subtitle: '黑框眼鏡 · 藍掛繩工牌青衫', badge: '手辦' },
    'avatar-06-twinbuns': { label: '甜酷丸子·桃子', subtitle: '雙丸子頭 · 香芋紫開衫斜挎包', badge: '手辦' },
    'avatar-07-turtleneck': { label: '極簡建築·陸工', subtitle: '銀灰偏分 · 橄欖綠工裝高領', badge: '手辦' },
    'avatar-08-cardigan': { label: '溫柔長髮·知夏', subtitle: '珍珠髮夾 · 薔薇粉長髮開衫', badge: '手辦' },
    'avatar-09-street': { label: '潮流工裝·凱文', subtitle: '磚紅針織冷帽 · 琥珀棒球夾克', badge: '手辦' },
    'avatar-10-hanfu': { label: '新中式雅韻·清歡', subtitle: '碧玉髮簪 · 青瓷立領馬面裙', badge: '手辦' },
    'pet:shiba-inu': { label: '元氣柴犬', subtitle: '暖橘捲尾萌寵形象', badge: '萌寵' },
    'pet:orange-cat': { label: '暖陽橘貓', subtitle: '圓潤大橘貓咪形象', badge: '萌寵' },
    'pet:corgi': { label: '短腿柯基', subtitle: '焦糖白胸立耳柯基', badge: '萌寵' },
    'pet:red-panda': { label: '治癒小熊貓', subtitle: '紅棕條紋大尾巴小熊貓', badge: '萌寵' },
    'pet:panda': { label: '憨態國寶熊貓', subtitle: '黑白圓滾竹林團子', badge: '萌寵' },
    'pet:capybara': { label: '佛系卡皮巴拉', subtitle: '頭頂柑橘情緒穩定水豚', badge: '萌寵' },
    'pet:husky': { label: '睿智哈士奇', subtitle: '灰白雙色藍眼二哈', badge: '萌寵' },
    'pet:lop-rabbit': { label: '垂耳奶油兔', subtitle: '軟糯長垂耳小兔', badge: '萌寵' },
    'pet:raccoon': { label: '機靈小浣熊', subtitle: '黑眼圈乾脆面君', badge: '萌寵' },
  },
  zoneStyle: {
    executive_oak: { label: '總裁茶席決策廳', subtitle: '深焙胡桃木地坪 · 中式木格柵圓月窗與朱砂功夫茶台', archBadge: '胡桃茶閣' },
    tech_lab: { label: '極客雙聯機櫃研發艙', subtitle: '深灰防靜電網格地坪 · 冰青導光溝槽與雙聯發光算力機櫃', archBadge: '算力機房' },
    creative_terrazzo: { label: '天窗畫架設計工坊', subtitle: '彩石水磨石地面 · 雙拱形高窗、色卡畫廊與雙色拼圓毯', archBadge: '水磨藝廊' },
    media_studio: { label: '柔光燈攝影新媒體艙', subtitle: '深炭聲學攝影棚 · L 型純白無影幕布、黑桁架聚光燈與 ON AIR 燈牌', archBadge: '無影影棚' },
    finance_vault: { label: '復古銀行燈法務財務室', subtitle: '桃花心木護牆板 · 英倫墨綠金線格紋毯與黃銅綠罩銀行燈', archBadge: '英倫金庫' },
    ops_command: { label: '弧形大屏指揮運營中心', subtitle: '深海戰術雷達甲板 · 跨牆三聯弧形巨幕與懸浮環形指揮光環', archBadge: '戰術巨幕' },
    product_atelier: { label: '階梯路演產品共創室', subtitle: '北歐人字拼白樺木 · 巨幅彩色便簽看板牆與雙層路演階梯看台', archBadge: '路演共創' },
    hr_bookcafe: { label: '原木書吧人力文化室', subtitle: '鼠尾草棋盤花磚 · 三聯拱形滿牆書龕、木花架垂藤與意式咖啡島', archBadge: '綠植書吧' },
  },
  sim: {
    statusLabels: { working: '工作中', break: '待命休息', meeting: '協作審批', offline: '離線' },
    tierLabels: {
      'compact-4': '4席精品間',
      'standard-6': '6席標準間',
      'standard-8': '8席標準間',
      'expanded-12': '12席擴編廳',
      'hall-16': '16席旗艦廳',
      'hall-20': '20席事業部大廳',
      'wing-24': '24席大部門翼廳',
      'plaza-36': '36席中心樞紐廳',
      'grand-48': '48席旗艦大平層',
    },
    loadLabels: { normal: '運轉正常', empty: '待入駐', overCapacity: '超編運行', full: '滿編運行', busy: '高負荷' },
    deptDescriptions: {
      hq: '統籌企業戰略決策、跨部門資源協同與核心經營管理',
      tech: '負責核心產品架構研發、智能體工程化與技術攻堅',
      marketing: '負責品牌視覺傳播、市場增長策略與客戶渠道拓展',
      design: '負責產品交互體驗設計、3D 視覺資產與品牌美學規範',
      general: '負責日常業務流轉、跨團隊高效協作與專項任務推進',
    },
    defaultDeptFallback: '本部門辦公區',
    deptIndexFallback: '部門 {idx}',
    roleAIAutomation: 'AI 流程自動化員工',
    roleAIAgent: 'AI 智能體數位員工',
    roleMember: '部門成員',
    nameAIFallback: 'AI 數位員工',
    nameMemberFallback: '成員',
    errorDeptNameEmpty: '部門名稱不能為空',
    errorEmpNameEmpty: '員工姓名不能為空',
    errorNoDept: '請先選擇有效部門',
    searchAITag: 'ai 數位員工 智能體 自動化',
  },
  console: {
    cards: {
      'knowledge-bases': { fallbackLabel: '知識庫', capabilityTip: '沉澱制度與業務資料，問答自動溯源', detailTip: '上傳與管理公司/部門/個人文檔庫，助手回答時自動引用原文段落與頁碼，支持跨部門申請借調。', fallbackRoleLabel: '成員', fallbackPrompt: '請列出當前我可存取的知識庫與共享知識庫概況，並告訴我如何快速檢索制度或上傳文檔' },
      agents: { fallbackLabel: '智能體', capabilityTip: '定製專屬崗位助手並派駐部門工位', detailTip: '配置具備特定提示詞、知識庫範圍與工具權限的崗位智能體，可設為部門共享並派駐到 3D 辦公室工位。', fallbackRoleLabel: '成員', fallbackPrompt: '請列出當前工作區可用的內建與自訂智能體清單，並簡要說明各自擅長的辦公場景' },
      'document-workflows': { fallbackLabel: '文件工作流', capabilityTip: '按國標起草公文報告並線上送審', detailTip: '支援通知、請示、紀要等標準公文 AI 擬稿、版式校驗、多級流轉審批與歸檔入庫。', fallbackRoleLabel: '成員', fallbackPrompt: '請查詢當前工作區的公文工作流列表，彙總待審批和起草中的公文狀態' },
      'my-collaboration': { fallbackLabel: '我的協同與批示', capabilityTip: '查收回覆上級工作批示與交辦事項', detailTip: '集中處理收到的工作批示、催辦提醒與任務交辦，一鍵標記已讀、填寫回執或交由助手擬寫進展匯報。', fallbackRoleLabel: '成員', fallbackPrompt: '請查看我的統一待辦與收到的工作批示收件匣，彙總當前需要我跟進回覆的事項' },
      automations: { fallbackLabel: '自動化', capabilityTip: '配置定時巡檢、週報彙總與觸發流', detailTip: '按 Cron 計劃或事件自動執行日報彙總、資料巡檢與通知推送，支持人工確認門禁與辦公室工位視覺化運行。', fallbackRoleLabel: '管理員', fallbackPrompt: '請列出我當前的定時自動化任務及待處理事項，並彙總各任務的啟停與運行概況' },
      workflows: { fallbackLabel: '工作流編排', capabilityTip: '拖曳編排多節點 Agent DAG、人工審批與子智能體協同', detailTip: '透過視覺化畫布串聯大模型、知識庫檢索、外部庫問數、條件分支、人工審批斷點、Webhook 與子智能體協同節點，支援 SSE 即時追蹤。', fallbackRoleLabel: '成員', fallbackPrompt: '請查詢當前工作區的視覺化工作流編排列表，彙總各工作流的發佈狀態與觸發方式' },
      artifacts: { fallbackLabel: '產物', capabilityTip: '瀏覽下載會話生成的海報、表格與文件', detailTip: '統一歸檔你在對話中生成的品牌宣傳海報、Word/PDF 公文草稿、圖表與分析報告，支援線上預覽與二次編輯。', fallbackRoleLabel: '成員', fallbackPrompt: '請列出我最近在對話中生成的產物檔案清單，並提供開啟產物庫入口' },
      toolbox: { fallbackLabel: '工具箱', capabilityTip: '管理本地瀏覽器連線、內建技能包與 MCP 服務', detailTip: '連線本地瀏覽器供助手協同操作，管理員可同時啟停企業技能包（Skills）與外部 MCP 工具服務。', fallbackRoleLabel: '成員', fallbackPrompt: '看看工具箱裡有哪些技能和 MCP 服務' },
      operations: { fallbackLabel: '運營統計', capabilityTip: '洞察團隊問答活躍度、採納率與效能', detailTip: '按部門與時間段查看知識問答頻次、公文流轉效率、模型呼叫趨勢及成員活躍概況。', fallbackRoleLabel: '部門管理員', fallbackPrompt: '看一下本週的運營統計概況' },
      'external-data-sources': { fallbackLabel: '資料中台', capabilityTip: '唯讀直連 OA/ERP 業務庫實現自然語言問數', detailTip: '安全接入企業外部資料庫與業務唯讀視圖，支援在對話中直接用白話查詢經營指標、庫存與審批台帳。', fallbackRoleLabel: '公司管理員', fallbackPrompt: '資料中台現在接了哪些庫' },
      'knowledge-quality': { fallbackLabel: '知識質量治理', capabilityTip: '體檢過期制度、零命中冷門文件與負回饋', detailTip: '自動識別長期未被檢索、即將過期或被員工點踩的知識條目，閉環提升企業知識庫準確率。', fallbackRoleLabel: '公司管理員', fallbackPrompt: '列出最近沒人搜到的文件' },
      health: { fallbackLabel: '平台健康體檢', capabilityTip: '即時巡檢模型池、儲存佇列與依賴狀態', detailTip: '一覽資料庫、向量引擎、模型池節點健康度與後台解析佇列負載，異常項支援一鍵自檢診斷。', fallbackRoleLabel: '公司管理員', fallbackPrompt: '平台現在健康嗎，有沒有異常' },
      audit: { fallbackLabel: '稽核日誌', capabilityTip: '審閱全公司操作稽核流水、匯出與保留清理', detailTip: '追蹤知識庫借調、公文審批、人員離職調崗、模型配置及敏感操作留痕，支援 CSV/JSONL 合規匯出。', fallbackRoleLabel: '管理員 / 稽核員', fallbackPrompt: '請查看最近的平台稽核日誌概況，彙總關鍵管理與安全事件' },
      organizations: { fallbackLabel: '部門管理', capabilityTip: '管理公司部門架構、管理者任命與跨部門借調審批', detailTip: '配置公司-部門兩級組織架構、工位歸屬、部門管理者權限及知識庫借調與入部審批。', fallbackRoleLabel: '部門管理員', fallbackPrompt: '列出公司現在的部門與人數' },
      settings: { fallbackLabel: '系統設定', capabilityTip: '配置模型池、預算配額、IM 同步與個人偏好', detailTip: '集中管理大模型接入金鑰、租戶 Token 配額、企微/飛書/釘釘組織同步、安全稽核與個人帳號設定。', fallbackRoleLabel: '成員', fallbackPrompt: '我可以在系統設定裡配置什麼' },
    },
    groups: {
      workspace: { title: '日常辦公與知識創作', hint: '查制度、寫公文、回覆批示與管理生成產物' },
      automation: { title: '智能連接與流程自動化', hint: '定時自動巡檢、外部業務庫問數與技能擴展' },
      governance: { title: '企業運營與系統治理', hint: '團隊效能統計、知識體檢、組織與系統全域設定' },
    },
  },
  builder: {
    hqBadge: 'HQ 總部',
    deptInitialFallback: '部',
    plaqueLabel: `${BRAND_NAMES['zh-TW']} · 陶土工坊`,
  },
  monitor: {
    rainPianoNowPlaying: '正在播放 · Lo-Fi',
    rainPianoTitle: '雨聲鋼琴',
    pourOverTag: '☕ 下午茶時光',
    pourOverTitle: '手沖拿鐵',
    jigsawTitle: '消消樂',
    jigsawSubtitle: '休閒三連消',
  },
})

// ===== ja-JP =====
const JA_JP: OfficeCatalogCopy = patchCatalog(EN_US, {
  sim: {
    statusLabels: { working: '作業中', break: 'スタンバイ', meeting: 'コラボ', offline: 'オフライン' },
    loadLabels: { normal: '正常稼働', empty: '空室', overCapacity: '超過稼働', full: '満員稼働', busy: '高負荷' },
    defaultDeptFallback: '部門ワークスペース',
    deptIndexFallback: '部門 {idx}',
    roleAIAutomation: 'AI 自動化ワーカー',
    roleAIAgent: 'AI エージェントワーカー',
    roleMember: '部門メンバー',
    nameAIFallback: 'AI ワーカー',
    nameMemberFallback: 'メンバー',
    errorDeptNameEmpty: 'Department name cannot be empty',
    errorEmpNameEmpty: 'Employee name cannot be empty',
    errorNoDept: 'Please select a valid department first',
    searchAITag: 'ai digital worker agent automation',
  },
  builder: {
    hqBadge: 'HQ',
    deptInitialFallback: 'D',
    plaqueLabel: `${BRAND_NAMES['ja-JP']} Clay Workshop`,
  },
})

// ===== ko-KR =====
const KO_KR: OfficeCatalogCopy = patchCatalog(EN_US, {
  sim: {
    statusLabels: { working: '근무 중', break: '대기', meeting: '협업', offline: '오프라인' },
    loadLabels: { normal: '정상 운영', empty: '공실', overCapacity: '초과 운영', full: '만석 운영', busy: '고부하' },
    defaultDeptFallback: '부서 업무 공간',
    deptIndexFallback: '부서 {idx}',
    roleAIAutomation: 'AI 프로세스 자동화 직원',
    roleAIAgent: 'AI 에이전트 디지털 직원',
    roleMember: '부서 구성원',
    nameAIFallback: 'AI 디지털 직원',
    nameMemberFallback: '구성원',
    errorDeptNameEmpty: 'Department name cannot be empty',
    errorEmpNameEmpty: 'Employee name cannot be empty',
    errorNoDept: 'Please select a valid department first',
    searchAITag: 'ai digital worker agent automation',
  },
  builder: {
    hqBadge: 'HQ',
    deptInitialFallback: 'D',
    plaqueLabel: `${BRAND_NAMES['ko-KR']} Clay Workshop`,
  },
})

// ===== ru-RU =====
const RU_RU: OfficeCatalogCopy = patchCatalog(EN_US, {
  sim: {
    statusLabels: { working: 'Работает', break: 'Ожидание', meeting: 'Совещание', offline: 'Не в сети' },
    loadLabels: { normal: 'Норма', empty: 'Пусто', overCapacity: 'Перегрузка', full: 'Полная загрузка', busy: 'Высокая нагрузка' },
    defaultDeptFallback: 'Рабочее пространство отдела',
    deptIndexFallback: 'Отдел {idx}',
    roleAIAutomation: 'ИИ-автоматизация',
    roleAIAgent: 'ИИ-агент',
    roleMember: 'Сотрудник отдела',
    nameAIFallback: 'ИИ-сотрудник',
    nameMemberFallback: 'Сотрудник',
    errorDeptNameEmpty: 'Department name cannot be empty',
    errorEmpNameEmpty: 'Employee name cannot be empty',
    errorNoDept: 'Please select a valid department first',
    searchAITag: 'ai digital worker agent automation',
  },
  builder: {
    hqBadge: 'HQ',
    deptInitialFallback: 'D',
    plaqueLabel: `${BRAND_NAMES['ru-RU']} Clay Workshop`,
  },
})

const BUNDLES: Record<BrandLocale, OfficeCatalogCopy> = {
  'zh-CN': ZH_CN,
  'zh-TW': ZH_TW,
  'en-US': EN_US,
  'ja-JP': JA_JP,
  'ko-KR': KO_KR,
  'ru-RU': RU_RU,
}

export function getOfficeCatalogCopy(locale?: string): OfficeCatalogCopy {
  return BUNDLES[normalizeBrandLocale(locale ?? resolveActiveLocale())]
}

export function fmtOfficeCatalog(tpl: string, vars: Record<string, string | number>): string {
  return tpl.replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''))
}
