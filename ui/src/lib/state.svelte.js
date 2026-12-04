// Shared state: the route, the numbers the navigation and pages show, and the models a chat can use.
import { get, stream } from './api.js'

export const app = $state({
  route: parse(location.hash),
  approvals: 0,
  unread: 0,
  online: true,
  toast: '',
  stats: null, // GET /api/stats
  status: null, // GET /api/status
  models: { models: [], default: '', active: '', switchable: false }, // active '' = the default
  sessions: [], // the conversations in the sidebar, newest first
  sessionQuery: '', // the sidebar's search
  commands: [], // the slash commands the user made (Settings)
})

// what a slash command hands to the page it opens: /memory's search, /job's prompt. The page takes it and clears it.
export const handoff = $state({ memoryQuery: '', jobPrompt: '' })

function stored(key, def) {
  try {
    return localStorage.getItem(key) ?? def
  } catch {
    return def
  }
}
function keep(key, value) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // private window: the choice lasts until the page closes
  }
}

// The sidebar (menu and conversations): open or folded to icons, per device. On a phone it is a drawer instead,
// open only until the next page.
export const layout = $state({ sidebar: stored('athena.sidebar', '1') === '1', drawer: false })

export function toggleSidebar() {
  layout.sidebar = !layout.sidebar
  keep('athena.sidebar', layout.sidebar ? '1' : '0')
}

export async function refreshCommands() {
  try {
    app.commands = (await get('/commands')).commands
  } catch {
    // keep the last list
  }
}

export async function refreshSessions() {
  try {
    app.sessions = (await get('/sessions?q=' + encodeURIComponent(app.sessionQuery))).sessions
  } catch (e) {
    toast(e.message)
  }
}

function parse(hash) {
  const [view = 'chat', id = ''] = hash.replace(/^#\/?/, '').split('/')
  return { view: view || 'chat', id }
}

window.addEventListener('hashchange', () => {
  app.route = parse(location.hash)
  layout.drawer = false
})

export function go(view, id = '') {
  location.hash = '#/' + view + (id ? '/' + id : '')
}

let toastTimer
export function toast(msg) {
  app.toast = msg
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => (app.toast = ''), 5000)
}

// listeners for owner-wide events (views subscribe to refresh themselves)
const listeners = new Set()
export function onOwnerEvent(fn) {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

export async function refreshCounts() {
  try {
    const [a, n] = await Promise.all([get('/approvals?status=waiting'), get('/notifications?unread=1')])
    app.approvals = a.approvals.length
    app.unread = n.notifications.length
    app.online = true
  } catch {
    app.online = false
  }
}

export async function refreshStats() {
  try {
    const [s, st] = await Promise.all([get('/stats'), get('/status')])
    app.stats = s
    app.status = st
    app.online = true
  } catch {
    app.online = false
  }
}

export async function refreshModels() {
  try {
    app.models = await get('/models')
  } catch {
    // keep the last list
  }
}

export function startOwnerStream() {
  refreshCounts()
  refreshStats()
  refreshModels()
  refreshSessions()
  refreshCommands()
  const iv = setInterval(refreshStats, 30000)
  const close = stream('/events', (type, data) => {
    refreshCounts()
    if (type === 'notification') refreshSessions() // a job ran: its conversation is new
    if (type === 'notification' && document.hidden && 'Notification' in window && Notification.permission === 'granted') {
      new Notification(data.title, { body: (data.body || '').slice(0, 200) })
    }
    for (const fn of listeners) fn(type, data)
  }, { closeOnEnd: false })
  return () => {
    clearInterval(iv)
    close()
  }
}
