<script lang="ts">
  import { onMount } from 'svelte';
  import PhotoImage from '../../../../shared-ui/PhotoImage.svelte';

  let { host, path, name, close }: { host: string; path: string; name: string; close: () => void } = $props();
  let dialog: HTMLDialogElement;
  let source = $derived(`/_frame/photo?${new URLSearchParams({ host, path })}`);

  onMount(() => { dialog.showModal(); });
</script>

<dialog aria-labelledby="photo-viewer-title" bind:this={dialog} onclose={close}>
  <header>
    <h2 id="photo-viewer-title">{name}</h2>
    <button class="secondary" type="button" aria-label="Close photo" onclick={() => dialog.close()}>×</button>
  </header>
  <PhotoImage src={source} label={name} maxHeight="calc(100vh - 110px)" />
</dialog>

<style>
  dialog {
    box-sizing: border-box;
    width: min(1050px, calc(100% - 28px));
    max-height: calc(100% - 28px);
    padding: 12px 16px;
    border: 1px solid #c7d9d7;
    border-radius: 12px;
    background: white;
    color: #142d31;
  }
  dialog::backdrop { background: #142d31b0; }
  header { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  h2 { margin: 0; min-width: 0; overflow-wrap: anywhere; font-size: 1rem; }
</style>
