/**
 * 任务182/A93 构建产物校验：three 只存在于 /platform/office 的异步 chunk。
 *
 * 这条检查是 A93①「主对话首屏零引入」的**机器可验**形式，不靠肉眼。
 * 判定逻辑：
 *   1. 从 dist/index.html 解析 <script type="module"> 的入口文件；
 *   2. 从该入口出发，沿 **静态 import**（import ... from / export ... from）
 *      做闭包遍历 —— 动态 import() 不算，那才是懒加载边界；
 *   3. 闭包内任何文件出现 three 的特征串或文件名命中 vendor-three 即失败。
 *
 * 另外独立核验：登录页与对话页的 chunk 也不得静态依赖 three。
 *
 * 用法：node scripts/assert-three-lazy.mjs [distDir]
 */
import { readFileSync, existsSync, readdirSync } from 'node:fs'
import { join, resolve, dirname, basename } from 'node:path'
import { fileURLToPath } from 'node:url'

const repoFrontend = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const distDir = resolve(process.argv[2] || join(repoFrontend, 'dist'))

/** three 的判定特征：包内标识与 engine 版本身份串。 */
const THREE_SIGNATURES = [
  /THREE\.WebGLRenderer/,
  /THREE_REVISION/,
  /three\.module\.js/,
  /from"three"/,
  /"three"\s*:\s*"0\./,
]

/** 静态 import/export 语句里的相对路径（动态 import() 刻意不匹配）。 */
const STATIC_IMPORT_RE = /(?:^|[\s;}])(?:import|export)\s*(?:[\s\w{},*$]*)\s*from\s*["']([^"']+)["']/g
const BARE_IMPORT_RE = /(?:^|[\s;}])import\s*["']([^"']+)["']/g

function fail(message) {
  console.error(`✗ ${message}`)
  process.exitCode = 1
}

function ok(message) {
  console.log(`✓ ${message}`)
}

/** 把 HTML 里的入口 script 找出来。 */
function entryScripts(html) {
  const entries = []
  const re = /<script[^>]*type=["']module["'][^>]*src=["']([^"']+)["'][^>]*>/g
  let match
  while ((match = re.exec(html)) !== null) entries.push(match[1])
  return entries
}

/** 把相对 import 解析成 dist 内的绝对路径；解析不到的返回 null。 */
function resolveDistPath(fromFile, spec, assetsByName) {
  if (!spec.startsWith('.') && !spec.startsWith('/')) {
    // 裸包名不该出现在构建产物里（已被打包），出现说明拆包异常。
    return null
  }
  if (spec.startsWith('/')) {
    const trimmed = spec.replace(/^\/+/, '')
    const candidate = join(distDir, trimmed)
    return existsSync(candidate) ? candidate : assetsByName.get(basename(trimmed)) ?? null
  }
  const candidate = resolve(dirname(fromFile), spec)
  if (existsSync(candidate)) return candidate
  const byName = assetsByName.get(basename(spec))
  return byName ?? null
}

/** 静态 import 闭包（动态 import() 是懒加载边界，不进闭包）。 */
function staticClosure(entryFiles, assetsByName) {
  const visited = new Set()
  const queue = [...entryFiles]
  while (queue.length) {
    const file = queue.pop()
    if (!file || visited.has(file)) continue
    if (!file.endsWith('.js') && !file.endsWith('.mjs')) {
      visited.add(file)
      continue
    }
    if (!existsSync(file)) continue
    visited.add(file)
    const code = readFileSync(file, 'utf8')
    for (const re of [STATIC_IMPORT_RE, BARE_IMPORT_RE]) {
      re.lastIndex = 0
      let match
      while ((match = re.exec(code)) !== null) {
        const resolvedPath = resolveDistPath(file, match[1], assetsByName)
        if (resolvedPath && !visited.has(resolvedPath)) queue.push(resolvedPath)
      }
    }
  }
  return visited
}

function containsThree(file) {
  if (basename(file).startsWith('vendor-three')) return true
  if (!file.endsWith('.js') && !file.endsWith('.mjs')) return false
  const code = readFileSync(file, 'utf8')
  return THREE_SIGNATURES.some((re) => re.test(code))
}

if (!existsSync(distDir)) {
  fail(`dist 目录不存在：${distDir}（先跑 npm run build）`)
  process.exit(1)
}

const assetsDir = join(distDir, 'assets')
const assetsByName = new Map()
if (existsSync(assetsDir)) {
  for (const name of readdirSync(assetsDir)) assetsByName.set(name, join(assetsDir, name))
}

// ---- 1) 主入口闭包里不得有 three ----
const indexHtml = join(distDir, 'index.html')
if (!existsSync(indexHtml)) {
  fail('dist/index.html 不存在')
  process.exit(1)
}
const entries = entryScripts(readFileSync(indexHtml, 'utf8')).map((src) =>
  join(distDir, src.replace(/^\/+/, '')),
)
if (!entries.length) {
  fail('index.html 里没有找到 module 入口脚本')
  process.exit(1)
}

const mainClosure = staticClosure(entries, assetsByName)
const leaked = [...mainClosure].filter(containsThree)
if (leaked.length) {
  fail(
    `主入口静态依赖里出现 three：\n${leaked.map((f) => `    ${f}`).join('\n')}`,
  )
} else {
  ok(`主入口静态闭包 ${mainClosure.size} 个文件，0 处 three 引用`)
}

// ---- 2) 登录页与对话首屏 chunk 也不得静态依赖 three ----
const CHAT_AND_LOGIN = [/^Login-/, /^AgentStreamDisplay-/, /^EmbedChatCore-/, /^main-/]
for (const [name, path] of assetsByName) {
  if (!CHAT_AND_LOGIN.some((re) => re.test(name))) continue
  const closure = staticClosure([path], assetsByName)
  const hits = [...closure].filter(containsThree)
  if (hits.length) {
    fail(`${name} 静态依赖里出现 three：\n${hits.map((f) => `    ${f}`).join('\n')}`)
  }
}
ok('登录页与对话首屏 chunk 均无 three 静态依赖')

// ---- 3) three 必须确实落在一个异步 chunk 里 ----
const threeChunks = [...assetsByName.keys()].filter((name) => name.startsWith('vendor-three'))
if (!threeChunks.length) {
  fail('没有找到独立的 vendor-three chunk：分包配置可能失效或 three 未被使用')
} else {
  ok(`three 独立 chunk：${threeChunks.join(', ')}`)
}

// ---- 4) 入口 HTML 不得预加载 vendor-three（preload 会抵消懒加载） ----
const html = readFileSync(indexHtml, 'utf8')
if (/vendor-three/.test(html)) {
  fail('index.html 里出现了 vendor-three（modulepreload 预取会让 3D 包进首屏）')
} else {
  ok('index.html 未预加载 vendor-three')
}

if (process.exitCode) {
  console.error('\n构建产物校验失败：three 未完全隔离在 /platform/office 的异步 chunk 中。')
} else {
  console.log('\n构建产物校验通过：three 严格懒加载，主入口/登录/对话首屏零引入。')
}
