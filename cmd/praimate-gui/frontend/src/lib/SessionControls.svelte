<script>
  export let list
  export let label
  export let messages = false
</script>

<div class="session-controls" aria-busy={$list.loading}>
  <input class="field" type="search" aria-label={label}
    placeholder={messages ? 'Search titles, messages, folders or models…' : 'Search titles, folders, CLIs or models…'}
    value={$list.query} on:input={event => list.search(event.currentTarget.value)} />
  <select class="field" aria-label="Session status" value={$list.status} on:change={event => list.filter(event.currentTarget.value)}>
    <option value="">All unarchived</option>
    <option value="pinned">Pinned</option>
    <option value="archived">Archived</option>
    <option value="live">Running</option>
    <option value="pending">Awaiting approval</option>
    <option value="idle">Inactive</option>
  </select>
  <span class="card-sub" role="status">
    {#if $list.loading}Loading…
    {:else if $list.rows.length}{$list.rows[0].Settings?.pinned && !$list.rows[0].Settings?.archived ? 'Pinned first' : 'Recent first'} · {$list.offset + 1}–{$list.offset + $list.rows.length}
    {:else if ($list.query || $list.status) && !$list.error}No matches{/if}
  </span>
  <div class="paging">
    {#if $list.offset || $list.more}
      <button class="btn sm" disabled={!$list.offset || $list.loading} on:click={list.previous}>Newer</button>
      <button class="btn sm" disabled={!$list.more || $list.loading} on:click={list.next}>Older</button>
    {/if}
    <button class="btn sm" on:click={() => list.load()} disabled={$list.loading}>Refresh</button>
  </div>
</div>
{#if $list.loading && !$list.rows.length}
  <div aria-hidden="true">{#each [1,2,3] as _}<div class="session-preview"></div>{/each}</div>
{/if}
{#if $list.error}<div class="banner" role="alert">Could not load sessions. {$list.error}</div>{/if}

<style>
  .session-controls { display:flex; gap:8px; align-items:center; flex-wrap:wrap; margin:0 0 12px; }
  .session-controls input { flex:1 1 255px; min-width:0; max-width:540px; }
  .session-controls select { width:auto; max-width:100%; }
  .paging { display:flex; flex-wrap:wrap; gap:6px; }
  .session-controls span { margin-right:auto }
</style>
