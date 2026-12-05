<script lang="ts">
  import { onMount } from 'svelte';

  type USBFrame = { serial: string; ready: boolean; detail: string; wifiMissing?: boolean };
  type SetupProgress = { output: string; finished: boolean; success: boolean };

  let devices = $state<USBFrame[]>([]);
  let serial = $state('');
  let scanning = $state(false);
  let scanned = $state(false);
  let scanError = $state('');
  let launchError = $state('');
  let opening = $state(false);
  let opened = $state(false);
  let progress = $state<SetupProgress>();
  let frameName = $state('');
  let managementURL = $state('');
  let apk = $state('');
  let sshKey = $state('');
  let setupKeyField = $state<HTMLInputElement>();
  let repairStock = $state(false);
  let vnc = $state(true);
  let makeHome = $state(true);
  let dialog: HTMLDialogElement;
  const selected = $derived(devices.find((device) => device.serial === serial));
  const enrollment = /^Finish enrolling [a-z0-9-]+ in your browser:\r?\n(https:\/\/\S+)/gm;
  const enrollmentURL = $derived(
    progress && !progress.finished ? [...progress.output.matchAll(enrollment)].at(-1)?.[1] : undefined
  );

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
      scanned = true;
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
    if (!selected?.ready || opening || (opened && !progress?.finished)) return;
    const keyField = setupKeyField;
    const setupKey = keyField?.value ?? '';
    opening = true;
    opened = false;
    launchError = '';
    try {
      const { Call } = await import('@wailsio/runtime');
      await Call.ByName('main.SetupService.OpenInstaller', {
        serial, frameName, managementURL, apk, sshKey, setupKey, repairStock, vnc, makeHome
      });
      if (keyField) keyField.value = '';
      opened = true;
      progress = undefined;
      void updateProgress();
    } catch (cause) {
      launchError = cause instanceof Error ? cause.message : String(cause);
    } finally {
      opening = false;
    }
  }

  async function updateProgress() {
    if (!opened || progress?.finished) return;
    try {
      const { Call } = await import('@wailsio/runtime');
      progress = (await Call.ByName('main.SetupService.USBSetupProgress')) as SetupProgress;
    } catch (cause) {
      launchError = cause instanceof Error ? cause.message : String(cause);
    }
  }

  async function openEnrollment(url?: string) {
    if (!url) return;
    try {
      const { Browser } = await import('@wailsio/runtime');
      await Browser.OpenURL(url);
    } catch (cause) {
      launchError = cause instanceof Error ? cause.message : String(cause);
    }
  }

  function openSetup() {
    dialog.showModal();
    void scan();
  }

  onMount(() => {
    const scanTimer = window.setInterval(() => {
      if (dialog.open) void scan();
    }, 5000);
    const progressTimer = window.setInterval(updateProgress, 2000);
    return () => {
      window.clearInterval(scanTimer);
      window.clearInterval(progressTimer);
    };
  });
</script>

<button class="add-frame" type="button" aria-label="Add frame" aria-haspopup="dialog" onclick={openSetup}>+</button>

<dialog aria-labelledby="setup-title" bind:this={dialog}>
  <div class="setup-heading">
    <h2 id="setup-title">USB setup</h2>
    <div class="setup-actions">
      <button class="secondary" type="button" onclick={scan} disabled={scanning}>Rescan USB</button>
      <button class="secondary close-setup" type="button" aria-label="Close USB setup" onclick={() => dialog.close()}>×</button>
    </div>
  </div>

  {#if scanning && !scanned}
    <p role="status">Preparing USB setup…</p>
  {:else if scanError}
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
        <p class="device-status">
          {selected.wifiMissing ? 'USB connected. Connect the frame to Wi-Fi for NetBird setup.' : selected.ready ? 'Ready for setup' : selected.detail}
        </p>
      {/if}

      <fieldset disabled={!selected?.ready || opening || (opened && !progress?.finished)}>
        <div class="fields">
          <label>
            Frame name
            <input bind:value={frameName} placeholder="aqua-living-room" pattern="[a-z0-9][a-z0-9\-]*" maxlength="63" required />
          </label>
          <label>
            NetBird management URL
            <input bind:value={managementURL} type="url" placeholder="Use this computer’s NetBird server" />
          </label>
        </div>
        <div class="options">
          <label><input type="checkbox" bind:checked={makeHome} /> Start Aqua Photos at boot</label>
          <label><input type="checkbox" bind:checked={vnc} /> Enable VNC</label>
        </div>
        <details class="advanced">
          <summary>Advanced</summary>
          <div class="fields">
            <label>
              Signed APK
              <span class="picker">
                <input bind:value={apk} placeholder="Build if needed" />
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
            <label>
              NetBird setup key
              <input type="password" bind:this={setupKeyField} autocomplete="off" placeholder="Use browser sign-in" />
            </label>
          </div>
          <div class="options">
            <label><input type="checkbox" bind:checked={repairStock} /> Repair CloudPhotoFrame</label>
          </div>
        </details>
        <button type="submit">{opening ? 'Opening…' : 'Run setup in Terminal'}</button>
      </fieldset>
    </form>
  {/if}
  {#if launchError}<p role="alert">{launchError}</p>{/if}
  {#if opened}
    <p role="status">{progress?.finished ? (progress.success ? 'USB setup complete.' : 'USB setup ended with an error.') : 'USB setup is running.'}</p>
    {#if enrollmentURL}
      <button class="secondary" onclick={() => openEnrollment(enrollmentURL)}>Open NetBird sign-in</button>
    {/if}
    {#if progress?.output}
      <details open>
        <summary>Installer output</summary>
        <pre>{progress.output.replace(enrollment, 'NetBird sign-in requested.')}</pre>
      </details>
    {/if}
  {/if}
</dialog>

<style>
  dialog {
    box-sizing: border-box;
    width: min(640px, calc(100% - 32px));
    max-height: calc(100dvh - 32px);
    padding: clamp(16px, 5vw, 28px);
    border: 1px solid #c7d9d7;
    border-radius: 16px;
    color: #142d31;
    background: #f8fbfa;
    box-shadow: 0 18px 52px #142d3133;
  }
  dialog::backdrop { background: #142d3166; }
  .add-frame, .close-setup { flex: none; font-size: 1.4rem; line-height: 1; padding: 10px 14px; }
  h2 { margin: 0; font-size: 1.25rem; }
  p { margin: 8px 0; color: #475f62; line-height: 1.45; }
  .setup-heading, .setup-actions, .picker { display: flex; align-items: center; gap: 8px; }
  .setup-heading { justify-content: space-between; }
  form { margin-top: 12px; }
  fieldset { border: 0; padding: 0; margin: 16px 0 0; min-width: 0; }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  .options { display: flex; flex-wrap: wrap; gap: 8px 20px; margin: 16px 0; }
  label { display: grid; gap: 5px; color: #142d31; font-size: 0.86rem; font-weight: 600; }
  .options label { display: flex; align-items: center; }
  .advanced { border-block: 1px solid #c7d9d7; margin-bottom: 16px; padding: 10px 0; }
  .advanced[open] > summary { margin-bottom: 12px; }
  summary { cursor: pointer; }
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
  pre { max-height: 20rem; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
  @media (max-width: 590px) { .fields { grid-template-columns: 1fr; } }
</style>
