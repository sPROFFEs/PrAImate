<script>
  // CLIs — detection + installation of the wrapped CLI agents,
  // Pick an install method per CLI
  // and watch its output stream live.
  import { onMount, onDestroy } from 'svelte'
  import { get } from 'svelte/store'
  import { api } from '../lib/api.js'
  import { activePage, cliCache, prefetchCLIs, showConfirm } from '../lib/stores.js'

  let clis = []
  let error = ''
  let loading = true
  let methods = {} // cli → [methods]
  let chosen = {} // cli → method id
  let installing = '' // cli currently installing
  let log = []
  let installModal = null // { id, label, kind, status, lines, path, message }
  let unsub = () => {}

  // managed helper tools (graphify, gstack)
  let tools = []
  let toolsError = ''
  let toolMethods = {}
  let toolChosen = {}

  function appendInstallLine(line) {
    if (!line) return
    log = [...log.slice(-300), line]
    if (installModal) {
      installModal = { ...installModal, lines: [...installModal.lines.slice(-300), line] }
    }
  }

  async function finishInstall(kind, id) {
    installModal = { ...installModal, status: 'refreshing', message: 'Checking the installation…' }
    appendInstallLine('✓ installer finished')
    appendInstallLine('→ refreshing PATH and re-detecting…')
    await api.refreshPATH()
    await load()
    const detected = kind === 'cli' ? clis.find((x) => x.id === id) : tools.find((x) => x.id === id)
    if (detected?.installed) {
      installModal = {
        ...installModal,
        status: 'success',
        path: detected.binary || '',
        message: id === 'gstack'
          ? 'gstack skills are ready. Reopen your CLI sessions to load them.'
          : ['rea', 'scrapling'].includes(id)
            ? 'The MCP connection was verified. Select it for a chat or agent.'
            : 'Installation complete. PATH was refreshed and the executable was detected.',
      }
      appendInstallLine(`✓ detected${detected.binary ? ` at ${detected.binary}` : ''}${detected.version ? ` · ${detected.version}` : ''}`)
      return
    }
    installModal = {
      ...installModal,
      status: 'error',
      message: detected?.probeError || (kind === 'tool' && toolsError) || 'The installer finished, but PrAImate could not detect the executable after refreshing PATH.',
    }
  }

  async function load() {
    loading = true
    try {
      clis = (await api.listCLIBackends()) || []
      error = ''
    } catch (e) {
      error = String(e)
    }
    toolsError = ''
    try { tools = (await api.listManagedTools()) || [] } catch (e) { toolsError = String(e) }
    loading = false
    // Keep the app-wide prefetch cache warm so re-opening the tab is
    // instant after this fresh probe.
    cliCache.set({ clis, tools, loaded: true })
  }

  async function showToolMethods(t) {
    if (toolMethods[t.id]) { toolMethods = { ...toolMethods, [t.id]: null }; return }
    try {
      const ms = (await api.listToolInstallMethods(t.id)) || []
      toolMethods = { ...toolMethods, [t.id]: ms }
      const runnable = ms.filter((m) => !m.missingPrereqs?.length)
      toolChosen[t.id] = runnable.find((m) => m.recommended)?.id || runnable[0]?.id || ''
    } catch (e) {
      error = String(e)
    }
  }

  async function installTool(t) {
    const methodID = toolChosen[t.id]
    if (!methodID) return
    const method = (toolMethods[t.id] || []).find((m) => m.id === methodID)
    if (method?.missingPrereqs?.some((p) => p === 'npm' || p === 'node')) {
      await showConfirm({
        title: 'Node.js & npm Required',
        message: `To install ${t.label} via npm, Node.js and npm must be installed on your system.\n\nPlease install Node.js and npm on your system (e.g. from https://nodejs.org or your package manager), then restart PrAImate so it detects npm on your PATH.`,
        confirmLabel: 'Understood',
        tone: 'primary'
      })
      return
    }
    if (methodID === 'npm' || methodID === 'pnpm' || (t.id === 'graphify' && methodID === 'uv')) {
      const ok = await showConfirm({
        title: 'Security Warning: Package Install',
        message: `npm/pnpm packages can execute code during installation via postinstall scripts.\n\nOnly install packages you trust.\n\nProceed with installing ${t.label}?`,
        tone: 'primary',
        confirmLabel: 'Install'
      })
      if (!ok) return
    }
    installing = t.id
    log = []
    error = ''
    installModal = { id: t.id, label: t.label, kind: 'tool', status: 'running', lines: [], path: '', message: 'Installing… live output appears below.' }
    try {
      await api.installManagedTool(t.id, methodID)
      await finishInstall('tool', t.id)
    } catch (e) {
      installModal = { ...installModal, status: 'error', message: String(e) }
      appendInstallLine(`✗ ${String(e)}`)
    } finally {
      installing = ''
    }
  }

  async function applyPackage(item, kind, rollback = false) {
    try {
      const file = rollback ? '' : await api.pickToolPackage()
      if (!rollback && !file) return
      installing = item.id
      log = []
      installModal = { id: item.id, label: item.label, kind, status: 'running', lines: [], message: rollback ? 'Activating previous package…' : 'Verifying local package…' }
      if (rollback) await api.rollbackToolPackage(item.id)
      else await api.installLocalToolPackage(item.id, file)
      await finishInstall(kind, item.id)
    } catch (e) {
      if (installModal?.id === item.id) installModal = { ...installModal, status: 'error', message: String(e) }
      else error = String(e)
    } finally {
      installing = ''
    }
  }

  async function showMethods(cli) {
    if (methods[cli.id]) { methods = { ...methods, [cli.id]: null }; return }
    try {
      const ms = (await api.listInstallMethods(cli.id)) || []
      methods = { ...methods, [cli.id]: ms }
      chosen[cli.id] = ms.find((m) => m.recommended)?.id || ms[0]?.id || ''
    } catch (e) {
      error = String(e)
    }
  }

  async function install(cli) {
    const methodID = chosen[cli.id]
    if (!methodID) return
    const method = (methods[cli.id] || []).find((m) => m.id === methodID)
    if (method?.missingPrereqs?.some((p) => p === 'npm' || p === 'node')) {
      await showConfirm({
        title: 'Node.js & npm Required',
        message: `To install ${cli.label} via npm, Node.js and npm must be installed on your system.\n\nPlease install Node.js and npm on your system (e.g. from https://nodejs.org or your package manager), then restart PrAImate so it detects npm on your PATH.`,
        confirmLabel: 'Understood',
        tone: 'primary'
      })
      return
    }
    if (methodID === 'npm' || methodID === 'pnpm') {
      const ok = await showConfirm({
        title: 'Security Warning: Package Install',
        message: `npm/pnpm packages can execute code during installation via postinstall scripts.\n\nOnly install packages you trust.\n\nProceed with installing ${cli.label}?`,
        tone: 'primary',
        confirmLabel: 'Install'
      })
      if (!ok) return
    }
    installing = cli.id
    log = []
    error = ''
    installModal = { id: cli.id, label: cli.label, kind: 'cli', status: 'running', lines: [], path: '', message: 'Installing… live output appears below.' }
    try {
      await api.installCLI(cli.id, methodID)
      await finishInstall('cli', cli.id)
    } catch (e) {
      installModal = { ...installModal, status: 'error', message: String(e) }
      appendInstallLine(`✗ ${String(e)}`)
    } finally {
      installing = ''
    }
  }

  onMount(async () => {
    if (typeof window !== 'undefined' && window.runtime?.EventsOn) {
      window.runtime.EventsOn('praimate:install', (ev) => {
        if (!installModal || !ev?.cli || ev.cli === installModal.id) appendInstallLine(ev?.line)
      })
      unsub = () => window.runtime.EventsOff('praimate:install')
    }
    // Render instantly from the app-warmed prefetch cache, then refresh
    // in the background so the tab never shows a spinner on first open.
    const cached = get(cliCache)
    if (cached.loaded) {
      clis = cached.clis
      tools = cached.tools
      loading = false
      await load()
      return
    }
    // App startup may already be probing. Await that same request instead
    // of launching a duplicate set of cold CLI processes.
    await prefetchCLIs()
    const warmed = get(cliCache)
    // KnownAgents always returns rows. An empty prefetch therefore means
    // the background binding failed; retry through load() so the tab
    // surfaces the real error instead of silently rendering no CLIs.
    if (!warmed.clis?.length || !warmed.tools?.length) {
      await load()
      return
    }
    clis = warmed.clis
    tools = warmed.tools
    loading = false
  })
  onDestroy(() => unsub())
