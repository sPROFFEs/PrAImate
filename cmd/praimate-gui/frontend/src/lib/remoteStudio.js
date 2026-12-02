// The web client owns its windows; the server prepares persistent project/chat
// state without requiring or launching a native editor on the host.
export function remoteStudio(client, openWindow, origin, version, workspaceChanged = () => {}, openNative = null) {
  async function openRoute(prepare) {
    const target = openNative ? null : openWindow('about:blank', '_blank')
    if (!openNative && !target) throw new Error('Allow pop-up windows to open the project editor')
    try {
      const route = await prepare()
      if (openNative) await openNative(route)
      else target.location = `${origin}/#${new URLSearchParams(route)}`
      return route.chat || route.workspace
    } catch (error) {
      target?.close()
      throw error
    }
  }

  function open(folder, chatId = '', config = null) {
    return openRoute(async () => {
      if (!chatId && config) {
        const result = await client.call('projects.prepare', [folder, config.agent || '', config.cli || 'claude', config.model || '', config.tools ?? 'edits', config.localEndpoint || '', config.localModel || ''])
        return { workspace: result.workspace, chat: result.chatId }
      }
      return { workspace: await client.call('projects.validate', [folder]), chat: chatId }
    })
  }
  return {
    open,
    openChat: id => openRoute(async () => {
      const chats = await client.call('api.ListChats', [])
      const chat = chats.find(item => item.ID === id)
      if (!chat) throw new Error('Conversation not found')
      return { workspace: await client.call('projects.validate', [chat.WorkspacePath]), chat: id }
    }),
    status: () => ({state:'installed',remote:true,binaryPath:openNative ? 'Server editor' : 'Browser editor',version,backendRunning:true}),
    openProject: (folder, cli, model, agent, tools) => open(folder, '', {cli,model,agent,tools}),
    openEditor: (folder, agent, cli, model, chatId, localEndpoint, ignoredKey, localModel) => open(folder, chatId, {agent,cli,model,localEndpoint,localModel}),
    async saveConfig(...args) {
      const workspace = args[8] ? await client.call('projects.validate', [args[8]]) : ''
      if (workspace) args[8] = workspace
      const result = await client.call('api.SaveStudioConfig', args)
      if (workspace) workspaceChanged(workspace)
      return result
    },
  }
}
