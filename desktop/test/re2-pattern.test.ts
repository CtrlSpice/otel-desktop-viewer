import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { validateGoRe2Pattern } from '../src/re2-pattern.ts'

test('desktop/src/re2-pattern.ts stays identical to frontend copy', () => {
  const desktopFile = path.resolve(import.meta.dirname, '../src/re2-pattern.ts')
  const frontendFile = path.resolve(
    import.meta.dirname,
    '../../desktopexporter/internal/frontend/src/components/shared/Toolbar/re2-pattern.ts'
  )
  assert.equal(
    readFileSync(desktopFile, 'utf8').replace(/\r\n/g, '\n'),
    readFileSync(frontendFile, 'utf8').replace(/\r\n/g, '\n')
  )
})

test('validateGoRe2Pattern enforces Go regexp/syntax parity fixes', () => {
  for (const valid of [
    '(a{100}){10}',
    '(a{1,}){1000}',
    '(a{0,10}){100}b',
    '\\_',
    '\\pl',
    '{01}a',
    'a{00}',
    'a*{01}',
    '(?:a){0,02}',
    '[\\d-a]',
    '[\\w-_]',
    '[\\p{L}-_]',
    '[\\p{Han}-z]',
    '\\Qab\\E?',
    '\\Qab\\E*',
    '\\Qab\\E{0,}',
    '\\Q😀a\\E?',
  ]) {
    assert.deepEqual(validateGoRe2Pattern(valid), { ok: true }, valid)
  }

  for (const invalid of [
    '(a{100}){11}',
    '(a{32}){32}',
    '(a{2,}){501}',
    '(a{0,500}){3}b',
    '((a{100})+){11}',
    '((a{0,}){500}){3}b',
    '\\é',
    '\\π',
    '\\😀',
    '\\pſ',
    '\\Pſ',
    '\\Q\\E+a',
    '[a-\\d]',
    '[a-\\p{L}]',
    '\\Qa\\E?',
    '\\Q😀\\E?',
  ]) {
    assert.equal(validateGoRe2Pattern(invalid).ok, false, invalid)
  }
})
