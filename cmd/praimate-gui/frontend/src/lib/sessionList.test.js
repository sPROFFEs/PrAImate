import test from 'node:test'
import assert from 'node:assert/strict'
import { get } from 'svelte/store'
import { sessionList, relativeTime, saveDraft, readDraft } from './sessionList.js'

test('late results cannot replace a new search and deletion heals an empty last page', async () => {
  let resolve
  const first = new Promise(done => { resolve = done })
  const backend = {
    sessionPage: (_, query, offset) => !query ? first : offset ? {} : { rows: Array.from({length:51}, (_, i) => ({ ID:String(i) })), activity: { '1':'live' } }
  }
  const list = sessionList('chat', backend)
  const pending = list.load()
  list.search('new')
  await list.load()
  resolve({ rows:[{ ID:'stale' }] })
  await pending
  assert.equal(get(list).rows.length,50)
  assert.ok(get(list).more && get(list).activity['1'] === 'live')
  await list.next()
  assert.equal(get(list).offset,0)
  assert.equal(get(list).rows[0].ID,'0')
})

test('elapsed time handles skew, invalid dates and older days', () => {
  const now = Date.parse('2026-03-03T00:00:00Z')
  assert.equal(relativeTime('2026-03-04',now),'Just now')
  assert.equal(relativeTime('invalid',now),'')
  assert.equal(relativeTime('2026-03-01',now),'2d ago')
})

test('drafts stay scoped to the original conversation and clear on send', () => {
  saveDraft('a','notes',[{path:'example'}])
  assert.equal(readDraft('b').text,'')
  assert.equal(readDraft('a').attachments[0].path,'example')
  saveDraft('a','',[])
  assert.equal(readDraft('a').text,'')
})
