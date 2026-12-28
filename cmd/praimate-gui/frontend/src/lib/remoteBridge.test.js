import test from 'node:test'
import assert from 'node:assert/strict'
import { installRemoteBridge } from './remoteBridge.js'
import { RemoteClient } from './remoteClient.js'

test('local managed Server uses native dialogs and windows with the remote workspace', async t => {
  const calls = []
  const window = new EventTarget()
  window.open = () => assert.fail('native Server attempted to open a browser popup')
  window.praimateManagedHost = { native: {
    PickFolder: async () => '/srv/chats',
    PickProjectFolder: async () => '/srv/code',
    PickToolPackage: async () => '/srv/verified-tool.tar.gz',
    OpenManagedWindow: async route => calls.push(['window', Object.fromEntries(new URLSearchParams(route))])
  }}
  t.mock.method(RemoteClient.prototype, 'events', () => {})
  const oldWindow = globalThis.window
  const oldLocation = globalThis.location
  globalThis.window = window
  globalThis.location = { hash: '', origin: 'https://server.example' }
  t.after(() => { globalThis.window = oldWindow; globalThis.location = oldLocation })

  const methods = ['projects.validate', 'api.SessionByID', 'terminals.claim', 'api.AssistantConfig', 'api.AssistantArtifactCatalog']
  const base = {id:'whisper-base', kind:'speech', name:'Whisper Base', artifact_id:'base', runtime_id:'whisper', installed:false}
  const respond = data => new Response(JSON.stringify(data))
  const fetchImpl = async (url, options) => {
    switch (new URL(url).pathname) {
      case '/v1/status':
        return respond({ protocol: 2, version: '1.3.12', identity: { role: 'admin' }, serverTime: new Date().toISOString() })
      case '/v1/methods':
        return respond(methods.map(name => ({ name })))
      case '/v1/call': {
        const { method, params } = JSON.parse(options.body)
        calls.push([method, ...params])
        if (method === 'api.SessionByID') return respond({ result: { ID: 'studio-1', WorkspacePath: '/srv/project' } })
        if (method === 'api.AssistantConfig') return respond({ result: {voice:{enabled:true,model_id:'whisper-base'}} })
        if (method === 'api.AssistantArtifactCatalog') return respond({ result: {items:[
          base, {kind:'speech', id:'whisper-small', installed:true},
          {artifact_id:'whisper', kind:'runtime', installed:true},
        ]} })
        return respond({ result: params[0] })
      }
      default: assert.fail(`Unexpected request ${url}`)
    }
  }

  await installRemoteBridge('native-owner', { fetchImpl })
  const app = window.go.main.App
  let reconnects = 0, updates = 0
  window.runtime.EventsOn('praimate:detached-connected', () => reconnects++)
  window.runtime.EventsOn('praimate:worker-update', () => updates++)
  await window.praimateRemote.client.onEvent({ name:'praimate:worker-update', payload:{id:'workers-1'} })
  assert.equal(updates, 1)
  assert.equal(reconnects, 0)
  assert.equal(await app.PickFolder(), '/srv/chats')
  assert.equal(await app.PickProjectFolder(), '/srv/code')
  assert.equal(await app.PickToolPackage(), '/srv/verified-tool.tar.gz')
  await app.DetachSession('chat', 'chat-1')
  await app.DetachSession('terminal', 'term-1')
  await app.DetachSession('workers', 'workers-1')
  await app.DetachSession('studio', 'studio-1')
  assert.deepEqual(calls, [
    ['projects.validate', '/srv/chats'],
    ['projects.validate', '/srv/code'],
    ['window', { page: 'chats', chat: 'chat-1' }],
    ['terminals.claim', 'term-1', false],
    ['window', { page: 'code', terminal: 'term-1' }],
    ['window', { page: 'workers', worker: 'workers-1' }],
    ['api.SessionByID', 'studio-1'],
    ['projects.validate', '/srv/project'],
    ['window', { workspace: '/srv/project', chat: 'studio-1' }],
  ])
  await assert.rejects(app.BeginVoiceCapture(), /Dictation needs Whisper Base/)
  base.installed = true
  assert.deepEqual(await app.BeginVoiceCapture(), {native:false,id:'client-capture'})
})
