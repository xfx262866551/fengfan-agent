import assert from 'node:assert/strict'
import test from 'node:test'

// 任务182/A93②④：WebGL 不可用 / 初始化异常时**必须无损降级**，不能白屏。
//
// 这里不真的跑 WebGL（Node 里没有），而是用最小桩件模拟三种故障：
//   1. getContext 返回 null（典型：显卡被禁用 / 远程桌面 / 无加速）；
//   2. getContext 抛异常（典型：驱动崩溃）；
//   3. 有上下文但只实现了 getExtension（正常路径）。
// 断言的是**降级决策**：isWebGLAvailable 返回 false，且探测不占用 context 名额。

type ContextResult = { getExtension(name: string): unknown } | null

/** 把 document 桩成只实现 canvas 探测所需的最小面。 */
function installDocumentStub(getContextImpl: (type: string) => ContextResult): () => void {
  const previous = globalThis.document
  // 被测代码只用到 createElement('canvas').getContext(...) 与 documentElement.style，
  // 所以这里用 as unknown as Document 把最小桩件塞进全局。
  const stub = {
    createElement(tag: string) {
      if (tag !== 'canvas') throw new Error(`unexpected element: ${tag}`)
      return {
        width: 0,
        height: 0,
        getContext: getContextImpl,
      }
    },
    documentElement: { style: {} },
  }
  globalThis.document = stub as unknown as Document
  return () => {
    if (previous === undefined) {
      delete (globalThis as { document?: Document }).document
    } else {
      globalThis.document = previous
    }
  }
}

/** 从被测模块拿 isWebGLAvailable。 */
async function loadProbe() {
  // OfficeScene 顶层 import 了 three；three 的模块体不碰 GL 上下文，
  // 所以 Node 里可以安全导入，只是没法真正创建 renderer。
  const mod = await import('../../components/office3d/OfficeScene.ts')
  return mod.isWebGLAvailable
}

test('WebGL 探测：getContext 返回 null → 判定不可用（降级到 2D）', async () => {
  const restore = installDocumentStub(() => null)
  try {
    const isWebGLAvailable = await loadProbe()
    assert.equal(isWebGLAvailable(), false, '拿不到上下文必须判为不可用')
  } finally {
    restore()
  }
})

test('WebGL 探测：getContext 抛异常 → 判定不可用而不是让异常冒泡', async () => {
  const restore = installDocumentStub(() => {
    throw new Error('driver crashed')
  })
  try {
    const isWebGLAvailable = await loadProbe()
    // 探测必须自己吞掉异常并返回 false，否则视图层会白屏。
    assert.doesNotThrow(() => isWebGLAvailable())
    assert.equal(isWebGLAvailable(), false)
  } finally {
    restore()
  }
})

test('WebGL 探测：有上下文 → 判定可用，并主动释放 context 不占名额', async () => {
  let loseCalled = false
  const fakeContext = {
    getExtension(name: string) {
      if (name === 'WEBGL_lose_context') {
        return {
          loseContext() {
            loseCalled = true
          },
        }
      }
      return null
    },
  }
  const restore = installDocumentStub(() => fakeContext)
  try {
    const isWebGLAvailable = await loadProbe()
    assert.equal(isWebGLAvailable(), true)
    assert.equal(loseCalled, true, '探测完必须 loseContext，否则会占满浏览器 16 个 context 名额')
  } finally {
    restore()
  }
})

test('CSS 变量色解析：普通色值原样返回，token 解析失败回落中性灰', async () => {
  const { resolveCssVarColor } = await import('../../components/office3d/OfficeScene.ts')
  assert.equal(resolveCssVarColor('#123456'), '#123456', '非 var() 值必须原样返回')
  // Node 环境没有 getComputedStyle：应回落到安全色而不是抛错。
  assert.equal(resolveCssVarColor('var(--td-success-color)'), '#8b96a0')
})
