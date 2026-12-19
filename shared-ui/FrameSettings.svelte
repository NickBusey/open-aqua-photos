<script module lang="ts">
  export type Settings = {
    folder: string; seconds: number; order: 'folder' | 'newest' | 'shuffle';
    transition: 'instant' | 'fade'; display: 'fit' | 'fill'; showClock: boolean;
    showInfo?: boolean; weatherLocation?: string;
    showDailyForecast?: boolean; showHourlyForecast?: boolean;
    brightnessMode: 'system' | 'manual' | 'ambient'; brightnessPercent: number;
    scheduleEnabled?: boolean; scheduleOff?: string; scheduleOn?: string; dimPercent?: number;
    dashboardUrl?: string; dashboardEntities?: string; dashboardToken?: string; dashboardTokenSaved?: boolean;
    mqttEnabled?: boolean; mqttPhoto?: boolean; mqttHost?: string; mqttPort?: number; mqttUsername?: string;
    mqttPassword?: string; mqttPasswordSaved?: boolean;
  };
</script>

<script lang="ts">
  let { name, read, write }: {
    name: string; read: () => Promise<Settings>; write: (settings: Settings) => Promise<void>;
  } = $props();

  const delays = [
    [5, '5 seconds'], [10, '10 seconds'], [15, '15 seconds'], [30, '30 seconds'],
    [60, '1 minute'], [300, '5 minutes'], [900, '15 minutes'], [3600, '1 hour'], [86400, '24 hours']
  ] as const;
  const orders = { folder: 'Folder order', newest: 'Newest files first', shuffle: 'Shuffle' };
  const brightness = { system: 'System default', manual: 'Manual', ambient: 'Ambient light' };
  let dialog: HTMLDialogElement;
  let settings = $state<Settings>();
  let savedDashboardUrl = $state('');
  let loading = $state(false);
  let saving = $state(false);
  let error = $state('');

  async function load() {
    loading = true;
    error = '';
    settings = undefined;
    try {
      settings = await read();
      savedDashboardUrl = settings.dashboardUrl ?? '';
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      loading = false;
    }
  }

  function resetPhotoSharing() {
    if (settings?.mqttPhoto) settings.mqttPhoto = false;
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!settings || saving) return;
    saving = true;
    error = '';
    try {
      await write({
        ...settings, dashboardToken: settings.dashboardEntities?.trim() ? settings.dashboardToken?.trim() : undefined,
        folder: settings.folder.trim(), weatherLocation: settings.weatherLocation?.trim(),
        mqttHost: settings.mqttHost?.trim(), mqttUsername: settings.mqttUsername?.trim()
      });
      settings = undefined;
      dialog.close();
    } catch (cause) {
      error = cause instanceof Error ? cause.message : String(cause);
    } finally {
      saving = false;
    }
  }

  function open() {
    dialog.showModal();
    if (!loading) void load();
  }
</script>

<button type="button" class="secondary gear" title="Slideshow settings" aria-label={`Slideshow settings for ${name}`}
  aria-haspopup="dialog" onclick={open}>⚙︎</button>

