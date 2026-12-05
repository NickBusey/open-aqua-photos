<script lang="ts">
  import { onMount } from 'svelte';
  import FrameMeasurements, { type Measurements } from '../../../../shared-ui/FrameMeasurements.svelte';
  import ManagerBuild, { type Build } from '../../../../shared-ui/ManagerBuild.svelte';
  import GalleryPagination from '../../../../shared-ui/GalleryPagination.svelte';
  import PhotoImage from '../../../../shared-ui/PhotoImage.svelte';
  import GalleryThumbnail from '../../../../shared-ui/GalleryThumbnail.svelte';
  import FrameSettings, { type Settings } from '../../../../shared-ui/FrameSettings.svelte';
  import NowPlaying, { type Action, type Playback } from '../../../../shared-ui/NowPlaying.svelte';

  type Status = Measurements & { name: string; apiVersion: number; build?: Build };
  type Photo = { path: string; name: string; size: number; thumbnailUrl: string; previewUrl?: string; previewData?: string };

  let pageSize = $state(18);
  let status = $state<Status | null>(null);
  let updatedAt = $state(0);
  let now = $state(0);
  let checkingStatus = false;
  let photos = $state<Photo[]>([]);
  let total = $state(0);
  let offset = $state(0);
  let trash = $state(false);
  let pending = $state('');
  let busy = $derived(pending !== '');
  let albumLoaded = $state(false);
  let error = $state('');
  let statusError = $state('');
  let message = $state('');
  let selected = $state<Photo | null>(null);
  let editing = $state(false);
  let filename = $state('');
  let picker: HTMLInputElement;
  let uploader = $state('');

  async function api(path: string, options?: RequestInit) {
    const response = await fetch(`/api/v1/${path}`, options);
    if (!response.ok) throw new Error((await response.text()).trim());
    return response;
  }

  async function readSettings() {
    return await (await api('settings', { signal: AbortSignal.timeout(8000) })).json() as Settings;
  }

  async function writeSettings(settings: Settings) {
    await api('settings', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(settings), signal: AbortSignal.timeout(18000)
    });
  }

  async function readPlayback() {
    const response = await api('playback', { signal: AbortSignal.timeout(8000) });
    return await response.json() as Playback;
  }

  function controlPlayback(action: Action) {
    return api('playback', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }), signal: AbortSignal.timeout(26000)
    });
  }

  function playerThumbnail(path: string, preview = false) {
    const query = new URLSearchParams({ path });
    if (preview) query.set('size', 'preview');
    return `/api/v1/photos/thumbnail?${query}`;
  }

  async function loadStatus() {
    if (checkingStatus) return;
    checkingStatus = true;
    try {
      const reading = await (await api('status', { signal: AbortSignal.timeout(8000) })).json() as Status;
      if (reading.apiVersion !== 1) throw new Error('Unsupported frame API version.');
      status = reading;
      updatedAt = Date.now();
      statusError = '';
    } catch (cause) {
      statusError = cause instanceof Error ? cause.message : String(cause);
    } finally {
      checkingStatus = false;
    }
  }

  async function loadPhotos(page: number, viewTrash: boolean, limit = pageSize) {
    const query = new URLSearchParams({
      offset: String(page), limit: String(limit), trash: viewTrash ? '1' : '0'
    });
    const result = await (await api(`photos?${query}`, { signal: AbortSignal.timeout(15000) })).json() as { photos: Photo[]; total: number };
    if (page > 0 && page >= result.total) {
      const lastOffset = Math.floor(Math.max(0, result.total - 1) / limit) * limit;
      await loadPhotos(lastOffset, viewTrash, limit);
      return;
    }
    photos = result.photos;
    total = result.total;
    offset = page;
    pageSize = limit;
    trash = viewTrash;
    albumLoaded = true;
  }

  async function run(label: string, task: () => Promise<void>) {
    if (busy) return;
    pending = label;
    error = '';
    message = '';
    try {
      await task();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      pending = '';
    }
  }

  const pathname = (photo: Photo) => `photos/file?${new URLSearchParams({ path: photo.path })}`;
  const photoURL = (photo: Photo, download = false) =>
    `/api/v1/${pathname(photo)}${trash ? '&trash=1' : ''}${download ? '&download=1' : ''}`;

  function view(page: number, viewTrash: boolean, limit = pageSize) {
    selected = null;
    editing = false;
    void run(viewTrash ? 'Loading Trash…' : 'Loading photo album…', () => loadPhotos(page, viewTrash, limit));
  }

  async function openCurrentPhoto(path: string) {
    if (busy) return;
    if (trash) {
      await run('Loading photo album…', () => loadPhotos(0, false));
      if (trash) return;
    }
    selected = { path, name: path.split('/').at(-1) ?? path, size: 0, thumbnailUrl: '' };
    editing = false;
  }

  async function upload(files: FileList | null) {
    if (!files?.length) return;
    await run('Uploading photos…', async () => {
      const author = uploader.trim();
      localStorage.setItem('aqua-photo-uploader', author);
      const uploaded = new Set<File>();
      let animated = 0;
      const failures: string[] = [];
      const batch = Array.from(files);
      const isMotion = (file: File) => /\.(mov|mp4)$/i.test(file.name);
      const stills = batch.filter((file) => !isMotion(file));
      const motion = batch.filter(isMotion);
      const stem = (name: string) => name.slice(0, name.lastIndexOf('.')).toLowerCase();
      for (const [index, file] of stills.entries()) {
        pending = `Uploading photo ${index + 1} of ${stills.length}…`;
        try {
          const query = new URLSearchParams({ path: file.name });
          if (author) query.set('uploader', author);
          await api(`photos/file?${query}`, { method: 'PUT', body: file });
          uploaded.add(file);
        } catch (cause) {
          failures.push(`${file.name}: ${cause instanceof Error ? cause.message : String(cause)}`);
        }
      }
      for (const clip of motion) {
        const matches = stills.filter((file) => stem(file.name) === stem(clip.name));
        if (matches.length !== 1) {
          failures.push(`${clip.name}: Select one matching still photo with the same filename.`);
          continue;
        }
        if (!uploaded.has(matches[0])) {
          failures.push(`${clip.name}: The matching photo could not be uploaded.`);
          continue;
        }
        const extension = clip.name.slice(clip.name.lastIndexOf('.')).toLowerCase();
        const query = new URLSearchParams({ path: matches[0].name, extension });
        pending = 'Uploading motion clip…';
        try {
          await api(`photos/motion?${query}`, { method: 'PUT', body: clip });
          animated++;
        } catch (cause) {
          failures.push(`${clip.name}: ${cause instanceof Error ? cause.message : String(cause)}`);
        }
      }
      message = `Uploaded ${uploaded.size} of ${stills.length} photos.`;
      if (motion.length) message += ` Added ${animated} of ${motion.length} motion clips.`;
      picker.value = '';
      pending = 'Loading photo album…';
      await loadPhotos(0, false);
      error = failures.join('\n');
    });
  }

  function editName(photo: Photo) {
    filename = photo.name.split('/').at(-1) ?? photo.name;
    editing = true;
  }

  async function rename(event: SubmitEvent) {
    event.preventDefault();
    if (!selected) return;
    const photo = selected;
    await run('Saving photo name…', async () => {
      await api(pathname(photo), {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: filename })
      });
      selected = null;
      editing = false;
      await loadPhotos(offset, trash);
      message = 'Photo renamed.';
    });
  }

  async function move(photo: Photo) {
    await run(trash ? 'Restoring photo…' : 'Moving photo to Trash…', async () => {
      const restored = trash;
      if (restored) {
        await api(`photos/restore?${new URLSearchParams({ path: photo.path })}`, { method: 'POST' });
      } else {
        await api(pathname(photo), { method: 'DELETE' });
      }
      selected = null;
      await loadPhotos(offset, trash);
      message = restored ? 'Photo restored.' : 'Photo moved to Trash.';
    });
  }

  onMount(() => {
    uploader = localStorage.getItem('aqua-photo-uploader') ?? '';
    void loadStatus();
    view(0, false);
    const poll = window.setInterval(loadStatus, 5000);
    const clock = window.setInterval(() => { now = Date.now(); }, 1000);
    return () => {
      window.clearInterval(poll);
      window.clearInterval(clock);
    };
  });
