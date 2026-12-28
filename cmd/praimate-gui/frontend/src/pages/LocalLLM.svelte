<script>
  // Local LLM — self-hosted OpenAI-compatible endpoints (Ollama,
  // GPUStack, vLLM, LiteLLM…). Multi-host support with model-batch loading.
  import { onMount } from 'svelte'
  import { api } from '../lib/api.js'
  import { showConfirm } from '../lib/stores.js'
  import { endpointTransport } from '../lib/endpointSecurity.js'
  import { probeWithCertificateException } from '../lib/localHostCertificate.js'

  let hosts = []
  let selectedHostId = ''
  let activeHost = { id: '', name: '', endpoint: '', apiKey: '', hasApiKey: false, removeApiKey: false, contextTokens: 0, outputTokens: 0, isDefault: true }

  let error = ''
  let notice = ''
  let testing = false
  let saving = false
  let changingHost = false
  $: busy = saving || changingHost || !!applyBusy
  $: savedEndpoint = hosts.find(host => host.id === activeHost.id)?.endpoint
  $: needsSave = activeHost.draft || activeHost.endpoint !== savedEndpoint || !!activeHost.apiKey || activeHost.removeApiKey
  let models = null
  let selectedModels = new Set()
  let applyBusy = ''
  let appliedModels = []
  let cliStatus = { opencode: false, openclaude: false }
  let showChangeKey = false
  let trustedEndpoint = ''
  let caPEM = ''

  $: transport = endpointTransport(activeHost.endpoint)

  async function load() {
    try {
      let savedHosts = (await api.listLocalHosts()) || []
      if (!savedHosts.length) {
        savedHosts = [{
          id: 'default',
          name: 'Default Host',
          endpoint: 'http://localhost:11434',
          hasApiKey: false,
          contextTokens: 0,
          outputTokens: 0,
          isDefault: true
        }]
      }
      const drafts = hosts.filter(h => h.draft && !savedHosts.some(saved => saved.id === h.id))
      hosts = [...savedHosts, ...drafts]
      if (!selectedHostId || !hosts.some(h => h.id === selectedHostId)) {
        const def = hosts.find(h => h.isDefault) || hosts[0]
        selectedHostId = def.id
      }
      selectHost(selectedHostId)
      await refreshAppliedModels()
    } catch (e) {
      error = String(e)
    }
  }

  function selectHost(id) {
    selectedHostId = id
    error = ''; notice = ''
    const found = hosts.find(h => h.id === id)
    if (found) {
      activeHost = { ...found, apiKey: '', removeApiKey: false }
    }
    showChangeKey = false
    trustedEndpoint = ''
    caPEM = ''
    if (found) api.localHostCertificateTrusted(found.endpoint).then(trusted => { if (activeHost.endpoint === found.endpoint && trusted) trustedEndpoint = found.endpoint }).catch(() => {})
    models = null
    selectedModels = new Set()
  }

  function addNewHost() {
    const id = 'host_' + Date.now()
    const newH = {
      id,
      name: 'New Host ' + (hosts.length + 1),
      endpoint: 'http://localhost:11434',
      hasApiKey: false,
      apiKey: '',
      removeApiKey: false,
      contextTokens: 0,
      outputTokens: 0,
      draft: true,
      isDefault: hosts.length === 0
    }
    hosts = [...hosts, newH]
    selectHost(id)
  }

  async function test() {
    testing = true
    error = ''
    const { id, endpoint, apiKey } = activeHost
    try {
      const result = await probeWithCertificateException({
        endpoint,
        probe: () => api.testLocalHost(id, endpoint, apiKey),
        inspect: api.inspectLocalHostCertificate,
        trust: async (hostEndpoint, certificate) => {
          await api.trustLocalHostCertificate(hostEndpoint, certificate)
          if (activeHost.id === id && activeHost.endpoint === endpoint) { trustedEndpoint = endpoint; notice = 'Certificate exception accepted for this HTTPS host.' }
        },
        confirm: showConfirm,
        current: () => activeHost.id === id && activeHost.endpoint === endpoint
      })
      if (activeHost.id !== id || activeHost.endpoint !== endpoint) return
      const res = result.models || []
      models = res
      selectedModels = new Set(res) // select all by default on probe
    } catch (e) {
      if (activeHost.id === id && activeHost.endpoint === endpoint) {
        const detail = String(e)
        error = /deadline exceeded|timed? out|timeout/i.test(detail)
          ? `${detail}. Check that the host is reachable from the machine running PrAImate.`
          : detail
      }
    } finally {
      testing = false
    }
  }

  async function removeCertificateException() {
    const endpoint = activeHost.endpoint
    if (!await showConfirm({ title: 'Remove certificate exception?', message: `Restore system certificate trust for ${endpoint}?`, confirmLabel: 'Remove exception' })) return
    try { await api.removeLocalHostCertificate(endpoint); trustedEndpoint = ''; notice = 'Certificate exception removed.' }
    catch (e) { error = String(e) }
  }

  async function importCA() {
    const {id,endpoint}=activeHost
    if (!await showConfirm({title:'Trust this certificate authority?',message:`Trust certificates issued by this CA for ${endpoint}? This replaces the saved leaf exception. PrAImate keeps the trust scoped to this host; OpenCode receives this CA for CLI processes started by PrAImate. Only paste public PEM certificates, never private keys. Hostname and expiry checks remain enabled.`,confirmLabel:'Trust CA'})) return
    if (activeHost.id!==id || activeHost.endpoint!==endpoint) return
    try {
      await api.trustLocalHostCertificate(endpoint,JSON.stringify({authorities:caPEM}))
      if (activeHost.id===id && activeHost.endpoint===endpoint) {trustedEndpoint=endpoint;caPEM='';notice='Certificate authority trusted. Restart existing CLI terminals to apply it.'}
    } catch(e) {error=String(e)}
  }

  function toggleModel(model) {
    if (selectedModels.has(model)) {
      selectedModels.delete(model)
    } else {
      selectedModels.add(model)
    }
    selectedModels = new Set(selectedModels)
  }

  function selectAllModels(val) {
    if (val && models) {
      selectedModels = new Set(models)
    } else {
      selectedModels = new Set()
    }
  }

  async function save() {
    if (busy) return
    saving = true
    error = ''
    try {
      activeHost.contextTokens = Number(activeHost.contextTokens) || 0
      activeHost.outputTokens = Number(activeHost.outputTokens) || 0
      const { draft, ...host } = activeHost
      await api.saveLocalHost(host)
      activeHost.apiKey = ''
      activeHost.removeApiKey = false
      showChangeKey = false
      await load()
      notice = `Host "${host.name}" saved.`
      return true
    } catch (e) {
      error = String(e)
    } finally {
      saving = false
    }
  }

  async function removeKeyNow() {
    const ok = await showConfirm({
      title: 'Remove API Key',
      message: `Remove the saved API key for "${activeHost.name}"?`
    })
    if (!ok) return
    activeHost.apiKey = ''
    activeHost.removeApiKey = true
    if (await save()) notice = 'API Key removed.'
  }

  async function deleteCurrentHost() {
    const { id, name, draft } = activeHost
    const ok = await showConfirm({
      title: draft ? 'Discard Host' : 'Delete Host',
      message: draft ? `Discard unsaved host "${name}"?` : `Delete host configuration "${name}"?`
    })
    if (!ok) return
    if (draft) {
      hosts = hosts.filter(h => h.id !== id)
      if (selectedHostId === id) {
        const next = hosts.find(h => h.isDefault) || hosts[0]
        if (next) selectHost(next.id)
        else await load()
      }
      notice = 'Draft discarded.'
      return
    }
    changingHost = true
    try {
      await api.deleteLocalHost(id)
      if (selectedHostId === id) selectedHostId = ''
      await load()
      notice = 'Host deleted.'
    } catch (e) {
      error = String(e)
    } finally { changingHost = false }
  }

  async function makeDefaultHost() {
    changingHost = true
    try {
      await api.setDefaultLocalHost(activeHost.id)
      await load()
      notice = `"${activeHost.name}" is now the default host.`
    } catch (e) {
      error = String(e)
    } finally { changingHost = false }
  }

  async function refreshAppliedModels() {
    try {
      appliedModels = (await api.listAppliedCLIModels()) || []
      cliStatus = (await api.localCLIStatus()) || cliStatus
    } catch {}
  }

  async function applySelectedModels(cli) {
    if (!selectedModels.size) {
      error = 'Please select at least one model to apply.'
      return
    }
    if (busy || needsSave) return
    const hostID = activeHost.id
    applyBusy = cli
    error = ''
    try {
      const list = Array.from(selectedModels)
      notice = await api.applyModelsToCLI(cli, hostID, list)
      if (cli === 'praimate-cli' && activeHost.id === hostID) {
        activeHost.nativeModels = [...new Set([...(activeHost.nativeModels || []), ...list])]
        hosts = hosts.map(h => h.id === activeHost.id ? { ...h, nativeModels: activeHost.nativeModels } : h)
      }
      await refreshAppliedModels()
    } catch (e) {
      error = String(e)
    } finally {
      applyBusy = ''
    }
  }

  async function removeAppliedModel(item) {
    const modelName = item.model || item.Model || ''
    const hostId = item.hostId || item.HostID || ''
    const cliStr = item.cli || item.CLI || ''
    const providerKey = item.providerKey || item.ProviderKey || ''
    applyBusy = `${cliStr}:${hostId}:${providerKey}:${modelName}`
    error = ''
    try {
      const cliTarget = cliStr === 'praimate-cli' ? 'praimate-cli' : cliStr.includes('openclaude') ? 'openclaude' : 'opencode'
      notice = await api.removeAppliedModelFromCLI(cliTarget, hostId, providerKey, modelName)
      if (cliTarget === 'praimate-cli' && activeHost.id === hostId) {
        activeHost.nativeModels = (activeHost.nativeModels || []).filter(m => m !== modelName)
        hosts = hosts.map(h => h.id === hostId ? { ...h, nativeModels: activeHost.nativeModels } : h)
      }
      await refreshAppliedModels()
    } catch (e) {
      error = String(e)
    } finally {
      applyBusy = ''
    }
  }

  onMount(async () => {
    await load()
  })
