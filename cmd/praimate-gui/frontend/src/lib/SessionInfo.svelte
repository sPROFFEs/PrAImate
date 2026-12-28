<script>
  import { relativeTime } from './sessionList.js'
  export let chat
  export let activity = ''
  export let agent = ''
  export let detached = false
  export let disabled = false
  $: title = chat.Title || chat.WorkspacePath || chat.ID
  $: date = chat.UpdatedAt || chat.CreatedAt
  $: elapsed = relativeTime(date)
  $: model = chat.Settings?.local?.model || chat.Settings?.model
  $: details = [chat.CLIAgent, agent, model, chat.ExitKind].filter(Boolean).join(' · ')
</script>

<button class="grow session-info" disabled={disabled || detached} on:click>
  <span class="headline">
    <span class="card-title" title={title}>{title}</span>
    {#if activity === 'pending'}<span class="pill warn">Awaiting approval</span>
    {:else if activity}<span class="pill ok">Running</span>
    {:else if chat.Settings?.surface === 'code'}<span class="pill">Stopped</span>{/if}
  </span>
  {#if chat.WorkspacePath}<span class="card-sub mono" title={chat.WorkspacePath}>{chat.WorkspacePath}</span>{/if}
  <span class="metadata">
    <span class="card-sub" title={details}>{details}</span>
    {#if elapsed}<time title={new Date(date).toLocaleString()}>{elapsed}</time>{/if}
  </span>
</button>

<style>
  .headline, .metadata {display:flex; align-items:center; gap:8px; min-width:0;}
  .card-title, .card-sub {min-width:0; overflow:hidden; white-space:nowrap; text-overflow:ellipsis;}
  .pill, time {flex:none;}
  time {font-size:11px; color:var(--text-dim);}
  time::before {content:'·'; margin-right:8px;}
  @media(max-width:520px) { .headline {flex-wrap:wrap; gap:4px} }
</style>
