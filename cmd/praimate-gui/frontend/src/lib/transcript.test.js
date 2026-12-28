import test from 'node:test'
import assert from 'node:assert/strict'
import { get } from 'svelte/store'
import { transcript } from './transcript.js'

function fixture() {
  const calls = []
  const rows = Array.from({length:1000}, (_,i) => ({ID:i+1}))
  const history = transcript({
    chatMessagePage: async (chat,before,after) => {
      calls.push([chat,before,after])
      return rows.filter(r => (!before || r.ID < before) && r.ID > after).slice(-61)
    },
    chatMessages:async () => [...rows]
  })
  return { calls, rows, history }
}

test('message window never skips a boundary on backward and forward navigation', async () => {
  const { rows, history } = fixture()
  let page = await history.load('chat')
  const seen = [...page]
  while (get(history).older) {
    page = await history.load('chat','older')
    assert.ok(page.length <= 60)
    seen.unshift(...page)
  }
  assert.deepEqual(seen,rows)
  while (get(history).newer) page = await history.load('chat','newer')
  assert.deepEqual(page,rows.slice(-60))
})

test('incremental refresh, a gap during reconnect, and full text find', async () => {
  const { calls, rows, history } = fixture()
  await history.load('chat')
  rows.push({ID:1002})
  assert.deepEqual(await history.load('chat'),rows.slice(-60))
  assert.deepEqual(calls.at(-1),['chat',0,1000])
  rows.push(...Array.from({length:400},(_,i)=>({ID:1003+i})))
  assert.deepEqual(await history.load('chat'),rows.slice(-60))
  assert.deepEqual(await history.load('chat','find'),rows)
  assert.deepEqual(await history.load('chat','latest'),rows.slice(-60))
  assert.equal(get(history).expanded,false)
})

test('an older response cannot overwrite a different conversation', async () => {
  let resolve
  const history = transcript({ chatMessagePage:id => id === 'a' ? new Promise(done=>resolve=done) : [{ID:1}] })
  const pending = history.load('a')
  assert.deepEqual(await history.load('b'),[{ID:1}])
  resolve([{ID:2}])
  assert.equal(await pending,null)
  assert.equal(get(history).loading,false)
})
