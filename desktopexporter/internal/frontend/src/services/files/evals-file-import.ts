import { TokenType } from '@streamparser/json'
import { isErrorReply, isReply, scanJSONFile } from './json-file'
import type { ImportPlan } from './otlp-file'

export type DroppedFolderFile = {
  readonly relativePath: string
  readonly file: File
}

export type DroppedFolder = {
  readonly name: string
  readonly files: readonly DroppedFolderFile[]
}

export interface DroppedEntrySnapshot {
  readonly directoryEntries: FileSystemDirectoryEntry[]
  readonly fileEntries: FileSystemFileEntry[]
}

export interface ResolvedDroppedSelection {
  readonly files: File[]
  readonly folders: DroppedFolder[]
}

const EVAL_BINARY_EXTENSIONS = [
  '.eval',
  '.parquet',
  '.db',
  '.sqlite',
  '.sqlite3',
] as const

const OTLP_WRAPPER_KEYS = new Set([
  'resourceSpans',
  'resourceLogs',
  'resourceMetrics',
  'resourceProfiles',
])

const EVAL_JSON_KEYS = new Set([
  'evalId',
  'eval',
  'gradingResult',
  'namedScores',
  'task_name',
  'trajectory_id',
  'schema_version',
  'verifier_result',
  'agent_result',
  'evaluation',
  'experiment',
  'cases',
  'results',
  'rows',
  'data',
  'summary_grades',
  'input',
  'prompt',
  'question',
  'messages',
  'query',
  'output',
  'completion',
  'answer',
  'prediction',
  'target',
  'expected',
  'ground_truth',
  'score',
  'scores',
  'grades',
  'passed',
])

const SQLITE_MAGIC = 'SQLite format 3\0'
const INVALID_OTLP_WRAPPER_PREFIX = 'Invalid OTLP wrapper: '

interface EvalImportReply {
  readonly format: string
  readonly experiments: number
  readonly writtenRecords: number
  readonly writtenResults: number
  readonly skippedUnchanged: number
  readonly rejectedResults: number
  readonly issues?: readonly string[]
}

function isString(value: unknown): value is string {
  return typeof value === 'string'
}

function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.trim().length > 0
}

function isSafeNonNegativeInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

function isStringArray(value: unknown): value is readonly string[] {
  return Array.isArray(value) && value.every(isString)
}

function isEvalImportReply(value: unknown): value is EvalImportReply {
  if (!isReply(value)) return false
  if (!('format' in value) || !isNonEmptyString(value.format)) return false
  if (!('experiments' in value) || !isSafeNonNegativeInteger(value.experiments))
    return false
  if (
    !('writtenRecords' in value) ||
    !isSafeNonNegativeInteger(value.writtenRecords)
  )
    return false
  if (
    !('writtenResults' in value) ||
    !isSafeNonNegativeInteger(value.writtenResults)
  )
    return false
  if (
    !('skippedUnchanged' in value) ||
    !isSafeNonNegativeInteger(value.skippedUnchanged)
  )
    return false
  if (
    !('rejectedResults' in value) ||
    !isSafeNonNegativeInteger(value.rejectedResults)
  )
    return false
  if (!('issues' in value) || value.issues === undefined) return true
  return isStringArray(value.issues)
}

export function hasBinaryEvalExtension(fileName: string): boolean {
  const lower = fileName.toLowerCase()
  return EVAL_BINARY_EXTENSIONS.some(ext => lower.endsWith(ext))
}

export async function hasBinaryEvalMagic(file: Blob): Promise<boolean> {
  if (file.size < 4) return false
  const bytes = new Uint8Array(await file.slice(0, 16).arrayBuffer())
  if (bytes.length >= 16) {
    let matchesSQLite = true
    for (let i = 0; i < 16; i++) {
      if (bytes[i] !== SQLITE_MAGIC.charCodeAt(i)) {
        matchesSQLite = false
        break
      }
    }
    if (matchesSQLite) return true
  }
  // PAR1
  if (
    bytes[0] === 0x50 &&
    bytes[1] === 0x41 &&
    bytes[2] === 0x52 &&
    bytes[3] === 0x31
  ) {
    return true
  }
  // ZIP PK\x03\x04, PK\x05\x06, PK\x07\x08
  if (
    bytes[0] === 0x50 &&
    bytes[1] === 0x4b &&
    ((bytes[2] === 0x03 && bytes[3] === 0x04) ||
      (bytes[2] === 0x05 && bytes[3] === 0x06) ||
      (bytes[2] === 0x07 && bytes[3] === 0x08))
  ) {
    return true
  }
  return false
}

