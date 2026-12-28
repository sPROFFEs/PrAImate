<script>
  import { tick } from 'svelte'
  import { api } from './api.js'
  import { showToast } from './stores.js'
  import { focusDialog } from './focusDialog.js'
  export let list
  export let remove
  function selectTitle(node) { node.focus(); node.select() }
  let target, title, rename = false, busy = false, error = ''
  export function open(chat) {
    if (busy) return
    target = chat
    title = chat.Title || ''
    error = ''
    rename = false
  }
  function close() { if (!busy) target = null }
  $: if (target && !busy && !$list.loading && !$list.rows.some(item => item.ID === target.ID)) close()
  async function run(action) {
    if (!target || busy) return
    const id = target.ID
    busy = true
    try {
      if (action === 'rename') await api.renameChat(id, title.trim())
      else await api.organizeSession(id, action)
      target = null
      if (action === 'duplicate') {
        list.search('')
        await list.filter('')
      } else await list.load(action === 'pin' ? 0 : undefined)
      const labels = { pin:'Session pinned', unpin:'Session unpinned', archive:'Session archived', restore:'Session restored', duplicate:'Session duplicated', rename:'Session renamed' }
      showToast({ title: labels[action], message: action === 'duplicate' ? 'The copy uses the same folder and starts an independent CLI session.' : '' })
    } catch (e) { error = String(e) }
    finally { busy = false }
  }
  async function confirmDelete() {
    const chat = target
    close()
    await tick()
    await remove(chat)
  }
</script>

{#if target}
  <div class="modal-backdrop" role="presentation" on:pointerdown|self={close}>
    <div class="modal-content actions" role="dialog" aria-modal="true" aria-label="Session actions" use:focusDialog={{onClose:close}}>
      <h2>{target.Title || target.ID}</h2>
      {#if error}<div class="banner" role="alert">{error}</div>{/if}
      {#if rename}
        <form on:submit|preventDefault={() => title.trim() && run('rename')}>
          <input class="field" aria-label="New session name" maxlength="256" bind:value={title} use:selectTitle />
          <button class="btn primary" disabled={busy || !title.trim()}>Save name</button>
        </form>
      {:else}
        <button class="btn" disabled={busy} on:click={() => rename = true}>Rename</button>
        {#if !target.Settings?.archived}
          <button class="btn" disabled={busy} on:click={() => run(target.Settings?.pinned ? 'unpin' : 'pin')}>{target.Settings?.pinned ? 'Unpin' : 'Pin to top'}</button>
        {/if}
        <button class="btn" disabled={busy} on:click={() => run('duplicate')}>Duplicate session</button>
        <button class="btn" disabled={busy} on:click={() => run(target.Settings?.archived ? 'restore' : 'archive')}>{target.Settings?.archived ? 'Restore' : 'Archive'}</button>
        <button class="btn danger" disabled={busy} on:click={confirmDelete}>Delete…</button>
      {/if}
      <button class="btn" disabled={busy} on:click={close}>Cancel</button>
    </div>
  </div>
{/if}
<style>
  .actions { width:min(360px,92vw); max-height:86dvh; overflow:auto; }
  .actions, form { display:grid; gap:8px; }
  h2 { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
</style>
