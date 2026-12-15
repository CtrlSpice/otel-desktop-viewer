import { jsonLanguage } from '@codemirror/lang-json'
import { type Language, StreamLanguage } from '@codemirror/language'
import { diff } from '@codemirror/legacy-modes/mode/diff'
import { go } from '@codemirror/legacy-modes/mode/go'
import {
  javascript,
  typescript,
} from '@codemirror/legacy-modes/mode/javascript'
import { python } from '@codemirror/legacy-modes/mode/python'
import { pgSQL } from '@codemirror/legacy-modes/mode/sql'
import { yaml } from '@codemirror/legacy-modes/mode/yaml'
import { highlightTree } from '@lezer/highlight'
import { editorHighlightStyle } from './editor-highlighting'
import { shellLanguage } from './shell-highlighting'

export type MarkdownCodeToken = {
  readonly text: string
  readonly classes: string
}

type MarkdownCodeKind =
  | 'shell'
  | 'sql'
  | 'json'
  | 'javascript'
  | 'typescript'
  | 'python'
  | 'yaml'
  | 'go'
  | 'diff'
  | 'plain'

const sqlLanguage = StreamLanguage.define(pgSQL)
const jsLanguage = StreamLanguage.define(javascript)
const tsLanguage = StreamLanguage.define(typescript)
const pyLanguage = StreamLanguage.define(python)
const yamlLanguage = StreamLanguage.define(yaml)
const goLanguage = StreamLanguage.define(go)
const diffLanguage = StreamLanguage.define(diff)

const LANG_ALIASES = {
  sh: 'shell',
  bash: 'shell',
  zsh: 'shell',
  shell: 'shell',
  console: 'shell',
  shellsession: 'shell',
  sql: 'sql',
  duckdb: 'sql',
  postgres: 'sql',
  postgresql: 'sql',
  json: 'json',
  jsonl: 'json',
  ndjson: 'json',
  js: 'javascript',
  javascript: 'javascript',
  ts: 'typescript',
  typescript: 'typescript',
  py: 'python',
  python: 'python',
  yaml: 'yaml',
  yml: 'yaml',
  go: 'go',
  golang: 'go',
  diff: 'diff',
  patch: 'diff',
  txt: 'plain',
  text: 'plain',
  plain: 'plain',
  plaintext: 'plain',
} as const satisfies Record<string, MarkdownCodeKind>

const LANG_ALIAS_MAP: ReadonlyMap<string, MarkdownCodeKind> = new Map(
  Object.entries(LANG_ALIASES)
)

const LANGUAGES: Record<Exclude<MarkdownCodeKind, 'plain'>, Language> = {
  shell: shellLanguage,
  sql: sqlLanguage,
  json: jsonLanguage,
  javascript: jsLanguage,
  typescript: tsLanguage,
  python: pyLanguage,
  yaml: yamlLanguage,
  go: goLanguage,
  diff: diffLanguage,
}

const LEADING_SQL_RE =
  /^(?:with|select|insert|update|delete|create|alter|drop|explain|pragma|describe|show|from)\b/i

const LEADING_SHELL_RE =
  /^(?:\$\s|(?:otel-desktop-viewer|curl|jq|docker|git|make|npm|go)[ \t])/

const EMBEDDED_SQL_START_RE = /^(?:with|select|explain|pragma)\b/i

function detectCodeKind(code: string): MarkdownCodeKind {
  const fullTrimmed = code.trim()
  if (fullTrimmed.startsWith('{') || fullTrimmed.startsWith('[')) {
    try {
      JSON.parse(fullTrimmed)
      return 'json'
    } catch {
      // Not valid JSON; avoid guessing JSON highlighting on arbitrary braces.
    }
  }
  const leading = code.trimStart()
  if (LEADING_SQL_RE.test(leading)) return 'sql'
  if (LEADING_SHELL_RE.test(leading)) return 'shell'
  return 'plain'
}

function resolveCodeKind(code: string, lang?: string): MarkdownCodeKind {
  const info = lang?.trim().toLowerCase().split(/\s+/)[0] ?? ''
  if (info) {
    const alias = LANG_ALIAS_MAP.get(info)
    if (alias) return alias
  }
  return detectCodeKind(code)
}

function highlightWithLanguage(
  language: Language,
  text: string
): MarkdownCodeToken[] {
  const tokens: MarkdownCodeToken[] = []
  let position = 0
  highlightTree(
    language.parser.parse(text),
    editorHighlightStyle,
    (from, to, classes) => {
      if (from > position) {
        tokens.push({ text: text.slice(position, from), classes: '' })
      }
      tokens.push({ text: text.slice(from, to), classes })
      position = to
    }
  )
  if (position < text.length) {
    tokens.push({ text: text.slice(position), classes: '' })
  }
  return tokens
}

function endsWithUnescapedQuote(text: string, quote: string): boolean {
  if (!text.endsWith(quote)) return false
  let backslashes = 0
  for (let i = text.length - 2; i >= 0 && text[i] === '\\'; i--) {
    backslashes++
  }
  return backslashes % 2 === 0
}

function shouldHighlightEmbeddedSql(inner: string): boolean {
  const leading = inner.trimStart()
  if (EMBEDDED_SQL_START_RE.test(leading)) {
    return (
      leading.length > 0 &&
      /^(?:with|select|explain|pragma)(?:\s|$)/i.test(leading)
    )
  }
  return (
    inner.includes('\n') &&
    /\b(?:select|with)\b[\s\S]*\b(?:from|where)\b/i.test(inner)
  )
}

function expandShellQuotedSql(
  tokens: MarkdownCodeToken[]
): MarkdownCodeToken[] {
  const out: MarkdownCodeToken[] = []
  let idx = 0

  while (idx < tokens.length) {
    const token = tokens[idx]!
    const quote = token.text[0]
    if (
      token.classes !== '' &&
      (quote === '"' || quote === "'") &&
      token.text.length >= 1
    ) {
      let endIdx = -1
      if (token.text.length >= 2 && endsWithUnescapedQuote(token.text, quote)) {
        endIdx = idx
      } else {
        for (let j = idx + 1; j < tokens.length; j++) {
          const next = tokens[j]!
          if (next.classes === '' && /^[\r\n\s]+$/.test(next.text)) {
            continue
          }
          if (next.classes !== token.classes) {
            break
          }
          if (endsWithUnescapedQuote(next.text, quote)) {
            endIdx = j
            break
          }
        }
      }

      if (endIdx >= idx) {
        const quoted = tokens
          .slice(idx, endIdx + 1)
          .map(item => item.text)
          .join('')
        const inner = quoted.slice(1, -1)
        if (inner.length > 0 && shouldHighlightEmbeddedSql(inner)) {
          out.push({ text: quote, classes: token.classes })
          out.push(...highlightWithLanguage(sqlLanguage, inner))
          out.push({ text: quote, classes: token.classes })
          idx = endIdx + 1
          continue
        }
      }
    }

    out.push(token)
    idx++
  }

  return out
}

/** Losslessly tokenize Markdown fenced code with shared Madoromi syntax classes. */
export function markdownCodeTokens(
  code: string,
  lang?: string
): MarkdownCodeToken[] {
  if (code.length === 0) return []
  const kind = resolveCodeKind(code, lang)
  if (kind === 'plain') {
    return [{ text: code, classes: '' }]
  }
  const tokens = highlightWithLanguage(LANGUAGES[kind], code)
  return kind === 'shell' ? expandShellQuotedSql(tokens) : tokens
}