</script>

<h1>Local LLM Hosts & Models</h1>
<p class="subtitle">Configure OpenAI-compatible endpoints (Ollama, GPUStack, vLLM, LiteLLM) and batch-register models across PrAImate CLI, OpenCode, PrAImate Code, and OpenClaude.</p>

{#if error}<div class="banner error-banner" role="alert">{error}</div>{/if}
{#if notice}<div class="card card-sub" style="border-left: 3px solid var(--ok);">{notice}</div>{/if}

<!-- Host selector bar -->
<div class="host-tabs-bar">
  <div class="host-tabs">
    {#each hosts as h (h.id)}
      <button class="host-tab" disabled={busy || h.id === selectedHostId} class:active={h.id === selectedHostId} on:click={() => selectHost(h.id)}>
        <span>{h.name || h.endpoint}</span>
        {#if h.isDefault}<span class="pill sm ok" style="margin-left:6px; font-size:10px">Default</span>{/if}
      </button>
    {/each}
  </div>
  <button class="btn sm" on:click={addNewHost} disabled={busy}>+ Add Host</button>
</div>

<!-- Active Host Card -->
<fieldset class="card host-settings" disabled={busy}>
  <div class="row" style="align-items: center; justify-content: space-between; margin-bottom: 12px">
    <div class="card-title" style="margin:0">Host Settings — {activeHost.name}</div>
    <div class="row" style="gap:6px">
      {#if activeHost.draft}
        <button class="btn sm" on:click={deleteCurrentHost} disabled={saving}>Discard Host</button>
      {:else if !activeHost.isDefault}
        <button class="btn sm" on:click={makeDefaultHost} title="Set as primary default host for sessions">Set as Default</button>
        <button class="btn sm danger" on:click={deleteCurrentHost}>Delete Host</button>
      {/if}
    </div>
  </div>

  <label class="lbl" for="local-llm-name">Host Name / Label</label>
  <input id="local-llm-name" class="field" bind:value={activeHost.name} placeholder="e.g. Local Ollama, GPU Server, Mac Studio" />

  <label class="lbl" for="local-llm-endpoint" style="margin-top:10px">Endpoint URL</label>
  <input id="local-llm-endpoint" class="field mono" bind:value={activeHost.endpoint} on:input={() => { models = null; selectedModels = new Set(); notice = '' }} placeholder="http://127.0.0.1:11434" />
  {#if trustedEndpoint && trustedEndpoint === activeHost.endpoint}<p class="hint">Custom certificate trust is enabled for this HTTPS host. Restart existing CLI terminals after changing trust. <button class="btn sm" on:click={removeCertificateException}>Remove certificate exception</button></p>{/if}
  {#if activeHost.endpoint.trim().startsWith('https://')}
    <details><summary>Private certificate authority</summary><p class="hint">If your server uses an internal CA, paste its public root CA certificate (and intermediates if needed). Changes apply to new CLI processes.</p><label class="lbl" for="local-ca">Public CA certificate bundle (PEM)</label><textarea id="local-ca" class="field mono" rows="5" bind:value={caPEM} placeholder="-----BEGIN CERTIFICATE-----"></textarea><button class="btn sm" disabled={!caPEM.trim()} on:click={importCA}>Review & trust CA</button></details>
  {/if}
  {#if transport.insecure}
    <div class="transport-warning" role="alert">
      <span class="transport-label">HTTP</span>
      <div>
        <strong>{transport.loopback ? 'Unencrypted local connection' : 'Unencrypted remote connection'}</strong>
        {#if transport.loopback}
          <p>Traffic stays on this local machine as long as the server listens on loopback.</p>
        {:else}
          <p>Prompts and file contents are sent over unencrypted HTTP. Use HTTPS, a VPN, or an SSH tunnel if connecting over the internet.</p>
        {/if}
      </div>
    </div>
  {/if}

  <!-- API Key Section with Clear Intuitive Controls -->
  <label class="lbl" style="margin-top:12px">API Key Authentication</label>
  {#if activeHost.hasApiKey}
    <div class="key-box configured">
      <div class="row" style="align-items:center; justify-content:space-between">
        <div class="row" style="align-items:center; gap:8px">
          <span class="key-icon">🔒</span>
          <div>
            <strong>API Key Configured</strong>
            <p class="card-sub" style="margin:2px 0 0">Stored securely in your encrypted database.</p>
          </div>
        </div>
        <div class="row" style="gap:6px">
          <button class="btn sm" type="button" on:click={() => (showChangeKey = !showChangeKey)}>
            {showChangeKey ? 'Cancel' : 'Change Key…'}
          </button>
          <button class="btn sm danger" type="button" on:click={removeKeyNow}>
            Remove Key
          </button>
        </div>
      </div>
      {#if showChangeKey}
        <div style="margin-top:12px; border-top:1px solid var(--border); padding-top:10px">
          <label class="lbl" for="local-llm-new-api-key">Enter New API Key</label>
          <input id="local-llm-new-api-key" class="field mono" type="password" bind:value={activeHost.apiKey} placeholder="Enter new API key to replace the stored one" />
        </div>
      {/if}
    </div>
  {:else}
    <div class="key-box unconfigured">
      <div class="row" style="align-items:center; gap:8px">
        <span class="key-icon">🔓</span>
        <div>
          <strong>No API Key Configured</strong>
          <p class="card-sub" style="margin:2px 0 0">Suitable for local Ollama without auth. If this server requires authentication, enter an API key below.</p>
        </div>
      </div>
      <div style="margin-top:10px">
        <input id="local-llm-api-key" class="field mono" type="password" bind:value={activeHost.apiKey} placeholder="e.g. sk-my-secret-key (optional)" />
      </div>
    </div>
  {/if}

  <div class="row" style="margin-top:12px">
    <div class="grow">
      <label class="lbl" for="local-llm-context-tokens">Context planning hint</label>
      <input id="local-llm-context-tokens" class="field" type="number" bind:value={activeHost.contextTokens} placeholder="e.g. 32768" />
    </div>
    <div class="grow">
      <label class="lbl" for="local-llm-output-tokens">Output reserve hint</label>
      <input id="local-llm-output-tokens" class="field" type="number" bind:value={activeHost.outputTokens} placeholder="e.g. 8192" />
    </div>
  </div>

  <p class="card-sub">PrAImate CLI uses these values as planning hints. Loaded backend metadata takes priority; output adapts to include reasoning. Use per-chat limits to set a fixed ceiling.</p>

  <div class="row" style="margin-top:16px">
    <button class="btn action-btn" on:click={test} disabled={testing || !activeHost.endpoint}>{testing ? 'Probing…' : 'Test connection'}</button>
    <button class="btn primary action-btn" on:click={save} disabled={saving}>{saving ? 'Saving…' : 'Save Host'}</button>
  </div>
</fieldset>

<!-- Probed Models Card with Checkboxes -->
{#if models !== null}
  <div class="card" style="margin-top:16px">
    <div class="row" style="align-items:center; justify-content:space-between; margin-bottom:10px">
      <div>
        <strong style="font-size:14px">{models.length} model(s) detected on {activeHost.name}</strong>
        <div class="card-sub">{needsSave ? 'Save this host before registering its models in a CLI.' : 'Select the models you want to make available to your CLIs.'}</div>
      </div>
      <div class="row" style="gap:6px">
        <button class="btn sm" on:click={() => selectAllModels(true)}>Select All</button>
        <button class="btn sm" on:click={() => selectAllModels(false)}>Deselect All</button>
      </div>
    </div>

    {#if models.length === 0}
      <div class="empty">Endpoint reachable, but no models were found. Download a model via `ollama pull` or host manager.</div>
    {:else}
      <div class="models-checklist">
        {#each models as m}
          <label class="model-check-item" class:checked={selectedModels.has(m)}>
            <input type="checkbox" checked={selectedModels.has(m)} on:change={() => toggleModel(m)} />
            <span class="mono model-check-name" title={m}>{m}</span>
          </label>
        {/each}
      </div>

      <div class="row" style="margin-top:16px; flex-wrap:wrap; gap:10px; align-items:center">
        <button class="btn primary" on:click={() => applySelectedModels('praimate-cli')} disabled={needsSave || busy || !selectedModels.size}>
          {applyBusy === 'praimate-cli' ? 'Applying…' : `Apply ${selectedModels.size} model(s) to PrAImate CLI`}
        </button>
        <button class="btn" on:click={() => applySelectedModels('opencode')} disabled={needsSave || busy || !selectedModels.size}>
          {applyBusy === 'opencode' ? 'Applying…' : `Apply ${selectedModels.size} model(s) to OpenCode / PrAImate Code`}
        </button>
        <button class="btn" on:click={() => applySelectedModels('openclaude')} disabled={needsSave || busy || !selectedModels.size}>
          {applyBusy === 'openclaude' ? 'Applying…' : `Apply to OpenClaude`}
        </button>
      </div>
    {/if}
  </div>
{/if}

<!-- Active Models list in CLI configs -->
<div class="row" style="align-items:center; justify-content:space-between; margin-top:28px">
  <div>
    <h2 style="font-size:16px; margin:0 0 2px">Active Models Loaded in CLIs ({appliedModels.length})</h2>
    <div class="card-sub">Models registered into CLI configs. Usable immediately in terminal/chat without re-configuring.</div>
  </div>
  {#if appliedModels.length > 0}
    <button class="btn sm" on:click={refreshAppliedModels} title="Refresh active models list">↻ Refresh</button>
  {/if}
</div>

<div class="card" style="margin-top:8px">
  {#if appliedModels.length === 0}
    <div class="empty">No models registered in CLIs yet. Probe a host above and click "Apply" to add models.</div>
  {:else}
    <div class="applied-container">
      <div class="applied-grid">
        {#each appliedModels as item}
          {@const modelName = item.model || item.Model || ''}
          {@const hostName = item.hostName || item.HostName || 'Local Host'}
          {@const endpoint = item.endpoint || item.Endpoint || ''}
          {@const cliLabel = item.cli || item.CLI || ''}
          {@const providerKey = item.providerKey || item.ProviderKey || ''}
          {@const modelRef = cliLabel.includes('opencode') && providerKey ? `${providerKey}/${modelName}` : modelName}
          {@const removalKey = `${cliLabel}:${item.hostId || item.HostID || ''}:${providerKey}:${modelName}`}
          <div class="applied-card">
            <div class="applied-info grow">
              <div class="applied-model-title mono" title={modelRef}>{modelRef}</div>
              <div class="row" style="gap:5px; margin-top:4px; align-items:center; flex-wrap:wrap">
                <span class="pill sm">{hostName}</span>
                {#if endpoint}<span class="card-sub mono" style="font-size:10.5px">{endpoint}</span>{/if}
                <span class="pill sm ok" style="font-size:10px">{cliLabel}</span>
              </div>
            </div>
            <button class="btn sm danger" on:click={() => removeAppliedModel(item)} disabled={busy} title="Remove this model from CLI configuration">
              {applyBusy === removalKey ? '…' : '×'}
            </button>
          </div>
        {/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .host-settings { min-width:0; margin-inline:0; }
  .host-tabs-bar { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 12px; }
  .host-tabs { display: flex; gap: 4px; overflow-x: auto; flex-wrap: wrap; }
  .host-tab { background: var(--bg-panel); border: 1px solid var(--border); color: var(--text-dim); padding: 7px 14px; border-radius: var(--radius-sm); font-size: 12.5px; cursor: pointer; display: flex; align-items: center; }
  .host-tab.active { background: var(--bg-raised); color: var(--text); border-color: var(--accent); font-weight: 600; }
  .action-btn { min-width: 120px; text-align: center; }
  .key-box { padding: 12px; border-radius: var(--radius-sm); border: 1px solid var(--border); background: var(--bg-raised); }
  .key-box.configured { border-color: color-mix(in oklch, var(--ok) 35%, var(--border)); }
  .key-icon { font-size: 16px; }
  .models-checklist { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 8px; max-height: 240px; overflow-y: auto; padding: 4px 0; }
  .model-check-item { display: flex; align-items: center; gap: 8px; min-width: 0; padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius-sm); background: var(--bg-raised); cursor: pointer; }
  .model-check-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12.5px; }
  .model-check-item.checked { border-color: var(--accent); background: var(--accent-soft); }
  .applied-container { max-height: 280px; overflow-y: auto; padding: 2px 0; }
  .applied-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(280px, 100%), 1fr)); gap: 8px; }
  .applied-card { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-width: 0; padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius-sm); background: var(--bg-raised); }
  .applied-info { min-width: 0; overflow: hidden; }
  .applied-info .row { min-width: 0; overflow: hidden; }
  .applied-info .card-sub { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .applied-model-title { font-weight: 600; font-size: 12.5px; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .transport-warning { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 11px; margin: 8px 0 14px; padding: 12px 13px; border: 1px solid color-mix(in srgb, var(--warn) 45%, var(--border)); border-radius: var(--radius-sm); background: color-mix(in srgb, var(--warn) 8%, var(--bg-panel)); }
  .transport-label { align-self: start; padding: 2px 6px; border-radius: 4px; background: color-mix(in srgb, var(--warn) 18%, transparent); color: var(--warn); font: 700 10px/1.5 var(--mono); letter-spacing: .05em; }
  .transport-warning strong { font-size: 13px; }
  .transport-warning p { margin: 3px 0 0; color: var(--text-dim); font-size: 12px; line-height: 1.5; }
</style>
