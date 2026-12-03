import {
  batchOTLPFile,
  scanOTLPFile,
  firstOTLPRecord,
  type FirstOTLPRecord,
  type ImportPlan,
  type ImportSignal,
} from './otlp-file'
import { isErrorReply, isReply } from './json-file'
import {
  hasBinaryEvalExtension,
  hasBinaryEvalMagic,
  inspectEvalJSONArrayCandidate,
  planHasEvalRootKeys,
  startsWithJSONArray,
  uploadEvalFolder,
  uploadSingleEvalFile,
  type DroppedFolder,
} from './evals-file-import'
import { telemetryAPI } from '../telemetry-service'
import type { ImportFailure } from '@/types/import-types'

const signals: readonly ImportSignal[] = ['traces', 'logs', 'metrics']

async function responseIssue(response: Response): Promise<string | undefined> {
  const text = await response.text()
  if (!response.ok) {
    try {
      const reply: unknown = JSON.parse(text)
      if (isErrorReply(reply))
        return reply.message.trim() || `HTTP ${response.status}`
    } catch {
      /* Non-JSON proxy errors are still useful to the user. */
    }
    return text.trim() || `HTTP ${response.status}`
  }
  const reply: unknown = JSON.parse(text)
  if (!isReply(reply)) throw new Error('Invalid OTLP response')
  const partial = 'partialSuccess' in reply ? reply.partialSuccess : undefined
  if (partial === undefined) return
  if (!isReply(partial))
    throw new Error('Invalid OTLP partial-success response')
  const count =
    ('rejectedSpans' in partial ? partial.rejectedSpans : undefined) ??
    ('rejectedLogRecords' in partial
      ? partial.rejectedLogRecords
      : undefined) ??
    ('rejectedDataPoints' in partial
      ? partial.rejectedDataPoints
      : undefined) ??
    '0'
  if (!(
    // oxlint-disable-next-line anti-slop/no-runtime-typeof -- OTLP uint64 counts may be decimal strings, validated without converting through Number.
    (typeof count === 'string' && /^\d+$/.test(count)) ||
    // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Numeric OTLP counts must be safe nonnegative integers before conversion to bigint.
    (typeof count === 'number' && Number.isSafeInteger(count) && count >= 0)
  )) {
    throw new Error('Invalid OTLP rejected-record count')
  }
  const errorMessage =
    'errorMessage' in partial ? partial.errorMessage : undefined
  // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Reject malformed optional OTLP error messages instead of coercing received values.
  if (errorMessage !== undefined && typeof errorMessage !== 'string') {
    throw new Error('Invalid OTLP error message')
  }
  const rejected = BigInt(count)
  if (rejected > 0n || errorMessage) {
    return errorMessage || `The receiver rejected ${rejected} records.`
  }
}

async function sendOTLPPlan(
  file: File,
  plan: ImportPlan,
  pageURL: string,
  signal: AbortSignal,
  onFirstRecord?: (record: FirstOTLPRecord | undefined) => void
): Promise<string[]> {
  onFirstRecord?.(firstOTLPRecord(file, plan))
  const issues = [...plan.profiles, ...plan.invalid].map(
    issue => `${issue.reason} (byte ${issue.offset + 1})`
  )
  if (!signals.some(kind => plan[kind].length)) return issues

  let config: { otlpHttpPort: number }
  try {
    config = await telemetryAPI.getImportConfig(signal)
  } catch (error) {
    signal.throwIfAborted()
    issues.push(
      error instanceof Error ? error.message : 'Unable to locate OTLP receiver'
    )
    return issues
  }
  const endpoint = new URL(pageURL)
  // The CLI serves the viewer and OTLP on the same host, with --http selecting the port.
  endpoint.protocol = 'http:'
  endpoint.port = String(config.otlpHttpPort)
  endpoint.username = ''
  endpoint.password = ''
  endpoint.search = ''
  endpoint.hash = ''

  for (const kind of signals) {
    endpoint.pathname = `/v1/${kind}`
    for (const batch of batchOTLPFile(file, kind, plan[kind])) {
      signal.throwIfAborted()
      if ('issue' in batch) {
        issues.push(
          `${kind}: ${batch.issue.reason} (byte ${batch.issue.offset + 1})`
        )
        continue
      }
      try {
        const response = await fetch(endpoint.href, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: batch.body,
          signal,
        })
        const issue = await responseIssue(response)
        if (issue) issues.push(`${kind}: ${issue}`)
      } catch (error) {
        signal.throwIfAborted()
        issues.push(
          `${kind}: ${error instanceof Error ? error.message : 'Request failed'}`
        )
      }
    }
  }
  return issues
}

/** All parsing finishes before the first request. Only the current batch is materialised. */
export async function importOTLPFile(
  file: File,
  pageURL: string,
  signal: AbortSignal,
  onFirstRecord?: (record: FirstOTLPRecord | undefined) => void
): Promise<string[]> {
  const plan = await scanOTLPFile(file, signal)
  return sendOTLPPlan(file, plan, pageURL, signal, onFirstRecord)
}

interface UnifiedFileImportOutcome {
  readonly issues: string[]
  readonly importedEvals: boolean
}

