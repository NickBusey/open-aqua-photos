<script lang="ts" module>
  export type FrameRendering = {
    screenWidth?: number; screenHeight?: number;
    photoWidth?: number; photoHeight?: number; fill?: boolean;
  };
</script>

<script lang="ts">
  let { src, preview, frame, photoAspect = false, empty = 'No preview', onfailure }: {
    src?: string; preview?: string; frame?: FrameRendering; photoAspect?: boolean; empty?: string; onfailure?: () => void;
  } = $props();
  let small = $state<'loading' | 'ready' | 'failed'>('loading');
  let large = $state<'loading' | 'ready' | 'failed'>('loading');
  let imageWidth = $state(0);
  let imageHeight = $state(0);
  let visible = $derived(small === 'ready' || large === 'ready');
  let screenWidth = $derived(frame?.screenWidth && frame?.screenHeight ? frame.screenWidth : 4);
  let screenHeight = $derived(frame?.screenWidth && frame?.screenHeight ? frame.screenHeight : 3);
  let aspect = $derived(photoAspect && imageWidth && imageHeight
    ? `${imageWidth} / ${imageHeight}` : `${screenWidth} / ${screenHeight}`);
  let opposite = $derived((screenWidth - screenHeight) *
    ((frame?.photoWidth || imageWidth) - (frame?.photoHeight || imageHeight)) < 0);

  function imageLoaded(event: Event) {
    const image = event.currentTarget as HTMLImageElement;
    imageWidth = image.naturalWidth;
    imageHeight = image.naturalHeight;
  }
</script>

<span class="thumbnail" class:framed={Boolean(frame)} class:crop={Boolean(frame?.fill && !opposite)}
  class:photo-aspect={photoAspect} style:aspect-ratio={aspect} aria-busy={Boolean(src && !visible && large === 'loading')}>
  {#if !visible}
    <span class="placeholder">{src ? large === 'failed' ? 'Thumbnail unavailable' : 'Loading…' : empty}</span>
  {/if}
  {#if frame && opposite && visible}
    <img src={large === 'ready' ? src : preview} alt="" class="backdrop" />
  {/if}
  {#if src && preview && small !== 'failed' && large !== 'ready'}
    <img src={preview} alt="" class:visible={small === 'ready'} class="preview" decoding="async"
      fetchpriority="high" onload={(event) => { imageLoaded(event); small = 'ready'; }} onerror={() => { small = 'failed'; }} />
  {/if}
  {#if src && (!preview || small !== 'loading') && large !== 'failed'}
    <img {src} alt="" class:visible={large === 'ready'} class="detail" decoding="async"
      loading={preview ? 'lazy' : 'eager'} fetchpriority="low" onload={(event) => { imageLoaded(event); large = 'ready'; }}
      onerror={() => { large = 'failed'; onfailure?.(); }} />
  {/if}
</span>

<style>
  .thumbnail { position: relative; display: grid; overflow: hidden; background: #e1ebe9; }
  img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; }
  .framed { background: #000; container-type: inline-size; }
  .framed:not(.crop) :is(.preview, .detail), .photo-aspect :is(.preview, .detail) { object-fit: contain; }
  .backdrop {
    opacity: 1;
    transform: scale(1.24);
    filter: blur(8px) brightness(.84);
    filter: blur(clamp(3px, 4cqw, 16px)) brightness(.84);
  }
  img.visible { opacity: 1; }
  .placeholder {
    display: grid; place-items: center; padding: 4px; background: #e1ebe9; color: #475f62;
    text-align: center; font-size: 0.75rem; font-weight: 500;
  }
</style>
