import { writable } from 'svelte/store'
import { api } from './api.js'

const pageSize = 50
export function sessionList(surface, backend = api) {
  let state = { rows: [], offset: 0, query: '', more: false, loading: true, error: '', status: '', activity: {} }
  const store = writable(state)
  let generation = 0, timer
  const update = patch => store.set(state = { ...state, ...patch })

  async function load(offset = state.offset) {
    clearTimeout(timer)
    const request = ++generation
    const query = state.query.trim()
    update({ loading: true, error: '' })
    try {
      const page = await backend.sessionPage(surface, query, offset, state.status)
      const rows = page.rows || []
      if (request !== generation) return
      if (!rows.length && offset) return load(0)
      update({ rows: rows.slice(0, pageSize), offset, more: rows.length > pageSize, loading: false, activity: page.activity || {} })
    } catch (e) {
      if (request === generation && state.loading) update({ error: String(e), loading: false })
    }
  }

  function search(query) {
    clearTimeout(timer)
    generation++
    update({ query, rows: [], offset: 0, more: false, loading: true, error: '' })
    timer = setTimeout(load, query ? 220 : 0)
  }

  function filter(status) {
    update({ status, offset: 0, rows: [], more: false })
    return load(0)
  }

  function watch(onDelete, visible = () => true) {
    let reloadTimer
    const deleted = event => {
      onDelete?.(event.detail)
      if (!state.rows.some(row => row.ID === event.detail)) return
      update({ rows: state.rows.filter(row => row.ID !== event.detail) })
      clearTimeout(reloadTimer)
      if (visible() && surface !== 'sessions') reloadTimer = setTimeout(load, 120)
    }
    const visibilityEvents = ['praimate:approval','praimate:approval-resolved','praimate:chat-finished','praimate:sessions-changed','praimate:remote-resync']
    const subscriptions = visibilityEvents.map(name => window.runtime?.EventsOn?.(name, () => {
      if (document.hidden || !visible()) return
      clearTimeout(reloadTimer)
      reloadTimer = setTimeout(() => { if (visible() && !state.loading) load() }, 250)
    }))
    const onVisibility = () => { if (!document.hidden && visible()) load() }
    document.addEventListener('visibilitychange', onVisibility)
    window.addEventListener('praimate:session-deleted', deleted)
    return () => {
      generation++
      clearTimeout(timer)
      clearTimeout(reloadTimer)
      subscriptions.forEach(unsubscribe => unsubscribe?.())
      document.removeEventListener('visibilitychange', onVisibility)
      window.removeEventListener('praimate:session-deleted', deleted)
    }
  }
  return { subscribe: store.subscribe, load, search, watch, filter, next: () => load(state.offset + pageSize), previous: () => load(Math.max(0, state.offset - pageSize)) }
}

export function relativeTime(value, now = Date.now()) {
  const time = Date.parse(value)
  if (!Number.isFinite(time) || String(value).startsWith('0001-')) return ''
  const minutes = Math.floor((now - time) / 60000)
  if (minutes < 1) return 'Just now'
  if (minutes < 60) return minutes + 'm ago'
  if (minutes < 1440) return Math.floor(minutes / 60) + 'h ago'
  if (minutes < 10080) return Math.floor(minutes / 1440) + 'd ago'
  return new Date(time).toLocaleDateString()
}

// Kept only in this renderer. Never put message text or attachments in browser storage.
const drafts = new Map()
export function saveDraft(id, text, attachments) {
  if (!id) return
  drafts.delete(id)
  if (text || attachments.length) drafts.set(id, { text, attachments: [...attachments] })
}
export const readDraft = id => drafts.get(id) || { text: '', attachments: [] }
export function sessionDeleted(id) {
  drafts.delete(id)
  window.dispatchEvent(new CustomEvent('praimate:session-deleted', { detail: id }))
}

export function sessionGroup(chat, now = new Date()) {
  if (chat.Settings?.pinned && !chat.Settings?.archived) return 'Pinned'
  const value = new Date(chat.UpdatedAt || chat.CreatedAt)
  const day = date => Date.UTC(date.getFullYear(), date.getMonth(), date.getDate())
  const age = (day(now) - day(value)) / 86400000
  return age <= 0 ? 'Today' : age === 1 ? 'Yesterday' : age < 7 ? 'Previous 7 days' : 'Older'
}
