import { TokenType } from '@streamparser/json'
import { scanJSONFile } from './json-file'

export type DroppedFolderFile = {
  readonly relativePath: string
  readonly file: File
}

export type DroppedFolder = {
  readonly name: string
  readonly files: readonly DroppedFolderFile[]
}

export interface PartitionedSelection {
  readonly plainFiles: File[]
  readonly folders: DroppedFolder[]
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

interface EvalImportReply {
  readonly issues?: readonly string[]
}

interface EvalErrorReply {
  readonly message: string
}

function isPlainRecord(value: unknown): value is object {
  // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Validate parsed JSON replies before property checks.
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function isStringArray(value: unknown): value is readonly string[] {
  return (
    Array.isArray(value) &&
    value.every(
      item =>
        // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Guard array items returned from JSON.parse.
        typeof item === 'string'
    )
  )
}

function isEvalErrorReply(value: unknown): value is EvalErrorReply {
  return (
    isPlainRecord(value) &&
    'message' in value &&
    // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Guard optional JSON error message field.
    typeof value.message === 'string'
  )
}

function isEvalImportReply(value: unknown): value is EvalImportReply {
  if (!isPlainRecord(value)) return false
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

/** Validates JSON syntax and inspects top-level keys of the first root object or array. */
export async function inspectEvalJSONCandidate(
  file: File,
  signal: AbortSignal
): Promise<'evals' | 'not_evals'> {
  let rootKind: 'array' | 'object' | undefined
  let depth = 0
  let expectingKey = false
  let rootObjectCount = 0
  let matchedEvalKey = false

  await scanJSONFile(
    file,
    ({ token, value }) => {
      if (token === TokenType.SEPARATOR) return
      if (depth === 0) {
        if (token === TokenType.LEFT_BRACKET) {
          rootKind ??= 'array'
          depth = 1
          return
        }
        if (token === TokenType.LEFT_BRACE) {
          rootKind ??= 'object'
          rootObjectCount++
          depth = 1
          expectingKey = true
          return
        }
        return
      }
      if (
        depth === 1 &&
        rootKind === 'object' &&
        rootObjectCount === 1 &&
        expectingKey &&
        token === TokenType.STRING
      ) {
        if (EVAL_JSON_KEYS.has(value)) matchedEvalKey = true
        return
      }
      if (depth === 1 && token === TokenType.COLON) {
        expectingKey = false
        return
      }
      if (depth === 1 && token === TokenType.COMMA && rootKind === 'object') {
        expectingKey = true
        return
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

  if (rootKind === 'array') return 'evals'
  if (matchedEvalKey) return 'evals'
  const lower = file.name.toLowerCase()
  if (
    rootObjectCount > 1 &&
    (lower.endsWith('.jsonl') || lower.endsWith('.ndjson'))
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
      if (isEvalErrorReply(parsed)) {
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

/** Group files chosen via a directory input (`webkitRelativePath`) into DroppedFolders. */
export function partitionFilesAndRelativeFolders(
  files: readonly File[]
): PartitionedSelection {
  const plainFiles: File[] = []
  const folderOrder: string[] = []
  const folderItems = new Map<string, DroppedFolderFile[]>()

  for (const file of files) {
    const rel = file.webkitRelativePath
      ? file.webkitRelativePath.replaceAll('\\', '/').replace(/^\/+/, '')
      : ''
    const slashIdx = rel.indexOf('/')
    if (slashIdx <= 0) {
      plainFiles.push(file)
      continue
    }
    const rootName = rel.slice(0, slashIdx)
    const segName = rel.split('/').at(-1) ?? ''
    if (segName.startsWith('.')) continue
    let existing = folderItems.get(rootName)
    if (!existing) {
      existing = []
      folderItems.set(rootName, existing)
      folderOrder.push(rootName)
    }
    existing.push({ relativePath: rel, file })
  }

  const folders: DroppedFolder[] = []
  for (const name of folderOrder) {
    const items = folderItems.get(name)
    if (items && items.length > 0) {
      folders.push({ name, files: items })
    }
  }
  return { plainFiles, folders }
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
