<script>
  import { onMount, onDestroy, tick } from 'svelte'
  import { focusDialog } from './focusDialog.js'
  import { activityCounts } from './workspaceActivity.js'
  import { floatingPanel } from './floatingPanel.js'
  import { api } from './api.js'
  import { showConfirm } from './stores.js'
  import { term } from './terminal.js'
  import { relativeTime, sessionDeleted, sessionList } from './sessionList.js'
  import SessionControls from './SessionControls.svelte'
  import { activePage, pageRevision, openChatId, pendingTerm } from './stores.js'
  // SessionPanel — a flyout listing every open chat/Studio/Code session
  // the user currently has, with a live indicator for chats that are
  // mid-stream. Click an item to jump back to it without losing the
  // running conversation. Triggered from the sidebar's "⚡ Sessions"
  // button.
  //
  // Cross-process Studio windows aren't directly focusable from this
  // process (Wails v2 = one window per process), so clicking a Studio
  // session re-opens the editor window for its folder + chat — if the
  // existing window is still alive, the OS just gives the user two; if
  // it crashed, this brings it back. Trade-off documented in the
  // tooltip.
  export let pages = []
  let palette = false
  let panel
  $: liveCount = ($activityCounts.chats || 0) + ($activityCounts.documents || 0) + ($activityCounts.code || 0)
  $: matchingPages = pages.filter(p => p.label.toLowerCase().includes($list.query.trim().toLowerCase()))
  export async function search() {
    if (deleting) return
    open = false
    await tick()
    palette = true
    error = ''
    list.search('')
    open = true
    list.filter('')
  }
  function place(node) {
    const close = () => open = false
    if (!palette) return floatingPanel(node, { anchor: trigger, close })
    document.body.appendChild(node)
    const trap = focusDialog(node, { onClose:close })
    node.addEventListener('keydown', navigate)
    const outside = event => { if (!node.contains(event.target)) close() }
    document.addEventListener('pointerdown', outside)
    return { destroy() { document.removeEventListener('pointerdown', outside); node.removeEventListener('keydown', navigate); trap.destroy(); node.remove() } }
  }
  function navigate(event) {
    if (!palette || event.isComposing || event.target.tagName === 'SELECT') return
    const buttons = [...panel.querySelectorAll('[data-result]')]
    if (event.key === 'Enter' && event.target.type === 'search' && $list.query.trim() && !$list.loading) {
      const session = panel.querySelector('.row-main')
      if (session && !matchingPages.some(p => p.label.toLowerCase() === $list.query.trim().toLowerCase())) {
        event.preventDefault()
        session.click()
        return
      }
    }
    const i = buttons.indexOf(event.target)
    if (event.key === 'Enter' && event.target.type === 'search' && buttons.length) {
      event.preventDefault()
      const exact = matchingPages.findIndex(p => p.label.toLowerCase() === $list.query.trim().toLowerCase())
      buttons[Math.max(0, exact)].click()
    } else if (['ArrowDown', 'ArrowUp'].includes(event.key) && buttons.length) {
      event.preventDefault()
      const next = i < 0 ? (event.key === 'ArrowDown' ? 0 : buttons.length - 1) : i + (event.key === 'ArrowDown' ? 1 : -1)
      buttons[(next + buttons.length) % buttons.length].focus()
    }
  }

  const list = sessionList('sessions')
  $: chats = $list.rows
  let agentNames = new Map()
  let open = false
  let loading = false
  let timer = null
  let trigger
  let error = ''
  let deleting = false

  async function load() {
    if (loading) return
    loading = true
    try {
      await list.load()
    } catch (e) {
      error = String(e)
    } finally {
      loading = false
    }
  }

  function surfaceOf(c) {
    const s = c?.Settings?.surface || ''
    if (s === 'studio') return 'studio'
    if (s === 'code') return 'code'
    if (s === 'agent-helper') return 'helper'
    return 'chat'
  }

  function surfaceLabel(s) {
    return s === 'studio' ? 'Studio' : s === 'code' ? 'Code' : s === 'helper' ? 'Agent helper' : 'Chat'
  }

  function agentName(c) {
    if (!c?.AgentID) return ''
    return agentNames.get(c.AgentID) || c.AgentID
  }

  function supportsNativeTerminalResume(cli) {
    return ['claude', 'openclaude', 'codex', 'opencode', 'praimate-code', 'praimate-cli'].includes(cli)
  }

  async function deleteSession(c) {
    await api.cancelChatTurn(c.ID)
    if (surfaceOf(c) === 'code') {
      const live = (await api.listTerminalSessions() || []).find(term => term.chatId === c.ID)
      if (live) await term.close(live.id)
    }
    await api.deleteChat(c.ID)
    if ($openChatId === c.ID) openChatId.set('')
    sessionDeleted(c.ID)
  }

  async function closeSession(c) {
    if (deleting || loading || $list.loading) return
    deleting = true
    try {
      const ok = await showConfirm({
        title: 'Delete session?',
        message: `Delete "${c.Title || c.ID}" from PrAImate? This stops its running reply or terminal and permanently deletes the saved conversation and messages throughout the application. It does not just remove this item from the panel. Project files are kept. This cannot be undone.`,
        confirmLabel: 'Delete session'
      })
      if (!ok) return
      error = ''
      await deleteSession(c)
      await load()
    } catch (e) { error = String(e) }
    finally { deleting = false }
  }

  async function closeAllSessions() {
    if (deleting || loading || $list.loading || !chats.length) return
    const sessions = [...chats]
    deleting = true
    try {
      const ok = await showConfirm({
        title: 'Delete all listed sessions?',
        message: `Permanently delete all ${sessions.length} listed conversations and their messages throughout PrAImate? Running replies and terminals will stop. This includes saved sessions that are not running. Project files are kept. This cannot be undone.`,
        confirmLabel: 'Delete listed sessions'
      })
      if (!ok) return
      error = ''
      for (const c of sessions) await deleteSession(c)
    } catch (e) { error = String(e) }
    finally { await load(); deleting = false }
  }

  async function jump(c) {
    open = false
    const s = surfaceOf(c)
    if (s === 'studio') {
      // Re-open the Studio window for this chat's folder. If the
      // original window is still alive the OS will surface a second
      // — Wails v2 has no cross-process focus primitive on Linux.
      try {
        await api.openEditorWindow(c.WorkspacePath || '', c.AgentID || '', c.CLIAgent || '', c.Settings?.model || '', c.ID, c.Settings?.local?.endpoint || '', c.Settings?.local?.api_key || '', c.Settings?.local?.model || '')
      } catch (e) { error = String(e); open = true }
      return
    }
    if (s === 'code') {
      let live
      try {
        live = (await api.listTerminalSessions() || []).find(term => term.chatId === c.ID)
        if (live) {
          const detached = await api.detachedWindows()
          if (detached?.some(item => item.kind === 'terminal' && item.sessionId === live.id)) {
            throw new Error('Close the detached terminal window to reattach it here.')
          }
          await api.bindChatToTerminal(live.id, c.ID)
        }
      } catch (e) { error = String(e); open = true; return }
      // Code sessions live on the Code page. If we have a live PTY
      // for this chat, reattach to its existing stream — no second
      // process. If not (GUI was restarted or the process died), use
      // that CLI's native resume command in the same folder. The presence of a
      // live term is also what the green "live" dot in the row
      // signals to the user.
      pendingTerm.set({
        termId: live ? live.id : '',
        chatId: c.ID,
        agentId: c.AgentID || '',
        agentName: agentName(c),
        cli: c.CLIAgent || '',
        cwd: c.WorkspacePath || '',
        label: c.Title || '',
        model: c.Settings?.model || '',
        localEndpoint: c.Settings?.local?.endpoint || '',
        localApiKey: c.Settings?.local?.api_key || '',
        localModel: c.Settings?.local?.model || '',
        note: live || c.Settings?.fresh_terminal
          ? ''
          : supportsNativeTerminalResume(c.CLIAgent)
            ? 'previous PTY ended — resumed the most recent native session in this folder'
            : 'previous PTY ended — this CLI has no automatic native resume; started a new process',
      })
      activePage.set('code')
      pageRevision.update((n) => n + 1)
      return
    }
    // Chats consumes the requested ID on mount, including same-page jumps.
    if ($activePage === 'chats' && $openChatId === c.ID) return
    openChatId.set(c.ID)
    activePage.set('chats')
    pageRevision.update((n) => n + 1)
  }

  onMount(() => {
    const stop = list.watch(null, () => open)
    // Events update the rows. Reconcile occasionally for external CLI writes.
    timer = setInterval(() => { if (open && !document.hidden && !deleting && !$list.loading) load() }, 30000)
    return stop
  })
  onDestroy(() => clearInterval(timer))

  function toggle() {
    const resetFilter = palette
    if (resetFilter) {
      list.search('')
      list.filter('')
    }
    palette = false
    open = !open
    if (open && !document.hidden) {
      error = ''
      if (!resetFilter) load()
      api.listAgents().then(items => {
        agentNames = new Map((items || []).map(a => [a.id, a.name || a.id]))
      }).catch(() => {})
    }
  }
