import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

// 任务190/A101（8-DEF-6）：消除全平台 `GET /api/v1/eval/status` 404 噪音。
//
// 形态：`Settings.vue` 挂在 `platform/index.vue` 上，所有平台路由都活着。
// 原来只按 `isCompanyAdmin` 决定探测，于是**进入任何页面**都会发一次
// `/api/v1/eval/status`；后端 `enterprise.eval_console` 默认关闭时该端点
// 按设计返回 404（不能返回 403，否则向探路者暴露存在性——见
// `RegisterEvalConsoleRoutes` 注释），结果每个页面控制台都多一条 404。
//
// 修法：探测同时要求「身份是公司管理员」且「设置面板真的打开」。
// 语义完全不变（关开关时入口仍然不出现），只是不再全站空转。

const settings = readFileSync(new URL('./Settings.vue', import.meta.url), 'utf8')
const evalApi = readFileSync(new URL('../../api/eval/index.ts', import.meta.url), 'utf8')
const evalStore = readFileSync(
  new URL('../../stores/evalCapability.ts', import.meta.url),
  'utf8',
)

test('评测探测同时受「公司管理员」与「设置面板可见」双重约束', () => {
  // 断言 watch 的源把 visible 也纳进来了（顺序无关，两者必须都在）。
  const watchBlock = settings.slice(
    settings.indexOf('任务190/A101（8-DEF-6）'),
    settings.indexOf('watch(currentSection'),
  )
  assert.ok(watchBlock.length > 0, '必须存在评测探测的 watch 块')
  assert.match(watchBlock, /authStore\.isCompanyAdmin/, '必须校验公司管理员身份')
  assert.match(watchBlock, /visible\.value/, '必须同时校验设置面板可见性')
  assert.match(
    watchBlock,
    /if \(isAdmin && isVisible\)/,
    '两个条件必须同时满足才发起探测',
  )
})

test('探测仍然只打 /api/v1/eval/status 一次（缓存语义未被破坏）', () => {
  // ensureProbed 内部的 probed/inflight 双保险必须还在，否则"只在设置页
  // 打开时探测"会退化成"每开一次设置页探一次"，噪音换了个地方。
  assert.match(evalStore, /if \(probed\.value\) return available\.value/)
  assert.match(evalStore, /if \(inflight\) return inflight/)
  assert.match(evalApi, /get\('\/api\/v1\/eval\/status'\)/)
})

test('404 仍被当作「开关关闭」处理，不升级为报错', () => {
  // 后端契约：开关关闭 → 404（而非 403）。前端必须继续静默降级，
  // 一旦改成抛错或弹提示，关开关的部署会看到满屏错误。
  assert.match(evalStore, /available\.value = false/, '失败必须静默降级')
  assert.ok(
    !/MessagePlugin|ElMessage|alert\(/.test(evalStore),
    '探测失败不得向用户弹提示',
  )
})
