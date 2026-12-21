const STORAGE_KEY = 'signal-detail:open'

function loadInitialOpen(): boolean {
  try {
    if (typeof localStorage === 'undefined') return true
    return localStorage.getItem(STORAGE_KEY) !== 'false'
  } catch {
    return true
  }
}

let open = $state(loadInitialOpen())
let revealRequest = $state(0)

function setOpen(value: boolean) {
  open = value
  try {
    if (typeof localStorage === 'undefined') return
    localStorage.setItem(STORAGE_KEY, String(open))
  } catch {
    // A full or blocked store costs persistence, not panel interaction.
  }
}

export const detailPanel = {
  get open() {
    return open
  },
  get revealRequest() {
    return revealRequest
  },
  setOpen,
  reveal() {
    setOpen(true)
    revealRequest++
  },
}
