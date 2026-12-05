<script lang="ts" module>
  export type Build = { version: string; commit?: string; builtAt?: string; deployedAt?: string; dirty: boolean };
  export type Release = Build & { sha256: string };
</script>

<script lang="ts">
  let { build }: { build: Build } = $props();
  let time = $derived(build.deployedAt ?? build.builtAt);
  const date = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
</script>

<div class="build" aria-label="Manager build">
  <strong>Manager {build.version}</strong>
  {#if build.commit}<code title="Git commit">{build.commit}</code>{/if}
  {#if build.dirty}<span>Local changes</span>{/if}
  {#if time}<span>{build.deployedAt ? 'Deployed' : 'Built'} <time datetime={time}>{date.format(new Date(time))}</time></span>{/if}
</div>

<style>
  .build { display: flex; align-items: baseline; flex-wrap: wrap; gap: 4px 12px; color: #475f62; font-size: 0.8rem; }
  code { overflow-wrap: anywhere; font-size: 0.76rem; }
</style>
