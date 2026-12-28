<script>
  import { focusDialog } from '../lib/focusDialog.js'
  import { toolLevelsForCli, normalizeToolsForCli } from '../lib/chatTools.js'
  import ModelRefresh from '../lib/ModelRefresh.svelte'
  import { onMount, onDestroy, tick } from 'svelte'
  import { Terminal } from '@xterm/xterm'
  import { FitAddon } from '@xterm/addon-fit'
  import '@xterm/xterm/css/xterm.css'
  import { api } from '../lib/api.js'
  import SkillBindingsEditor from '../lib/SkillBindingsEditor.svelte'
  import SkillChoiceDraft from '../lib/SkillChoiceDraft.svelte'
  import { term } from '../lib/terminal.js'
  import { terminalRenderers } from '../lib/terminalRenderers.js'
  import { codeReopenPayload } from '../lib/codeReopen.js'
  import { localRoutingUnavailableMessage, supportsLocalRouting } from '../lib/localRouting.js'
  import { localChoice, localChoiceKey } from '../lib/localModelChoice.js'
  import { pendingTerm, showSkillPreparationToast, showConfirm } from '../lib/stores.js'
  import { get } from 'svelte/store'
  import { sessionList, sessionDeleted } from '../lib/sessionList.js'
  import SessionMenu from '../lib/SessionMenu.svelte'
  import { sessionGroup } from '../lib/sessionList.js'
  let sessionMenu
  import SessionInfo from '../lib/SessionInfo.svelte'
  import SessionControls from '../lib/SessionControls.svelte'
  const list = sessionList('code')

  let workspaceChats = []
  let agentNames = new Map()
  $: codeChats = $list.rows.filter((c) => c.Settings?.surface === 'code')

  function fmtDate(s) {
    if (!s || s.startsWith('0001-')) return ''
    return new Date(s).toLocaleString()
  }

  function agentName(chat) {
    return agentNames.get(chat.AgentID) || chat.AgentID
  }

  let opening = false
  let openingMessage = ''
  let disposed = false
  let listScroll = 0

  async function withSession(action, message = 'Opening session…') {
    if (opening || disposed) return
    opening = true
    openingMessage = message
    error = ''
    listScroll = document.querySelector('.main')?.scrollTop || 0
    try { await action() }
    catch (e) { error = String(e) }
    finally { opening = false }
  }

  async function remove(chat) {
    const ok = await showConfirm({
      title: 'Delete Code session?',
      message: `Stop the terminal and permanently delete "${chat.Title || chat.WorkspacePath}" and its saved history? Project files are kept.`,
      confirmLabel: 'Delete session'
    })
    if (!ok) return
    await withSession(async () => {
      const live = (await api.listTerminalSessions() || []).find(t => t.chatId === chat.ID)
      if (live) { await term.close(live.id); terminalRenderers.dispose(live.id) }
      await api.deleteChat(chat.ID)
      sessionDeleted(chat.ID)
    }, 'Deleting session…')
  }

  function reopenCode(chat) {
    return withSession(async () => {
      const terms = await api.listTerminalSessions() || []
      const live = terms.find(t => t.chatId === chat.ID)
      if (live) {
        if (detachedTerms.has(live.id)) throw new Error('Close the detached terminal window to reattach it here.')
        await api.bindChatToTerminal(live.id, chat.ID)
      }
      await attachPending(codeReopenPayload(chat, live?.id))
    })
  }

  function openWorkspace(wc) {
    return withSession(async () => {
      const live = (await api.listTerminalSessions() || []).find(t => t.chatId === wc.id)
      if (live && detachedTerms.has(live.id)) throw new Error('Close the detached terminal window to reattach it here.')
      const result = live ? { termId: live.id, cli: wc.agent, cwd: wc.sandbox } : await api.openWorkspaceChat(wc.id)
      await attachPending({ ...result, label: wc.label })
    })
  }

  let agents = []
  let error = ''

  // PrAImate Code bundled CLI install state
  let codeInstalled = true
  let installing = false
  let installLog = ''
  // Set when no prebuilt exists for this OS/arch — offer the local
  // compile (BuildToolFromSource) instead of a retry that can't work.
  let compileOffer = false
  let unsubInstall = () => {}
  let unsubDetached = () => {}
  let detachedTerms = new Set()

  // setup state
  let agent = null
  let cli = ''
  let sessionName = ''
  let model = ''
  let cwd = ''
  let sessionLabel = '' // header label for the running session

  // CLI + model pickers (shared by the clean-session card and the
  // agent-config view). clis: [{id, available, modelHint}].
  let cfg = null
  let cfgSaving = false
  let mcpServers = []


  function cfgCliChanged() {
    cfg.tools = normalizeToolsForCli(cfg.cli, cfg.tools)
    cfg.model = ''
    cfg.suggestions = []
    cfg.modelLoading = true
    const requestedConfig = cfg, requestedCLI = cfg.cli
    api.listCLIModels(requestedCLI).then(r => { if (cfg === requestedConfig && cfg.cli === requestedCLI) { cfg.suggestions = r || []; cfg.modelLoading = false } }).catch(() => { if (cfg === requestedConfig && cfg.cli === requestedCLI) { cfg.modelLoading = false } })
  }
  function openConfig(chat) {
    error = ''
    cfg = {
      chat, name: chat.Title || '', workspacePath: chat.WorkspacePath || '', cli: chat.CLIAgent, model: chat.Settings?.model || '',
      tools: normalizeToolsForCli(chat.CLIAgent, chat.Settings?.tools),
      localEndpoint: chat.Settings?.local?.endpoint || '',
      localApiKey: chat.Settings?.local?.api_key || '',
      localModel: chat.Settings?.local?.model || '',
      suggestions: [], modelLoading: true,
      mcps: (chat.Settings?.mcp_servers || []).slice(),
    }
    const requestedConfig = cfg
    api.listCLIModels(chat.CLIAgent).then(r => { if (cfg === requestedConfig && cfg.cli === chat.CLIAgent) { cfg.suggestions = r || []; cfg.modelLoading = false } }).catch(() => { if (cfg === requestedConfig && cfg.cli === chat.CLIAgent) cfg.modelLoading = false })
    api.mcpServers().then(r => { mcpServers = (r || []).filter(s => s.enabled) }).catch(() => {})
  }
  async function saveConfig() {
    if (!cfg || cfgSaving) return
    cfgSaving = true; error = ''
    try {
      await api.updateChatConfig(cfg.chat.ID, cfg.cli, cfg.model.trim(), normalizeToolsForCli(cfg.cli, cfg.tools), cfg.localEndpoint.trim(), cfg.localApiKey, cfg.localModel.trim())
      if (cfg.name.trim() && cfg.name.trim() !== cfg.chat.Title) {
        await api.renameChat(cfg.chat.ID, cfg.name.trim())
      }
      if (cfg.workspacePath !== undefined && cfg.workspacePath.trim() !== (cfg.chat.WorkspacePath || '')) {
        await api.updateChatWorkspace(cfg.chat.ID, cfg.workspacePath.trim())
        if (cwd === cfg.chat.WorkspacePath || !cwd) cwd = cfg.workspacePath.trim()
      }
      await api.setChatMCPServers(cfg.chat.ID, cfg.mcps || [])
      cfg = null
      await list.load()
    } catch (e) { error = String(e) } finally { cfgSaving = false }
  }

  let clis = []
  let modelSuggestions = []
  let modelLoading = false
  let modelLoadSeq = 0
  $: selectedCliInfo = clis.find((c) => c.id === cli)
  $: modelSupported = !!selectedCliInfo?.modelHint
  // Local LLM (Settings → Local LLM). useLocal routes the session at the
  // configured endpoint; localModel picks from its live model list.
  let localOpt = null // { configured, endpoint, hasApiKey, models[], error }
  let useLocal = false
  let localModel = ''
  let localEndpoint = ''
  $: localRoutable = supportsLocalRouting(cli)
  $: if (!localRoutable && useLocal) useLocal = false

  async function loadModels() {
    const seq = ++modelLoadSeq
    if (!cli) { modelSuggestions = []; return }
    modelLoading = true
    const requestedCLI = cli
    try { const models = (await api.listCLIModels(requestedCLI)) || []; if (seq === modelLoadSeq && cli === requestedCLI) modelSuggestions = models } catch { if (seq === modelLoadSeq) modelSuggestions = [] }
    finally { if (seq === modelLoadSeq) modelLoading = false }
  }
  // Refresh model suggestions whenever the chosen CLI changes.
  $: if (cli && (cleanSetup || agent) && !started) { loadModels() }

  async function checkCode() {
    try { codeInstalled = await api.praimateCodeInstalled() } catch { codeInstalled = false }
  }

  async function installCode() {
    installing = true
    installLog = ''
    error = ''
    compileOffer = false
    try {
      // Returns { ok, log, error, noPrebuiltAsset } — never a string.
      const res = await api.installPraimateCode()
      installLog = res?.log || ''
      if (res && res.ok === false) {
        if (res.noPrebuiltAsset) {
          compileOffer = true
        } else {
          error = 'Install failed: ' + (res.error || 'unknown error')
        }
      }
      await checkCode()
    } catch (e) {
      error = 'Install failed: ' + String(e)
    } finally {
      installing = false
    }
  }

  // Compile PrAImate Code locally (clones the repo, builds with bun).
  // Output streams over "praimate:install" into installLog.
  async function compileCode() {
    installing = true
    installLog = ''
    error = ''
    compileOffer = false
    try {
      await api.buildToolFromSource('praimate-code')
      await checkCode()
    } catch (e) {
      error = 'Compile failed: ' + String(e)
    } finally {
      installing = false
    }
  }

  // running terminal
  let started = false
  // Skills attached to the current Code chat (cached locally; persists
  // to the chat row through SetChatSkills on Done).
  let sessionChatId = ''
  let sessionSkills = []
  let exited = false
  let termId = null
  $: if(window.praimateMobile)window.dispatchEvent(new CustomEvent('praimate:mobile-terminal',{detail:{id:termId}}))
  let el            // xterm host div
  let xterm = null
  let renderer = null

  function load() {
    list.load()
    api.listAgents().then(items => {
      agents = items || []
      agentNames = new Map(agents.map(a => [a.id, a.name || a.id]))
    }).catch(() => {})
    api.listWorkspaceChats().then(items => { workspaceChats = items || [] }).catch(() => {})
    api.localLLMModels().then(items => { localOpt = items }).catch(() => {})
    api.listCLIs().then(items => {
      clis = items || []
      if (!cli) cli = clis.find(c => c.available)?.id || clis[0]?.id || ''
    }).catch(e => { error = String(e) })
  }

  // Start a clean session — no agent persona, just CLI + model + folder.
  function newClean() {
    sessionName = ''
    useLocal = false
    localEndpoint = ''
    localModel = ''
    agent = null
    model = ''
    error = ''
    initialSkillChoices = null
    if (!cli) {
      const firstAvail = clis.find((c) => c.available)
      cli = firstAvail ? firstAvail.id : (clis[0]?.id ?? '')
    }
    cleanSetup = true
  }
  let cleanSetup = false
  let initialSkillChoices = null

  async function notifyTerminalSkills(chatID) {
    if (!chatID) return
    try {
      const selection = await api.chatSkillsV2(chatID)
      const refs = (selection?.config?.bindings || []).map((binding) => binding.ref)
      showSkillPreparationToast(refs, 'Terminal')
    } catch { /* the terminal remains usable if the evidence lookup fails */ }
  }

  async function chooseFolder() {
    try {
      const p = await term.pickFolder()
      if (p) cwd = p
    } catch (e) {
      error = String(e)
    }
  }

  function launch() { return withSession(startSession) }

  async function startSession() {
    if (!cwd) { error = 'Pick a project folder first.'; return }
    if (!cli) { error = 'Pick a CLI first.'; return }
    const local = useLocal && localOpt?.configured
    if (local && !localRoutable) {
      error = `${cli} local-LLM routing is not supported by PrAImate.`
      return
    }
    error = ''
    try {
      // agent.id when launched from an agent; '' for a clean session.
      const created = await api.startCodeSessionWithSkills(
        agent ? agent.id : '',
        cli,
        local ? '' : (modelSupported ? model.trim() : ''),
        cwd,
        local ? localEndpoint || localOpt.endpoint : '',
        local ? localModel.trim() : '',
        initialSkillChoices
      )
      termId = created.termId
      sessionChatId = created.chatId
    } catch (e) {
      error = String(e)
      return
    }
    sessionLabel = sessionName.trim() || (agent ? agent.name : cli) + (local ? ' · local' : '')
    // Persist and bind before yielding control, otherwise a quick navigation
    // can leave a live PTY that the Sessions panel cannot find again.
    try {
      if (sessionChatId && sessionName.trim()) {
        await api.renameChat(sessionChatId, sessionName.trim())
      }
      if (sessionChatId) {
        try { sessionSkills = (await api.chatSkills(sessionChatId)) || [] } catch {}
        await notifyTerminalSkills(sessionChatId)
      }
    } catch { /* recording must not stop the terminal */ }
    cleanSetup = false
    started = true
    await tick()
    try {
      await mountXterm()
    } catch (e) {
      error = `Terminal renderer failed: ${String(e)}`
    }
  }

  async function mountXterm() {
    if (disposed || !el) return
    const id = termId
    const chatID = sessionChatId
    renderer = terminalRenderers.acquire(id, () => {
      const terminal = new Terminal({
        fontFamily: 'JetBrains Mono, ui-monospace, monospace', fontSize: 13,
        cursorBlink: true, theme: { background: '#101218', foreground: '#e6e9f0' },
      })
      const addon = new FitAddon()
      terminal.loadAddon(addon)
      terminal.attachCustomKeyEventHandler((event) => {
        if (event.type === 'keydown' && event.ctrlKey && event.key.toLowerCase() === 'c' && terminal.hasSelection()) {
          const text = terminal.getSelection()
          if (text && window.runtime?.ClipboardSetText) { window.runtime.ClipboardSetText(text); terminal.clearSelection(); return false }
        }
        return true
      })
      return { xterm: terminal, fit: addon }
    }, async () => {
      if (chatID) {
        try { return await term.codeSnapshot(chatID, id) } catch { /* legacy unbound terminal */ }
      }
      return term.snapshot(id)
    })
    xterm = renderer.xterm
    exited = renderer.exited
    await renderer.mount(el, () => { exited = true })
  }

  function teardown(closeTerminal = false) {
    if (closeTerminal && termId) { term.close(termId); terminalRenderers.dispose(termId) }
    else renderer?.detach()
    renderer = null
    xterm = null
    termId = null
  }

  async function returnToList() {
    await list.load()
    await tick()
    if (!disposed && !started) document.querySelector('.main')?.scrollTo({ top: listScroll })
  }

  function reset() {
    teardown(true)
    cleanSetup = false
    started = false
    exited = false
    sessionChatId = ''
    sessionSkills = []
    agent = null
    returnToList()
  }

  async function detachTerminal() {
    if (!termId) return
    const id = termId
    error = ''
    try {
      await api.detachSession('terminal', id, sessionLabel || cli || 'Terminal')
      if (!window.praimateRemote) detachedTerms = new Set([...detachedTerms, id])
      teardown(false)
      cleanSetup = false
      started = false
      exited = false
      sessionChatId = ''
      sessionSkills = []
      agent = null
      returnToList()
    } catch (e) {
      error = String(e)
    }
  }

  // Attach to a PTY the Chats / Sessions page already started, OR
  // resume the CLI's latest native session in the same folder when the prior
  // PTY is gone (or fall back to a normal launch for unsupported CLIs).
  // The Sessions panel signals "PTY is gone" by setting termId=''; we
  // launch with the native resume selector in that case.
  async function attachPending(p) {
    if (disposed) return
    model = p.localModel || p.model || ''
    sessionLabel = p.label || p.cli || 'Terminal'
    cli = p.cli
    cwd = p.cwd
    agent = p.agentId ? agents.find((a) => a.id === p.agentId) || { id: p.agentId, name: p.agentName || p.agentId } : null
    sessionChatId = p.chatId || ''
    if (sessionChatId) {
      try { sessionSkills = (await api.chatSkills(sessionChatId)) || [] } catch { sessionSkills = [] }
      await notifyTerminalSkills(sessionChatId)
    }
    if (disposed) return
    if (p.termId) {
      // Live PTY — just reattach xterm to the existing stream.
      termId = p.termId
      started = true
      await tick()
      try {
        await mountXterm()
      } catch (e) {
        error = `Terminal renderer failed: ${String(e)}`
        return
      }
      if (p.note) {
        xterm?.write(`\x1b[2m[${p.note}]\x1b[0m\r\n`)
      }
      return
    }
    // No live PTY — start from the persisted chat truth. This restores the
    // local route and the exact versioned skill bindings atomically.
    try {
      if (sessionChatId) {
        termId = await api.startTerminalForChat(sessionChatId, true)
      } else {
        termId = await term.start(
          p.agentId || '', cli, p.model || '', cwd,
          p.localEndpoint || '', p.localApiKey || '', p.localModel || '', true, sessionSkills)
      }
    } catch (e) {
      error = String(e)
      return
    }
    started = true
    await tick()
    try {
      await mountXterm()
    } catch (e) {
      error = `Terminal renderer failed: ${String(e)}`
      return
    }
    if (p.note) {
      xterm?.write(`\x1b[2m[${p.note}]\x1b[0m\r\n`)
    }
  }

  onMount(() => {
    const stopWatching = list.watch(id => {
      if (sessionChatId === id) reset()
      if (cfg?.chat.ID === id) cfg = null
    }, () => !started)
    load()
    checkCode()
    api.detachedWindows().then((items) => {
      detachedTerms = new Set((items || []).filter((item) => item.kind === 'terminal').map((item) => item.sessionId))
    }).catch(() => {})
    // Live install/compile output for the PrAImate Code card.
    if (typeof window !== 'undefined' && window.runtime?.EventsOn) {
      unsubInstall = window.runtime.EventsOn('praimate:install', (ev) => {
        if (ev?.cli === 'praimate-code' || ev?.cli === 'build:praimate-code') {
          installLog = (installLog ? installLog + '\n' : '') + ev.line
          const lines = installLog.split('\n')
          if (lines.length > 200) installLog = lines.slice(-200).join('\n')
        }
      })
      unsubInstall ||= () => {}
      unsubDetached = window.runtime.EventsOn('praimate:detached-windows', (items) => {
        detachedTerms = new Set((items || []).filter((item) => item.kind === 'terminal').map((item) => item.sessionId))
      })
      unsubDetached ||= () => {}
    }
    const p = get(pendingTerm)
    if (p) {
      pendingTerm.set(null)
      withSession(() => attachPending(p))
    }
    return stopWatching
  })
  // Page navigation/minimising detaches the renderer but intentionally keeps
  // the PTY alive. Stop/New session are the explicit process-ending actions.
  onDestroy(() => { disposed = true; unsubInstall(); unsubDetached(); teardown(false) })
