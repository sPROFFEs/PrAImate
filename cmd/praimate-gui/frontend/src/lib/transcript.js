import { writable } from 'svelte/store'

const size = 60

// Only keep the visible page and a stack of message IDs. The 61st row tells
// us when to offer another page or when a disconnected client missed a page.
export function transcript(api) {
  const state = writable({ loading: false })
  let generation = 0, id, rows = [], cursors = [], more = false, expanded = false
  function publish(loading) {
    state.set({ loading, older: more, newer: cursors.length > 0, expanded })
  }
  function reset() {
    generation++
    id = null
    rows = []
    cursors = []
    more = expanded = false
    publish(false)
  }
  async function load(chat, direction = 'refresh') {
    if (chat !== id) { reset(); id = chat }
    const current = ++generation
    const base = rows
    let stack = []
    if (direction === 'older' && more) stack = [...cursors, rows[0].ID]
    if (direction === 'newer') stack = cursors.slice(0, -1)
    const after = direction === 'refresh' && !cursors.length && !expanded ? base.at(-1)?.ID || 0 : 0
    publish(true)
    try {
      const all = direction === 'find'
      const page = (await (all ? api.chatMessages(chat) : api.chatMessagePage(chat, stack.at(-1) || 0, after))) || []
      if (current !== generation) return null
      const next = after ? base.concat(page) : page
      more = !all && (next.length > size || (!!after && more))
      rows = all ? next : next.slice(-size)
      expanded = all
      cursors = stack
      return rows
    } finally {
      if (current === generation) publish(false)
    }
  }
  return { subscribe: state.subscribe, reset, load }
}
