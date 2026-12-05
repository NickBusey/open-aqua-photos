<script lang="ts">
  import { onMount } from 'svelte';

  type USBFrame = { serial: string; ready: boolean; detail: string };

  let devices = $state<USBFrame[]>([]);
  let serial = $state('');
  let scanning = $state(false);
  let scanError = $state('');
  let launchError = $state('');
  let opening = $state(false);
  let opened = $state(false);
  let frameName = $state('');
  let managementURL = $state('');
  let apk = $state('');
  let sshKey = $state('');
  let repairStock = $state(false);
  let vnc = $state(false);
  let makeHome = $state(false);
  const selected = $derived(devices.find((device) => device.serial === serial));

  async function scan() {
    if (scanning) return;
    scanning = true;
    try {
      const { Call } = await import('@wailsio/runtime');
      devices = (await Call.ByName('main.SetupService.USBFrames')) as USBFrame[];
      if (!devices.some((device) => device.serial === serial)) {
        serial = (devices.find((device) => device.ready) ?? devices[0])?.serial ?? '';
      }
      scanError = '';
    } catch (cause) {
      devices = [];
      scanError = cause instanceof Error ? cause.message : String(cause);
    } finally {
      scanning = false;
    }
  }

  async function chooseFile(kind: 'apk' | 'sshKey') {
    try {
      const { Dialogs } = await import('@wailsio/runtime');
      const file = await Dialogs.OpenFile({ CanChooseFiles: true, AllowsMultipleSelection: false });
      if (file && kind === 'apk') apk = file;
      if (file && kind === 'sshKey') sshKey = file;
    } catch (cause) {
      launchError = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function install(event: SubmitEvent) {
    event.preventDefault();
    if (!selected?.ready || opening) return;
    opening = true;
    opened = false;
    launchError = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      await Call.ByName('main.SetupService.OpenInstaller', {
        serial, frameName, managementURL, apk, sshKey, repairStock, vnc, makeHome
      });
      opened = true;
    } catch (cause) {
      launchError = cause instanceof Error ? cause.message : String(cause);
    } finally {
      opening = false;
    }
  }

  onMount(() => {
    void scan();
    const timer = window.setInterval(scan, 5000);
    return () => window.clearInterval(timer);
  });
</script>

<section aria-labelledby="setup-title">
  <div class="setup-heading">
    <h2 id="setup-title">USB setup</h2>
    <button class="secondary" onclick={scan} disabled={scanning}>Rescan USB</button>
  </div>

  {#if scanError}
    <p role="status">{scanError}</p>
  {:else if devices.length === 0}
    <p>{scanning ? 'Looking for USB frames…' : 'Connect a frame by USB to start setup.'}</p>
  {:else}
    <form onsubmit={install}>
      <label>
        USB frame
        <select bind:value={serial}>
          {#each devices as device (device.serial)}
            <option value={device.serial}>{device.serial}</option>
          {/each}
        </select>
      </label>
      {#if selected}
        <p class="device-status">{selected.ready ? 'Ready for setup' : selected.detail}</p>
      {/if}

      <fieldset disabled={!selected?.ready || opening}>
        <div class="fields">
          <label>
            Frame name
            <input bind:value={frameName} placeholder="aqua-living-room" pattern="[a-z0-9][a-z0-9\-]*" maxlength="63" />
          </label>
          <label>
            NetBird management URL
            <input bind:value={managementURL} type="url" placeholder="https://netbird.example.org" />
          </label>
          <label>
            Signed APK
            <span class="picker">
              <input bind:value={apk} placeholder="Use the project APK" />
              <button class="secondary" type="button" aria-label="Choose signed APK" onclick={() => chooseFile('apk')}>Browse</button>
            </span>
          </label>
          <label>
            SSH key
            <span class="picker">
              <input bind:value={sshKey} placeholder="Reuse or generate a frame key" />
              <button class="secondary" type="button" aria-label="Choose SSH key" onclick={() => chooseFile('sshKey')}>Browse</button>
            </span>
          </label>
        </div>
        <div class="options">
          <label><input type="checkbox" bind:checked={makeHome} /> Start Aqua Photos at boot</label>
          <label><input type="checkbox" bind:checked={vnc} /> Enable VNC</label>
          <label><input type="checkbox" bind:checked={repairStock} /> Repair CloudPhotoFrame</label>
        </div>
        <button type="submit">{opening ? 'Opening…' : 'Run setup in Terminal'}</button>
      </fieldset>
    </form>
  {/if}
  {#if launchError}<p role="alert">{launchError}</p>{/if}
  {#if opened}<p role="status">Follow the prompts in Terminal. The new frame will appear here after setup.</p>{/if}
</section>

<style>
  section { margin-top: 32px; border-top: 1px solid #c7d9d7; padding-top: 20px; }
  h2 { margin: 0; font-size: 1.25rem; }
  p { margin: 8px 0; color: #475f62; line-height: 1.45; }
  .setup-heading, .picker { display: flex; align-items: center; gap: 8px; }
  .setup-heading { justify-content: space-between; }
  form { margin-top: 12px; }
  fieldset { border: 0; padding: 0; margin: 16px 0 0; min-width: 0; }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  .options { display: flex; flex-wrap: wrap; gap: 8px 20px; margin: 16px 0; }
  label { display: grid; gap: 5px; color: #142d31; font-size: 0.86rem; font-weight: 600; }
  .options label { display: flex; align-items: center; }
  input:not([type="checkbox"]), select {
    box-sizing: border-box;
    min-width: 0;
    width: 100%;
    background: white;
    border: 1px solid #b7ccca;
    border-radius: 6px;
    color: #142d31;
    padding: 8px;
    font: inherit;
    font-weight: 400;
  }
  .device-status { font-size: 0.85rem; }
  @media (max-width: 590px) { .fields { grid-template-columns: 1fr; } }
</style>
