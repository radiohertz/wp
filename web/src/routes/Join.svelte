<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import Icon from '../components/Icon.svelte';
  import Logo from '../components/Logo.svelte';
  import { api } from '../lib/api';
  import { loadPrefs, savePrefs } from '../lib/call.svelte';
  import type { Me } from '../lib/messages';

  let { token, onJoined }: { token: string; onJoined: (me: Me) => void } = $props();

  type Info = { valid: boolean; status: string; nowPlaying?: string; watching?: number; calls?: boolean; poster?: boolean; posterId?: number };
  let info = $state<Info | null>(null);
  let name = $state(localStorage.getItem('wp_name') ?? '');
  let error = $state('');
  let busy = $state(false);
  let posterFailed = $state(false);

  const prefs = loadPrefs();
  let mic = $state(prefs.mic);
  let cam = $state(prefs.cam);
  let stream: MediaStream | null = null;
  let previewEl: HTMLVideoElement | undefined = $state();
  let level = $state(0);
  let deviceError = $state('');
  let raf = 0;
  let audioCtx: AudioContext | null = null;

  onMount(async () => {
    info = await api.get<Info>(`/api/join/${encodeURIComponent(token)}`).catch(() => ({ valid: false, status: 'invalid' }));
    if (info.valid && info.calls) startPreview();
  });

  async function startPreview() {
    stopPreview();
    if (!mic && !cam) return;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: mic, video: cam ? { width: 640, height: 480 } : false });
      deviceError = '';
    } catch {
      deviceError = 'Camera or microphone access was blocked. You can still join and turn them on later.';
      return;
    }
    if (previewEl && cam) {
      previewEl.srcObject = stream;
      previewEl.play().catch(() => {});
    }
    if (mic && stream.getAudioTracks().length) {
      audioCtx = new AudioContext();
      const an = audioCtx.createAnalyser();
      an.fftSize = 512;
      audioCtx.createMediaStreamSource(stream).connect(an);
      const data = new Uint8Array(an.fftSize);
      const loop = () => {
        an.getByteTimeDomainData(data);
        let peak = 0;
        for (const v of data) peak = Math.max(peak, Math.abs(v - 128));
        level = Math.min(1, peak / 64);
        raf = requestAnimationFrame(loop);
      };
      loop();
    }
  }

  function stopPreview() {
    cancelAnimationFrame(raf);
    audioCtx?.close();
    audioCtx = null;
    stream?.getTracks().forEach((t) => t.stop());
    stream = null;
    level = 0;
  }

  onDestroy(stopPreview);

  function toggleMic() {
    mic = !mic;
    startPreview();
  }
  function toggleCam() {
    cam = !cam;
    startPreview();
  }

  async function join(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      const me = await api.post<Me>(`/api/join/${encodeURIComponent(token)}`, { name });
      localStorage.setItem('wp_name', name.trim());
      savePrefs({ mic, cam });
      stopPreview();
      history.replaceState(null, '', '/'); // don't keep the invite token in the address bar
      onJoined({ ...me, calls: info?.calls });
    } catch (err: any) {
      error = err.message;
      if (err.status === 410) info = { valid: false, status: 'expired' };
    } finally {
      busy = false;
    }
  }
</script>

