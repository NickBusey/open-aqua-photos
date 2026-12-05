<script lang="ts">
  let { src, label }: { src: string; label: string } = $props();
  let state = $state<'loading' | 'ready' | 'failed'>('loading');
</script>

<div class="image" aria-busy={state === 'loading'}>
  {#if state === 'loading'}
    <span role="status" class="placeholder">Loading photo…</span>
  {:else if state === 'failed'}
    <span class="placeholder">Photo unavailable</span>
  {/if}
  <img {src} alt={label} class:visible={state === 'ready'} decoding="async"
    onload={() => state = 'ready'} onerror={() => state = 'failed'} />
</div>

<style>
  .image { display: grid; position: relative; place-items: center; min-height: 100px; margin: 12px 0; }
  .placeholder, img { grid-area: 1 / 1; }
  .placeholder { padding: 4px; color: #475f62; font-size: 0.8rem; font-weight: 500; text-align: center; }
  img { display: block; max-width: 100%; max-height: 55vh; object-fit: contain; opacity: 0; }
  img.visible { opacity: 1; }
</style>
