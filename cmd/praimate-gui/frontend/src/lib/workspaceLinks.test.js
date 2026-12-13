import test from 'node:test'
import assert from 'node:assert/strict'
import { installWorkspaceLinks } from './workspaceLinks.js'

function workspaceClick() {
  const scope = { dataset: { workspaceKind: 'workers', workspaceId: 'run', workspaceTask: 'task', workspaceAttempt: 'attempt' } }
  const anchor = { dataset: { workspaceTarget: 'docs/notes.md:7' }, closest: () => scope }
  return { button: 0, target: { closest: () => anchor }, preventDefault() { this.defaultPrevented = true } }
}

test('workspace clicks use the locally managed host and preserve the selected attempt', async () => {
  const root = { addEventListener(_type, handler) { this.click = handler } }
  const calls = []
  installWorkspaceLinks(root, {
    praimateRemote: {},
    praimateManagedHost: { native: { OpenWorkspaceLink: request => calls.push(request) } },
  }, assert.fail)
  const event = workspaceClick()
  root.click(event)
  await Promise.resolve()
  assert.equal(event.defaultPrevented, true)
  assert.deepEqual(calls, [{ Kind: 'workers', ID: 'run', Task: 'task', Attempt: 'attempt', Target: 'docs/notes.md:7' }])
})

test('browser clients cannot launch a file on the PrAImate Server host', async () => {
  const root = { addEventListener(_type, handler) { this.click = handler } }
  let failure
  installWorkspaceLinks(root, {
    praimateRemote: {},
    go: { main: { App: { OpenWorkspaceLink: () => assert.fail('unexpected backend invocation') } } },
  }, error => { failure = error })
  root.click(workspaceClick())
  await new Promise(resolve => setImmediate(resolve))
  assert.match(failure?.message || '', /local desktop app/)
})
