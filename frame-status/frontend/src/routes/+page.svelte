<script lang="ts">
  import { onMount } from 'svelte';
  import FrameStats, { type FrameStatus } from './FrameStats.svelte';
  import USBSetup from './USBSetup.svelte';

  type Frame = { name: string; host: string };
  type FrameRow = Frame & { status: FrameStatus | null; checking: boolean; error: string };

  let frames = $state<FrameRow[]>([]);
  let loading = $state(true);
  let error = $state('');
  let terminalError = $state('');

  async function checkFrame(frame: FrameRow, Call: typeof import('@wailsio/runtime').Call) {
    if (frame.checking) return;
    frame.checking = true;
    try {
      frame.status = (await Call.ByName('main.FrameService.Status', frame.host)) as FrameStatus;
      frame.error = frame.status.error ?? '';
    } catch (cause) {
      frame.error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      frame.checking = false;
    }
  }

  async function openSSH(host: string) {
    terminalError = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      await Call.ByName('main.FrameService.OpenSSH', host);
    } catch (cause) {
      terminalError = cause instanceof Error ? cause.message : String(cause);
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
            return row;
          }
          return { ...frame, status: null, checking: false, error: '' };
        });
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
    return () => {
      stopped = true;
      window.clearInterval(timer);
    };
  });
</script>

<svelte:head>
  <title>Aqua Frame Status</title>
  <meta name="description" content="Monitor your photo frames over SSH." />
</svelte:head>

<main>
  <header>
    <h1>Frame status</h1>
    <p>System stats update every 5 seconds.</p>
  </header>

  {#if terminalError}<p role="alert">{terminalError}</p>{/if}
  {#if error}
    <div class="notice" role="alert">
      <strong>Couldn’t load frames</strong>
      <p>{error}</p>
    </div>
  {/if}
  {#if frames.length}
    <ul aria-label="Photo frames">
      {#each frames as frame (frame.host)}
        <li>
          <div class="identity">
            <h2>{frame.name}</h2>
            <p>{frame.host}</p>
          </div>
          <div class="reading" aria-live="polite">
            {#if frame.error}
              <span class="badge failed"><span></span>SSH error</span>
              <p class="detail">{frame.error}</p>
            {:else if frame.status}
              <span class="badge online"><span></span>Reachable</span>
              <button class="secondary ssh" aria-label={`Open SSH terminal for ${frame.name}`} onclick={() => openSSH(frame.host)}>Open SSH</button>
            {:else}
              <span class="badge pending"><span></span>Checking…</span>
            {/if}
          </div>
          {#if frame.status && !frame.error}
            <FrameStats status={frame.status} />
          {/if}
        </li>
      {/each}
    </ul>
  {:else if loading}
    <p role="status">Loading frames…</p>
  {:else if !error}
    <div class="notice">
      <strong>No frames configured</strong>
      <p>Set up a USB frame below or add an existing SSH profile to <code>frames.json</code>.</p>
    </div>
  {/if}
  <USBSetup />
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
    border-bottom: 1px solid #c7d9d7;
    padding-bottom: 24px;
  }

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
  .ssh { margin-left: 8px; }

  ul { padding: 0; margin: 16px 0 0; list-style: none; display: grid; gap: 10px; }
  .notice { margin-top: 16px; }

  li, .notice {
    border: 1px solid #d1dfde;
    border-radius: 12px;
    background: #fff;
    padding: 18px 20px;
    overflow-wrap: anywhere;
  }

  li { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; align-items: start; }
  .identity p { font-size: 0.8rem; font-family: ui-monospace, monospace; }
  .reading { text-align: right; }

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
    li { grid-template-columns: 1fr; gap: 12px; }
    .reading { text-align: left; }
  }
</style>