export async function startsWithJSONArray(file: Blob): Promise<boolean> {
  if (file.size === 0) return false
  const head = new Uint8Array(await file.slice(0, 64).arrayBuffer())
  let idx = 0
  if (
    head.length >= 3 &&
    head[0] === 0xef &&
    head[1] === 0xbb &&
    head[2] === 0xbf
  ) {
    idx = 3
  }
  while (idx < head.length) {
    const b = head[idx]
    if (b === 0x20 || b === 0x09 || b === 0x0a || b === 0x0d) {
      idx++
      continue
    }
    return b === 0x5b
  }
  return false
}

/** Checks top-level keys already collected during scanOTLPFile without re-reading the file. */
export function planHasEvalRootKeys(plan: ImportPlan): boolean {
  for (const issue of plan.invalid) {
    if (
      issue.reason.startsWith(INVALID_OTLP_WRAPPER_PREFIX) &&
      issue.reason.endsWith('.')
    ) {
      const key = issue.reason.slice(
        INVALID_OTLP_WRAPPER_PREFIX.length,
        issue.reason.length - 1
      )
      if (EVAL_JSON_KEYS.has(key)) {
        return true
      }
    }
  }
  return false
}

/** Validates JSON array syntax and requires the first element to be an evaluation object. */
export async function inspectEvalJSONArrayCandidate(
  file: File,
  signal: AbortSignal
): Promise<'evals' | 'not_evals'> {
  let rootOpened = false
  let rootCount = 0
  let depth = 0
  let firstElementChecked = false
  let firstElementIsObject = false
  let insideFirstElement = false
  let expectingFirstElemKey = false
  let matchedEvalKey = false
  let hasOTLPKey = false

  await scanJSONFile(
    file,
    ({ token, value }) => {
      if (token === TokenType.SEPARATOR) return
      if (depth === 0) {
        rootCount++
        if (token === TokenType.LEFT_BRACKET && !rootOpened) {
          rootOpened = true
          depth = 1
          return
        }
        if (
          token === TokenType.LEFT_BRACE ||
          token === TokenType.LEFT_BRACKET
        ) {
          depth = 1
        }
        return
      }

      if (depth === 1 && !firstElementChecked) {
        if (token === TokenType.RIGHT_BRACKET) {
          firstElementChecked = true
          depth = 0
          return
        }
        firstElementChecked = true
        if (token === TokenType.LEFT_BRACE) {
          firstElementIsObject = true
          insideFirstElement = true
          expectingFirstElemKey = true
          depth = 2
          return
        }
        if (token === TokenType.LEFT_BRACKET) {
          depth = 2
        }
        return
      }

      if (insideFirstElement && depth === 2) {
        if (expectingFirstElemKey && token === TokenType.STRING) {
          if (OTLP_WRAPPER_KEYS.has(value)) hasOTLPKey = true
          if (EVAL_JSON_KEYS.has(value)) matchedEvalKey = true
          return
        }
        if (token === TokenType.COLON) {
          expectingFirstElemKey = false
          return
        }
        if (token === TokenType.COMMA) {
          expectingFirstElemKey = true
          return
        }
        if (token === TokenType.RIGHT_BRACE) {
          insideFirstElement = false
          depth = 1
          return
        }
      }

      if (token === TokenType.LEFT_BRACE || token === TokenType.LEFT_BRACKET) {
        depth++
        return
      }
      if (
        token === TokenType.RIGHT_BRACE ||
        token === TokenType.RIGHT_BRACKET
      ) {
        depth--
      }
    },
    signal
  )

  if (
    rootOpened &&
    rootCount === 1 &&
    firstElementIsObject &&
    matchedEvalKey &&
    !hasOTLPKey
  ) {
    return 'evals'
  }
  return 'not_evals'
}

async function parseEvalImportResponse(response: Response): Promise<string[]> {
  const text = await response.text()
  if (!response.ok) {
    try {
      const parsed: unknown = JSON.parse(text)
      if (isErrorReply(parsed)) {
        return [parsed.message.trim() || `HTTP ${response.status}`]
      }
    } catch {
      /* Plain-text proxy or gateway errors remain informative. */
    }
    return [text.trim() || `HTTP ${response.status}`]
  }
  const parsed: unknown = JSON.parse(text)
  if (!isEvalImportReply(parsed)) {
    throw new Error('Invalid Evals import response')
  }
  return parsed.issues ? [...parsed.issues] : []
}

