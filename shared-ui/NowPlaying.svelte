<script lang="ts" module>
  import type { FrameRendering } from './GalleryThumbnail.svelte';

  export type Playback = FrameRendering & { available: boolean; paused: boolean; path?: string; asleep?: boolean; canWake?: boolean; night?: boolean };
  export type Action = 'previous' | 'next' | 'pause' | 'play' | 'wake';
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import GalleryThumbnail from './GalleryThumbnail.svelte';

  let { read, control, thumbnail, openPhoto }: {
    read: () => Promise<Playback>;
    control: (action: Action) => Promise<unknown>;
    thumbnail: (path: string, preview?: boolean) => string;
    openPhoto?: (path: string) => void;
  } = $props();

  let playback = $state<Playback | null>(null);
  let moving = $state(false);
  let error = $state('');
  let statusError = $state(false);
  let screen = $derived((!playback?.available && !playback?.canWake) || statusError ? ''
    : playback.night ? (playback.asleep ? 'Night mode · screen off' : 'Night mode · dimmed')
    : playback.asleep ? 'Screen off' : '');
  let reading = false;
  let generation = 0;
  let stopped = false;

  async function refresh() {
    if (reading || moving) return;
    reading = true;
    const request = generation;
    try {
      const result = await read();
      if (!stopped && request === generation) {
        playback = result;
        statusError = false;
      }
    } catch {
      if (!stopped && request === generation) statusError = true;
    } finally {
      reading = false;
    }
  }

  async function send(action: Action) {
    if (moving || statusError || (action === 'wake' ? !playback?.canWake : !playback?.available)) return;
    moving = true;
    generation++;
    error = '';
    try {
      await control(action);
      if (action === 'wake') {
        // The manager reads the player preferences once per second.
        await new Promise(resolve => setTimeout(resolve, 1100));
      }
    } catch (cause) {
      if (!stopped) error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      moving = false;
      if (!stopped) void refresh();
    }
  }

  onMount(() => {
    void refresh();
    const timer = window.setInterval(refresh, 3000);
    return () => { stopped = true; window.clearInterval(timer); };
  });
</script>

{#snippet previewArt()}
    {#key playback?.path}
      <GalleryThumbnail frame={playback ?? {}}
        src={playback?.path ? thumbnail(playback.path) : undefined}
        preview={playback?.path ? thumbnail(playback.path, true) : undefined}
        empty={playback || statusError ? 'No preview' : 'Loading…'} />
    {/key}
{/snippet}

<section class="player" aria-label="Now playing">
  {#if openPhoto && playback?.path}
    {@const path = playback.path}
    <button type="button" class="art photo-button" aria-label="Open current photo" onclick={() => openPhoto?.(path)}>
      {@render previewArt()}
    </button>
  {:else}
    <div class="art">{@render previewArt()}</div>
  {/if}
  <div class="details">
    <strong>Now playing</strong>
    {#if screen}
      <div class="display">
        <span class="screen" class:night={playback?.night}>{screen}</span>
        {#if playback?.canWake}
          <button type="button" class="wake" disabled={moving} onclick={() => send('wake')}>Wake</button>
        {/if}
      </div>
    {/if}
    {#if !playback?.available || statusError}
      <small>{statusError || playback ? 'Slideshow unavailable' : 'Checking slideshow…'}</small>
    {/if}
    <div class="controls">
      <button type="button" disabled={moving || statusError || !playback?.available} onclick={() => send('previous')}>Previous</button>
      <button type="button" disabled={moving || statusError || !playback?.available} onclick={() => send(playback?.paused ? 'play' : 'pause')}>
        {playback?.paused ? 'Play' : 'Pause'}
      </button>
      <button type="button" disabled={moving || statusError || !playback?.available} onclick={() => send('next')}>Next</button>
    </div>
    {#if error}<small role="alert">{error}</small>{/if}
  </div>
</section>

<style>
  .player { display: flex; gap: 9px; align-items: center; margin: 0; }
  .art { width: 92px; flex: 0 0 auto; background: #e1ebe9; border-radius: 7px; overflow: hidden; }
  .details { display: grid; gap: 4px; }
  .details strong { font-size: 0.8rem; }
  .details small { font-size: 0.73rem; color: #475f62; }
  .display { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  button.wake { background: #14595b; color: white; border-color: #14595b; }
  .screen { justify-self: start; font-size: 0.7rem; font-weight: 650; color: #475f62; background: #e1ebe9; border-radius: 999px; padding: 2px 8px; }
  .screen.night { color: #e8ecff; background: #2c3561; }
  .controls { display: flex; flex-wrap: wrap; gap: 4px; }
  button { background: white; color: #14595b; border: 1px solid #b7ccca; border-radius: 6px; padding: 5px 8px; font: inherit; font-size: 0.74rem; font-weight: 650; cursor: pointer; }
  button:disabled { cursor: default; opacity: 0.6; }
  button:focus-visible { outline: 2px solid #14595b; outline-offset: 2px; }
  button.photo-button { padding: 0; border: 0; border-radius: 7px; }
</style>