</script>

<div class="row" style="margin-bottom:4px">
  <h1 class="grow" style="margin:0">CLIs</h1>
  <button class="btn" title="Re-scan PATH for tools installed in another terminal" on:click={async () => { await api.refreshPATH(); await load() }} disabled={loading}>Re-scan PATH</button>
  <button class="btn" on:click={load} disabled={loading}>{loading ? 'Probing…' : 'Re-detect'}</button>
</div>
<p class="subtitle">The third-party CLI agents PrAImate wraps. Install or repair them here.</p>

{#if error}
  {#if error.includes('install pnpm directly')}
    <!-- svelte-ignore a11y-click-events-have-key-events -->
    <!-- svelte-ignore a11y-no-static-element-interactions -->
    <div class="modal-backdrop" on:click={() => error = ''}>
      <div class="modal-content" on:click|stopPropagation>
        <h2>pnpm installation failed</h2>
        <p class="subtitle" style="margin-bottom:12px">
          The automated installer couldn't set up pnpm (often due to missing permissions or a corepack bug in Node 20+).
          To work around this, please install it directly:
        </p>
        
        <div class="code-block">
          <strong>Linux:</strong><br/>
          <span class="mono">curl -fsSL https://get.pnpm.io/install.sh | sh -</span><br/>
          <span class="mono">exec $SHELL</span><br/>
          <br/>
          <strong>Windows (PowerShell):</strong><br/>
          <span class="mono">iwr https://get.pnpm.io/install.ps1 -useb | iex</span>
        </div>
        
        <p class="subtitle" style="margin-top:12px; margin-bottom:0">
          Once installed, PrAImate will detect it automatically.
        </p>
        
        <div class="row" style="margin-top:16px; justify-content:flex-end">
          <button class="btn" on:click={() => error = ''}>Close</button>
        </div>
      </div>
    </div>
  {:else}
    <div class="banner">{error}</div>
  {/if}
{/if}

{#if installModal}
  <!-- svelte-ignore a11y-click-events-have-key-events -->
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div class="modal-backdrop" on:click|self={() => !['running', 'refreshing'].includes(installModal.status) && (installModal = null)}>
    <div class="modal-content install-modal" role="dialog" aria-modal="true" aria-labelledby="install-title">
      <div class="row">
        <div class="grow">
          <h2 id="install-title">{installModal.status === 'success' ? 'Installation complete' : installModal.status === 'error' ? 'Installation failed' : `Installing ${installModal.label}`}</h2>
          <div class="card-sub">{installModal.message}</div>
        </div>
        <span class="pill" class:ok={installModal.status === 'success'} class:err={installModal.status === 'error'} class:warn={installModal.status === 'running' || installModal.status === 'refreshing'}>
          {installModal.status === 'refreshing' ? 'refreshing PATH' : installModal.status}
        </span>
      </div>
      {#if installModal.path}<div class="detected-path mono">{installModal.path}</div>{/if}
      <pre class="install-log modal-log">{installModal.lines.join('\n') || 'Waiting for installer output…'}</pre>
      <div class="row" style="justify-content:flex-end; margin-top:14px">
        {#if installModal.status === 'success' && ['rea', 'scrapling'].includes(installModal.id)}
          <button class="btn primary" on:click={() => { installModal = null; activePage.set('mcp') }}>Open MCP</button>
        {/if}
        <button class="btn" on:click={() => (installModal = null)} disabled={installModal.status === 'running' || installModal.status === 'refreshing'}>
          {installModal.status === 'success' ? 'Done' : 'Close'}
        </button>
      </div>
    </div>
  </div>
{/if}

{#if loading && clis.length === 0}<div class="empty">Probing installed CLIs…</div>{/if}

{#each clis as c}
  <div class="card">
    <div class="row">
      <div class="grow">
        <div class="card-title">
          {c.label}
          <span class="pill" class:ok={c.installed} class:err={!c.installed}>{c.installed ? 'installed' : 'not installed'}</span>
        </div>
        <div class="card-sub mono">
          {c.binary}{c.version ? ' · ' + c.version : ''}
          {#if c.probeError} · {c.probeError}{/if}
        </div>
        {#if c.supportedVersion}
          <div class="card-sub">Supported version {c.supportedVersion}{c.source ? ' · ' + c.source : ''}</div>
        {/if}
        {#if c.canInstallFromFile || c.canRollback}
          <details class="package-options">
            <summary>Package options</summary>
            {#if c.canInstallFromFile}
              <p class="card-sub">Choose a matching PrAImate release asset you already downloaded. PrAImate verifies it before installation.</p>
              <button class="btn" disabled={installing !== ''} on:click={() => applyPackage(c, 'cli')}>Install from file…</button>
            {/if}
            {#if c.canRollback}<button class="btn" disabled={installing !== ''} on:click={() => applyPackage(c, 'cli', true)}>Restore previous version</button>{/if}
          </details>
        {/if}
      </div>
      <button class="btn" class:primary={!c.installed} on:click={() => showMethods(c)}>
        {c.installed ? 'Update / reinstall…' : 'Install…'}
      </button>
    </div>
    {#if methods[c.id]}
      <div style="margin-top:10px">
        {#if methods[c.id].length === 0}
          <div class="card-sub">No automated method on this OS. Manual: <span class="mono">{c.installHint}</span></div>
        {:else}
          <div class="row">
            <select class="field grow" bind:value={chosen[c.id]}>
              {#each methods[c.id] as m}
                <option value={m.id} disabled={m.missingPrereqs?.length > 0}>
                  {m.label}{m.recommended ? ' (recommended)' : ''}{m.missingPrereqs?.length ? ` — needs ${m.missingPrereqs.join(', ')}` : ''}
                </option>
              {/each}
            </select>
            <button class="btn primary" on:click={() => install(c)} disabled={installing !== ''}>
              {installing === c.id ? 'Installing…' : 'Run'}
            </button>
          </div>
          {#if chosen[c.id]}
            <div class="card-sub mono" style="margin-top:6px">
              {methods[c.id].find((m) => m.id === chosen[c.id])?.command}
            </div>
          {/if}
        {/if}
      </div>
    {/if}
  </div>
{/each}

{#if toolsError}<div class="banner" role="alert">{toolsError}</div>{/if}
{#if tools.length > 0}
  <h1 style="font-size:16px; margin-top:24px">Managed tools</h1>
  <p class="subtitle">Install and maintain the tools used by your agents.</p>
  {#each tools as t}
    <div class="card">
      <div class="row">
        <div class="grow">
          <div class="card-title">
            {t.label}
            <span class="pill" class:ok={t.installed} class:err={!t.installed}>{t.installed ? 'installed' : 'not installed'}</span>
          </div>
          <div class="card-sub mono">{t.binary}{t.version ? ' · ' + t.version : ''}</div>
          {#if t.probeError}<div class="card-sub" role="status">{t.probeError}</div>{/if}
          {#if t.supportedVersion}<div class="card-sub">Supported version {t.supportedVersion}{t.source ? ' · ' + t.source : ''}{t.mcpState ? ' · MCP ' + t.mcpState.toLowerCase() : ''}</div>{/if}
          {#if t.canInstallFromFile || t.canRollback}
            <details class="package-options">
              <summary>Package options</summary>
              {#if t.canInstallFromFile}
                <p class="card-sub">Choose a matching PrAImate release asset you already downloaded. PrAImate verifies it before installation.</p>
                <button class="btn" disabled={installing !== ''} on:click={() => applyPackage(t, 'tool')}>Install from file…</button>
              {/if}
              {#if t.canRollback}<button class="btn" disabled={installing !== ''} on:click={() => applyPackage(t, 'tool', true)}>Restore previous version</button>{/if}
            </details>
          {/if}
          {#if t.id === 'gstack'}<div class="card-sub">Installs skills into detected hosts. Setup uses Bash and Bun to install gstack's dependencies.</div>{/if}
          {#if t.id === 'scrapling'}<div class="card-sub">Read and render pages. Configure the profile and private origins in MCP, then reopen active sessions.</div>{/if}
          {#if t.id === 'rea'}<div class="card-sub">Registers a local artifact analysis server in MCP. Reopen a managed session to use it with its MCP selection.</div>{/if}
          {#if t.id === 'graphify'}<div class="card-sub" style="font-size:11.5px; margin-top:2px">Knowledge-graph RAG engine for agents. Optional: extends the built-in RAG engine with semantic extraction and PDF/media support.</div>{/if}
        </div>
        <button class="btn" class:primary={!t.installed} on:click={() => showToolMethods(t)}>
          {t.installed ? 'Update…' : 'Install…'}
        </button>
      </div>
      {#if toolMethods[t.id]}
        <div style="margin-top:10px">
          {#if toolMethods[t.id].length === 0}
            <div class="card-sub">No automated method on this OS. Manual: <span class="mono">{t.installHint}</span></div>
          {:else}
            <div class="row">
              <select class="field grow" bind:value={toolChosen[t.id]}>
                {#each toolMethods[t.id] as m}
                  <option value={m.id} disabled={m.missingPrereqs?.length > 0}>
                    {m.label}{m.recommended ? ' (recommended)' : ''}{m.missingPrereqs?.length ? ` — needs ${m.missingPrereqs.join(', ')}` : ''}
                  </option>
                {/each}
              </select>
              <button class="btn primary" on:click={() => installTool(t)} disabled={installing !== '' || !toolChosen[t.id]}>
                {installing === t.id ? 'Installing…' : 'Run'}
              </button>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/each}
{/if}

<style>
  .package-options { margin-top: 6px; }
  .package-options summary { cursor: pointer; color: var(--text-dim); font-size: 12px; }
  .package-options .btn { margin: 4px 6px 0 0; }
  .install-log {
    margin: 6px 0 0;
    max-height: 280px;
    overflow-y: auto;
    font-family: var(--mono, ui-monospace, monospace);
    font-size: 12px;
    white-space: pre-wrap;
    word-break: break-word;
    color: var(--text-dim);
  }
  .install-modal { max-width: 720px; }
  .modal-log {
    min-height: 120px;
    max-height: 360px;
    margin-top: 14px;
    padding: 10px 12px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
  }
  .detected-path {
    margin-top: 12px;
    padding: 8px 10px;
    color: var(--ok);
    background: color-mix(in oklch, var(--ok) 8%, transparent);
    border: 1px solid color-mix(in oklch, var(--ok) 30%, transparent);
    border-radius: var(--radius-sm);
    overflow-wrap: anywhere;
  }
</style>