<dialog aria-labelledby="slideshow-title" bind:this={dialog}
  onclose={() => { settings = undefined; }}
  oncancel={(event) => { if (saving) event.preventDefault(); }}>
  <div class="heading">
    <h2 id="slideshow-title">Slideshow settings</h2>
    <button type="button" class="secondary close" aria-label="Close slideshow settings" disabled={saving} onclick={() => dialog.close()}>×</button>
  </div>
  {#if loading}
    <p role="status">Loading settings…</p>
  {:else if settings}
    <form onsubmit={save}>
      <fieldset disabled={saving}>
        <label class="folder">Photo folder <input type="text" bind:value={settings.folder} required /></label>
        <label>Time per photo
          <select bind:value={settings.seconds}>
            {#if !delays.some(([seconds]) => seconds === settings?.seconds)}
              <option value={settings.seconds} disabled>{settings.seconds} seconds</option>
            {/if}
            {#each delays as [seconds, label]}<option value={seconds}>{label}</option>{/each}
          </select>
        </label>
        <label>Slideshow order
          <select bind:value={settings.order}>
            {#each Object.entries(orders) as [value, label]}<option {value}>{label}</option>{/each}
          </select>
        </label>
        <label>Transition
          <select bind:value={settings.transition}><option value="instant">Instant</option><option value="fade">Fade</option></select>
        </label>
        <label>Photo display
          <select bind:value={settings.display}><option value="fit">Fit entire photo</option><option value="fill">Fill screen</option></select>
        </label>
        <label>Screen brightness
          <select bind:value={settings.brightnessMode}>
            {#each Object.entries(brightness) as [value, label]}<option {value}>{label}</option>{/each}
          </select>
        </label>
        {#if settings.brightnessMode === 'manual'}
          <label>Manual brightness (%)
            <input type="number" min="8" max="100" step="1" bind:value={settings.brightnessPercent} required />
          </label>
        {/if}
        {#if settings.showInfo !== undefined}
          <label class="checkbox"><input type="checkbox" bind:checked={settings.showInfo} /> Info overlay</label>
          {#if settings.showInfo}
            {#if settings.showDailyForecast !== undefined}
              <label class="checkbox"><input type="checkbox" bind:checked={settings.showDailyForecast} /> Three-day forecast</label>
              <label class="checkbox"><input type="checkbox" bind:checked={settings.showHourlyForecast} /> 24-hour weather chart</label>
            {/if}
          {:else}
            <label class="checkbox"><input type="checkbox" bind:checked={settings.showClock} /> Show separate clock</label>
          {/if}
        {:else}
          <label class="checkbox"><input type="checkbox" bind:checked={settings.showClock} /> Show date and time</label>
        {/if}
        {#if settings.scheduleEnabled !== undefined}
          <label class="checkbox"><input type="checkbox" bind:checked={settings.scheduleEnabled} /> Display schedule</label>
          {#if settings.scheduleEnabled}
            <label>Screen off <input type="time" bind:value={settings.scheduleOff} required /></label>
            <label>Screen on <input type="time" bind:value={settings.scheduleOn} required /></label>
            <label class="folder">Brightness after sunset (%)
              <input type="number" min="8" max="100" step="1" bind:value={settings.dimPercent} required />
              <small>Dims from sunset to sunrise at the weather location and turns off between the times above. Tap the frame to wake it.</small>
            </label>
          {/if}
        {/if}
        {#if settings.showInfo || settings.scheduleEnabled}
          <label class="folder">Weather location
            <input type="text" bind:value={settings.weatherLocation} maxlength="100" placeholder="City or postal code" />
            <small>Weather and location data from <a href="https://open-meteo.com/" target="_blank" rel="noreferrer">Open-Meteo</a>.</small>
          </label>
        {/if}
        {#if settings.dashboardUrl !== undefined}
          <label class="folder">Home Assistant dashboard
            <input type="url" bind:value={settings.dashboardUrl} maxlength="1024" required={!!settings.dashboardEntities?.trim()} placeholder="https://home.example.com"
              oninput={() => { if (settings) settings.dashboardToken = ''; }} />
            <small>Swipe down on the frame. For stock frames, enter your server URL and configure tiles below. Clear all three fields to remove the dashboard.</small>
          </label>
          <label class="folder">Entity IDs
            <input type="text" bind:value={settings.dashboardEntities} maxlength="1024" placeholder="light.desk, sensor.temperature"
              oninput={(event) => { if (settings && !event.currentTarget.value.trim()) settings.dashboardToken = ''; }} />
            <small>Up to 24 comma-separated IDs. For a web dashboard, enter its full URL above and leave this blank. Requires a compatible WebView.</small>
          </label>
          {#if settings.dashboardEntities?.trim()}
            {@const saved = settings.dashboardTokenSaved && savedDashboardUrl === settings.dashboardUrl?.trim()}
            <label class="folder">Long-lived access token
              <input type="password" bind:value={settings.dashboardToken} maxlength="1024" autocomplete="new-password"
                required={!saved} placeholder={saved ? 'Saved for this server' : 'Paste token'} />
              <small>Use a dedicated non-admin account and a trusted connection. Anyone at the frame can control the selected lights and switches.</small>
            </label>
          {/if}
        {/if}
        {#if settings.mqttEnabled !== undefined}
          <label class="checkbox"><input type="checkbox" bind:checked={settings.mqttEnabled} /> Home Assistant (MQTT)</label>
          {#if settings.mqttEnabled}
            <label>Broker address
              <input type="text" bind:value={settings.mqttHost} oninput={resetPhotoSharing} required maxlength="253" placeholder="mqtt.example.net" />
            </label>
            <label>Port <input type="number" min="1" max="65535" step="1" bind:value={settings.mqttPort} oninput={resetPhotoSharing} required /></label>
            <label>Username <input type="text" bind:value={settings.mqttUsername} maxlength="100" autocomplete="off" /></label>
            <label>Password
              <input type="password" bind:value={settings.mqttPassword} maxlength="200" autocomplete="new-password"
                disabled={!settings.mqttUsername?.trim()} placeholder={settings.mqttPasswordSaved ? 'Saved' : ''} />
            </label>
            {#if settings.mqttPhoto !== undefined}
              <label class="checkbox"><input type="checkbox" bind:checked={settings.mqttPhoto} /> Share current photo</label>
              <small class="folder">Anyone who can subscribe to the photo topic on this broker can see the JPEG preview.</small>
            {/if}
            <small class="folder">Home Assistant finds the frame through MQTT discovery. It can read the light sensor and control the screen and slideshow.</small>
          {/if}
        {/if}
      </fieldset>
      {#if error}<p role="alert">{error}</p>{/if}
      <div class="actions">
        <button type="button" class="secondary" disabled={saving} onclick={() => dialog.close()}>Cancel</button>
        <button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save settings'}</button>
      </div>
    </form>
  {:else if error}
    <p role="alert">{error}</p>
    <button type="button" class="secondary" onclick={load}>Retry</button>
  {/if}
</dialog>

<style>
  .gear, .close { min-width: 34px; font-size: 1.1rem; line-height: 1.1; }
  dialog {
    box-sizing: border-box;
    width: min(440px, calc(100% - 28px));
    max-height: calc(100% - 36px);
    padding: 20px;
    border: 1px solid #c7d9d7;
    border-radius: 12px;
    background: white;
    color: #142d31;
  }
  dialog::backdrop { background: #142d315e; }
  .heading { display: flex; gap: 12px; align-items: center; justify-content: space-between; }
  h2 { margin: 0; font-size: 1.15rem; }
  p { font-size: 0.9rem; overflow-wrap: anywhere; }
  fieldset { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; margin: 16px 0; padding: 0; border: 0; }
  label { display: grid; align-content: start; gap: 5px; font-size: 0.87rem; font-weight: 650; }
  .folder, .checkbox { grid-column: 1 / -1; }
  .checkbox { display: flex; align-items: center; }
  select, input:not([type='checkbox']) {
    box-sizing: border-box; width: 100%; padding: 7px; border: 1px solid #c7d9d7;
    border-radius: 6px; background: white; color: #142d31; font: inherit; font-weight: 400;
  }
  .actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
