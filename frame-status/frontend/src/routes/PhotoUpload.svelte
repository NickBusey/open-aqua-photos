<script lang="ts">
  type Target = { host: string; name: string; apiUrl?: string };
  type Photo = { id: string; name: string; hasMotion: boolean };
  type Result = { sent: number; errors: string[] };

  let { frames, initialHost, uploaded }: {
    frames: Target[]; initialHost: string; uploaded: (host: string) => void;
  } = $props();
  let targets = $derived(frames.filter((frame) => frame.apiUrl));
  let dialog: HTMLDialogElement;
  let photos = $state<Photo[]>([]);
  let destinations = $state<string[]>([]);
  let uploader = $state('');
  let results = $state<Record<string, Result>>({});
  let choosing = $state(false);
  let uploading = $state(false);
  let submitted = $state(false);
  let error = $state('');

  function open() {
    destinations = targets.some((frame) => frame.host === initialHost) ? [initialHost] : [];
    photos = [];
    results = {};
    submitted = false;
    error = '';
    uploader = localStorage.getItem('aqua-photo-uploader') ?? '';
    dialog.showModal();
  }

  async function choose() {
    choosing = true;
    error = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      const selected = await Call.ByName('main.FrameService.ChoosePhotos') as Photo[] | null;
      if (selected?.length) photos = selected;
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      choosing = false;
    }
  }

  async function send(event: SubmitEvent) {
    event.preventDefault();
    if (choosing || uploading || submitted || !photos.length || !destinations.length) return;
    uploading = true;
    submitted = true;
    const ids = photos.map((photo) => photo.id);
    const author = uploader.trim();
    try {
      localStorage.setItem('aqua-photo-uploader', author);
      const { Call } = await import('@wailsio/runtime');
      await Promise.all(destinations.map(async (host) => {
        try {
          const result = await Call.ByName('main.FrameService.UploadPhotos', host, ids, author) as Result;
          results[host] = result;
          if (result.sent) uploaded(host);
        } catch (cause) {
          results[host] = { sent: 0, errors: [cause instanceof Error ? cause.message : String(cause)] };
        }
      }));
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      uploading = false;
    }
  }
</script>

<button type="button" class="secondary" disabled={!targets.length} aria-haspopup="dialog" onclick={open}>Add photos</button>

<dialog aria-labelledby="upload-heading" bind:this={dialog}
  oncancel={(event) => { if (uploading || choosing) event.preventDefault(); }}>
  <h2 id="upload-heading">Add photos</h2>
  <form onsubmit={send}>
    {#if !submitted}
      <button type="button" class="secondary" disabled={choosing} onclick={choose}>
        {choosing ? 'Choosing files…' : photos.length ? 'Change selection' : 'Choose files'}
      </button>
      {#if photos.length}
        <ul class="photos" aria-label="Selected photos">
          {#each photos as photo (photo.id)}
            <li>{photo.name}{#if photo.hasMotion} <small>Live Photo</small>{/if}</li>
          {/each}
        </ul>
      {/if}
      <label class="uploader">Uploaded by <input bind:value={uploader} type="text" maxlength="80" placeholder="Your name (optional)" /></label>
      <fieldset disabled={choosing}>
        <legend>Send to</legend>
        {#each targets as frame (frame.host)}
          <label><input type="checkbox" value={frame.host} bind:group={destinations} /> {frame.name}</label>
        {/each}
      </fieldset>
    {:else}
      <ul class="results" aria-label="Upload results" aria-live="polite">
        {#each targets.filter((frame) => destinations.includes(frame.host)) as frame (frame.host)}
          {@const result = results[frame.host]}
          <li>
            <strong>{frame.name}</strong>
            <p>{result ? `Uploaded ${result.sent} of ${photos.length} photos` : 'Uploading…'}</p>
            {#each result?.errors ?? [] as issue}<p class="error">{issue}</p>{/each}
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <div class="actions">
      <button type="button" class="secondary" disabled={uploading || choosing} onclick={() => dialog.close()}>
        {submitted ? 'Done' : 'Cancel'}
      </button>
      {#if !submitted}
        <button type="submit" disabled={choosing || !photos.length || !destinations.length}>Upload photos</button>
      {/if}
    </div>
  </form>
</dialog>

<style>
  dialog {
    box-sizing: border-box;
    width: min(460px, calc(100% - 28px));
    max-height: calc(100% - 36px);
    padding: 20px;
    border: 1px solid #c7d9d7;
    border-radius: 12px;
    background: white;
    color: #142d31;
  }
  dialog::backdrop { background: #142d315e; }
  h2 { font-size: 1.15rem; margin: 0 0 14px; }
  fieldset { border: 0; padding: 0; margin: 15px 0; }
  legend { font-weight: 650; margin-bottom: 7px; }
  label { display: flex; gap: 7px; align-items: center; min-height: 29px; }
  .uploader { display: grid; margin-top: 14px; font-size: 0.9rem; }
  .uploader input { padding: 7px; border: 1px solid #c7d9d7; border-radius: 6px; font: inherit; }
  .photos { max-height: 138px; overflow: auto; padding-left: 20px; }
  .photos li, p { overflow-wrap: anywhere; }
  small { color: #475f62; }
  .results { list-style: none; padding: 0; }
  .results li + li { margin-top: 10px; border-top: 1px solid #c7d9d7; padding-top: 10px; }
  .results p { margin: 4px 0; }
  .error { color: #962d1e; }
  .actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
