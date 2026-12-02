import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务188/A99：三端 IM SSO 的前端契约（A99③④⑤）。
//
// 三层断言：
//   1. **白名单**：`sanitizeInternalRedirect` 必须与服务端同规则，外部载荷一律归一为空；
//   2. **登录页**：三端按钮按配置动态出现、回调按渠道分流、回跳透传；
//   3. **Deep Link**：IM 卡片路径形状与前端定位参数一致（任何一侧漂移都会 404）。

import { sanitizeInternalRedirect } from './utils/safeInternalRedirect.ts'

const loginView = readFileSync(
  new URL('./views/auth/Login.vue', import.meta.url),
  'utf8',
)
const imSSOApi = readFileSync(new URL('./api/imSSO.ts', import.meta.url), 'utf8')
const routerSource = readFileSync(new URL('./router/index.ts', import.meta.url), 'utf8')
const profileView = readFileSync(
  new URL('./views/settings/UserProfile.vue', import.meta.url),
  'utf8',
)

// ---------------------------------------------------------------------------
// 1. 站内回跳白名单（前端侧负对照）
// ---------------------------------------------------------------------------

test('sanitizeInternalRedirect：合法站内路径原样通过', () => {
  const accepted = [
    '/platform/chat',
    '/platform/my-collaboration?directive_id=abc-123',
    '/platform/settings?section=userprofile',
    '/',
    '/platform/logs?since=2026-12-02T10:30:00Z',
  ]
  for (const raw of accepted) {
    assert.equal(sanitizeInternalRedirect(raw), raw, `应放行：${raw}`)
  }
})

test('sanitizeInternalRedirect：开放重定向载荷全部拦截为空', () => {
  const rejected = [
    '',
    '   ',
    'https://evil.com',
    'http://evil.com/phish',
    '//evil.com',
    '///evil.com',
    '/\\evil.com',
    '/platform\\..\\..\\evil',
    'javascript:alert(1)',
    '/javascript:alert(1)',
    'data:text/html,<script>alert(1)</script>',
    '/platform/chat\nhttps://evil.com',
    '/\r\nLocation: https://evil.com',
    'evil.com',
    'mailto:a@b.c',
    null,
    undefined,
    123,
  ]
  for (const raw of rejected) {
    assert.equal(
      sanitizeInternalRedirect(raw),
      '',
      `必须拦截：${String(raw)}`,
    )
  }
})

test('sanitizeInternalRedirect：返回值不变量（空串或单斜杠开头）', () => {
  const samples = ['/ok', '//bad', 'https://bad', '/a?b=1', '', '  /pad  ', '/%2F%2Fevil.com']
  for (const raw of samples) {
    const got = sanitizeInternalRedirect(raw)
    if (!got) continue
    assert.ok(got.startsWith('/'), `必须站内：${raw} -> ${got}`)
    assert.ok(!got.startsWith('//'), `不得协议相对：${raw} -> ${got}`)
  }
})

// ---------------------------------------------------------------------------
// 2. 登录页三端按钮与回调分流
// ---------------------------------------------------------------------------

test('登录页：三端按钮按配置动态展示，且未启用时不渲染', () => {
  assert.match(loginView, /v-if="anyIMSSOEnabled"/, '分隔线应只在至少一个渠道启用时出现')
  // 2026-12-02 实测缺陷回归：钉钉按钮曾只被外层 anyIMSSOEnabled 兜住，
  // 于是"飞书已配、钉钉未配"时仍渲染钉钉按钮，点下去只弹"未配置"。
  assert.match(loginView, /v-if="dingtalkEnabled"/, '钉钉按钮必须按自己的配置出现')
  assert.match(loginView, /v-if="feishuEnabled"/, '飞书按钮必须按配置出现')
  assert.match(loginView, /v-if="wecomEnabled"/, '企微按钮必须按配置出现')
  assert.match(loginView, /feishuLogo/, '必须使用飞书品牌图标')
  assert.match(loginView, /wecomLogo/, '必须使用企微品牌图标')
  // 文案必须走 i18n 副本，不得硬编码中文。
  assert.match(loginView, /enterpriseLoginCopy\.feishuLogin/)
  assert.match(loginView, /enterpriseLoginCopy\.wecomLogin/)
})

