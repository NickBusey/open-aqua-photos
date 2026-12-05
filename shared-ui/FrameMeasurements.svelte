<script lang="ts" module>
  type Capacity = { usedKiB: number; totalKiB: number };

  export type Measurements = {
    uptimeSeconds: number | null;
    cpuPercent: number | null;
    onlineCores?: number;
    load1Minute: number | null;
    memory: Capacity | null;
    storage: Capacity | null;
    temperatures?: { sensor: string; celsius: number }[];
    ambientLux: number | null;
    android?: string;
  };
</script>

<script lang="ts">
  let { status, updatedAt, now, stale = false }: {
    status: Measurements; updatedAt: number; now: number; stale?: boolean;
  } = $props();

  type Gauge = { label: string; value: number | null; min: number; max: number; text: string; scale: string };
  const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });
  const uptimeScales = [3600, 86400, 604800, 2592000, 31536000];

  function duration(seconds: number) {
    const days = Math.floor(seconds / 86400);
    const hours = Math.floor(seconds / 3600) % 24;
    const minutes = Math.floor(seconds / 60) % 60;
    return [days && `${days}d`, hours && `${hours}h`, minutes && `${minutes}m`]
      .filter(Boolean).join(' ') || `${seconds}s`;
  }

  function numeric(label: string, value: number | null | undefined, max: number, unit: string, min = 0): Gauge {
    return {
      label, value: value ?? null, min, max,
      text: value == null ? 'Unavailable' : `${number.format(value)}${unit ? ` ${unit}` : ''}`,
      scale: `${number.format(min)} to ${number.format(max)}${unit ? ` ${unit}` : ''}`
    };
  }

  function capacity(label: string, value: Capacity | null): Gauge {
    if (!value || value.totalKiB <= 0) return numeric(label, null, 100, '%');
    const divisor = value.totalKiB >= 1048576 ? 1048576 : 1024;
    const unit = divisor === 1048576 ? 'GiB' : 'MiB';
    const gauge = numeric(label, 100 * value.usedKiB / value.totalKiB, 100, '%');
    gauge.text = `${number.format(value.usedKiB / divisor)} / ${number.format(value.totalKiB / divisor)} ${unit}`;
    gauge.scale = `${number.format(gauge.value ?? 0)}% used`;
    return gauge;
  }

  function uptime(value: number | null): Gauge {
    const max = uptimeScales.find(limit => (value ?? 0) <= limit) ?? Math.ceil((value ?? 0) / 86400) * 86400;
    return { label: 'Uptime', value, min: 0, max, text: value == null ? 'Unavailable' : duration(value), scale: `0 to ${duration(max)}` };
  }

  function sensorName(name: string) {
    const label = name.replace(/_thermal_zone$/, '').replaceAll('_', ' ');
    return ['cpu', 'gpu', 'soc'].includes(label) ? label.toUpperCase() : label;
  }

  let gauges = $derived([
    uptime(status.uptimeSeconds),
    numeric('CPU', status.cpuPercent, 100, '%'),
    numeric('Load · 1 min', status.load1Minute, status.onlineCores || Math.max(1, Math.ceil(status.load1Minute ?? 0)), ''),
    capacity('Memory', status.memory),
    capacity('Storage', status.storage),
    ...(status.temperatures?.length ? status.temperatures.map(reading =>
      numeric(`Temperature · ${sensorName(reading.sensor)}`, reading.celsius, 120, '°C', -20)
    ) : [numeric('Temperature', null, 120, '°C', -20)]),
    numeric('Ambient light', status.ambientLux, 10 ** Math.ceil(Math.log10(Math.max(100, status.ambientLux ?? 0))), 'lux')
  ]);

  let elapsed = $derived(Math.max(0, Math.floor((now - updatedAt) / 1000)));
  let age = $derived(elapsed < 1 ? 'just now' : `${duration(elapsed)} ago`);

  function position(gauge: Gauge) {
    return Math.min(gauge.max, Math.max(gauge.min, gauge.value ?? gauge.min));
  }
</script>

<section class="measurements" aria-label="Measurements">
  <div class="heading">
    <strong>Measurements</strong>
    <time class:stale datetime={new Date(updatedAt).toISOString()} title={new Date(updatedAt).toLocaleString()}>
      {stale ? 'Last updated' : 'Updated'} {age}
    </time>
  </div>
  <dl>
    {#each gauges as gauge}
      <div class="card">
        <dt>{gauge.label}</dt>
        <dd>
          {#if gauge.value != null}
            <span class="dial" role="meter" aria-label={gauge.label}
              aria-valuemin={gauge.min} aria-valuemax={gauge.max} aria-valuenow={position(gauge)} aria-valuetext={gauge.text}
              style:--sweep={`${180 * (position(gauge) - gauge.min) / (gauge.max - gauge.min)}deg`}></span>
          {:else}
            <span class="dial" aria-hidden="true"></span>
          {/if}
          <strong>{gauge.text}</strong>
          {#if gauge.value != null}<small>{gauge.scale}</small>{/if}
        </dd>
      </div>
    {/each}
  </dl>
  {#if status.android || status.onlineCores}
    <p class="device">
      {#if status.android}<span>Android {status.android}</span>{/if}
      {#if status.onlineCores}<span>{status.onlineCores} online {status.onlineCores === 1 ? 'core' : 'cores'}</span>{/if}
    </p>
  {/if}
</section>

<style>
  .measurements { grid-column: 1 / -1; font-variant-numeric: tabular-nums; }
  .heading { display: flex; gap: 6px 14px; align-items: baseline; flex-wrap: wrap; margin-bottom: 9px; }
  .heading strong { font-size: 0.9rem; }
  time, small, dt, .device { color: #475f62; font-size: 0.75rem; }
  time.stale { color: #89431e; }
  dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(116px, 1fr)); gap: 8px; margin: 0; }
  .card { min-width: 0; background: #fff; border: 1px solid #d1dfde; border-radius: 8px; padding: 9px 7px; text-align: center; }
  dt { min-height: 2.15em; line-height: 1.15; overflow-wrap: anywhere; display: grid; place-items: center; }
  dd { display: grid; justify-items: center; margin: 0; gap: 4px; }
  dd strong { font-size: 0.83rem; overflow-wrap: anywhere; }
  .dial { position: relative; width: 54px; height: 27px; overflow: hidden; display: block; }
  .dial::before {
    content: ''; position: absolute; inset: 0 0 auto; aspect-ratio: 1; border-radius: 50%;
    background: conic-gradient(from 270deg, #14595b 0 var(--sweep, 0deg), #dbe8e6 var(--sweep, 0deg) 180deg, transparent 180deg);
    mask-image: radial-gradient(transparent 0 56%, #000 58% 69%, transparent 71%);
  }
  .device { display: flex; gap: 5px 14px; flex-wrap: wrap; margin: 8px 0 0; }
</style>
