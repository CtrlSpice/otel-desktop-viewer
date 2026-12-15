import { describe, expect, it } from 'vitest'
import { markdownCodeTokens } from './markdown-code-highlighting'

describe('markdownCodeTokens', () => {
  it.each([
    ['sh', 'otel-desktop-viewer query "select 1" | head -1'],
    ['bash', '# inspect traces\nfor id in a b; do echo "$id"; done'],
    ['zsh', 'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:4318"'],
    ['shell', 'curl -fsSL https://example.com/health'],
    ['console', '$ git status --short'],
    ['sql', 'WITH s AS (SELECT count(*) FROM spans) SELECT * FROM s;'],
    ['duckdb', "PRAGMA table_info('spans');"],
    [
      'postgres',
      'EXPLAIN ANALYZE SELECT trace_id FROM traces WHERE duration > 0;',
    ],
    ['postgresql', 'SELECT 1 AS ok;'],
    ['json', '{"service":"checkout-api","ok":true,"count":42}'],
    ['jsonl', '{"id":1}\n{"id":2}'],
    ['js', 'const total = items.reduce((sum, n) => sum + n, 0)'],
    ['javascript', 'export function greet(name) { return name }'],
    ['ts', 'type Verdict = { readonly passed: boolean }'],
    ['typescript', 'const count: number = 3'],
    ['py', 'def check_pool(active: int) -> bool:\n    return active < 100'],
    ['python', 'import json\nprint(json.dumps({"ok": True}))'],
    ['yaml', 'service:\n  name: checkout-api\n  replicas: 3'],
    ['yml', 'enabled: true'],
    ['go', 'func main() {\n\tfmt.Println("ready")\n}'],
    ['golang', 'type Run struct { ID string }'],
    ['diff', '--- a/file\n+++ b/file\n@@ -1 +1 @@\n-old\n+new'],
    ['patch', '-old line\n+new line'],
  ])('highlights explicit %s fence losslessly', (lang, code) => {
    const tokens = markdownCodeTokens(code, lang)
    expect(tokens.map(token => token.text).join('')).toBe(code)
    expect(tokens.some(token => token.classes !== '')).toBe(true)
  })

  it('conservatively auto-detects JSON, SQL, and shell when lang is omitted or unknown', () => {
    const jsonCode = '{"nested": {"active_clients": 100}}'
    const jsonTokens = markdownCodeTokens(jsonCode)
    expect(jsonTokens.map(t => t.text).join('')).toBe(jsonCode)
    expect(jsonTokens.some(t => t.classes !== '')).toBe(true)

    const arrayJson = '[1, 2, true]'
    expect(
      markdownCodeTokens(arrayJson, 'unknown').some(t => t.classes !== '')
    ).toBe(true)

    const sqlCode =
      'with s as (\n  select count(*) from spans\n)\nselect * from s'
    const sqlTokens = markdownCodeTokens(sqlCode)
    expect(sqlTokens.map(t => t.text).join('')).toBe(sqlCode)
    expect(sqlTokens.find(t => t.text === 'select')?.classes).not.toBe('')

    const shellCode = '$ jq ".hits" response.json'
    const shellTokens = markdownCodeTokens(shellCode)
    expect(shellTokens.map(t => t.text).join('')).toBe(shellCode)
    expect(shellTokens.some(t => t.classes !== '')).toBe(true)

    const cliCode = 'otel-desktop-viewer traces list --limit 10'
    expect(markdownCodeTokens(cliCode).some(t => t.classes !== '')).toBe(true)

    const badJson = '{ not valid json'
    expect(markdownCodeTokens(badJson)).toEqual([
      { text: badJson, classes: '' },
    ])

    const prose = 'Plain diagnostic note without a fence language.'
    expect(markdownCodeTokens(prose)).toEqual([{ text: prose, classes: '' }])
    expect(markdownCodeTokens(sqlCode, 'plaintext')).toEqual([
      { text: sqlCode, classes: '' },
    ])
  })

  it('sub-tokenizes single-line and multiline SQL strings inside shell blocks while preserving quotes and round-trip text', () => {
    const singleLine =
      'otel-desktop-viewer query "with s as ( select count(*) from spans )"'
    const singleTokens = markdownCodeTokens(singleLine, 'sh')
    expect(singleTokens.map(t => t.text).join('')).toBe(singleLine)
    const openQuote = singleTokens.find(t => t.text === '"')
    const selectTok = singleTokens.find(t => t.text === 'select')
    expect(openQuote?.classes).not.toBe('')
    expect(selectTok?.classes).not.toBe('')
    expect(selectTok?.classes).not.toBe(openQuote?.classes)

    const multiLine =
      'otel-desktop-viewer query "with s as (\r\n\tselect trace_id, count(*) from spans group by 1\r\n)"'
    const multiTokens = markdownCodeTokens(multiLine)
    expect(multiTokens.map(t => t.text).join('')).toBe(multiLine)
    const multiSelect = multiTokens.find(t => t.text === 'select')
    const multiFrom = multiTokens.find(t => t.text === 'from')
    expect(multiSelect?.classes).not.toBe('')
    expect(multiFrom?.classes).not.toBe('')
    expect(multiSelect?.classes).not.toBe(
      multiTokens.find(t => t.text === '"')?.classes
    )

    const plainMultilineString = 'echo "hello\nworld"'
    const plainTokens = markdownCodeTokens(plainMultilineString, 'bash')
    expect(plainTokens.map(t => t.text).join('')).toBe(plainMultilineString)

    expect(markdownCodeTokens('')).toEqual([])
  })
})
