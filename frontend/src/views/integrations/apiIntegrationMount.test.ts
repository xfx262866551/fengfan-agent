import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const source = readFileSync(join(here, 'ApiIntegrationSettings.vue'), 'utf-8')

test('ApiIntegrationSettings starts load() immediately on mount without waiting for Wails polling', () => {
  const mountMatch = source.match(/onMounted\(\s*(?:async\s*)?\(\)\s*=>\s*\{([\s\S]*?)\n\}\)/)
  assert.ok(mountMatch, 'expected onMounted hook in ApiIntegrationSettings.vue')
  const mountBody = mountMatch[1]

  assert.match(mountBody, /\bload\(\)/, 'onMounted must invoke load()')
  assert.doesNotMatch(
    mountBody,
    /await\s+(?:tryLoadWailsApiBaseURL|loadDesktopApiPrefs)\s*\(/,
    'onMounted must not block load() by awaiting Wails detection or desktop prefs',
  )

  const loadPos = mountBody.indexOf('load()')
  const wailsPos = mountBody.indexOf('tryLoadWailsApiBaseURL')
  assert.ok(loadPos >= 0 && (wailsPos === -1 || loadPos < wailsPos), 'load() should start before background Wails probing')
})

test('ApiIntegrationSettings guards background Wails polling on unmount', () => {
  assert.match(source, /\blet\s+unmounted\s*=\s*false\b/, 'expected unmounted flag declaration')

  const wailsFnMatch = source.match(/async function tryLoadWailsApiBaseURL\(\)\s*\{([\s\S]*?)\n\}/)
  assert.ok(wailsFnMatch, 'expected tryLoadWailsApiBaseURL function')
  assert.match(wailsFnMatch[1], /if\s*\(\s*unmounted\s*\)\s*return/, 'tryLoadWailsApiBaseURL must bail out when unmounted')

  const unmountMatch = source.match(/onBeforeUnmount\(([\s\S]*?)\)\s*(?:\n|<\/script>)/)
  assert.ok(unmountMatch, 'expected onBeforeUnmount hook')
  assert.match(unmountMatch[1], /unmounted\s*=\s*true/, 'onBeforeUnmount must set unmounted = true')
})
