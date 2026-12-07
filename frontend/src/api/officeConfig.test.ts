import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

import type * as OfficeConfigApi from './officeConfig'

type Call = { method: string; url: string; body: unknown; config?: unknown }
let calls: Call[] = []
let fetchImpl: (url: string, init?: RequestInit) => Promise<Response>
let refreshTokenImpl: (() => Promise<string>) | undefined
const storage = new Map<string, string>()
let api: typeof OfficeConfigApi

function loadApi() {
  const source = readFileSync(new URL('./officeConfig.ts', import.meta.url), 'utf8')
  const compiled = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  const exports: Partial<typeof OfficeConfigApi> = {}
  const request = (method: string) => (url: string, body: unknown, config?: unknown) => {
    calls.push(config !== undefined ? { method, url, body, config } : { method, url, body })
    return Promise.resolve({ success: true, data: body })
  }
  runInNewContext(compiled, {
    exports,
    FormData,
    URLSearchParams,
    localStorage: {
      getItem: (key: string) => storage.get(key) ?? null,
      setItem: (key: string, value: string) => storage.set(key, value),
    },
    fetch: (url: string, init?: RequestInit) => fetchImpl(url, init),
    require(name: string) {
      if (name === '@/utils/request') {
        return {
          get: request('GET'),
          put: request('PUT'),
          patch: request('PATCH'),
          postUpload: request('UPLOAD'),
          refreshAccessTokenShared: () => (refreshTokenImpl ? refreshTokenImpl() : Promise.reject(new Error('no refresh'))),
        }
      }
      if (name === '@/utils/api-base') return { getApiBaseUrl: () => '/prefix' }
      throw new Error(`Unexpected import: ${name}`)
    },
  })
  return exports as typeof OfficeConfigApi
}

before(() => {
  api = loadApi()
  fetchImpl = async () => new Response('')
})

beforeEach(() => {
  calls = []
})

after(() => {
  calls = []
  storage.clear()
})

test('department PATCH preserves the complete space configuration', async () => {
  const input = {
    name: '研发部', office_config: { zone_color: '#12abEF', floor_no: 20, sort_order: 3, zone_style: 'glass' },
  }
  await api.updateOfficeDepartment(7, 12, input)
  assert.deepEqual(calls, [{
    method: 'PATCH', url: '/api/v1/tenants/7/departments/12', body: input,
  }])
})

test('member profile PATCH escapes user ids and sends only profile fields', async () => {
  await api.updateOfficeMemberProfile(7, 'user/1', {
    job_title: '工程师', job_category: 'engineering', seat_index: 0,
  })
  assert.deepEqual(calls[0], {
    method: 'PATCH',
    url: '/api/v1/tenants/7/members/user%2F1/profile',
    body: { job_title: '工程师', job_category: 'engineering', seat_index: 0 },
  })
})

test('brand GET/PUT and multipart logo upload use tenant-scoped endpoints', async () => {
  const brand = { name: '风帆', slogan: '知识协同', accent_color: '#123456', theme_preset: 'modern_blue' as const }
  await api.getOfficeBrand(7)
  await api.updateOfficeBrand(7, brand)
  const form = new FormData()
  form.append('file', new Blob(['not-a-real-image'], { type: 'image/png' }), 'logo.png')
  await api.uploadOfficeLogo(7, form as unknown as File)
  assert.deepEqual(calls.map((c) => [c.method, c.url]), [
    ['GET', '/api/v1/tenants/7/office/brand'],
    ['PUT', '/api/v1/tenants/7/office/brand'],
    ['UPLOAD', '/api/v1/tenants/7/office/brand/logo'],
  ])
  assert.deepEqual(calls[1]?.body, brand)
  assert.equal(calls[2]?.body instanceof FormData, true)
})

test('AI-seat GET/PUT carries the selected department and explicit id lists', async () => {
  await api.getOfficeAISeats(7, 12)
  await api.updateOfficeAISeats(7, 12, { agent_ids: ['a'], automation_ids: ['b'] })
  await api.getOfficeAISeats(12)
  assert.deepEqual(calls.map((c) => c.url), [
    '/api/v1/tenants/7/office/ai-seats?dept_tenant_id=12',
    '/api/v1/tenants/7/office/ai-seats?dept_tenant_id=12',
    '/api/v1/tenants/12/office/ai-seats',
  ])
  assert.deepEqual(calls[1]?.body, { agent_ids: ['a'], automation_ids: ['b'] })
})

test('authenticated logo fetch adds Bearer and tenant headers and returns a Blob', async () => {
  storage.set('weknora_token', 'test-token')
  storage.set('weknora_selected_tenant_id', '7')
  let request: { url: string; init?: RequestInit } | undefined
  fetchImpl = async (url, init) => {
    request = { url, init }
    return new Response('png-bytes', { headers: { 'Content-Type': 'image/png' } })
  }
  const blob = await api.fetchOfficeLogoBlob(7, '/api/v1/tenants/7/office/brand/logo/file-1')
  assert.equal(request?.url, '/prefix/api/v1/tenants/7/office/brand/logo/file-1')
  const headers = request?.init?.headers as Record<string, string>
  assert.equal(headers.Authorization, 'Bearer test-token')
  assert.equal(headers['X-Tenant-ID'], '7')
  assert.equal(await blob.text(), 'png-bytes')
})

test('logo fetch rejects unauthenticated and non-2xx responses', async () => {
  storage.delete('weknora_token')
  await assert.rejects(api.fetchOfficeLogoBlob(7, '/api/v1/tenants/7/office/brand/logo/x'), /authentication/)
  storage.set('weknora_token', 'test-token')
  fetchImpl = async () => new Response('forbidden', { status: 403 })
  await assert.rejects(api.fetchOfficeLogoBlob(7, '/api/v1/tenants/7/office/brand/logo/x'), /HTTP 403/)
})
