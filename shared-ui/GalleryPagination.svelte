<script lang="ts">
  let { offset, pageSize, count, total, busy, onpage, onpagesize }: {
    offset: number;
    pageSize: number;
    count: number;
    total: number;
    busy: boolean;
    onpage: (offset: number) => void;
    onpagesize: (pageSize: number) => void;
  } = $props();

  const pageSizes = [6, 12, 18, 24];
  const currentPage = $derived(Math.floor(offset / pageSize) + 1);
  const lastPage = $derived(Math.ceil(total / pageSize));
  const pages = $derived.by(() => {
    const start = Math.max(2, Math.min(currentPage - 1, lastPage - 3));
    const end = Math.min(lastPage - 1, start + 2);
    const visible = [1];
    for (let page = start; page <= end; page++) visible.push(page);
    if (lastPage > 1) visible.push(lastPage);
    return visible;
  });

  function changePageSize(event: Event & { currentTarget: HTMLSelectElement }) {
    const select = event.currentTarget;
    const size = Number(select.value);
    // Keep the displayed size in sync with the currently loaded photos.
    select.value = String(pageSize);
    onpagesize(size);
  }
</script>

<div class="pagination">
  <div class="results">
    <label>
      Photos per page
      <select value={pageSize} disabled={busy} onchange={changePageSize}>
        {#each pageSizes as size (size)}
          <option value={size}>{size}</option>
        {/each}
      </select>
    </label>
    <span aria-live="polite">{count ? offset + 1 : 0}–{offset + count} of {total}</span>
  </div>
  {#if lastPage > 1}
    <nav aria-label="Photo pages">
      <button type="button" disabled={busy || currentPage === 1} onclick={() => onpage(offset - pageSize)}>Previous</button>
      {#each pages as page, index (page)}
        {#if index > 0 && page - pages[index - 1] > 1}
          <span aria-hidden="true">…</span>
        {/if}
        <button type="button" aria-label={`Page ${page}`} aria-current={page === currentPage ? 'page' : undefined}
          disabled={busy} onclick={() => { if (page !== currentPage) onpage((page - 1) * pageSize); }}>
          {page}
        </button>
      {/each}
      <button type="button" disabled={busy || currentPage >= lastPage} onclick={() => onpage(offset + pageSize)}>Next</button>
    </nav>
  {/if}
</div>

<style>
  .pagination, .results, label, nav { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
  .pagination { justify-content: space-between; gap: 12px; margin-top: 12px; }
  .results { gap: 12px; color: #475f62; font-size: 0.9rem; }
  button, select { min-height: 36px; box-sizing: border-box; border: 1px solid #c7d9d7; border-radius: 7px; background: #fff; color: #14595b; font: inherit; }
  button { min-width: 36px; padding: 5px 9px; font-weight: 600; cursor: pointer; }
  select { padding: 4px 6px; }
  button:not([aria-current]):hover:enabled { background: #e4f0ef; }
  button[aria-current='page'] { background: #14595b; border-color: #14595b; color: #fff; cursor: default; }
  button:disabled, select:disabled { opacity: 0.6; cursor: default; }
  button:focus-visible, select:focus-visible { outline: 2px solid #14595b; outline-offset: 2px; }
</style>
