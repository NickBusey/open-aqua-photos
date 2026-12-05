<script lang="ts">
  import { onMount, tick } from 'svelte';
  import GalleryThumbnail from '../../../../shared-ui/GalleryThumbnail.svelte';
  import FrameMeasurements, { type Measurements } from '../../../../shared-ui/FrameMeasurements.svelte';
  import ManagerBuild, { type Build, type Release } from '../../../../shared-ui/ManagerBuild.svelte';
  import NowPlaying, { type Action, type Playback } from '../../../../shared-ui/NowPlaying.svelte';
  import FrameAlbum from './FrameAlbum.svelte';
  import FramePhotoViewer from './FramePhotoViewer.svelte';
  import FrameSettings, { type Settings } from '../../../../shared-ui/FrameSettings.svelte';
  import USBSetup from './USBSetup.svelte';
  import PhotoUpload from './PhotoUpload.svelte';

  type Frame = { name: string; host: string; apiUrl?: string };
  type FrameStatus = Measurements & {
    managerUrl?: string; error?: string; build?: Build; update?: Release;
    updateCurrent?: boolean; updateRunning?: boolean; updateMessage?: string; updateError?: string;
  };
  type FrameRow = Frame & {
    status: FrameStatus | null; updatedAt: number; checking: boolean; error: string;
    preview: Playback | null; previewChecked: boolean; checkingPreview: boolean;
    updating: boolean; updateMessage: string; updateError: string;
  };

  let frames = $state<FrameRow[]>([]);
  let loading = $state(true);
  let error = $state('');
  let actionError = $state('');
  let now = $state(0);
  let selectedHost = $state('');
  let selectedFrame = $derived(frames.find((frame) => frame.host === selectedHost));
  let detailHeading = $state<HTMLHeadingElement>();
  let openingVNC = $state('');
  let fullPhoto = $state('');
  let albumVersions = $state<Record<string, number>>({});
  let updates = $derived(frames.filter((frame) => frame.status?.update && !frame.error && !frame.updating));

  function updateAll() {
    for (const frame of updates) void updateManager(frame);
  }

  async function openFrame(host: string) {
    actionError = '';
    selectedHost = host;
    await tick();
    detailHeading?.focus();
  }

  async function showGrid() {
    const host = selectedHost;
    actionError = '';
    selectedHost = '';
    await tick();
    document.getElementById(`frame-card-${host}`)?.focus();
  }

  async function checkPreview(frame: FrameRow, Call: typeof import('@wailsio/runtime').Call) {
    if (!frame.apiUrl || frame.checkingPreview) return;
    frame.checkingPreview = true;
    try {
      frame.preview = (await Call.ByName('main.FrameService.Playback', frame.host)) as Playback;
    } catch {
      // Keep the last photo if a preview poll fails independently of status.
    } finally {
      frame.previewChecked = true;
      frame.checkingPreview = false;
    }
  }

  async function checkFrame(frame: FrameRow, Call: typeof import('@wailsio/runtime').Call) {
    if (frame.checking) return;
    frame.checking = true;
    try {
      const reading = (await Call.ByName('main.FrameService.Status', frame.host)) as FrameStatus;
      frame.error = reading.error ?? '';
      frame.updating = Boolean(reading.updateRunning);
      frame.updateMessage = reading.updateMessage ?? '';
      frame.updateError = reading.updateError ?? '';
      if (!frame.error) {
        frame.status = reading;
        frame.updatedAt = Date.now();
        if (!selectedHost) void checkPreview(frame, Call);
      }
    } catch (cause) {
      frame.error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      frame.checking = false;
    }
  }

  async function openSSH(host: string) {
    actionError = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      await Call.ByName('main.FrameService.OpenSSH', host);
    } catch (cause) {
      actionError = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function openVNC(host: string) {
    actionError = '';
    openingVNC = host;
    try {
      const { Call } = await import('@wailsio/runtime');
      await Call.ByName('main.FrameService.OpenVNC', host);
    } catch (cause) {
      if (selectedHost === host) actionError = cause instanceof Error ? cause.message : String(cause);
    } finally {
      openingVNC = '';
    }
  }

  async function readPlayback(host: string) {
    const { Call } = await import('@wailsio/runtime');
    return (await Call.ByName('main.FrameService.Playback', host)) as Playback;
  }

  async function controlPlayback(host: string, action: Action) {
    const { Call } = await import('@wailsio/runtime');
    await Call.ByName('main.FrameService.ControlPlayback', host, action);
  }

  function playerThumbnail(host: string, path: string, preview = false) {
    const query = new URLSearchParams({ host, path });
    if (preview) query.set('size', 'preview');
    return `/_frame/thumbnail?${query}`;
  }

  async function updateManager(frame: FrameRow) {
    const release = frame.status?.update;
    if (frame.updating || !release) return;
    frame.updating = true;
    frame.updateError = '';
    frame.updateMessage = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      await Call.ByName('main.FrameService.UpdateManager', frame.host, release.sha256);
      await checkFrame(frame, Call);
    } catch (cause) {
      frame.updateError = cause instanceof Error ? cause.message : String(cause);
      frame.updating = false;
    }
  }

  async function openManager(url: string) {
    actionError = '';
    try {
      const target = new URL(url);
      if (target.protocol !== 'https:') throw new Error('The frame manager URL must use HTTPS.');
      const { Browser } = await import('@wailsio/runtime');
      await Browser.OpenURL(target);
    } catch (cause) {
      actionError = cause instanceof Error ? cause.message : String(cause);
    }
  }

  onMount(() => {
    let stopped = false;
    let readingInventory = false;

    async function poll() {
      if (readingInventory) return;
      readingInventory = true;
      try {
        const { Call } = await import('@wailsio/runtime');
        const inventory = (await Call.ByName('main.FrameService.List')) as Frame[];
        if (stopped) return;
        error = '';
        const existing = new Map(frames.map((row) => [row.host, row]));
        frames = (inventory ?? []).map((frame) => {
          const row = existing.get(frame.host);
          if (row) {
            row.name = frame.name;
            row.apiUrl = frame.apiUrl;
            return row;
          }
          return { ...frame, status: null, updatedAt: 0, checking: false, error: '',
            preview: null, previewChecked: false, checkingPreview: false,
            updating: false, updateMessage: '', updateError: '' };
        });
        if (selectedHost && !frames.some((frame) => frame.host === selectedHost)) selectedHost = '';
        for (const frame of frames) void checkFrame(frame, Call);
      } catch (cause) {
        error = cause instanceof Error ? cause.message : String(cause);
      } finally {
        readingInventory = false;
        if (!stopped) loading = false;
      }
    }

    void poll();
    const timer = window.setInterval(poll, 5000);
    const clock = window.setInterval(() => { now = Date.now(); }, 1000);
    return () => {
      stopped = true;
      window.clearInterval(timer);
      window.clearInterval(clock);
    };
  });
