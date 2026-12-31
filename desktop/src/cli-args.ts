const VALUE_FLAGS = new Set([
  '--host',
  '--allowed-host',
  '--http',
  '--grpc',
  '--browser-port',
  '--db',
  '--db-max-size',
  '--db-max-memory',
  '--self-telemetry-endpoint',
  '--redact-key-pattern',
  '--redact-value-pattern',
])

const PATTERN_FLAGS = new Set([
  '--redact-key-pattern',
  '--redact-value-pattern',
])

const PORT_FLAGS = new Set(['--http', '--grpc', '--browser-port'])

const INVALID_BOOLEAN_ATTEMPTS = new Set([
  '0',
  '1',
  't',
  'f',
  'yes',
  'no',
  'on',
  'off',
])

type OpenBrowserTokenClassification =
  | { kind: 'valid'; value: 'true' | 'false' }
  | { kind: 'invalid' }
  | { kind: 'unrelated' }

function classifyOpenBrowserToken(raw: string): OpenBrowserTokenClassification {
  const normalized = raw.toLowerCase()
  if (normalized === 'true' || normalized === 'false') {
    return { kind: 'valid', value: normalized }
  }
  if (INVALID_BOOLEAN_ATTEMPTS.has(normalized)) {
    return { kind: 'invalid' }
  }
  return { kind: 'unrelated' }
}

function invalidOpenBrowserBooleanError(raw: string): Error {
  return new Error(
    `Invalid boolean "${raw}" for --open-browser: expected "true" or "false".`
  )
}

const IGNORED_EXACT_ARGS = new Set([
  '--allow-file-access-from-files',
  '--no-sandbox',
  '--in-process-gpu',
  '--headless',
  '--test-type',
  '--updated',
  '--variations-seed-version',
])

const IGNORED_PREFIXES = [
  '-psn_',
  '--inspect',
  '--remote-debugging-',
  '--remote-allow-origins=',
  '--user-data-dir=',
  '--enable-',
  '--disable-',
  '--force-',
  '--ozone-',
  '--original-process-start-time=',
  '--flag-switches-',
  '--crashpad-',
  '--use-gl=',
  '--gpu-',
  '--v=',
  '--log-level=',
  '--lang=',
  '--class=',
  '--js-flags=',
  '--field-trial-handle=',
  '--squirrel-',
]

function isIgnoredElectronArg(arg: string): boolean {
  if (IGNORED_EXACT_ARGS.has(arg)) {
    return true
  }
  return IGNORED_PREFIXES.some(prefix => arg.startsWith(prefix))
}

function isMacOSLaunchPair(arg: string): boolean {
  return arg.startsWith('-NS') || arg.startsWith('-Apple')
}

function validatePortFlag(flag: string, rawValue: string): void {
  if (!/^\d+$/.test(rawValue)) {
    throw new Error(
      `Invalid port "${rawValue}" for ${flag}: expected an integer between 1 and 65535.`
    )
  }
  const port = Number(rawValue)
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error(
      `Invalid port "${rawValue}" for ${flag}: expected an integer between 1 and 65535.`
    )
  }
}

function validateValueFlag(flag: string, value: string): void {
  if (value.trim() === '') {
    throw new Error(`Missing value for ${flag}.`)
  }
  if (PORT_FLAGS.has(flag)) {
    validatePortFlag(flag, value)
  }
}

function isRecognizedFlagToken(token: string): boolean {
  if (
    token === '--' ||
    token === '-h' ||
    token === '--help' ||
    token === '-v' ||
    token === '--version'
  ) {
    return true
  }
  if (
    token === '--open-browser' ||
    token.startsWith('--open-browser=') ||
    token === '--user-data-dir' ||
    isMacOSLaunchPair(token) ||
    isIgnoredElectronArg(token)
  ) {
    return true
  }
  const eq = token.indexOf('=')
  const name = eq > 0 ? token.slice(0, eq) : token
  return VALUE_FLAGS.has(name)
}

/**
 * Builds the argument array passed to the bundled `otel-desktop-viewer` binary.
 * Only user-supplied CLI flags are forwarded, leaving saved `settings.json`
 * values in charge whenever flags (including `--open-browser`) are omitted.
 */
export function buildCollectorArgs(rawArgs: ReadonlyArray<string>): string[] {
  const forwarded: string[] = []

  for (let i = 0; i < rawArgs.length; i++) {
    const arg = rawArgs[i]
    if (arg === undefined || arg === '' || arg === '--') {
      continue
    }

    if (arg === '--user-data-dir') {
      const next = rawArgs[i + 1]
      if (next !== undefined && !next.startsWith('-')) {
        i++
      }
      continue
    }

    if (isMacOSLaunchPair(arg)) {
      const next = rawArgs[i + 1]
      if (next !== undefined && !next.startsWith('-')) {
        i++
      }
      continue
    }

    if (isIgnoredElectronArg(arg)) {
      continue
    }

    if (arg === '--open-browser' || arg.startsWith('--open-browser=')) {
      if (arg === '--open-browser') {
        const next = rawArgs[i + 1]
        if (next === undefined) {
          forwarded.push('--open-browser')
        } else {
          const classified = classifyOpenBrowserToken(next)
          if (classified.kind === 'valid') {
            i++
            forwarded.push(`--open-browser=${classified.value}`)
          } else if (classified.kind === 'invalid') {
            throw invalidOpenBrowserBooleanError(next)
          } else {
            forwarded.push('--open-browser')
          }
        }
      } else {
        const value = arg.slice('--open-browser='.length)
        const classified = classifyOpenBrowserToken(value)
        if (classified.kind !== 'valid') {
          throw invalidOpenBrowserBooleanError(value)
        }
        forwarded.push(`--open-browser=${classified.value}`)
      }
      continue
    }

    if (!arg.startsWith('-')) {
      continue
    }

    const eqIndex = arg.indexOf('=')
    if (eqIndex > 0) {
      const flag = arg.slice(0, eqIndex)
      const value = arg.slice(eqIndex + 1)
      if (VALUE_FLAGS.has(flag)) {
        validateValueFlag(flag, value)
        forwarded.push(`${flag}=${value}`)
        continue
      }
      throw new Error(`Unsupported desktop launch flag "${flag}".`)
    }

    if (VALUE_FLAGS.has(arg)) {
      const value = rawArgs[i + 1]
      if (value === undefined) {
        throw new Error(`Missing value for ${arg}.`)
      }
      if (PATTERN_FLAGS.has(arg)) {
        if (isRecognizedFlagToken(value)) {
          throw new Error(`Missing value for ${arg}.`)
        }
        validateValueFlag(arg, value)
        forwarded.push(`${arg}=${value}`)
        i++
        continue
      }
      if (value.startsWith('-')) {
        throw new Error(`Missing value for ${arg}.`)
      }
      validateValueFlag(arg, value)
      forwarded.push(arg, value)
      i++
      continue
    }

    throw new Error(`Unsupported desktop launch flag "${arg}".`)
  }

  return forwarded
}
