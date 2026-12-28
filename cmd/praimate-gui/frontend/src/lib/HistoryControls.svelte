<script>
  import { tick } from 'svelte'
  export let history
  export let chatID
  export let thread
  export let messages
  export let disabled = false
  export let error
  async function move(direction) {
    try {
      const page = await history.load(chatID, direction)
      if (!page) return
      messages = page
      await tick()
      if (thread) thread.scrollTop = direction === 'newer' ? 0 : thread.scrollHeight
    } catch (e) { error = String(e) }
  }
</script>

{#if $history.older || $history.newer || $history.loading}
  <div class="history" aria-label="Message history" role="group">
    {#if $history.older}<button class="btn sm" disabled={disabled || $history.loading} on:click={() => move('older')}>Earlier messages</button>{/if}
    {#if $history.newer}
      <button class="btn sm" disabled={disabled || $history.loading} on:click={() => move('newer')}>Newer messages</button>
      <button class="btn sm" disabled={disabled || $history.loading} on:click={() => move('latest')}>Latest</button>
    {/if}
    {#if $history.loading}<span class="card-sub" role="status">Loading history…</span>{/if}
  </div>
{/if}
<style>
  .history { display:flex; flex-wrap:wrap; flex:none; gap:5px; align-items:center; justify-content:center; padding:4px; }
</style>
