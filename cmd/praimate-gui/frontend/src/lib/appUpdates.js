import { writable } from 'svelte/store'
import { api } from './api.js'
import { showConfirm } from './stores.js'

export const appUpdateStatus = writable(null)

export async function checkAppUpdate() {
  const info = await api.checkUpdate()
  appUpdateStatus.set(info)
}

export async function installAppUpdate(info) {
  await api.performUpdate()
  if (info?.edition !== 'server') return
  // Keep the installed version visible even if the connection drops after
  // the server finishes writing the bundle.
  appUpdateStatus.set({ ...info, installed: info.latest, hasUpdate: false, restartRequired: true })
  await checkAppUpdate().catch(() => {})
}

export async function restartUpdatedServer(info) {
  const accepted = await showConfirm({
    title: 'Restart PrAImate Server?',
    message: 'Restarting activates the installed update and interrupts active chats, workers and terminals. Wait for any work you want to finish.',
    confirmLabel: 'Restart server'
  })
  if (!accepted) return
  await window.praimateRemote.client.call('api.ServerRestart')
  appUpdateStatus.set({ ...info, restartRequested: true })
}
