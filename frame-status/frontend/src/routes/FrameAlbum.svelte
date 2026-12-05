<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import GalleryPagination from '../../../../shared-ui/GalleryPagination.svelte';
  import GalleryThumbnail from '../../../../shared-ui/GalleryThumbnail.svelte';

  let { host, name, updatedAt }: { host: string; name: string; updatedAt: number } = $props();

  type Photo = { path: string; name: string; previewUrl?: string; previewData?: string };
  let pageSize = $state(12);
  let open = $state(true);
  let loading = $state(false);
  let error = $state('');
  let photos = $state<Photo[]>([]);
  let total = $state(0);
  let offset = $state(0);
  let request = $state({ offset: 0, limit: 12 });
  let albumLoaded = $state(false);
  let failures = $state<Record<string, boolean>>({});
  let failed = $derived(photos.some(photo => failures[photo.path]));
  let generation = $state(0);
  let lastAttempt = 0;
  let recoveryAttempts = 0;

  async function load(page: number, limit = pageSize) {
    if (loading) return;
    loading = true;
    lastAttempt = Date.now();
    request = { offset: page, limit };
    error = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      while (true) {
        const result = await Call.ByName('main.FrameService.Photos', host, page, limit) as { photos: Photo[]; total: number };
        if (page > 0 && page >= result.total) {
          page = Math.floor(Math.max(0, result.total - 1) / limit) * limit;
          continue;
        }
        photos = result.photos ?? [];
        total = result.total;
        offset = page;
        pageSize = limit;
        albumLoaded = true;
        recoveryAttempts = 0;
        failures = {};
        generation++;
        break;
      }
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      loading = false;
    }
  }

  function toggle() {
    open = !open;
    if (open) {
      recoveryAttempts = 0;
      void load(0);
    }
  }

  function retry() {
    recoveryAttempts = 0;
    void load(request.offset, request.limit);
  }

  $effect(() => {
    if (!open || loading || !error || updatedAt <= lastAttempt || recoveryAttempts >= 2) return;
    recoveryAttempts++;
    untrack(() => { void load(request.offset, request.limit); });
  });

  onMount(() => { void load(0); });
</script>

<div class="album">
  <button type="button" class="secondary" aria-expanded={open} aria-controls={`album-${host}`} onclick={toggle}>
    {open ? 'Hide album' : 'Browse album'}
  </button>
  {#if open}
    <section id={`album-${host}`} aria-label={`Album on ${name}`}>
      {#if loading && !photos.length}
        <p role="status">Loading photo album…</p>
      {/if}
      {#if error}
        <p role="alert">{error}</p>
        <button type="button" class="secondary" onclick={retry}>Retry album</button>
      {/if}
      {#if photos.length}
        <ul class="gallery">
          {#each photos as photo (photo.path)}
            <li>
              {#key generation}
                {@const url = `/_frame/thumbnail?${new URLSearchParams({ host, path: photo.path })}`}
                <GalleryThumbnail src={url}
                  preview={photo.previewData ? `data:image/jpeg;base64,${photo.previewData}` : photo.previewUrl ? `${url}&size=preview` : undefined}
                  onfailure={() => { failures[photo.path] = true; }} />
              {/key}
              <span class="name" title={photo.name}>{photo.name}</span>
            </li>
          {/each}
        </ul>
        {#if failed}<button type="button" class="secondary" disabled={loading} onclick={() => load(offset)}>Retry thumbnails</button>{/if}
      {:else if !loading && !error}
        <p>There are no photos in this album.</p>
      {/if}
      {#if albumLoaded && !error}
        <GalleryPagination {offset} {pageSize} {total} busy={loading} count={photos.length}
          onpage={load} onpagesize={(size) => load(0, size)} />
      {/if}
    </section>
  {/if}
</div>

<style>
  .album { grid-column: 1 / -1; }
  p { color: #475f62; font-size: 0.9rem; }
  .gallery { display: grid; grid-template-columns: repeat(auto-fill, minmax(100px, 1fr)); gap: 8px; list-style: none; margin: 12px 0; padding: 0; }
  li { min-width: 0; overflow: hidden; border: 1px solid #d1dfde; border-radius: 7px; }
  .name { display: block; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-size: 0.75rem; padding: 6px; }
</style>
