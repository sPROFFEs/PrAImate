<script>
  import { versionLabel } from './lib/versionLabel.js'
  import { isWorkerRun } from './lib/workerActivity.js'
  import { onMount, onDestroy } from 'svelte'
  import { api, onApproval } from './lib/api.js'
  import { appUpdateStatus, checkAppUpdate, installAppUpdate, restartUpdatedServer } from './lib/appUpdates.js'
  import { activePage, appEdition, pageRevision, prefetchCLIs, agentStudio, openChatId, openWorkerId, pendingTerm } from './lib/stores.js'
  import { visibleNavigation } from './lib/editionNavigation.js'
  import { assistantCodePayload } from './lib/codeReopen.js'
  import { initTheme, themeMode, setThemeMode } from './lib/theme.js'
  import logo from './assets/monke-icon.png'
  import mascot from './assets/monke-mascot.png'
  import { activityCounts, trackActivity, rememberView, restoreView } from './lib/workspaceActivity.js'
  let sessionPanel
  let tracking = false
  import SessionPanel from './lib/SessionPanel.svelte'
  import PrivacyNotice from './lib/PrivacyNotice.svelte'
  import DatabaseUnlock from './lib/DatabaseUnlock.svelte'
  import Toast from './lib/Toast.svelte'
  import ConfirmModal from './lib/ConfirmModal.svelte'
  import { assistantConfig, assistantTranscript, refreshAssistantConfig, matchesShortcut, beginCapture, cancelCapture } from './lib/voiceInput.js'
  let assistantOpen = false, assistantComponent = null, assistantPhase = ''
  let globalVoiceCapture = null, globalVoiceHeld = false, globalVoiceBusy = false, globalVoiceError = '', globalVoiceCode = '', globalVoiceGeneration = 0
  async function openAssistant() {
    assistantOpen = true
    if (!assistantComponent) assistantComponent = (await import('./lib/AssistantPanel.svelte')).default
  }
  async function startGlobalVoice() {
    if (globalVoiceHeld || globalVoiceBusy) return
    globalVoiceHeld = true; globalVoiceGeneration++; globalVoiceError = ''
    const generation = globalVoiceGeneration
    try { const next = await beginCapture(); if (generation !== globalVoiceGeneration || !globalVoiceHeld) { next.cancel(); return }; globalVoiceCapture = next; next.onLimit = finishGlobalVoice }
    catch(e) { if (generation === globalVoiceGeneration) { globalVoiceError = String(e); globalVoiceHeld = false } }
  }
  async function finishGlobalVoice() {
    if (!globalVoiceHeld) return
    globalVoiceHeld = false
    if (!globalVoiceCapture) { cancelCapture(); return }
    globalVoiceBusy = true
    const generation = globalVoiceGeneration
    try {
      const recording = globalVoiceCapture; globalVoiceCapture = null
      const audio = await recording.finish()
      if (generation !== globalVoiceGeneration) return
      const result = await api.transcribeVoice(audio, {page:$activePage,chat_id:$openChatId || '',agent_id:$agentStudio?.id || ''})
      if (generation !== globalVoiceGeneration) return
      await openAssistant()
      if (generation !== globalVoiceGeneration) return
      assistantTranscript.set({text:result.text,autoSend:!!$assistantConfig?.voice?.auto_send})
    } catch(e) { globalVoiceError = String(e) } finally { globalVoiceBusy = false }
  }
  function cancelGlobalVoice() { globalVoiceGeneration++; globalVoiceHeld = false; globalVoiceCapture?.cancel(); globalVoiceCapture = null; cancelCapture(); if (globalVoiceBusy) api.cancelVoice().catch(() => {}) }
  $: if (!$assistantConfig?.voice?.enabled && (globalVoiceHeld || globalVoiceBusy)) cancelGlobalVoice()
  function globalVoiceKeyup(e) { if (globalVoiceHeld && (e.code || e.key) === globalVoiceCode) finishGlobalVoice() }
  function globalVoiceBlur() { if (globalVoiceHeld) cancelGlobalVoice() }
  async function toggleAssistant() {
    assistantOpen = !assistantOpen
    if (assistantOpen && !assistantComponent) assistantComponent = (await import('./lib/AssistantPanel.svelte')).default
  }

  // Lucide-style outline icon paths (24x24 viewBox, stroke-based).
  const icons = {
		dashboard: 'M3 3h7v7H3zM14 3h7v4h-7zM14 11h7v10h-7zM3 14h7v7H3z',
    code: 'M8 9l-4 3 4 3M16 9l4 3-4 3M13 5l-2 14',
    chats: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z',
    studio: 'M3 3h18v18H3zM3 9h18M9 21V9',
    documents: 'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z M14 2v6h6 M16 13H8 M16 17H8 M10 9H8',
    run: 'M12 8V4m0 0h4m-4 0H8m-4 9a8 8 0 0 1 16 0v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2zM9 14h.01M15 14h.01',
    workers: 'M12 5v4M12 9l-7 5M12 9l7 5M3 14h4v4H3zM17 14h4v4h-4zM10 1h4v4h-4z',
    skills: 'M12 2l2.4 7.4 7.6 2.6-7.6 2.6L12 22l-2.4-7.4L2 12l7.6-2.6z',
    clis: 'M4 17l6-6-6-6M12 19h8M2 4a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2z',
    mcp: 'M12 22v-5M9 8V2M15 8V2M6 8h12v5a6 6 0 0 1-12 0z',
    server: 'M4 3h16v7H4zM4 14h16v7H4zM8 6.5h.01M8 17.5h.01M12 6.5h5M12 17.5h5',
    localllm: 'M4 4h16v16H4zM9 9h6v6H9zM9 1v3M15 1v3M9 20v3M15 20v3M1 9h3M1 15h3M20 9h3M20 15h3',
    settings:
      'M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
    sun: 'M12 17a5 5 0 1 0 0-10 5 5 0 0 0 0 10zM12 1v2M12 21v2M4.2 4.2l1.4 1.4M18.4 18.4l1.4 1.4M1 12h2M21 12h2M4.2 19.8l1.4-1.4M18.4 5.6l1.4-1.4',
    monitor: 'M3 3h18v14H3zM8 21h8M12 17v4',
    moon: 'M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8z',
    info: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20zM12 10v7M12 7h.01',
    chevronLeft: 'M15 18l-6-6 6-6',
    chevronRight: 'M9 18l6-6-6-6',
  }

  // Sidebar collapse — icons-only rail. Persisted to localStorage so it
  // survives reloads; default expanded on first run.
  let collapsed = false
  let workerApprovals = []
  let workerApprovalError = ''
  async function answerWorkerApproval(request, allow, always = false) {
    try {
      await api.resolveApproval(request.id, allow, always)
      workerApprovals = workerApprovals.filter((item) => item.id !== request.id)
      workerApprovalError = ''
    } catch (e) { workerApprovalError = String(e) }
  }
  try {
    collapsed = localStorage.getItem('praimate:sidebar-collapsed') === '1'
  } catch {}
  function toggleCollapsed() {
    collapsed = !collapsed
    try {
      localStorage.setItem('praimate:sidebar-collapsed', collapsed ? '1' : '0')
    } catch {}
  }

  // Code-oriented order: lead with the live coding terminal, then
  // conversations and agents, with config last.
  const pageDefinitions = [
    { id: 'dashboard', label: 'Dashboard', icon: icons.dashboard, load: () => import('./pages/Dashboard.svelte') },
    { id: 'code', label: 'Code', icon: icons.code, load: () => import('./pages/Code.svelte') },
    { id: 'chats', label: 'Chats', icon: icons.chats, load: () => import('./pages/Chats.svelte') },
    { id: 'studio', label: 'Studio', icon: icons.studio, load: () => import('./pages/Studio.svelte') },
    { id: 'documents', label: 'Documents', icon: icons.documents, load: () => import('./pages/Documents.svelte') },
    { id: 'agents', label: 'Agents', icon: icons.run, load: () => import('./pages/Agents.svelte') },
    { id: 'workers', label: 'Workers', icon: icons.workers, load: () => import('./pages/Workers.svelte') },
    { id: 'skills', label: 'Skills', icon: icons.skills, load: () => import('./pages/Skills.svelte') },
    { id: 'clis', label: 'CLI & Tools', icon: icons.clis, load: () => import('./pages/CLIs.svelte') },
    { id: 'localllm', label: 'Local LLM', icon: icons.localllm, load: () => import('./pages/LocalLLM.svelte') },
    { id: 'mcp', label: 'MCP', icon: icons.mcp, load: () => import('./pages/MCP.svelte') },
    { id: 'server', label: 'Server', icon: icons.server, load: () => import('./pages/Server.svelte') },
    { id: 'settings', label: 'Settings', icon: icons.settings, load: () => import('./pages/Settings.svelte') },
    { id: 'about', label: 'About', icon: icons.info, load: () => import('./pages/About.svelte') },
  ]
  $: pages = visibleNavigation(pageDefinitions, $appEdition, window.praimateRemote?.status?.identity?.role)

  // Load only the surface the user is looking at. In particular, detached
  // windows no longer parse the full main UI and the main window does not pay
  // CodeMirror's memory cost until Studio/agent editing is opened.
  let pageComponent = null
  let requestedPage = ''
  let pageLoadToken = 0
  let mainContent
	let pageLoadError = ''
  async function loadPage(id) {
    if (requestedPage === id && pageComponent) return
    if (window.praimateMobile) mainContent?.scrollTo({top:0,left:0})
    requestedPage = id
    pageLoadError = ''
    pageComponent = null
    const token = ++pageLoadToken
    const page = pages.find((item) => item.id === id) || pages[0]
    try {
      const module = await page.load()
      if (token === pageLoadToken) pageComponent = module.default
    } catch (e) {
      if (token === pageLoadToken) pageLoadError = `Could not load ${page.label}: ${String(e)}`
    }
  }

  let specialComponent = null
  let specialError = ''
  let requestedSpecial = ''
  let specialLoadToken = 0
  async function loadSpecial(kind) {
    if (requestedSpecial === kind && specialComponent) return
    requestedSpecial = kind
    specialComponent = null
    specialError = ''
    const token = ++specialLoadToken
    const loaders = {
      detached: () => import('./pages/DetachedSession.svelte'),
      workerMonitor: () => import('./pages/WorkerExecution.svelte'),
      editor: () => import('./pages/Editor.svelte'),
      agentStudio: () => import('./pages/AgentStudio.svelte'),
    }
    try {
      const module = await loaders[kind]()
      if (token === specialLoadToken) specialComponent = module.default
    } catch (e) {
      if (token === specialLoadToken) specialError = `Could not load window: ${String(e)}`
    }
  }

  const cleanup = []
  onDestroy(() => {
    window.removeEventListener('keydown', handleKeydown)
    window.removeEventListener('keyup', globalVoiceKeyup)
    window.removeEventListener('blur', globalVoiceBlur)
    if (globalVoiceHeld || globalVoiceBusy) cancelGlobalVoice()
    cleanup.forEach((dispose) => dispose?.())
  })

  let health = null
  // Detached chat/terminal children are presentation-only processes. Detect
  // them before asking for the encrypted DB password; the main process owns
  // the database and sends this window only its scoped session data.
  let detachedMode = null
  // Studio mode: this process was spawned as a document-editor window —
  // render the Editor shell instead of the main app.
  let editorMode = null
  // First-run setup when no launcher config exists yet.
  let firstRun = null
  let privacyNotice = null
  let databaseLock = null
  let closeBlocked = null
  let updatingApp = false
  let updateError = ''
  let dismissedUpdate = null
  $: availableUpdate = $appUpdateStatus !== dismissedUpdate && ($appUpdateStatus?.hasUpdate || $appUpdateStatus?.restartRequired) ? $appUpdateStatus : null

  async function applyUpdate() {
    updatingApp = true
    updateError = ''
    try {
      if (availableUpdate?.restartRequired) await restartUpdatedServer(availableUpdate)
      else await installAppUpdate(availableUpdate)
    } catch (e) {
      updateError = String(e)
    } finally {
      updatingApp = false
    }
  }

  async function loadUnlockedApp() {
    try { appEdition.set((await api.about()).edition || 'desktop') } catch {}
    await refreshAssistantConfig().catch(() => {})
    try {
      editorMode = await api.editorMode()
    } catch {
      editorMode = { active: false }
    }
    try {
      privacyNotice = await api.privacyNotice()
    } catch {
      privacyNotice = { required: true }
    }
    try {
      firstRun = await api.firstRun()
    } catch {
      firstRun = { needed: false }
    }
    try {
      health = await api.health()
    } catch (e) {
      health = { ok: false, error: String(e) }
    }

    // Warm the CLI & Tools detection cache in the background so the tab
    // opens instantly instead of probing on first view. Only for the
    // main app window (skip in editor/setup modes).
    if (editorMode && !editorMode.active && !firstRun?.needed) {
      if (!tracking) {
        tracking = true
        await restoreView(pages)
        cleanup.push(rememberView(), trackActivity())
      }
      prefetchCLIs()
      checkAppUpdate().catch(() => {})
    }
    if (window.praimateRemote) window.dispatchEvent(new Event('praimate:app-ready'))
  }

  let zoomLevel = 1.0;

  function handleKeydown(e) {
    if (sessionPanel && (e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'k'
        && !e.isComposing && !e.defaultPrevented && !e.target?.closest?.('.xterm, .cm-editor')
        && !document.querySelector('[aria-modal="true"]')) {
      e.preventDefault()
      if (!e.repeat) sessionPanel.search()
      return
    }
    if (databaseLock?.unlocked && $assistantConfig?.voice?.enabled && matchesShortcut(e,$assistantConfig.voice.shortcut)) {
      if (!document.activeElement?.closest('[data-voice-composer]') && !document.querySelector('.picker-backdrop')) { e.preventDefault(); if (!e.repeat) { globalVoiceCode = e.code || e.key; startGlobalVoice() } }
      return
    }
    if (databaseLock?.unlocked && !e.repeat && matchesShortcut(e, $assistantConfig?.shortcut)) { e.preventDefault(); toggleAssistant(); return }
    if (e.key === 'Escape' && assistantOpen) { assistantOpen = false; return }
    if (e.ctrlKey || e.metaKey) {
      if (e.key === '=' || e.key === '+') {
        e.preventDefault()
        zoomLevel = Math.min(zoomLevel + 0.1, 3.0)
        document.body.style.zoom = zoomLevel
      } else if (e.key === '-') {
        e.preventDefault()
        zoomLevel = Math.max(zoomLevel - 0.1, 0.5)
        document.body.style.zoom = zoomLevel
      } else if (e.key === '0') {
        e.preventDefault()
        zoomLevel = 1.0
        document.body.style.zoom = zoomLevel
      }
    }
  }

  onMount(async () => {
    window.addEventListener('praimate:open-assistant', openAssistant)
    cleanup.push(()=>window.removeEventListener('praimate:open-assistant', openAssistant))
    const closeMobileAssistant=()=>assistantOpen=false
    window.addEventListener('praimate:close-assistant',closeMobileAssistant)
    cleanup.push(()=>window.removeEventListener('praimate:close-assistant',closeMobileAssistant))
    window.addEventListener('keydown', handleKeydown)
    window.addEventListener('keyup', globalVoiceKeyup)
    window.addEventListener('blur', globalVoiceBlur)
    cleanup.push(initTheme())
    try {
      detachedMode = await api.detachedMode()
    } catch {
      detachedMode = { active: false }
    }
    if (detachedMode?.active) {
      // A Studio/Chat/Terminal child must acknowledge the broker before
      // loading its potentially heavy surface. This keeps the parent launch
      // call bounded even when a project tree or editor bundle is large.
      try { await api.detachedRendererReady() } catch {}
      return
    }
    cleanup.push(onApproval((request) => {
      if ((isWorkerRun(request.chatId) || request.chatId?.startsWith('assistant-')) && !workerApprovals.some(item => item.id === request.id)) workerApprovals = [...workerApprovals, request]
    }))
    if (window.runtime?.EventsOn) {
      if (window.praimateRemote) {
        const restoreApprovals = async () => {
          try { const activity = await api.remoteActivity(); workerApprovals = activity.approvals.filter(request => isWorkerRun(request.chatId) || request.chatId?.startsWith('assistant-')) } catch {}
        }
        cleanup.push(window.runtime.EventsOn('praimate:remote-resync', restoreApprovals))
        cleanup.push(window.runtime.EventsOn('praimate:remote-resync', () => {
          if ($appUpdateStatus?.restartRequested) checkAppUpdate().catch(() => {})
        }))
        restoreApprovals()
      }
      cleanup.push(window.runtime.EventsOn('praimate:approval-resolved', request => { workerApprovals = workerApprovals.filter(item => item.id !== request.id) }))
      cleanup.push(window.runtime.EventsOn('assistant:config', config => assistantConfig.set(config)))
      cleanup.push(window.runtime.EventsOn('assistant:appearance', theme => setThemeMode(theme)))
      cleanup.push(window.runtime.EventsOn('assistant:navigate', event => { const terminal = assistantCodePayload(event); if (terminal) pendingTerm.set(terminal); agentStudio.set(event.agent_id ? {id:event.agent_id} : null); if (event.chat_id) openChatId.set(event.chat_id); activePage.set(event.page); pageRevision.update(value => value + 1); if (event.worker_id) openWorkerId.set(event.worker_id) }))
      cleanup.push(window.runtime.EventsOn('assistant:event', event => { assistantPhase = event.phase; if (['completed','failed','cancelled'].includes(event.phase)) workerApprovals = workerApprovals.filter(request => !request.chatId?.startsWith('assistant-')) }))
      cleanup.push(window.runtime.EventsOn('praimate:close-blocked', (event) => { closeBlocked = event }))
    }
    // A genuinely fresh install chooses between a new workspace and an
    // existing backup before creating a database password. A cloned backup
    // already carries its encrypted DB and password envelope, so creating a
    // new local DB first would make the restore impossible by construction.
    try {
      firstRun = await api.firstRun()
    } catch {
      firstRun = { needed: false, beforeUnlock: false }
    }
    try {
      databaseLock = await api.databaseLockStatus()
    } catch (e) {
      databaseLock = { unlocked: false, setupRequired: false, error: String(e) }
    }
    if (databaseLock?.unlocked) {
      await loadUnlockedApp()
    }
  })

  async function databaseUnlocked(event) {
    databaseLock = { ...databaseLock, unlocked: true, setupRequired: false }
    await loadUnlockedApp()
  }

  async function setupDone() {
    firstRun = { ...firstRun, needed: false }
    try {
      databaseLock = await api.databaseLockStatus()
    } catch (e) {
      databaseLock = { unlocked: false, setupRequired: false, error: String(e) }
    }
    if (databaseLock?.unlocked) await loadUnlockedApp()
  }

  function privacyAccepted() {
    privacyNotice = { ...privacyNotice, required: false }
  }

  // Quick theme cycle in the sidebar footer: dark → light → system.
  const modeOrder = ['dark', 'light', 'system']
  function cycleTheme() {
    const next = modeOrder[(modeOrder.indexOf($themeMode) + 1) % modeOrder.length]
    setThemeMode(next)
  }
  $: themeIcon =
    $themeMode === 'dark' ? icons.moon : $themeMode === 'light' ? icons.sun : icons.monitor

  // Re-key the page component on navigation (and explicit attach revisions)
  // so Code/Chats consume freshly queued cross-page requests.
  $: current = pages.find((p) => p.id === $activePage) || pages[0]
  $: if (detachedMode?.active) loadSpecial(detachedMode.kind === 'studio' ? 'editor' : detachedMode.kind === 'workers' ? 'workerMonitor' : 'detached')
  $: if (!detachedMode?.active && editorMode?.active) loadSpecial('editor')
  $: if (!detachedMode?.active && editorMode && !editorMode.active && $agentStudio) loadSpecial('agentStudio')
  $: if (!detachedMode?.active && editorMode && !editorMode.active && !firstRun?.needed && !$agentStudio) loadPage($activePage)
</script>

{#if assistantOpen && assistantComponent && databaseLock?.unlocked}<svelte:component this={assistantComponent} on:close={() => assistantOpen = false} />{/if}

{#if !detachedMode}
  <div class="boot-screen">Preparing PrAImate…</div>
{:else if detachedMode.active}
  {#if specialComponent}
    {#if detachedMode.kind === 'studio'}<svelte:component this={specialComponent} folder={detachedMode.folder} chatId={detachedMode.sessionId} />{:else}<svelte:component this={specialComponent} mode={detachedMode} />{/if}
  {:else if specialError}<div class="boot-screen"><div class="banner">{specialError}</div></div>{:else}<div class="boot-screen">Opening session…</div>{/if}
{:else if !databaseLock}
  <div class="boot-screen">Preparing secure storage…</div>
{:else if firstRun?.needed && firstRun?.beforeUnlock}
  {#await import('./pages/Setup.svelte')}<div class="boot-screen">Preparing setup…</div>
  {:then setup}<svelte:component this={setup.default} defaultRoot={firstRun.defaultRoot} on:done={setupDone} />
  {:catch err}<div class="banner" role="alert">{String(err)}</div>{/await}
{:else if !databaseLock.unlocked}
  <DatabaseUnlock info={databaseLock} on:unlocked={databaseUnlocked} />
{:else if editorMode?.active}
  {#if specialComponent}<svelte:component this={specialComponent} folder={editorMode.folder} chatId={editorMode.chatId} />{:else if specialError}<div class="boot-screen"><div class="banner">{specialError}</div></div>{:else}<div class="boot-screen">Opening Studio…</div>{/if}
{:else if editorMode && firstRun?.needed}
  {#await import('./pages/Setup.svelte')}<div class="boot-screen">Preparing setup…</div>
  {:then setup}<svelte:component this={setup.default} defaultRoot={firstRun.defaultRoot} on:done={setupDone} />
  {:catch err}<div class="banner" role="alert">{String(err)}</div>{/await}
{:else if editorMode && $agentStudio}
  {#key $agentStudio.id ?? 'new'}
    {#if specialComponent}<svelte:component this={specialComponent} />{:else if specialError}<div class="boot-screen"><div class="banner">{specialError}</div></div>{:else}<div class="boot-screen">Opening agent studio…</div>{/if}
  {/key}
{:else if editorMode}
<div class="shell">
  <nav class="sidebar" class:collapsed aria-label="Main navigation">
    <!-- Collapsed: the logo itself is the expand button (no floating
         chevron overlapping the icon). Expanded: logo + wordmark + a
         collapse chevron pinned to the right edge. -->
    <div class="brand">
      {#if collapsed}
        <button class="brand-toggle" on:click={toggleCollapsed} title="Expand sidebar" aria-label="Expand sidebar" aria-expanded="false"><img src={logo} alt="PrAImate" /></button>
      {:else}<img src={logo} alt="PrAImate" />{/if}
      {#if !collapsed}
        <span>PrAImate{#if $appEdition === 'server'}<small style="display:block;font-size:10px;letter-spacing:.08em;color:var(--accent)">SERVER</small>{/if}</span>
        <button
          class="icon-btn collapse-btn"
          title="Collapse sidebar"
          aria-label="Collapse sidebar" aria-expanded="true"
          on:click|stopPropagation={toggleCollapsed}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d={icons.chevronLeft} /></svg>
        </button>
      {/if}
    </div>
    {#each pages as p}
      {#if p.id === 'dashboard' || p.id === 'agents' || p.id === 'clis'}
        <div class="nav-group" aria-hidden="true">{#if !collapsed}{p.id === 'dashboard' ? 'Workspace' : p.id === 'agents' ? 'Automation' : 'Configure'}{/if}</div>
      {/if}
      <button
        class="nav-item"
        class:active={$activePage === p.id}
        title={collapsed ? p.label : ''}
        aria-label={p.label} aria-current={$activePage === p.id ? 'page' : undefined}
        on:click={() => activePage.set(p.id)}>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d={p.icon} /></svg>
        {#if !collapsed}<span class="nav-label">{p.label}</span>{/if}
        {#if $activityCounts[p.id]}<span class="nav-count" title={$activityCounts[p.id] + ' running'}>{$activityCounts[p.id]}</span>{/if}
      </button>
    {/each}
    <div style="flex:1"></div>
    <div class="sessions-slot" hidden={collapsed}><SessionPanel bind:this={sessionPanel} {pages} /></div>
    <button class="mascot assistant-toggle" class:assistant-working={['loading','thinking','approval','executing'].includes(assistantPhase)} style="background-image:url({mascot})" aria-label="Open PrAImate assistant" title={assistantPhase && !['completed','cancelled','failed'].includes(assistantPhase) ? 'Assistant · '+assistantPhase : 'PrAImate Assistant'} on:click={toggleAssistant}></button>
    <div class="sidebar-footer">
      {#if health}
        {#if health.ok}
          <span class="pill ok">v{health.version}</span>
        {:else}
          <span class="pill err">backend error</span>
        {/if}
      {:else}
        <span></span>
      {/if}
      <button class="icon-btn" title="Theme: {$themeMode}" aria-label="Theme: {$themeMode}. Switch theme" on:click={cycleTheme}>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d={themeIcon} /></svg>
      </button>
    </div>
  </nav>

  <main class="main" data-page={$activePage} bind:this={mainContent}>
    {#if availableUpdate}
      <div class="update-banner" role="alert">
        <div class="update-copy">
          <span class="update-tag">UPDATE</span>
          {#if availableUpdate.restartRequired}
            <span>{availableUpdate.restartRequested ? 'Server restart requested.' : (availableUpdate.installed ? `Server ${versionLabel(availableUpdate.installed)} installed.` : 'Server update installed.')} {availableUpdate.restartRequested ? '' : 'Restart Server to activate it.'}</span>
          {:else}
            <span>PrAImate <strong>{versionLabel(availableUpdate.latest)}</strong> available (currently {versionLabel(availableUpdate.current)})</span>
          {/if}
        </div>
        <div class="update-actions">
          {#if updateError}<span class="update-err">{updateError}</span>{/if}
          {#if availableUpdate.restartRequired && availableUpdate.canRestart && !availableUpdate.restartRequested}
            <button class="btn sm primary" type="button" on:click={applyUpdate} disabled={updatingApp}>Restart server</button>
          {:else if availableUpdate.hasUpdate}
            <button class="btn sm primary" type="button" on:click={applyUpdate} disabled={updatingApp}>
              {availableUpdate.edition === 'server' ? (updatingApp ? 'Installing update…' : 'Install server update') : (updatingApp ? 'Updating & restarting…' : 'Update & restart')}
            </button>
          {/if}
          <button class="btn sm" type="button" aria-label="Dismiss update" on:click={() => (dismissedUpdate = availableUpdate)} disabled={updatingApp}>
            ✕
          </button>
        </div>
      </div>
    {/if}
    {#if health && !health.ok}
      <div class="banner">Backend failed to initialise: {health.error}</div>
    {/if}
    {#key `${$activePage}:${$pageRevision}`}
      {#if pageLoadError}<div class="banner" role="alert">{pageLoadError}</div>{:else if pageComponent}<svelte:component this={pageComponent} />{:else}<div class="boot-screen">Opening {current.label}…</div>{/if}
    {/key}
  </main>
</div>
{:else}
  <div class="boot-screen">Preparing PrAImate…</div>
{/if}

{#if globalVoiceHeld || globalVoiceBusy || globalVoiceError}
  <div class="global-voice" role="status"><span>{globalVoiceError || (globalVoiceHeld ? 'Listening… Release the shortcut to transcribe.' : 'Transcribing locally…')}</span><button class="btn sm" on:click={() => { cancelGlobalVoice(); globalVoiceError = '' }}>Cancel</button></div>
{/if}
<Toast />
<ConfirmModal />

{#each workerApprovals as request (request.id)}
  <div class="picker-backdrop">
    <div class="picker" role="dialog" aria-modal="true" aria-label="Application action approval" style="max-width:560px">
      <div class="picker-head"><strong class="grow">{request.chatId?.startsWith('assistant-') ? 'Assistant' : 'Worker'} requests {request.tool}</strong></div>
      <div class="picker-body" style="padding:16px;white-space:pre-wrap;overflow-wrap:anywhere">{request.detail}</div>
      {#if workerApprovalError}<p role="alert" style="padding:0 16px;color:var(--err)">{workerApprovalError}</p>{/if}
      <div class="picker-actions">
        <button on:click={() => answerWorkerApproval(request, false)}>Deny</button>
        <button on:click={() => answerWorkerApproval(request, true)}>Allow once</button>
        <button on:click={() => answerWorkerApproval(request, true, true)}>{request.chatId?.startsWith('assistant-') ? 'Allow for this session' : 'Allow for this chat'}</button>
      </div>
    </div>
  </div>
{/each}

{#if closeBlocked}
  <div class="picker-backdrop">
    <div class="picker" role="dialog" aria-modal="true" aria-label="Detached windows are still open" style="max-width:520px">
      <div class="picker-head"><strong class="grow">Close secondary windows first</strong><button class="picker-x" on:click={() => (closeBlocked = null)}>×</button></div>
      <div class="picker-body" style="padding:16px">
        <p style="margin-top:0">PrAImate stays open while {closeBlocked.count} secondary session window{closeBlocked.count === 1 ? ' is' : 's are'} running. Close those windows, then close PrAImate.</p>
        {#each closeBlocked.windows || [] as child}
          <div class="card-sub">• {child.title} <span class="pill">{child.kind}</span></div>
        {/each}
      </div>
      <div class="picker-foot" style="justify-content:flex-end"><button class="btn primary" on:click={() => (closeBlocked = null)}>Keep PrAImate open</button></div>
    </div>
  </div>
{/if}

{#if !detachedMode?.active && databaseLock?.unlocked && privacyNotice?.required && !editorMode?.active}
  <PrivacyNotice on:accepted={privacyAccepted} />
{/if}

<style>
  .update-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 10px 14px;
    margin: 0 0 14px 0;
    background: color-mix(in oklch, var(--accent) 15%, var(--bg-panel));
    border: 1px solid var(--accent);
    border-radius: var(--radius-sm, 6px);
    color: var(--text);
  }
  .update-copy {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
  }
  .update-tag {
    font-size: 10px;
    font-weight: 700;
    background: var(--accent);
    color: var(--accent-fg);
    padding: 2px 6px;
    border-radius: 4px;
    letter-spacing: 0.5px;
  }
  .update-actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .update-err {
    color: var(--err);
    font-size: 12px;
  }
  .picker-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 12px 16px;
  }

  .global-voice { position:fixed; z-index:850; right:22px; top:22px; display:flex; align-items:center; gap:12px; max-width:calc(100vw - 44px); padding:12px 16px; background:var(--bg-panel, #202329); color:var(--text); border:1px solid var(--border); border-radius:12px; box-shadow:var(--shadow-overlay); font-size:13px; }
  .assistant-working { filter:drop-shadow(0 0 6px var(--accent)); }
  .assistant-toggle { display:block; height:96px; pointer-events:auto; opacity:1; -webkit-mask-image:none; mask-image:none; cursor:pointer; background-color:transparent; background-position:center; border:none; padding:0; image-rendering:auto; filter:drop-shadow(0 2px 2px #0003); transition:transform .18s var(--ease),filter .18s var(--ease); }
  .nav-count { margin-left:auto; background:var(--accent); color:var(--bg); padding:1px 6px; border-radius:12px; font-size:11px; }
  .collapsed .nav-count { font-size:0; width:6px; height:6px; padding:0; position:absolute; right:3px; top:4px; }
  .nav-item { position:relative; }
  .sidebar.collapsed .assistant-toggle { display:block; height:44px; margin:4px 0; }
  .assistant-toggle:hover { transform:translateY(-2px); filter:drop-shadow(0 4px 5px #0004); }
  .assistant-toggle.assistant-working { filter:drop-shadow(0 0 6px var(--accent)); }
  @media(prefers-reduced-motion:reduce) { .assistant-toggle { transition:none; } .assistant-toggle:hover { transform:none; } }
  .assistant-toggle:focus-visible { outline:2px solid var(--accent); outline-offset:3px; border-radius:12px; }
</style>