</script>

<svelte:head>
  <title>{status?.name ?? 'Aqua Frame Manager'}</title>
  <meta name="description" content="Manage the photos on this Aqua frame." />
</svelte:head>

<main>
  <header>
    <div class="frame-heading">
      <div class="frame-title">
        <h1>{status?.name ?? 'Aqua Frame Manager'}</h1>
        <FrameSettings name={status?.name ?? 'this frame'} read={readSettings} write={writeSettings} />
      </div>
      <NowPlaying read={readPlayback} control={controlPlayback} thumbnail={playerThumbnail} openPhoto={openCurrentPhoto} />
    </div>
    {#if status}
      {#if status.build}<div class="build"><ManagerBuild build={status.build} /></div>{/if}
      <FrameMeasurements {status} {updatedAt} {now} stale={Boolean(statusError)} />
    {:else if !statusError}
      <p role="status" class="loading">Loading frame status…</p>
    {/if}
    {#if statusError}<p role="status" class="error">{status ? 'Update failed.' : 'Status unavailable.'} {statusError}</p>{/if}
  </header>

  <section aria-labelledby="album-title">
    <div class="toolbar">
      <div>
        <h2 id="album-title">{trash ? 'Trash' : 'Photo album'}</h2>
        {#if albumLoaded}<p>{total} {total === 1 ? 'photo' : 'photos'}</p>{/if}
      </div>
      <div class="actions">
        <button type="button" class="secondary" disabled={busy || !albumLoaded} onclick={() => view(0, !trash)}>{trash ? 'Back to album' : 'View Trash'}</button>
        <label class="upload-name">Uploaded by <input type="text" maxlength="80" placeholder="Your name (optional)" bind:value={uploader} disabled={busy} /></label>
        <button type="button" disabled={busy || (!albumLoaded && !error)} onclick={() => picker.click()}>Upload photos</button>
        <input bind:this={picker} type="file" multiple accept="image/jpeg,image/png,image/webp,.mov,.mp4" hidden onchange={(event) => upload(event.currentTarget.files)} />
      </div>
    </div>
    {#if pending || (!albumLoaded && !error)}<p role="status" class="loading">{pending || 'Loading photo album…'}</p>{/if}
    {#if message}<p role="status">{message}</p>{/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if error && !albumLoaded}<button type="button" class="secondary" disabled={busy} onclick={() => view(0, false)}>Retry album</button>{/if}

    {#if selected}
      <div class="detail">
        <div class="toolbar">
          <strong>{selected.name}</strong>
          <button type="button" class="secondary" onclick={() => { selected = null; editing = false; }}>Close preview</button>
        </div>
        {#key selected.path}
          <PhotoImage src={photoURL(selected)} label={selected.name} />
        {/key}
        <div class="actions">
          {#if trash}
            <button type="button" disabled={busy} onclick={() => selected && move(selected)}>Restore</button>
          {:else}
            <a class="button secondary" href={photoURL(selected, true)}>Download</a>
            <button type="button" class="secondary" disabled={busy} onclick={() => selected && editName(selected)}>Rename</button>
            <button type="button" class="secondary" disabled={busy} onclick={() => selected && move(selected)}>Move to Trash</button>
          {/if}
        </div>
        {#if editing}
          <form class="actions" onsubmit={rename}>
            <label>New filename <input bind:value={filename} required /></label>
            <button disabled={busy}>Save name</button>
          </form>
        {/if}
      </div>
    {/if}

    {#if photos.length}
      <ul class="gallery" aria-busy={busy}>
        {#each photos as photo (photo.path)}
          <li>
            <button type="button" class="photo" disabled={busy} onclick={() => { selected = photo; editing = false; }}>
              <GalleryThumbnail src={photo.thumbnailUrl} photoAspect preview={photo.previewData ? `data:image/jpeg;base64,${photo.previewData}` : photo.previewUrl} />
              <span>{photo.name}</span>
            </button>
          </li>
        {/each}
      </ul>
    {:else if albumLoaded && !busy}
      <p>{trash ? 'Trash is empty.' : 'There are no photos in this album.'}</p>
    {/if}

    {#if albumLoaded}
      <GalleryPagination {offset} {pageSize} {total} {busy} count={photos.length}
        onpage={(page) => view(page, trash)} onpagesize={(size) => view(0, trash, size)} />
    {/if}
  </section>
</main>

<style>
  :global(html) { background: #eef4f3; color: #142d31; font-family: system-ui, sans-serif; }
  :global(body) { margin: 0; }
  main { width: min(1040px, 100% - 36px); margin: 0 auto; padding: clamp(26px, 6vw, 54px) 0; }
  header { border-bottom: 1px solid #c7d9d7; padding-bottom: 24px; }
  h1 { font-size: clamp(2rem, 5vw, 3.1rem); letter-spacing: -0.04em; margin: 0 0 12px; }
  .upload-name { display: flex; gap: 6px; align-items: center; font-size: 0.85rem; }
  .upload-name input { width: 138px; padding: 7px; border: 1px solid #c7d9d7; border-radius: 6px; font: inherit; }
  .frame-title { display: flex; align-items: center; gap: 12px; }
  .frame-heading { display: flex; justify-content: space-between; gap: 12px; align-items: center; flex-wrap: wrap; margin-bottom: 12px; }
  .frame-heading h1 { margin: 0; }
  h2, p { margin: 0; }
  .build { margin-bottom: 12px; }
  p { color: #475f62; font-size: 0.9rem; line-height: 1.4; }
  section { margin-top: 24px; }
  section > p { margin: 10px 0; }
  .loading { display: flex; gap: 8px; align-items: center; }
  .loading::before { content: ''; width: 13px; height: 13px; border: 2px solid #c7d9d7; border-top-color: #14595b; border-radius: 50%; animation: spin .9s linear infinite; }
  @keyframes spin { to { transform: rotate(1turn); } }
  @media (prefers-reduced-motion: reduce) { .loading::before { animation: none; } }
  .toolbar, .actions { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
  .toolbar { justify-content: space-between; }
  .toolbar p { margin-top: 4px; }
  button, .button { background: #14595b; color: white; border: 1px solid #14595b; border-radius: 7px; padding: 8px 12px; font: inherit; font-weight: 600; cursor: pointer; text-decoration: none; }
  button:disabled { cursor: wait; opacity: 0.6; }
  button:focus-visible, .button:focus-visible { outline: 2px solid #14595b; outline-offset: 3px; }
  .secondary { background: #fff; border-color: #c7d9d7; color: #14595b; }
  .gallery { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); align-items: start; gap: 12px; list-style: none; margin: 16px 0; padding: 0; }
  .photo { display: block; width: 100%; padding: 0; border: 1px solid #d1dfde; border-radius: 10px; background: white; color: #142d31; overflow: hidden; text-align: left; }
  .photo span { display: block; font-size: 0.78rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 8px; }
  .detail { margin-top: 14px; background: #fff; border: 1px solid #d1dfde; border-radius: 10px; padding: 14px; overflow-wrap: anywhere; }
  .detail form { margin-top: 12px; }
  .error { color: #89431e; white-space: pre-line; }
</style>