test('登录页：配置探测覆盖三端（钉钉 + 飞书 + 企微）', () => {
  assert.match(loginView, /loadDingTalkConfig\(\)/)
  assert.match(loginView, /loadIMSSOConfigs\(\)/)
  assert.match(imSSOApi, /export const IM_SSO_PROVIDERS/, '渠道清单必须集中定义')
  assert.deepEqual(
    imSSOApi.match(/IM_SSO_PROVIDERS[^=]*=\s*\[([^\]]+)\]/)?.[1]
      .split(',')
      .map((part) => part.trim().replace(/['"]/g, ''))
      .filter(Boolean),
    ['dingtalk', 'feishu', 'wecom'],
  )
})

test('登录页：回调按渠道分流，钉钉沿用既有函数（向后兼容）', () => {
  assert.match(loginView, /parseIMSSOCallbackQuery\(/, '回调参数必须统一解析')
  assert.match(
    loginView,
    /provider === 'dingtalk'\s*\n?\s*\? await dingTalkCallback/,
    '钉钉必须继续走既有 dingTalkCallback',
  )
  assert.match(loginView, /await imSSOCallback\(provider,/, '飞书/企微走统一回调接口')
  // 三端 loading 都要复位（否则一个渠道失败会把按钮永久锁在 loading）。
  // 三行在同一条 finally 里，wecom 在最后一行，因此向前取一段。
  const wecomIdx = loginView.indexOf('wecomLoading.value = false')
  assert.ok(wecomIdx > 0, '回调分支必须复位 wecomLoading')
  const finallyBlock = loginView.slice(Math.max(0, wecomIdx - 200), wecomIdx)
  assert.match(finallyBlock, /dingtalkLoading\.value = false/, '同一 finally 块必须复位钉钉 loading')
  assert.match(finallyBlock, /feishuLoading\.value = false/, '同一 finally 块必须复位飞书 loading')
})

test('登录页：离职/冻结账号给出明确提示而不是泛化失败', () => {
  assert.match(loginView, /account_inactive/, '必须识别服务端的 account_inactive 原因')
  assert.match(loginView, /enterpriseLoginCopy\.value\.accountInactive|copy\.accountInactive/)
})

test('登录页：回跳目标双端校验（query + sessionStorage），并优先服务端签名值', () => {
  assert.match(loginView, /sanitizeInternalRedirect\(route\.query\.redirect\)/, '必须校验 ?redirect=')
  assert.match(loginView, /weknora_pending_redirect/, '跨跳转要暂存回跳目标')
  assert.match(
    loginView,
    /const serverRedirect = sanitizeInternalRedirect\(\(resp as any\)\.redirect_path\)/,
    '服务端签名载荷里的回跳优先',
  )
  // persistLoginResponse 里也必须走回跳（密码登录/邀请兑换同样受益）。
  const persist = loginView.slice(loginView.indexOf('await authStore.refreshFromAuthMe()'))
  assert.match(persist.slice(0, 600), /sanitizeInternalRedirect\(postLoginRedirect\.value\)/)
})

test('登录页：授权 URL 携带站内回跳，且不自己拼跳转地址', () => {
  assert.match(
    loginView,
    /getIMSSOAuthorizeURL\(\s*provider,\s*imSSORedirectURI\(provider\),\s*postLoginRedirect\.value,?\s*\)/s,
    '飞书/企微必须把回跳交给服务端签名',
  )
  assert.match(
    loginView,
    /getIMSSOAuthorizeURL\('dingtalk', redirectURI, postLoginRedirect\.value\)/,
    '钉钉也必须透传回跳（同一套安全模型）',
  )
})

// ---------------------------------------------------------------------------
// 2b. 返工 P1-2 / P1-3：回调链路与绑定模式
// ---------------------------------------------------------------------------

test('返工 P1-2：三端 redirect_uri 一律指向前端登录页（不打后端 POST 回调）', () => {
  // 根因：飞书/企微 IdP 是浏览器 GET 跳回，后端只注册 POST JSON 回调，
  // 指到后端必然 401。因此三端都必须回登录页，由前端解析后 POST 换身份。
  assert.match(
    imSSOApi,
    /export function imSSORedirectURI\(_provider: IMSSOProvider\): string \{\s*\n\s*return `\$\{window\.location\.origin\}\$\{window\.location\.pathname\}`/,
    '三端必须统一回到前端登录页',
  )
  // 负对照：不得再出现"拼后端 callback 路径"的写法。
  assert.ok(
    !/\/api\/v1\/auth\/\$\{provider\}\/callback/.test(
      imSSOApi.slice(imSSOApi.indexOf('export function imSSORedirectURI'), imSSOApi.indexOf('providerFromState')),
    ),
    'redirect_uri 不得指向后端 POST 回调端点',
  )
})

test('返工 P1-2：渠道可从 state 签名载荷解析（IdP 回跳不带渠道名）', () => {
  assert.match(imSSOApi, /export function providerFromState\(/, '必须有 state 载荷解析函数')
  assert.match(imSSOApi, /payload\?\.provider/, '从载荷读 provider')
  // 解析顺序：显式 ?sso= 优先 → state 载荷 → 钉钉兼容兜底。
  const parseBody = imSSOApi.slice(
    imSSOApi.indexOf('export function parseIMSSOCallbackQuery'),
    imSSOApi.indexOf('export function parseIMSSOCallbackQuery') + 900,
  )
  assert.match(parseBody, /explicit === 'dingtalk'/, '必须先看显式 sso 参数')
  assert.match(parseBody, /providerFromState\(state\)/, '其次看 state 签名载荷')
})

test('返工 P1-3：绑定入口显式传 state_mode=bind（漏传恒 400）', () => {
  // getIMSSOAuthorizeURL 必须把 stateMode 写进 query。
  assert.match(
    imSSOApi,
    /params\.set\('state_mode', stateMode\)/,
    'state_mode 必须进 query，否则服务端按 login 签发',
  )
  assert.match(
    imSSOApi,
    /stateMode: IMSSOStateMode = 'login'/,
    '默认值必须是 login（登录入口不传时行为不变）',
  )
  // UserProfile 的绑定按钮必须传 bind。
  assert.match(
    profileView,
    /getIMSSOAuthorizeURL\(provider, redirectUri, '', 'bind'\)/,
    '绑定入口必须显式传 bind，否则 BindCallback 校验失败返回 400',
  )
})

test('路由守卫：未登录访问受保护页时把站内目标带给登录页', () => {
  assert.match(
    routerSource,
    /query: safeTarget \? \{ redirect: safeTarget \} : undefined/,
    '必须把 fullPath 作为 redirect 传给 /login',
  )
  assert.match(routerSource, /to\.fullPath\.startsWith\('\/'\)/, '只透传站内路径')
})

// ---------------------------------------------------------------------------
// 3. Deep Link 与个人绑定
// ---------------------------------------------------------------------------

test('IM 批示 Deep Link：路径形状与前端定位参数一致', () => {
  // 后端 DirectiveDeepLinkPath 生成 /platform/my-collaboration?directive_id=<id>；
  // 前端 MyCollaborationView 读取同名 query。这里锁住前端这一侧。
  const myCollab = readFileSync(
    new URL('./views/platform/MyCollaborationView.vue', import.meta.url),
    'utf8',
  )
  assert.match(myCollab, /directive_id/, '员工页必须读取 directive_id 查询参数')
  assert.match(imSSOApi, /sanitizeInternalRedirect/, '回跳路径必须经前端白名单')
})

test('个人设置：三端绑定入口齐备（钉钉 + 飞书 + 企微）', () => {
  assert.match(profileView, /handleBindDingTalk/, '钉钉绑定必须保留')
  assert.match(profileView, /handleBindIMSSO\('feishu'\)/, '必须有飞书绑定入口')
  assert.match(profileView, /handleBindIMSSO\('wecom'\)/, '必须有企微绑定入口')
  assert.match(profileView, /handleIMSSOBindReturn\('feishu'\)/, '必须处理飞书绑定回调')
  assert.match(profileView, /handleIMSSOBindReturn\('wecom'\)/, '必须处理企微绑定回调')
  assert.match(profileView, /getIMSSOConfig/, '绑定入口必须按渠道配置显示')
})

test('API 层：三端端点形状一致且都走 /api/v1/auth/{provider}/*', () => {
  for (const suffix of ['/config', '/url', '/callback', '/bind']) {
    assert.ok(
      imSSOApi.includes('${provider}' + suffix) || imSSOApi.includes(suffix),
      `API 层必须覆盖 ${suffix}`,
    )
  }
  assert.match(imSSOApi, /`\/api\/v1\/auth\/\$\{provider\}\/config`/)
  assert.match(imSSOApi, /`\/api\/v1\/auth\/\$\{provider\}\/url\?\$\{params\.toString\(\)\}`/)
  assert.match(imSSOApi, /`\/api\/v1\/auth\/\$\{provider\}\/callback`/)
  assert.match(imSSOApi, /`\/api\/v1\/auth\/\$\{provider\}\/bind`/)
})
