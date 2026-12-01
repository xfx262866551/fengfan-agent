import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

import type * as OfficeApi from './officeCollaboration'

const storage = new Map<string, string>()
const localStorageMock = {
  getItem: (key: string) => storage.get(key) ?? null,
  setItem: (key: string, value: string) => storage.set(key, value),
  removeItem: (key: string) => storage.delete(key),
}
let fetchImpl: (url: string, init?: RequestInit) => Promise<Response>
let api: typeof OfficeApi

function loadApi() {
  const source = readFileSync(new URL('./officeCollaboration.ts', import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const exports: Partial<typeof OfficeApi> = {}
  runInNewContext(compiled, {
    exports,
    localStorage: localStorageMock,
    fetch: (url: string, init?: RequestInit) => fetchImpl(url, init),
    require(name: string) {
      if (name === '@/utils/request') {
        return {
          get: () => { throw new Error('Unexpected GET') },
          post: () => { throw new Error('Unexpected POST') },
        }
      }
      if (name === '@/utils/api-base') return { getApiBaseUrl: () => '/prefix' }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  return exports as typeof OfficeApi
}

before(() => {
  api = loadApi()
  fetchImpl = async () => new Response('')
})

after(() => {
  storage.clear()
})

test('directive export sends Bearer and tenant headers and returns the response Blob', async () => {
  storage.set('weknora_token', 'test-token')
  storage.set('weknora_selected_tenant_id', '9')
  let request: { url: string; init?: RequestInit } | undefined
  fetchImpl = async (url, init) => {
    request = { url, init }
    return new Response('id,title\n1,Example', {
      status: 200,
      headers: { 'Content-Type': 'text/csv' },
    })
  }

  const blob = await api.exportDirectivesBlob(7, 'csv', {
    target_user_id: 'user/1',
    status: 'replied',
    limit: 200,
    offset: 20,
  })

  assert.equal(request?.url, '/prefix/api/v1/tenants/7/directives/export?target_user_id=user%2F1&status=replied&format=csv')
  const headers = request?.init?.headers as Record<string, string>
  assert.equal(headers.Authorization, 'Bearer test-token')
  assert.equal(headers['X-Tenant-ID'], '9')
  assert.equal(headers.Accept, 'text/csv')
  assert.equal(await blob.text(), 'id,title\n1,Example')
})

test('directive export falls back to the path tenant and preserves JSONL format', async () => {
  storage.set('weknora_token', 'test-token')
  storage.delete('weknora_selected_tenant_id')
  let request: { url: string; init?: RequestInit } | undefined
  fetchImpl = async (url, init) => {
    request = { url, init }
    return new Response('{"id":"1"}\n', {
      status: 200,
      headers: { 'Content-Type': 'application/x-ndjson' },
    })
  }

  await api.exportDirectivesBlob(11, 'jsonl')
  assert.equal(request?.url, '/prefix/api/v1/tenants/11/directives/export?format=jsonl')
  assert.equal((request?.init?.headers as Record<string, string>)['X-Tenant-ID'], '11')
})

test('directive export rejects non-2xx responses with status and server detail', async () => {
  storage.set('weknora_token', 'test-token')
  fetchImpl = async () => new Response(JSON.stringify({ error: { message: 'forbidden' } }), {
    status: 403,
    statusText: 'Forbidden',
  })

  await assert.rejects(
    api.exportDirectivesBlob(7, 'csv'),
    /Directive export failed \(HTTP 403 Forbidden\): forbidden/,
  )
})

test('directive export fails before fetching when authentication is missing', async () => {
  storage.delete('weknora_token')
  let called = false
  fetchImpl = async () => {
    called = true
    return new Response('')
  }

  await assert.rejects(api.exportDirectivesBlob(7, 'csv'), /requires authentication/)
  assert.equal(called, false)
})

test('reply gating allows only sent, delivered, or read directives', () => {
  assert.equal(api.canReplyToDirective({ status: 'sent' }), true)
  assert.equal(api.canReplyToDirective({ status: 'delivered' }), true)
  assert.equal(api.canReplyToDirective({ status: 'read' }), true)
  assert.equal(api.canReplyToDirective({ status: 'replied' }), false)
  assert.equal(api.canReplyToDirective({ status: 'completed' }), false)
  assert.equal(api.MAX_BATCH_DIRECTIVE_TARGETS, 20)
})
