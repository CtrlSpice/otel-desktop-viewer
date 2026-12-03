import {
  batchOTLPFile,
  scanOTLPFile,
  firstOTLPRecord,
  type FirstOTLPRecord,
  type ImportPlan,
  type ImportSignal,
} from './otlp-file'
import {
  hasBinaryEvalExtension,
  hasBinaryEvalMagic,
  inspectEvalJSONCandidate,
  partitionFilesAndRelativeFolders,
  startsWithJSONArray,
  uploadEvalFolder,
  uploadSingleEvalFile,
  type DroppedFolder,
} from './evals-file-import'
import { telemetryAPI } from '../telemetry-service'
import type { ImportFailure } from '@/types/import-types'

const signals: readonly ImportSignal[] = ['traces', 'logs', 'metrics']

function isReply(value: unknown): value is object {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function isErrorReply(value: unknown): value is { message: string } {
  return (
    isReply(value) && 'message' in value && typeof value.message === 'string'
  )
}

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

async function importUnifiedFile(
  file: File,
  pageURL: string,
  signal: AbortSignal,
  onFirstRecord?: (record: FirstOTLPRecord | undefined) => void
): Promise<UnifiedFileImportOutcome> {
  if (!__EVALS_BUILT__) {
    return {
      issues: await importOTLPFile(file, pageURL, signal, onFirstRecord),
      importedEvals: false,
    }
  }

  if (hasBinaryEvalExtension(file.name) || (await hasBinaryEvalMagic(file))) {
    onFirstRecord?.(undefined)
    const issues = await uploadSingleEvalFile(file, pageURL, signal)
    return { issues, importedEvals: issues.length === 0 }
  }

  if (await startsWithJSONArray(file)) {
    await inspectEvalJSONCandidate(file, signal)
    onFirstRecord?.(undefined)
    const issues = await uploadSingleEvalFile(file, pageURL, signal)
    return { issues, importedEvals: issues.length === 0 }
  }

  const plan = await scanOTLPFile(file, signal)
  const hasOTLPWrappers =
    plan.traces.length > 0 ||
    plan.logs.length > 0 ||
    plan.metrics.length > 0 ||
    plan.profiles.length > 0
  if (!hasOTLPWrappers) {
    const classification = await inspectEvalJSONCandidate(file, signal)
    if (classification === 'evals') {
      onFirstRecord?.(undefined)
      const issues = await uploadSingleEvalFile(file, pageURL, signal)
      return { issues, importedEvals: issues.length === 0 }
    }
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
) {
  let controller = new AbortController()
  let pending = Promise.resolve()

  function enqueueFolderList(
    folders: readonly DroppedFolder[],
    batchController: AbortController
  ) {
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
  }

  return {
    enqueue(
      files: readonly File[],
      first?: {
        record: (record: FirstOTLPRecord | undefined) => void
        submitted: () => void
      }
    ): Promise<void> {
      const batchController = controller
      let plainFiles: readonly File[] = files
      let relativeFolders: readonly DroppedFolder[] = []
      if (__EVALS_BUILT__) {
        const partitioned = partitionFilesAndRelativeFolders(files)
        plainFiles = partitioned.plainFiles
        relativeFolders = partitioned.folders
      }

      if (plainFiles.length === 0 && relativeFolders.length > 0 && first) {
        first.record(undefined)
        first.submitted()
      }

      for (const file of plainFiles) {
        const navigation = file === plainFiles[0] ? first : undefined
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

      if (__EVALS_BUILT__ && relativeFolders.length > 0) {
        enqueueFolderList(relativeFolders, batchController)
      }
      return pending
    },
    enqueueFolders(folders: readonly DroppedFolder[]): Promise<void> {
      if (!__EVALS_BUILT__ || folders.length === 0) return pending
      enqueueFolderList(folders, controller)
      return pending
    },
    cancel() {
      controller.abort()
      controller = new AbortController()
    },
  }
}