</script>

<div class="wrap">
  <button bind:this={trigger} aria-expanded={open} aria-controls="session-flyout" class="sess-btn" title="Saved and running sessions" on:click={toggle} class:on={open}>
    <span class="dot" class:live={liveCount > 0}></span>
    <span class="lbl">Sessions{liveCount ? ` · ${liveCount} live` : ''}</span>
  </button>

  <button class="quick" aria-label="Search pages and sessions" title="Search pages and sessions (Ctrl+K)" on:click={search}>⌕ <kbd>Ctrl K</kbd></button>
  {#if open}
    <div class="sheet" class:palette bind:this={panel} id="session-flyout" role="dialog" aria-label={palette ? 'Quick search' : 'Sessions'} aria-modal={palette} tabindex="-1" use:place>
      {#if palette}
        <div class="panel-search">
          <SessionControls {list} messages label="Search pages and sessions" />
          <div class="shortcuts">
            {#each matchingPages as page}
              <button data-result class="btn sm" on:click={() => { open = false; activePage.set(page.id) }}>{page.label}</button>
            {/each}
          </div>
          <div class="row"><span class="card-sub grow">↑ ↓ Navigate · Enter Open · Esc Close</span>
            <button class="btn sm" on:click={() => open = false}>Close</button>
          </div>
          {#if error}<div class="panel-error" role="alert">{error}</div>{/if}
        </div>
      {:else}
      <div class="sheet-head">
        <strong class="grow">Sessions</strong>
        <button class="close-all" title="Delete all listed sessions and their saved history" on:click={closeAllSessions} disabled={loading || $list.loading || !!$list.error || deleting || chats.length === 0}>Delete listed</button>
        <button class="x" title="Close panel" aria-label="Close sessions panel" on:click={() => (open = false)}>×</button>
      </div>
      {#if error}<div class="panel-error" role="alert">{error}</div>{/if}
      <div class="panel-hint">Saved conversations and running terminals. Deleting a session removes its history from PrAImate.</div>
      <div class="panel-search"><SessionControls {list} messages label="Search saved sessions" /></div>
      {/if}
      {#if !chats.length && !$list.loading && !$list.error && !$list.query && !$list.status}
        <div class="empty">No chats yet — start one from the Code, Chats, or Agents page.</div>
      {/if}
      {#each chats as c (c.ID)}
        {@const s = surfaceOf(c)}
        {@const liveStream = !!$list.activity[c.ID]}
        {@const liveTerm = s === 'code' && liveStream}
        <div class="row" role="presentation">
          <button data-result class="row-main grow" disabled={deleting} on:click={() => jump(c)} title={liveTerm ? `${c.Title} (PTY running — click to reattach)` : `Jump to ${c.Title}`}>
            <span class="pulse" class:live={liveStream || liveTerm}></span>
            <span class="surf surf-{s}">{surfaceLabel(s)}</span>
            <span class="title grow">{c.Title || c.ID}</span>
            <span class="meta">{#if $list.activity[c.ID] === 'pending'}Awaiting approval · {/if}{#if c.AgentID}Agent: {agentName(c)} · {/if}{c.CLIAgent || ''} · {relativeTime(c.UpdatedAt || c.CreatedAt)}</span>
          </button>
          {#if !palette}<button class="row-close" disabled={deleting || loading || $list.loading} aria-label={`Delete session ${c.Title || c.ID}`} title="Delete session and saved history" on:click|stopPropagation={() => closeSession(c)}>×</button>{/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .wrap { position:relative; display:flex; gap:4px; align-items:center; }
  .quick { display:flex; align-items:center; gap:3px; padding:4px; background:none; color:var(--text-dim); border:1px solid var(--border); border-radius:6px; cursor:pointer; font-size:15px; }
  kbd { font-size:10px; white-space:nowrap; }
  .palette { top:9dvh; left:50%; transform:translateX(-50%); max-height:80dvh; }
  .palette .panel-search { position:sticky; top:0; background:var(--bg-raised); padding:12px; border-bottom:1px solid var(--border); }
  .shortcuts { display:flex; gap:6px; flex-wrap:wrap; margin-bottom:8px; }
  .palette :global(.session-preview) { display:none; }
  .palette .row-main { scroll-margin-block:230px 10px; }
  .palette .row-main:focus-visible { background:var(--bg-panel); outline-offset:-2px; }
  .sess-btn {
    display: inline-flex; align-items: center; gap: 8px;
    background: none; border: 1px solid transparent;
    color: var(--text); cursor: pointer;
    padding: 5px 10px; font-size: 12px; border-radius: 8px;
    min-width:0; flex:1; text-align:left;
  }
  .sess-btn:hover, .sess-btn.on {
    background: var(--bg-raised, rgba(255,255,255,0.06));
    border-color: var(--border);
  }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--text-dim); flex: none; }
  .dot.live { background: #4ec9b0; box-shadow: 0 0 0 0 rgba(78,201,176,0.5); animation: pulse 1.6s infinite; }
  .lbl { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

  .sheet {
    position: fixed;
    width: min(540px, calc(100vw - 24px));
    max-height: min(640px, calc(100dvh - 24px));
    overflow-y: auto;
    background: var(--bg-raised, var(--bg-panel));
    border: 1px solid var(--border-bright, var(--border));
    border-radius: 10px;
    box-shadow: var(--shadow-overlay, 0 12px 36px rgba(0,0,0,0.25));
    z-index: 19000;
  }
  .panel-error { padding: 12px; color: var(--err); overflow-wrap: anywhere; }
  .panel-search { padding:8px 12px 0; }
  .panel-hint { padding: 10px 12px; font-size: 11px; color: var(--text-dim); border-bottom: 1px solid var(--border); }
  .sheet-head { position: sticky; top: 0; background: var(--bg-raised, var(--bg-panel)); z-index: 1; display: flex; gap: 6px; align-items: center; padding: 8px 10px; border-bottom: 1px solid var(--border); }
  .sheet-head .x { background: none; border: none; color: var(--text-dim); cursor: pointer; padding: 2px 8px; font-size: 14px; }
  .close-all { background: none; border: 1px solid var(--border); border-radius: 5px; color: var(--err); cursor: pointer; font-size: 11px; padding: 3px 6px; }
  .close-all:disabled { cursor: default; opacity: .5; }
  .empty { padding: 16px; color: var(--text-dim); font-size: 12px; }

  .row {
    display: flex; align-items: stretch;
    border-bottom: 1px solid var(--border);
  }
  .row:last-child { border-bottom: none; }
  .row:hover { background: var(--bg-panel); }
  .row-main {
    display: flex; align-items: center; gap: 8px;
    flex: 1; text-align: left;
    background: none; border: none; color: var(--text);
    padding: 8px 10px; font-size: 12px;
    cursor: pointer; min-width: 0;
  }
  .row-close {
    background: none; border: none; color: var(--text-dim);
    cursor: pointer; padding: 0 12px; font-size: 16px;
    border-left: 1px solid var(--border);
  }
  .row-close:hover { color: var(--err, #e85c5c); background: color-mix(in oklch, var(--err, #e85c5c) 12%, transparent); }
  .pulse { width: 8px; height: 8px; border-radius: 50%; background: var(--border); flex: none; }
  .pulse.live { background: #4ec9b0; animation: pulse 1.6s infinite; }
  .surf {
    font-size: 10px; letter-spacing: 0.04em;
    padding: 2px 6px; border-radius: 6px;
    background: var(--bg-panel); color: var(--text-dim);
    flex: none;
  }
  .surf-studio { color: var(--accent); }
  .surf-code   { color: var(--warn); }
  .surf-helper { color: var(--accent); }
  .title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meta { font-size: 10px; color: var(--text-dim); max-width: 42%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  @media (prefers-reduced-motion: reduce) { .dot.live, .pulse.live { animation: none; } }
  .grow { flex: 1; min-width: 0; }

  @keyframes pulse {
    0%   { box-shadow: 0 0 0 0 rgba(78,201,176,0.45); }
    70%  { box-shadow: 0 0 0 6px rgba(78,201,176,0); }
    100% { box-shadow: 0 0 0 0 rgba(78,201,176,0); }
  }
</style>
