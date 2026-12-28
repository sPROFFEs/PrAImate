import test from 'node:test'
import assert from 'node:assert/strict'
import { get } from 'svelte/store'
import { activePage, openChatId, toast, dismissToast } from './stores.js'
import { activityCounts, restoreView, trackActivity } from './workspaceActivity.js'
import { sessionGroup } from './sessionList.js'

test('pinning takes precedence, dates are grouped by local calendar day', () => {
  const now = new Date(2026, 9, 26, 0, 5)
  const chat = { UpdatedAt:new Date(2026,9,25,23,55) }
  assert.equal(sessionGroup(chat,now),'Yesterday')
  assert.equal(sessionGroup({...chat,Settings:{pinned:true}},now),'Pinned')
  assert.equal(sessionGroup({...chat,Settings:{pinned:true,archived:true}},now),'Yesterday')
})

test('restore only permitted pages and respect an explicit navigation', async t => {
  let view = {page:'server'}
  globalThis.window = { go:{main:{App:{WorkspaceView:async()=>view}}} }
  t.after(() => { delete globalThis.window; activePage.set('dashboard'); openChatId.set(null) })
  const pages = [{id:'chats'}]
  await restoreView(pages)
  assert.equal(get(activePage),'dashboard')
  view = {page:'chats',chat:'last'}
  activePage.set('code')
  await restoreView(pages)
  assert.equal(get(activePage),'code')
  activePage.set('dashboard')
  await restoreView(pages)
  assert.equal(get(activePage),'chats')
  assert.equal(get(openChatId),'last')
})

test('worker progress deduplicates active IDs and completion notices, subscriptions released', async t => {
  const events = new Map()
  globalThis.document = new EventTarget()
  globalThis.window = Object.assign(new EventTarget(), {
    runtime:{EventsOn(name,handler){events.set(name,handler);return ()=>events.delete(name)}},
    go:{main:{App:{WorkspaceActivity:async()=>({counts:{code:2},workers:[]})}}}
  })
  const stop = trackActivity()
  t.after(() => {stop();dismissToast();delete globalThis.window;delete globalThis.document})
  await Promise.resolve()
  const emit = status => events.get('praimate:worker-update')({id:'run',status})
  emit('running')
  emit('running')
  assert.deepEqual(get(activityCounts),{code:2,workers:1})
  emit('review')
  assert.match(get(toast).title,/review/)
  dismissToast()
  emit('review')
  assert.equal(get(toast),null)
  stop()
  assert.equal(events.size,0)
})