</script>

{#if !started || !window.praimateMobile}
<div class="row" style="margin-bottom:4px">
  <h1 class="grow" style="margin:0">Code</h1>
  {#if !started && !cleanSetup}
    <button class="btn primary" disabled={opening} on:click={newClean}>+ New session</button>
  {/if}
</div>
<p class="subtitle">Run a CLI live in a project folder — the real tool, with streaming, tool calls, and file edits. Start a clean session on any CLI/model, or launch an agent persona.</p>
{/if}

{#if error}<div class="banner">{error}</div>{/if}

{#if !started && !codeInstalled}
  <div class="card">
    <div class="card-title">PrAImate Code (bundled coding CLI) not installed</div>
    <div class="card-sub">
      PrAImate Code is our version-pinned build of OpenCode. Install it once
      (~150MB download) to use it as a CLI here and via <span class="mono">praimate code</span>.
    </div>
    <div class="row" style="margin-top:10px">
      <button class="btn primary" on:click={installCode} disabled={installing}>
        {installing ? 'Installing…' : 'Install PrAImate Code'}
      </button>
      {#if compileOffer}
        <button class="btn" on:click={compileCode} disabled={installing}>Compile from source</button>
      {/if}
    </div>
    {#if compileOffer}
      <div class="card-sub" style="margin-top:8px; color: var(--warn)">
        No prebuilt PrAImate Code is published for this OS/arch. You can compile
        it locally instead — needs <span class="mono">git</span> and
        <span class="mono">bun</span>{navigator.platform?.startsWith('Win') ? ' plus Git Bash' : ''}
        on PATH (several minutes, large download).
      </div>
    {/if}
    {#if installLog}<pre class="mono" style="margin-top:10px; max-height:140px; overflow:auto">{installLog}</pre>{/if}
  </div>
{/if}

{#if !started}
  {#if cleanSetup}
    <!-- New clean session modal -->
    <!-- svelte-ignore a11y-click-events-have-key-events -->
    <!-- svelte-ignore a11y-no-static-element-interactions -->
    <div class="modal-backdrop" on:click|self={() => !opening && (cleanSetup = false)}>
      <div class="modal-content" role="dialog" aria-modal="true" aria-label="New Code session" use:focusDialog={{onClose: () => !opening && (cleanSetup = false)}} style="max-width:620px; max-height:88vh; overflow-y:auto">
        <h2 style="margin:0 0 4px">New code session</h2>
        <div class="card-sub" style="margin-bottom:12px">Run a CLI live in your project folder — no agent persona or context file is written. Pick the CLI and (optionally) the model.</div>
        <label class="lbl">Session Name (optional)</label>
        <input class="field" style="max-width:320px; margin-bottom:10px" bind:value={sessionName} placeholder="e.g. Refactor Auth" />
        <label class="lbl">CLI</label>
        <select class="field" style="max-width:320px" bind:value={cli}>
          {#if clis.length === 0}<option value="">probing installed CLIs…</option>{/if}
          {#each clis as c}
            <option value={c.id} disabled={!c.available}>{c.label || c.id}{c.available ? '' : ' — not installed'}</option>
          {/each}
        </select>
        {#if localOpt?.configured && localRoutable}
          <label class="row" style="margin-top:12px; gap:8px; cursor:pointer">
            <input type="checkbox" bind:checked={useLocal} />
            <span>Use a configured local LLM</span>
          </label>
        {:else if localOpt?.configured}
          <div class="card-sub" style="margin-top:10px">{localRoutingUnavailableMessage(cli)}</div>
        {/if}

        {#if useLocal && localOpt?.configured && localRoutable}
          <label class="lbl">Local model</label>
          {#if localOpt.allModels?.length}
            <select class="field mono" style="max-width:420px; margin-bottom:6px" value={localChoiceKey(localOpt, localEndpoint || localOpt.endpoint, localModel)} on:change={(e) => {
              const choice = localChoice(localOpt, e.currentTarget.value)
              if (choice) { localEndpoint = choice.endpoint; localModel = choice.model }
            }}>
              <option value="">Select a detected model…</option>
              {#each localOpt.hosts || [] as host}
                <optgroup label={`${host.name} (${host.endpoint})`}>
                  {#each host.models as m}
                    <option value={`${host.id}::${m}`}>{m}</option>
                  {/each}
                </optgroup>
              {/each}
            </select>
          {/if}
          <input class="field mono" style="max-width:420px" list="code-local-models" placeholder="or type model name (e.g. qwen2.5-coder)" bind:value={localModel} />
          <datalist id="code-local-models">{#each localOpt.models || [] as m}<option value={m}></option>{/each}</datalist>
          {#if localOpt.error && !localOpt.allModels?.length}<div class="card-sub" style="color: var(--warn)">Couldn't list models from the endpoint: {localOpt.error}. You can still type a model name.</div>{/if}
        {:else}
          <label class="lbl">Model {modelSupported ? `(${selectedCliInfo.modelHint})` : '(this CLI has no model flag — it uses its own config)'}</label>
          <input
            class="field mono"
            style="max-width:420px"
            list="code-models"
            placeholder={modelSupported ? 'blank = CLI default' : 'not supported'}
            bind:value={model}
            disabled={!modelSupported} />
          <datalist id="code-models">{#each modelSuggestions as m}<option value={m}></option>{/each}</datalist>
          {#if modelLoading}<div class="card-sub">Loading models...</div>{/if}
          <ModelRefresh cli={cli} on:models={event => { if (cli === event.detail.cli) modelSuggestions = event.detail.models }} />
        {/if}
        <label class="lbl">Project folder *</label>
        <div class="row">
          <input class="field grow mono" bind:value={cwd} placeholder="/path/to/your/project" />
          <button class="btn" on:click={chooseFolder}>Browse…</button>
        </div>
        <SkillChoiceDraft bind:choices={initialSkillChoices} />
        {#if error}<div class="banner error-banner" role="alert" style="margin-top:12px">{error}</div>{/if}
        <div class="row" style="margin-top:16px; justify-content:flex-end">
          <button class="btn" disabled={opening} on:click={() => { cleanSetup = false; error = '' }}>Cancel</button>
          <button class="btn primary" on:click={launch} disabled={opening || !cwd || !cli}>Launch {cli || 'CLI'}</button>
        </div>
      </div>
    </div>
  {:else if !agent}
  <SessionControls {list} label="Search Code sessions" />
  {#if opening}<div class="card-sub" role="status">{openingMessage}</div>{/if}
  {#if !codeChats.length && !$list.loading && !$list.query && !$list.status && !$list.error}
    <div class="empty">No Code sessions yet. Choose “New session” to open a terminal.</div>
  {/if}
  {#if codeChats.length > 0}
    <SessionMenu bind:this={sessionMenu} {list} {remove} />
    {#each codeChats as chat, index (chat.ID)}
      {#if !index || sessionGroup(chat) !== sessionGroup(codeChats[index - 1])}
        <h2 class="session-group">{sessionGroup(chat)}</h2>
      {/if}
      <div class="card row session-row" role="group" on:contextmenu|preventDefault={() => !opening && sessionMenu.open(chat)}>
        <SessionInfo {chat} activity={$list.activity[chat.ID]} agent={chat.AgentID ? agentName(chat) : ''} disabled={opening} on:click={() => reopenCode(chat)} />
        <button class="btn primary" disabled={opening} on:click={() => reopenCode(chat)}>{$list.activity[chat.ID] ? 'Attach' : 'Reopen'}</button>
        <button class="btn" disabled={opening} on:click={() => openConfig(chat)}>Edit</button>
        <button class="btn" disabled={opening} aria-haspopup="dialog" aria-label={'Actions for ' + (chat.Title || chat.ID)} title="Session actions" on:click={() => sessionMenu.open(chat)}>•••</button>
      </div>
    {/each}
  {/if}

  {#if workspaceChats.length > 0 && !$list.query && !$list.status}
    <h1 style="font-size:16px; margin-top:24px">Workspace chats</h1>
    <p class="subtitle">Existing workpath-based chats. Open one to resume its CLI session in the Code terminal.</p>
    {#each workspaceChats as wc}
      <div class="card row">
        <div class="grow">
          <div class="card-title">{wc.label}</div>
          <div class="card-sub">
            {wc.agent}{#if wc.template} · {wc.template}{/if} · {fmtDate(wc.lastUsed)}
          </div>
        </div>
        <button class="btn" disabled={opening} on:click={() => openWorkspace(wc)}>Open in Code</button>
      </div>
    {/each}
  {/if}
  {:else}
    <div class="row" style="margin-bottom:14px">
      <button class="btn" on:click={() => (agent = null)}>← Agents</button>
      <strong>{agent.name}</strong>
    </div>
    <label class="lbl">Session Name</label>
    <input class="field" style="max-width:320px; margin-bottom:10px" bind:value={sessionName} placeholder="e.g. Debugging" />
    <label class="lbl">CLI</label>
    <select class="field" bind:value={cli} style="max-width:240px">
      {#each agent.supports || [] as s}<option value={s}>{s}</option>{/each}
    </select>
    {#if modelSupported}
      <label class="lbl">Model <span class="card-sub">(optional — blank uses the CLI default)</span></label>
      <input class="field" list="code-models" bind:value={model} placeholder="provider/model or model name" style="max-width:420px" />
      <datalist id="code-models">{#each modelSuggestions as m}<option value={m}></option>{/each}</datalist>
      {#if modelLoading}<div class="card-sub">Loading models...</div>{/if}
          <ModelRefresh cli={cli} on:models={event => { if (cli === event.detail.cli) modelSuggestions = event.detail.models }} />
    {/if}
    <label class="lbl">Project folder</label>
    <div class="row">
      <input class="field grow" bind:value={cwd} placeholder="/path/to/your/project" />
      <button class="btn" on:click={chooseFolder}>Browse…</button>
    </div>
    <SkillChoiceDraft bind:choices={initialSkillChoices} />
    <div style="margin-top:16px">
      <button class="btn primary" on:click={launch} disabled={opening || !cwd}>Launch {cli} here</button>
    </div>
    <p class="card-sub" style="margin-top:10px">
      PrAImate writes the agent's instructions into the folder's context
      file ({cli === 'codex' || cli === 'opencode' ? 'AGENTS.md' : 'CLAUDE.md'})
      so {cli} adopts the persona. The CLI must be installed and on PATH.
    </p>
  {/if}
{:else}
  <div class="code-live">
  <div class="row" style="margin-bottom:10px">
    <div class="grow"><strong>{sessionLabel}</strong> <span class="pill">{cli}</span>{#if model}<span class="pill">{model}</span>{/if} <span class="card-sub mono">{cwd}</span></div>
    {#if exited}<button class="btn primary" on:click={reset}>New session</button>{/if}
    {#if !window.praimateMobile}<button class="btn" on:click={detachTerminal} disabled={exited} title="Move this terminal into its own window">Detach</button>{/if}
    <button class="btn danger" on:click={reset}>Stop</button>
  </div>
  <div class="termhost" bind:this={el}></div>
  </div>
{/if}

<style>
  .termhost {
    height: calc(100vh - 150px);
    height: calc(100dvh - 150px);
    min-height: 120px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: #101218;
    padding: 8px;
    overflow: hidden;
  }
</style>


{#if cfg}
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div class="picker-backdrop" on:click|self={() => !cfgSaving && (cfg = null)}>
    <div class="picker" role="dialog" aria-modal="true" aria-label="Session settings" use:focusDialog={{onClose: () => !cfgSaving && (cfg = null)}} style="max-width:640px; max-height:90vh; overflow-y:auto; display:flex; flex-direction:column;">
      <div class="picker-head">
        <strong class="grow">Settings — {cfg.chat.Title || cfg.chat.WorkspacePath}</strong>
        <button class="picker-x" aria-label="Close settings" disabled={cfgSaving} on:click={() => !cfgSaving && (cfg = null)}>×</button>
      </div>
      <div class="picker-body grow" style="padding:16px;">
        <div class="card-sub" style="margin-bottom:12px;">Switching the CLI starts a fresh session on the next message; the history stays.</div>
        <label class="lbl">Session Name</label>
        <input class="field" style="max-width:320px; margin-bottom:12px" bind:value={cfg.name} />

        <label class="lbl">Project folder</label>
        <div class="row" style="margin-bottom:12px">
          <input class="field grow mono" bind:value={cfg.workspacePath} placeholder="/path/to/project" />
          <button class="btn" type="button" on:click={async () => { const p = await api.pickFolder(); if (p) cfg.workspacePath = p }}>Browse…</button>
        </div>

        <label class="lbl">CLI</label>
        <select class="field" style="max-width:320px" bind:value={cfg.cli} on:change={cfgCliChanged}>
          {#if clis.length === 0}<option value={cfg.cli}>{cfg.cli} (probing CLIs…)</option>{/if}
          {#each clis as c}
            <option value={c.id} disabled={!c.available && c.id !== cfg.chat.CLIAgent}>
              {c.label}{c.available ? '' : ' — not installed'}
            </option>
          {/each}
        </select>
        <label class="lbl">Model (blank = CLI default)</label>
        <input class="field mono" style="max-width:420px" list="cfg-model-suggestions" bind:value={cfg.model} />
        <datalist id="cfg-model-suggestions">
          {#each cfg.suggestions as m}<option value={m}></option>{/each}
        </datalist>
        {#if cfg.modelLoading}<div class="card-sub">Loading models...</div>{/if}
      <ModelRefresh cli={cfg.cli} on:models={event => { if (cfg && cfg.cli === event.detail.cli) cfg = { ...cfg, suggestions: event.detail.models } }} />
        <label class="lbl">Tools</label>
        <div class="row">
            {#each toolLevelsForCli(cfg.cli) as lvl}
              <button class="btn sm" class:primary={cfg.tools === lvl.id} title={lvl.hint} on:click={() => (cfg.tools = lvl.id)}>{lvl.label}</button>
            {/each}
        </div>
        {#if localOpt?.configured && supportsLocalRouting(cfg.cli)}
          <label class="row" style="margin-top:12px; gap:8px; cursor:pointer">
            <input type="checkbox" checked={!!cfg.localEndpoint} on:change={(e) => { if (e.target.checked) { cfg.localEndpoint = localOpt.endpoint } else { cfg.localEndpoint = ''; cfg.localModel = '' } }} />
            <span>Use a configured local LLM</span>
          </label>
          {#if cfg.localEndpoint}
            <label class="lbl" style="margin-top:8px">Local model</label>
            {#if localOpt.allModels?.length}
              <select class="field mono" style="max-width:420px; margin-bottom:6px" value={localChoiceKey(localOpt, cfg.localEndpoint, cfg.localModel)} on:change={(e) => {
                const choice = localChoice(localOpt, e.currentTarget.value)
                if (choice) { cfg.localEndpoint = choice.endpoint; cfg.localModel = choice.model; cfg = cfg }
              }}>
                <option value="">Select a detected model…</option>
                {#each localOpt.hosts || [] as host}
                  <optgroup label={`${host.name} (${host.endpoint})`}>
                    {#each host.models as m}
                      <option value={`${host.id}::${m}`}>{m}</option>
                    {/each}
                  </optgroup>
                {/each}
              </select>
            {/if}
            <input class="field mono" style="max-width:420px" list="cfg-local-models" bind:value={cfg.localModel} placeholder="or type model name (e.g. qwen2.5-coder)" />
            <datalist id="cfg-local-models">{#each localOpt.models || [] as m}<option value={m}></option>{/each}</datalist>
          {/if}
        {:else if cfg.localEndpoint}
          <div class="card-sub" style="margin-top:8px">{localRoutingUnavailableMessage(cfg.cli)}</div>
          <div class="row" style="margin-top:8px">
            {#if cfg.cli === 'claude' && clis.some((c) => c.id === 'openclaude' && c.available)}
              <button class="btn sm" on:click={() => { cfg.cli = 'openclaude'; cfgCliChanged() }}>Switch to OpenClaude</button>
            {/if}
            <button class="btn sm" on:click={() => { cfg.localEndpoint = ''; cfg.localModel = ''; cfg = cfg }}>Clear local route</button>
          </div>
        {/if}
        {#key cfg.chat.ID}<SkillBindingsEditor chatID={cfg.chat.ID} />{/key}
        <label class="lbl" style="margin-top:10px">MCP servers</label>
        {#if mcpServers.length === 0}
          <div class="card-sub">No enabled MCP servers.</div>
        {:else}
          <div class="mcp-grid">
            {#each mcpServers as mcp}
              <label class="mcp-choice">
                <input type="checkbox" value={mcp.id} bind:group={cfg.mcps} />
                <span><strong>{mcp.name}</strong> <span class="card-sub">{mcp.transport}</span></span>
              </label>
            {/each}
          </div>
        {/if}
      </div>
      <div class="picker-foot" style="justify-content:flex-end;">
        <button class="btn" on:click={() => !cfgSaving && (cfg = null)}>Cancel</button>
        <button class="btn primary" on:click={saveConfig} disabled={cfgSaving}>{cfgSaving ? 'Saving…' : 'Save'}</button>
      </div>
    </div>
  </div>
{/if}