export async function uploadSingleEvalFile(
  file: File,
  pageURL: string,
  signal: AbortSignal
): Promise<string[]> {
  const endpoint = new URL('/api/evals/import', pageURL)
  endpoint.searchParams.set('name', file.name)
  try {
    const response = await fetch(endpoint.href, {
      method: 'POST',
      headers: { 'Content-Type': 'application/octet-stream' },
      body: file,
      signal,
    })
    return await parseEvalImportResponse(response)
  } catch (error) {
    signal.throwIfAborted()
    return [error instanceof Error ? error.message : 'Request failed']
  }
}

export async function uploadEvalFolder(
  folder: DroppedFolder,
  pageURL: string,
  signal: AbortSignal
): Promise<string[]> {
  if (folder.files.length === 0) {
    return [`Folder "${folder.name}" contains no files to import.`]
  }
  const endpoint = new URL('/api/evals/import', pageURL)
  const form = new FormData()
  form.append('mode', 'directory')
  form.append('name', folder.name)
  for (const item of folder.files) {
    form.append('path', item.relativePath)
    form.append('file', item.file, item.file.name)
  }
  try {
    const response = await fetch(endpoint.href, {
      method: 'POST',
      body: form,
      signal,
    })
    return await parseEvalImportResponse(response)
  } catch (error) {
    signal.throwIfAborted()
    return [error instanceof Error ? error.message : 'Request failed']
  }
}

/** Snapshot DataTransfer items synchronously before any await clears DataTransfer. */
export function extractDroppedEntries(
  dataTransfer: DataTransfer | null
): DroppedEntrySnapshot | null {
  if (!dataTransfer?.items || dataTransfer.items.length === 0) return null
  const directoryEntries: FileSystemDirectoryEntry[] = []
  const fileEntries: FileSystemFileEntry[] = []
  for (let i = 0; i < dataTransfer.items.length; i++) {
    const item = dataTransfer.items[i]
    if (!item || item.kind !== 'file') continue
    if (!('webkitGetAsEntry' in item)) return null
    const entry = item.webkitGetAsEntry()
    if (!entry) continue
    if (isDirectoryEntry(entry)) {
      directoryEntries.push(entry)
    } else if (isFileEntry(entry)) {
      fileEntries.push(entry)
    }
  }
  if (directoryEntries.length === 0) return null
  return { directoryEntries, fileEntries }
}

function isDirectoryEntry(
  entry: FileSystemEntry
): entry is FileSystemDirectoryEntry {
  return entry.isDirectory
}

function isFileEntry(entry: FileSystemEntry): entry is FileSystemFileEntry {
  return entry.isFile
}

export async function readDroppedEntries(
  snapshot: DroppedEntrySnapshot
): Promise<ResolvedDroppedSelection> {
  const files: File[] = []
  for (const entry of snapshot.fileEntries) {
    if (entry.name.startsWith('.')) continue
    files.push(await readFileEntry(entry))
  }
  const folders: DroppedFolder[] = []
  for (const dirEntry of snapshot.directoryEntries) {
    if (dirEntry.name.startsWith('.')) continue
    const items: DroppedFolderFile[] = []
    await walkDirectoryEntry(dirEntry, dirEntry.name, items)
    folders.push({ name: dirEntry.name, files: items })
  }
  return { files, folders }
}

function readFileEntry(entry: FileSystemFileEntry): Promise<File> {
  return new Promise((resolve, reject) => {
    entry.file(resolve, reject)
  })
}

function readDirectoryBatch(
  reader: FileSystemDirectoryReader
): Promise<FileSystemEntry[]> {
  return new Promise((resolve, reject) => {
    reader.readEntries(resolve, reject)
  })
}

async function walkDirectoryEntry(
  dir: FileSystemDirectoryEntry,
  prefix: string,
  out: DroppedFolderFile[]
): Promise<void> {
  const reader = dir.createReader()
  for (;;) {
    const batch = await readDirectoryBatch(reader)
    if (batch.length === 0) break
    for (const child of batch) {
      if (child.name.startsWith('.')) continue
      const childPath = `${prefix}/${child.name}`
      if (isDirectoryEntry(child)) {
        await walkDirectoryEntry(child, childPath, out)
      } else if (isFileEntry(child)) {
        const file = await readFileEntry(child)
        out.push({ relativePath: childPath, file })
      }
    }
  }
}
