import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { beforeEach, describe, it } from 'node:test'
import ts from 'typescript'

type SpyFn = ((...args: any[]) => any) & { calls: any[][] }
function createSpy(): SpyFn {
  const fn = ((...args: any[]) => {
    fn.calls.push(args)
    return Promise.resolve({ success: true, data: [] })
  }) as SpyFn
  fn.calls = []
  return fn
}

const request = {
  get: createSpy(),
  post: createSpy(),
  put: createSpy(),
  del: createSpy(),
  postChat: createSpy(),
  getDown: createSpy(),
  postUpload: createSpy(),
}

const chatApiSource = readFileSync(new URL('../api/chat/index.ts', import.meta.url), 'utf8')
const chatApiExports: any = {}
const chatApiTranspiled = ts.transpileModule(chatApiSource, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText
new Function('exports', 'require', chatApiTranspiled)(chatApiExports, (name: string) => {
  if (name === '../../utils/request' || name === '@/utils/request') return request
  throw new Error(`Unexpected module: ${name}`)
})

const { archiveSession, getSessionsList, unarchiveSession } = chatApiExports

beforeEach(() => {
  request.get.calls.length = 0
  request.post.calls.length = 0
})

describe('session archive API compatibility', () => {
  it('preserves legacy positional source/kind arguments and keyword', async () => {
    await getSessionsList(3, 30, 'feishu', 'all', { keyword: ' quarter report ' })
    const url = new URL(request.get.calls[0]![0], 'https://example.test')
    assert.deepEqual(Object.fromEntries(url.searchParams), {
      page: '3', page_size: '30', source: 'feishu', kind: 'all', keyword: 'quarter report',
    })
  })
  for (const archived of ['false', 'true', 'all'] as const) {
    it(`passes archived=${archived} without losing pagination/source/keyword`, async () => {
      await getSessionsList(2, 20, 'embed:channel-a', 'all', { archived, keyword: 'annual plan' })
      const url = new URL(request.get.calls[0]![0], 'https://example.test')
      assert.equal(url.searchParams.get('archived'), archived)
      assert.equal(url.searchParams.get('source'), 'embed:channel-a')
      assert.equal(url.searchParams.get('keyword'), 'annual plan')
      assert.equal(url.searchParams.get('page'), '2')
      assert.equal(url.searchParams.get('page_size'), '20')
    })
  }
  it('keeps the default active-only backend contract when options are absent', async () => {
    await getSessionsList(1, 20)
    assert.deepEqual(request.get.calls[0], ['/api/v1/sessions?page=1&page_size=20'])
  })
  it('posts both mutations to the frozen routes', async () => {
    await archiveSession('session-a')
    await unarchiveSession('session-a')
    assert.deepEqual(request.post.calls, [
      ['/api/v1/sessions/session-a/archive', {}],
      ['/api/v1/sessions/session-a/unarchive', {}],
    ])
  })
})
