import test from 'node:test'
import assert from 'node:assert/strict'
import { buildCsv } from './operationsCsv.ts'

test('buildCsv neutralizes Excel/WPS formula injection prefixes', () => {
  const csv = buildCsv(
    ['Employee', 'Department', 'Calls'],
    [
      ['=SUM(A1)', '+1+1', 10],
      ['-2+3', '@cmd|calc', 5],
      ['\t=1', '\r=1', 2],
      ['  =IMPORTXML()', '张三, 李四', 1],
    ],
  )

  assert.ok(csv.startsWith('\uFEFF'), 'keeps UTF-8 BOM')
  const body = csv.slice(1).split('\r\n')
  assert.equal(body.length, 5)
  assert.equal(body[1], `'=SUM(A1),'+1+1,10`)
  assert.equal(body[2], `'-2+3,'@cmd|calc,5`)
  assert.equal(body[3], `"\'\t=1","\'\r=1",2`)
  assert.equal(body[4], `'  =IMPORTXML(),"张三, 李四",1`)
})

test('buildCsv keeps normal numeric and text cells unchanged', () => {
  const csv = buildCsv(['Name', 'Cost'], [['Alice', '0.1250'], ['李四', 42]])
  const body = csv.slice(1).split('\r\n')
  assert.equal(body[1], 'Alice,0.1250')
  assert.equal(body[2], '李四,42')
})