</script>

<svelte:head>
  <title>Open Aqua Photos</title>
  <meta name="description" content="Monitor your photo frames and browse their albums." />
</svelte:head>

<main>
  <header>
    <div>
      <h1>Open Aqua Photos</h1>
      {#if selectedFrame}<p>System stats update every 5 seconds.</p>{/if}
    </div>
    <div class="toolbar">
      {#if !selectedFrame && updates.length}
        <button type="button" class="secondary update-all" onclick={updateAll}>Update all</button>
      {/if}
      <PhotoUpload {frames} initialHost={selectedHost} uploaded={(host) => {
        albumVersions[host] = (albumVersions[host] ?? 0) + 1;
      }} />
      <USBSetup />
    </div>
  </header>

  {#if actionError}<p role="alert">{actionError}</p>{/if}
  {#if error}
    <div class="notice" role="alert">
      <strong>Couldn’t load frames</strong>
      <p>{error}</p>
    </div>
  {/if}
  {#if selectedFrame}
    {@const frame = selectedFrame}
    <button type="button" class="secondary back" onclick={showGrid}>← All frames</button>
    {#key frame.host}
      <article class="frame-detail" aria-labelledby="frame-title">
        <div class="identity">
          <h2 id="frame-title" bind:this={detailHeading} tabindex="-1">{frame.name}</h2>
          <p>{frame.host}</p>
          {#if frame.apiUrl}
            <div class="player">
              <NowPlaying read={() => readPlayback(frame.host)} control={(action) => controlPlayback(frame.host, action)}
                openPhoto={(path) => { fullPhoto = path; }}
                thumbnail={(path, preview) => playerThumbnail(frame.host, path, preview)} />
            </div>
          {/if}
        </div>
        <div class="reading" aria-live="polite">
          {#if frame.error}
            <span class="badge failed"><span></span>{frame.apiUrl ? 'API error' : 'SSH error'}</span>
            <p class="detail">{frame.error}</p>
          {:else if frame.status}
            <span class="badge online"><span></span>Reachable</span>
          {:else}
            <span class="badge pending"><span></span>Checking…</span>
          {/if}
          <div class="frame-actions">
            {#if frame.status && !frame.error}
              <button type="button" class="secondary" aria-label={`Open SSH terminal for ${frame.name}`} onclick={() => openSSH(frame.host)}>Open SSH</button>
            {/if}
            <button type="button" class="secondary" disabled={Boolean(openingVNC)} onclick={() => openVNC(frame.host)}>
              {openingVNC === frame.host ? 'Opening VNC…' : 'Open VNC'}
            </button>
            {#if frame.apiUrl}
              <button type="button" class="secondary" onclick={() => openManager(frame.status?.managerUrl ?? frame.apiUrl!)}>Open manager</button>
              {#key frame.host}
                <FrameSettings name={frame.name}
                  read={async () => {
                    const { Call } = await import('@wailsio/runtime');
                    return await Call.ByName('main.FrameService.Settings', frame.host) as Settings;
                  }}
                  write={async (settings) => {
                    const { Call } = await import('@wailsio/runtime');
                    await Call.ByName('main.FrameService.UpdateSettings', frame.host, settings);
                  }} />
              {/key}
            {/if}
          </div>
        </div>
        {#if frame.apiUrl && frame.status}
          <div class="build">
            {#if frame.status.build}<ManagerBuild build={frame.status.build} />
            {:else}<p>Deployed build details unavailable.</p>{/if}
            {#if frame.updating || (frame.status.update && !frame.error)}
              <button type="button" class="secondary" disabled={frame.updating} onclick={() => updateManager(frame)}>
                {frame.updating ? 'Installing manager update…' : `Update manager to ${frame.status.update?.version}`}
              </button>
            {:else if frame.status.updateCurrent && !frame.error}
              <span class="badge online" title="Matches the staged manager build">Up to date</span>
            {/if}
            {#if frame.updateMessage}<p role="status">{frame.updateMessage}</p>{/if}
            {#if frame.updateError}<p role="alert" class="detail">{frame.updateError}</p>{/if}
          </div>
        {/if}
        {#if frame.status}
          <FrameMeasurements status={frame.status} updatedAt={frame.updatedAt} {now} stale={Boolean(frame.error)} />
        {/if}
        {#if frame.apiUrl}
          {#key albumVersions[frame.host]}
            <FrameAlbum host={frame.host} name={frame.name} updatedAt={frame.updatedAt} openPhoto={(path) => { fullPhoto = path; }} />
          {/key}
        {/if}
      </article>
      {#if fullPhoto}
        <FramePhotoViewer host={frame.host} path={fullPhoto} name={fullPhoto.split('/').at(-1) ?? fullPhoto}
          close={() => { fullPhoto = ''; }} />
      {/if}
    {/key}
  {:else if frames.length}
    <ul class="frame-grid" aria-label="Photo frames">
      {#each frames as frame (frame.host)}
        {@const status = frame.updating ? 'Updating' : frame.error ? 'Offline' :
          frame.status?.update ? 'Update available' : frame.status ? 'Online' : 'Checking'}
        {@const path = frame.error ? undefined : frame.preview?.path}
        <li>
          <button type="button" class="frame-card" id={`frame-card-${frame.host}`}
            aria-label={`${frame.name}, ${status.toLowerCase()}`} onclick={() => openFrame(frame.host)}>
            {#key path}
              <GalleryThumbnail frame={frame.preview ?? {}}
                src={path ? playerThumbnail(frame.host, path) : undefined}
                preview={path ? playerThumbnail(frame.host, path, true) : undefined}
                empty={frame.error ? 'Preview unavailable' : frame.apiUrl && !frame.previewChecked ? 'Loading preview…' : 'No current photo'} />
            {/key}
            <span class="card-caption">
              <span class="frame-name">{frame.name}</span>
              <span class="card-status">
                <span class="status-dot" class:connected={status === 'Online'} class:offline={status === 'Offline'}
                  class:pending-update={status === 'Update available' || status === 'Updating'} aria-hidden="true"></span>
                {status}
              </span>
            </span>
          </button>
        </li>
      {/each}
    </ul>
  {:else if loading}
    <p role="status">Loading frames…</p>
  {:else if !error}
    <div class="notice">
      <strong>No frames configured</strong>
      <p>Use the + button to set up a frame over USB or add an existing SSH profile to <code>frames.json</code>.</p>
    </div>
  {/if}
</main>

<style>
  :global(html) {
    background: #eef4f3;
    color: #142d31;
    font-family: system-ui, sans-serif;
  }

  :global(body) { margin: 0; }

  main {
    max-width: 760px;
    margin: 0 auto;
    padding: clamp(24px, 7vw, 64px) clamp(20px, 6vw, 48px);
  }

  header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
    border-bottom: 1px solid #c7d9d7;
    padding-bottom: 24px;
  }
  .toolbar { display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 8px; }
  .toolbar .update-all { white-space: nowrap; }

  h1 {
    margin: 0;
    font-size: clamp(2rem, 5vw, 3rem);
    line-height: 1.1;
    letter-spacing: -0.045em;
  }

  h2 { margin: 0 0 4px; font-size: 1.1rem; }
  p { margin: 6px 0 0; color: #475f62; line-height: 1.45; }

  :global(button) {
    background: #14595b;
    color: white;
    border: 0;
    border-radius: 8px;
    font: inherit;
    font-weight: 650;
    padding: 10px 16px;
    cursor: pointer;
  }

  :global(button:hover:enabled) { background: #0c4547; }
  :global(button:disabled) { opacity: 0.72; cursor: wait; }
  :global(button:focus-visible) { outline: 2px solid #0c4547; outline-offset: 3px; }

  :global(button.secondary) {
    border: 1px solid #b7ccca;
    background: white;
    color: #14595b;
    padding: 6px 10px;
  }
  :global(button.secondary:hover:enabled) { background: #e4f0ef; }
  .frame-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 200px), 1fr));
    gap: 16px;
    padding: 0;
    margin: 24px 0 0;
    list-style: none;
  }

  .frame-card {
    display: block;
    width: 100%;
    overflow: hidden;
    padding: 0;
    border: 1px solid #d1dfde;
    border-radius: 12px;
    background: #fff;
    color: #142d31;
    text-align: left;
    box-shadow: 0 1px 2px #142d3110;
    transition: border-color 120ms ease, box-shadow 120ms ease;
  }

  .frame-card:hover:enabled {
    border-color: #7ba9a5;
    background: #fff;
    box-shadow: 0 4px 12px #142d3118;
  }

  .card-caption {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: 8px 12px;
    flex-wrap: wrap;
    padding: 13px 14px;
  }
  .frame-name { overflow-wrap: anywhere; }
  .card-status { display: inline-flex; align-items: center; gap: 6px; color: #475f62; font-size: 0.75rem; }
  .status-dot { flex: none; width: 9px; height: 9px; border-radius: 50%; background: #728481; }
  .status-dot.connected { background: #247749; }
  .status-dot.offline { background: #ba3737; }
  .status-dot.pending-update { background: #d1a11a; }

  .back { margin: 16px 0 12px; }
  .notice { margin-top: 16px; }

  .frame-detail, .notice {
    border: 1px solid #d1dfde;
    border-radius: 12px;
    background: #fff;
    padding: 18px 20px;
    overflow-wrap: anywhere;
  }

  .frame-detail { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; align-items: start; }
  .identity h2:focus { outline: none; }
  .identity p { font-size: 0.8rem; font-family: ui-monospace, monospace; }
  .identity .player { margin-top: 9px; }
  .reading { text-align: right; }
  .frame-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; margin-top: 8px; }
  .build { grid-column: 1 / -1; display: flex; align-items: center; flex-wrap: wrap; gap: 6px 12px; }
  .build p { margin: 0; font-size: 0.8rem; }

  .badge {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    border-radius: 99px;
    padding: 4px 9px;
    font-size: 0.78rem;
    font-weight: 650;
  }

  .badge span { width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
  .pending { background: #eef4f3; color: #475f62; }
  .online { background: #e4f5ec; color: #1e6548; }
  .failed { background: #fcefe6; color: #89431e; }
  .detail { font-size: 0.85rem; }

  @media (max-width: 520px) {
    .frame-detail { grid-template-columns: 1fr; gap: 12px; }
    .reading { text-align: left; }
    .frame-actions { justify-content: flex-start; }
  }
</style>
