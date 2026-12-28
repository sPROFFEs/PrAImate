import { get, writable } from 'svelte/store'
import { api } from './api.js'
import { activePage, openChatId, showToast, toast } from './stores.js'
import { activeWorkerRun } from './workerActivity.js'

export const activityCounts = writable({})

// Listen only in the main shell. The summary repairs missed events when a
// device reconnects or a backgrounded window becomes visible again.
export function trackActivity() {
  let timer, revision = 0, disposed = false
  let workers = new Set()
  async function snapshot() {
    if (disposed || document.hidden) return
    const token = ++revision
    try {
      const current = await api.workspaceActivity()
      if (disposed || token !== revision || !current) return
      workers = new Set(current.workers || [])
      activityCounts.set({ ...current.counts, workers: workers.size })
    } catch { /* Reconcile on the next event or focus. */ }
  }
  function schedule() {
    clearTimeout(timer)
    timer = setTimeout(snapshot, 180)
  }
  function notice(title, failed) {
    if (!get(toast) || (failed && get(toast).dismissible)) showToast({title, tone:failed ? 'err' : 'ok'})
  }
  function worker(event) {
    if (!event?.id) return
    const wasActive = workers.has(event.id)
    if (activeWorkerRun(event)) workers.add(event.id)
    else workers.delete(event.id)
    if (wasActive === workers.has(event.id)) return
    revision++
    activityCounts.update(counts => ({ ...counts, workers: workers.size }))
    const title = { completed:'Worker run completed', failed:'Worker run needs attention', draft:'Worker plan ready', review:'Worker changes ready for review' }[event.status]
    if (wasActive && title) notice(title, event.status === 'failed')
    schedule()
  }
  function finished(event) {
    schedule()
    if (!event?.chatId || (get(activePage) === 'chats' && get(openChatId) === event.chatId)) return
    notice(event.error ? 'A chat needs attention' : 'Chat reply ready', !!event.error)
  }
  const listeners = [
    ['praimate:sessions-changed', schedule], ['praimate:remote-resync', schedule],
    ['praimate:chat-finished', finished], ['praimate:worker-update', worker]
  ].map(([name, handler]) => window.runtime?.EventsOn?.(name, handler))
  document.addEventListener('visibilitychange', schedule)
  window.addEventListener('focus', schedule)
  snapshot()
  return () => {
    disposed = true
    listeners.forEach(off => off?.())
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', schedule)
    window.removeEventListener('focus', schedule)
  }
}

// Never store typed text, search terms or attachment paths. Only native
// windows share the profile's DB. Keep a remote tab's view local to the tab.
export function rememberView() {
  let timer, writing = false, pending
  async function save() {
    if (writing || !pending) return
    writing = true
    const { page, chat } = pending
    pending = null
    try {
      await api.saveWorkspaceView(page, chat)
    } catch { /* Presentation state must not prevent navigation. */ }
    finally { writing = false; if (pending) save() }
  }
  function schedule() {
    pending = { page:get(activePage), chat:get(activePage) === 'chats' ? get(openChatId) || '' : '' }
    clearTimeout(timer)
    timer = setTimeout(save, 250)
  }
  const stopPage = activePage.subscribe(schedule)
  const stopChat = openChatId.subscribe(schedule)
  window.addEventListener('pagehide', save)
  return () => { clearTimeout(timer); stopPage(); stopChat(); window.removeEventListener('pagehide', save) }
}

export async function restoreView(pages) {
  try {
    const view = await api.workspaceView()
    if (!view || get(activePage) !== 'dashboard' || get(openChatId) || !pages.some(p => p.id === view.page)) return
    if (view.page === 'chats' && view.chat) openChatId.set(view.chat)
    activePage.set(view.page)
  } catch { /* A missing view opens the dashboard. */ }
}
