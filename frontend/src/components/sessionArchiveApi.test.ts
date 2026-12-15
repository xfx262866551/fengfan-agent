import { beforeEach, describe, expect, it, vi } from 'vitest'
import { archiveSession, getSessionsList, unarchiveSession } from '@/api/chat/index'

const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => request)
beforeEach(() => vi.clearAllMocks())

describe('session archive API compatibility', () => {
  it('preserves legacy positional source/kind arguments and keyword', async () => {
    await getSessionsList(3, 30, 'feishu', 'all', { keyword: ' quarter report ' })
    const url = new URL(request.get.mock.calls[0][0], 'https://example.test')
    expect(Object.fromEntries(url.searchParams)).toEqual({
      page: '3', page_size: '30', source: 'feishu', kind: 'all', keyword: 'quarter report',
    })
  })
  it.each(['false', 'true', 'all'] as const)('passes archived=%s without losing pagination/source/keyword', async archived => {
    await getSessionsList(2, 20, 'embed:channel-a', 'all', { archived, keyword: 'annual plan' })
    const url = new URL(request.get.mock.calls[0][0], 'https://example.test')
    expect(url.searchParams.get('archived')).toBe(archived)
    expect(url.searchParams.get('source')).toBe('embed:channel-a')
    expect(url.searchParams.get('keyword')).toBe('annual plan')
    expect(url.searchParams.get('page')).toBe('2')
    expect(url.searchParams.get('page_size')).toBe('20')
  })
  it('keeps the default active-only backend contract when options are absent', async () => {
    await getSessionsList(1, 20)
    expect(request.get).toHaveBeenCalledWith('/api/v1/sessions?page=1&page_size=20')
  })
  it('posts both mutations to the frozen routes', async () => {
    await archiveSession('session-a')
    await unarchiveSession('session-a')
    expect(request.post.mock.calls).toEqual([
      ['/api/v1/sessions/session-a/archive', {}], ['/api/v1/sessions/session-a/unarchive', {}],
    ])
  })
})
