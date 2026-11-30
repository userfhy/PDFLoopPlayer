import assert from 'node:assert/strict'
import test from 'node:test'
import { decodeText, paginateText } from '../src/textDocument.ts'

void test('decodes UTF-8, UTF-16 BOMs, and GB18030', () => {
  const utf8 = new TextEncoder().encode('中文 😀')
  assert.equal(decodeText(utf8), '中文 😀')
  assert.equal(decodeText(new Uint8Array([0xef, 0xbb, 0xbf, ...utf8])), '中文 😀')
  assert.equal(decodeText(new Uint8Array([0xff, 0xfe, 0x2d, 0x4e, 0x87, 0x65])), '中文')
  assert.equal(decodeText(new Uint8Array([0xfe, 0xff, 0x4e, 0x2d, 0x65, 0x87])), '中文')
  assert.equal(decodeText(new Uint8Array([0xd6, 0xd0, 0xce, 0xc4])), '中文')
  assert.equal(decodeText(new Uint8Array([0x94, 0x39, 0xfc, 0x36])), '😀')
})

void test('rejects malformed BOM files and text with binary control characters', () => {
  assert.throws(() => decodeText(new Uint8Array([0xff, 0xfe, 0x41])))
  assert.throws(() => decodeText(new Uint8Array([0xef, 0xbb, 0xbf, 0xd6, 0xd0])))
  assert.throws(() => decodeText(new Uint8Array([0x41, 0, 0x42])))
})

void test('wraps lines and paginates without splitting grapheme clusters', () => {
  const measure = (glyph: string) => glyph === '    ' ? 4 : 1
  assert.deepEqual(paginateText('甲👩‍💻é乙\r\n\r\n\tZ\r尾\n', measure, 4, 2), [
    ['甲👩‍💻é乙', ''],
    ['    ', 'Z'],
    ['尾']
  ])
  assert.deepEqual(paginateText('甲👩‍💻é乙', measure, 2, 2), [['甲👩‍💻', 'é乙']])
  assert.deepEqual(paginateText('a\nb\n', measure, 4, 2), [['a', 'b']])
})