export interface FirstImportSelection {
  readonly record: (record: FirstOTLPRecord | undefined) => void
  readonly submitted: () => void
}

export interface FileImporter {
  enqueue(files: readonly File[], first?: FirstImportSelection): Promise<void>
  enqueueFolders?(folders: readonly DroppedFolder[]): Promise<void>
  cancel(): void
}

async function importUnifiedFile(
  file: File,
  pageURL: string,
  signal: AbortSignal,
  onFirstRecord?: (record: FirstOTLPRecord | undefined) => void
): Promise<UnifiedFileImportOutcome> {
  if (hasBinaryEvalExtension(file.name) || (await hasBinaryEvalMagic(file))) {
    onFirstRecord?.(undefined)
    const issues = await uploadSingleEvalFile(file, pageURL, signal)
    return { issues, importedEvals: issues.length === 0 }
  }

  if (await startsWithJSONArray(file)) {
    const arrayKind = await inspectEvalJSONArrayCandidate(file, signal)
    onFirstRecord?.(undefined)
    if (arrayKind !== 'evals') {
      return {
        issues: ['OTLP input must contain JSON objects.'],
        importedEvals: false,
      }
    }
    const issues = await uploadSingleEvalFile(file, pageURL, signal)
    return { issues, importedEvals: issues.length === 0 }
  }

  const plan = await scanOTLPFile(file, signal)
  const hasOTLPWrappers =
    plan.traces.length > 0 ||
    plan.logs.length > 0 ||
    plan.metrics.length > 0 ||
    plan.profiles.length > 0
  if (!hasOTLPWrappers && planHasEvalRootKeys(plan)) {
    onFirstRecord?.(undefined)
    const issues = await uploadSingleEvalFile(file, pageURL, signal)
    return { issues, importedEvals: issues.length === 0 }
  }

  return {
    issues: await sendOTLPPlan(file, plan, pageURL, signal, onFirstRecord),
    importedEvals: false,
  }
}

/** One serial queue also covers files selected while an earlier selection is running. */
export function createFileImporter(
  pageURL: string,
  onFailure: (failure: ImportFailure) => void,
  onEvalsImported?: () => void
): FileImporter {
  let controller = new AbortController()
  let pending = Promise.resolve()

  if (!__EVALS_BUILT__) {
    return {
      enqueue(
        files: readonly File[],
        first?: FirstImportSelection
      ): Promise<void> {
        const batchController = controller
        for (const file of files) {
          const navigation = file === files[0] ? first : undefined
          pending = pending.then(async () => {
            if (batchController.signal.aborted) return
            let issues: string[]
            try {
              issues = await importOTLPFile(
                file,
                pageURL,
                batchController.signal,
                navigation?.record
              )
            } catch (error) {
              if (batchController.signal.aborted) return
              issues = [
                error instanceof Error ? error.message : 'Unable to read file',
              ]
            }
            navigation?.submitted()
            if (!batchController.signal.aborted && issues.length) {
              onFailure({
                fileName: file.name,
                reason: issues.join('\n'),
                occurredAt: BigInt(Date.now()) * 1_000_000n,
              })
            }
          })
        }
        return pending
      },
      cancel() {
        controller.abort()
        controller = new AbortController()
      },
    }
  }

  return {
    enqueue(
      files: readonly File[],
      first?: FirstImportSelection
    ): Promise<void> {
      const batchController = controller
      for (const file of files) {
        const navigation = file === files[0] ? first : undefined
        pending = pending.then(async () => {
          if (batchController.signal.aborted) return
          let issues: string[]
          let importedEvals = false
          try {
            const result = await importUnifiedFile(
              file,
              pageURL,
              batchController.signal,
              navigation?.record
            )
            issues = result.issues
            importedEvals = result.importedEvals
          } catch (error) {
            if (batchController.signal.aborted) return
            issues = [
              error instanceof Error ? error.message : 'Unable to read file',
            ]
          }
          navigation?.submitted()
          if (!batchController.signal.aborted) {
            if (issues.length) {
              onFailure({
                fileName: file.name,
                reason: issues.join('\n'),
                occurredAt: BigInt(Date.now()) * 1_000_000n,
              })
            } else if (importedEvals) {
              onEvalsImported?.()
            }
          }
        })
      }
      return pending
    },
    enqueueFolders(folders: readonly DroppedFolder[]): Promise<void> {
      if (folders.length === 0) return pending
      const batchController = controller
      for (const folder of folders) {
        pending = pending.then(async () => {
          if (batchController.signal.aborted) return
          let issues: string[]
          try {
            issues = await uploadEvalFolder(
              folder,
              pageURL,
              batchController.signal
            )
          } catch (error) {
            if (batchController.signal.aborted) return
            issues = [
              error instanceof Error ? error.message : 'Unable to read folder',
            ]
          }
          if (batchController.signal.aborted) return
          if (issues.length) {
            onFailure({
              fileName: folder.name,
              reason: issues.join('\n'),
              occurredAt: BigInt(Date.now()) * 1_000_000n,
            })
          } else {
            onEvalsImported?.()
          }
        })
      }
      return pending
    },
    cancel() {
      controller.abort()
      controller = new AbortController()
    },
  }
}
