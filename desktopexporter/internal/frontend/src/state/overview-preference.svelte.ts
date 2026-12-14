export const OVERVIEW_OPEN_STORAGE_KEY = 'odv.overviewOpen'

function readStoredOpen(): boolean | null {
  if (typeof localStorage === 'undefined') return null
  try {
    const stored = localStorage.getItem(OVERVIEW_OPEN_STORAGE_KEY)
    if (stored === null) return true
    return stored !== 'false'
  } catch {
    return null
  }
}

let open = $state(readStoredOpen() ?? true)

function setOpen(value: boolean) {
  open = value
  if (typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(OVERVIEW_OPEN_STORAGE_KEY, String(open))
  } catch {
    // A full or blocked store costs persistence, not panel interaction.
  }
}

/** Shared sticky Overview visibility preference defaulting to open. */
export const overviewPreference = {
  get open() {
    return open
  },
  setOpen,
  toggle() {
    setOpen(!open)
  },
  syncFromStorage() {
    const stored = readStoredOpen()
    if (stored !== null) {
      open = stored
    }
  },
}