<div class="wrap">
  <Logo />

  {#if !info}
    <p class="muted">Checking your invite…</p>
  {:else if info.valid}
    <div class="card join">
      {#if info.calls}
        <div class="preview-col">
          <div class="preview">
            {#if cam && !deviceError}
              <!-- svelte-ignore a11y_media_has_caption -->
              <video bind:this={previewEl} muted playsinline class="mirror"></video>
            {:else}
              <div class="camoff">
                <div class="head"><Icon name="user" size={40} stroke={1.6} /></div>
                <span>{deviceError || 'Camera is off'}</span>
              </div>
            {/if}
            {#if mic && !deviceError}
              <div class="meter" aria-hidden="true">
                {#each [0.15, 0.35, 0.6, 0.85] as step}
                  <span class:on={level > step} style:height="{4 + step * 10}px"></span>
                {/each}
                {level > 0.15 ? 'Mic is picking you up' : 'Say something to test your mic'}
              </div>
            {/if}
          </div>
          <div class="devices">
            <button type="button" class="ctl" class:off={!mic} onclick={toggleMic} aria-label={mic ? 'Mute microphone' : 'Unmute microphone'} aria-pressed={!mic}>
              <Icon name={mic ? 'mic' : 'micOff'} />
            </button>
            <button type="button" class="ctl" class:off={!cam} onclick={toggleCam} aria-label={cam ? 'Turn camera off' : 'Turn camera on'} aria-pressed={!cam}>
              <Icon name={cam ? 'cam' : 'camOff'} />
            </button>
          </div>
        </div>
      {/if}

      <form onsubmit={join}>
        <div class="intro">
          <span class="invited"><Icon name="snowflake" size={14} />You're invited</span>
          <h1>Movie night</h1>
          <div class="now">
            {#if info.poster && info.posterId && !posterFailed && info.nowPlaying}
              <img
                class="poster"
                src={`/api/join/${encodeURIComponent(token)}/poster?v=${info.posterId}`}
                alt={info.nowPlaying}
                onerror={() => (posterFailed = true)}
              />
            {/if}
            <p class="muted">
              {#if info.nowPlaying}Now playing <b>{info.nowPlaying}</b>{:else}The host hasn't picked a movie yet{/if}
              · {info.watching ?? 0} {info.watching === 1 ? 'person is' : 'people are'} here
            </p>
          </div>
        </div>
        <div class="field">
          <label for="name">Your display name</label>
          <!-- svelte-ignore a11y_autofocus -->
          <input id="name" class="input big" bind:value={name} maxlength="32" required autocomplete="nickname" autofocus />
          <span class="hint">Shown in chat and on your video tile.</span>
        </div>
        {#if error}<p class="error-text" role="alert">{error}</p>{/if}
        <button class="btn btn-primary btn-lg" disabled={busy || !name.trim()}>{busy ? 'Joining…' : 'Join the room'}</button>
        {#if info.calls}<p class="hint">Headphones recommended, so the movie doesn't echo into your mic.</p>{/if}
      </form>
    </div>
  {:else}
    <div class="card dead">
      <div class="dead-icon"><Icon name="linkOff" size={26} /></div>
      <h1>This invite link no longer works</h1>
      <p class="muted">It may have expired, reached its use limit, or been revoked. Ask the host for a new link.</p>
    </div>
  {/if}
</div>

<style>
  .wrap { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 32px; padding: 48px 24px; }
  .join { width: 100%; max-width: 880px; display: flex; flex-wrap: wrap; gap: 24px; padding: 24px; }
  .preview-col { flex: 1 1 360px; min-width: 0; display: flex; flex-direction: column; gap: 12px; }
  .preview { position: relative; width: 100%; aspect-ratio: 4 / 3; border-radius: var(--radius-lg); background: var(--surface-3); overflow: hidden; display: flex; align-items: center; justify-content: center; }
  .preview video { width: 100%; height: 100%; object-fit: cover; }
  .mirror { transform: scaleX(-1); }
  .camoff { display: flex; flex-direction: column; align-items: center; gap: 12px; color: var(--muted); text-align: center; padding: 16px; font-size: 13px; }
  .head { width: 88px; height: 88px; border-radius: 50%; background: var(--raised); display: flex; align-items: center; justify-content: center; }
  .meter { position: absolute; left: 12px; bottom: 12px; display: flex; align-items: flex-end; gap: 2px; padding: 4px 8px; border-radius: 6px; background: rgba(0,0,0,.6); font-size: 12px; }
  .meter span { width: 3px; border-radius: 1px; background: #4a4a4e; }
  .meter span:last-of-type { margin-right: 6px; }
  .meter span.on { background: var(--green-dot); }
  .devices { display: flex; gap: 8px; justify-content: center; }
  .ctl { width: 44px; height: 44px; border-radius: 12px; border: 0; background: var(--raised); color: var(--text); display: flex; align-items: center; justify-content: center; }
  .ctl.off { background: var(--red); color: #fff; }
  form { flex: 1 1 320px; min-width: 0; display: flex; flex-direction: column; gap: 20px; justify-content: center; }
  .intro { display: flex; flex-direction: column; gap: 8px; }
  .invited { display: flex; align-items: center; gap: 6px; font-size: 13px; color: var(--red-text); font-weight: 500; }
  h1 { font-size: 32px; line-height: 1.15; }
  .intro p { margin: 0; line-height: 1.5; }
  .intro b { color: var(--text); font-weight: 500; }
  .now { display: flex; align-items: center; gap: 14px; }
  .poster { width: 120px; flex: 0 0 120px; aspect-ratio: 2 / 3; object-fit: cover; border-radius: var(--radius); background: var(--surface-3); box-shadow: 0 8px 24px rgba(0, 0, 0, .35); }
  .big { height: 48px; font-size: 15px; }
  .dead { width: 100%; max-width: 440px; padding: 32px; display: flex; flex-direction: column; gap: 12px; align-items: center; text-align: center; }
  .dead h1 { font-size: 24px; }
  .dead p { margin: 0; line-height: 1.5; }
  .dead-icon { width: 56px; height: 56px; border-radius: 50%; background: var(--red-soft); color: #ff8a80; display: flex; align-items: center; justify-content: center; }
</style>
