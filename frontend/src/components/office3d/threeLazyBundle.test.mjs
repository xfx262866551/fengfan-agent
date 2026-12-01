import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { existsSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

// 任务182/A93①：构建产物校验必须通过 —— three 只在 /platform/office 的异步 chunk。
//
// 这条测试在 dist 存在时执行；没有 dist（例如只跑单测没构建）就跳过并说明原因。
// 门禁流程里 npm run build 在跑单测前后都会执行，CI 侧按构建后跑即生效。

const frontendRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..', '..')
const distDir = join(frontendRoot, 'dist')
const scriptPath = join(frontendRoot, 'scripts', 'assert-three-lazy.mjs')

test('three 懒加载：主入口/登录/对话首屏零引入，three 仅在异步 chunk', (t) => {
  if (!existsSync(join(distDir, 'index.html'))) {
    t.skip('dist 尚未构建（先 npm run build 再跑本测试）')
    return
  }
  // 脚本失败时会以非零退出并打印具体是哪个文件泄漏了 three。
  const output = execFileSync(process.execPath, [scriptPath, distDir], {
    cwd: frontendRoot,
    encoding: 'utf8',
  })
  assert.match(output, /构建产物校验通过/, output)
  assert.match(output, /vendor-three/, 'three 应有独立 chunk')
  assert.match(output, /0 处 three 引用/, '主入口静态闭包内不得出现 three')
})
