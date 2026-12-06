import assert from 'node:assert/strict'
import test from 'node:test'

import {
  assertReadableProjectPath,
  assertWritableProjectPath,
  createInMemoryDirectoryHandle,
  createProjectFolder,
  deleteProjectEntry,
  editProjectFile,
  isSensitiveCredentialProjectPath,
  listProjectEntries,
  normalizeRelativeProjectPath,
  readProjectFileSlice,
  searchProjectText,
  shouldSkipImportedRelativePath,
  writeProjectFile,
} from './localProjectFs.ts'

test('相对路径防越界守卫：拦截 ..、绝对路径、Windows 盘符与 .git 篡改', () => {
  assert.equal(normalizeRelativeProjectPath('./src\\utils/app.ts'), 'src/utils/app.ts')
  assert.equal(normalizeRelativeProjectPath('', true), '')
  assert.equal(shouldSkipImportedRelativePath('my-app/node_modules/pkg/index.js'), true)
  assert.equal(shouldSkipImportedRelativePath('my-app/src/index.ts'), false)
  for (const forbidden of ['../secret.env', 'src/../../etc/passwd', '/etc/hosts', 'E:\\My_Agent\\a.txt']) {
    assert.throws(() => normalizeRelativeProjectPath(forbidden))
  }
  for (const gitBypass of ['.git/config', '.GIT/hooks/pre-commit', 'sub/.GiT/HEAD']) {
    assert.throws(() => assertReadableProjectPath(gitBypass))
    assert.throws(() => assertWritableProjectPath(gitBypass))
  }
  assert.throws(() => assertWritableProjectPath('.vscode/tasks.json'))
  assert.equal(isSensitiveCredentialProjectPath('.env'), true)
  assert.equal(isSensitiveCredentialProjectPath('config/.env.production'), true)
  assert.equal(isSensitiveCredentialProjectPath('keys/server.pem'), true)
  assert.equal(isSensitiveCredentialProjectPath('src/main.ts'), false)
})

test('本地项目文件夹完整增删查改（Create / List / Read / Search / Edit / Delete）闭环', async () => {
  const root = createInMemoryDirectoryHandle('fengfan-local-app')

  await createProjectFolder(root, 'docs')
  await writeProjectFile(root, 'docs/plan.md', '# 项目计划\n第一阶段：初始化\n第二阶段：验收\n')
  await writeProjectFile(root, 'src/main.ts', 'export const version = "1.0.0"\n')

  const entries = await listProjectEntries(root, '', true)
  assert.deepEqual(
    entries.map((e) => `${e.kind}:${e.path}`),
    ['directory:docs', 'file:docs/plan.md', 'directory:src', 'file:src/main.ts'],
  )

  const slice = await readProjectFileSlice(root, 'docs/plan.md', 1, 2)
  assert.match(slice, /1: # 项目计划/)
  assert.match(slice, /2: 第一阶段：初始化/)

  const searchOut = await searchProjectText(root, 'version')
  assert.match(searchOut, /src\/main\.ts:1:/)

  await editProjectFile(root, 'src/main.ts', '"1.0.0"', '"2.0.0"')
  const afterEdit = await readProjectFileSlice(root, 'src/main.ts', 1, 5)
  assert.match(afterEdit, /"2\.0\.0"/)

  await deleteProjectEntry(root, 'docs/plan.md')
  const afterDelete = await listProjectEntries(root, 'docs', false)
  assert.equal(afterDelete.length, 0)
})
