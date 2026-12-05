<script lang="ts" module>
  type Capacity = { usedKiB: number; totalKiB: number };

  export type FrameStatus = {
    uptimeSeconds: number | null;
    cpuPercent: number | null;
    onlineCores?: number;
    load1Minute: number | null;
    memory: Capacity | null;
    storage: Capacity | null;
    temperatures?: { sensor: string; celsius: number }[];
    ambientLux: number | null;
    android?: string;
    error?: string;
  };
</script>

<script lang="ts">
  let { status }: { status: FrameStatus } = $props();

  const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });

  function formatUptime(seconds: number) {
    const days = Math.floor(seconds / 86_400);
    const hours = Math.floor((seconds % 86_400) / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    return [days && `${days}d`, hours && `${hours}h`, minutes && `${minutes}m`]
      .filter(Boolean).join(' ') || `${seconds}s`;
  }

  function formatCapacity({ usedKiB, totalKiB }: Capacity) {
    const divisor = totalKiB >= 1048576 ? 1048576 : 1024;
    const unit = divisor === 1048576 ? 'GiB' : 'MiB';
    return `${number.format(usedKiB / divisor)} / ${number.format(totalKiB / divisor)} ${unit}`;
  }

  function sensorName(name: string) {
    const label = name.replace(/_thermal_zone$/, '').replaceAll('_', ' ');
    return ['cpu', 'gpu', 'soc'].includes(label) ? label.toUpperCase() : label;
  }
</script>

<dl>
  <div>
    <dt>Uptime</dt>
    <dd>
      {status.uptimeSeconds != null ? formatUptime(status.uptimeSeconds) : 'Unavailable'}
      {#if status.android}<span>Android {status.android}</span>{/if}
    </dd>
  </div>
  <div>
    <dt>CPU</dt>
    <dd>
      {status.cpuPercent != null ? `${number.format(status.cpuPercent)}%` : 'Unavailable'}
      {#if status.onlineCores}
        <span>{status.onlineCores} online {status.onlineCores === 1 ? 'core' : 'cores'}</span>
      {/if}
      {#if status.load1Minute != null}<span>{number.format(status.load1Minute)} load · 1 min</span>{/if}
    </dd>
  </div>
  <div>
    <dt>Memory</dt>
    <dd>{status.memory ? formatCapacity(status.memory) : 'Unavailable'}</dd>
  </div>
  <div>
    <dt>Storage (/data)</dt>
    <dd>{status.storage ? formatCapacity(status.storage) : 'Unavailable'}</dd>
  </div>
  <div>
    <dt>Temperature</dt>
    {#each status.temperatures ?? [] as reading}
      <dd>{sensorName(reading.sensor)} {number.format(reading.celsius)} °C</dd>
    {:else}
      <dd>Unavailable</dd>
    {/each}
  </div>
  <div>
    <dt>Ambient light</dt>
    <dd>
      {status.ambientLux != null ? `${number.format(status.ambientLux)} lux` : 'Unavailable'}
      {#if status.ambientLux != null}<span>Last sensor reading</span>{/if}
    </dd>
  </div>
</dl>

<style>
  dl {
    grid-column: 1 / -1;
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 16px;
    margin: 0;
    padding-top: 14px;
    border-top: 1px solid #e2ebea;
  }

  dt { color: #475f62; font-size: 0.78rem; margin-bottom: 4px; }
  dd { margin: 0; font-size: 0.9rem; font-weight: 650; font-variant-numeric: tabular-nums; }
  span { display: block; margin-top: 3px; color: #475f62; font-size: 0.75rem; font-weight: 400; }

  @media (max-width: 540px) {
    dl { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  }
</style>
