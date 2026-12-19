<script lang="ts">
  import { onMount } from 'svelte';
  import AdminHeader from '../components/AdminHeader.svelte';
  import { api } from '../lib/api';
  import type { Settings } from '../lib/messages';
  import { toast } from '../lib/toast.svelte';

  let s = $state<Settings | null>(null);
  let hwaccel = $state('none');
  let tmdb = $state(false);
  let busy = $state(false);

  onMount(async () => {
    const res = await api.get<{ settings: Settings; hwaccel: string; tmdb?: boolean }>('/api/admin/settings').catch((e) => {
      toast.show(e.message);
      return null;
    });
    if (res) {
      s = res.settings;
      hwaccel = res.hwaccel;
      tmdb = !!res.tmdb;
    }
  });

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (!s) return;
    busy = true;
    try {
      await api.put('/api/admin/settings', { ...s, maxBitrateKbps: Number(s.maxBitrateKbps), cacheMaxGb: Number(s.cacheMaxGb) });
      toast.show('Settings saved');
    } catch (err: any) {
      toast.show(err.message);
    } finally {
      busy = false;
    }
  }

  const HW: Record<string, string> = {
    none: 'Off (CPU encoding with libx264)',
    videotoolbox: 'Apple VideoToolbox',
    nvenc: 'NVIDIA NVENC',
    vaapi: 'VAAPI (Intel / AMD)',
  };
</script>

<div class="page">
  <AdminHeader />
  <div class="content">
    <h1>Settings</h1>
    {#if s}
      <form onsubmit={save}>
        <section class="card">
          <h2>Playback</h2>
          <div class="row">
            <div class="text">
              <span id="gcc" class="name">Guests can control playback</span>
              <span class="hint">When off, only you can play, pause and skip.</span>
            </div>
            <button type="button" class="toggle" role="switch" aria-checked={s.guestsCanControl} aria-labelledby="gcc" onclick={() => (s!.guestsCanControl = !s!.guestsCanControl)}></button>
          </div>
          <fieldset class="row col">
            <legend class="name">When someone is buffering</legend>
            <label class="radio"><input type="radio" bind:group={s.bufferingPolicy} value="wait" />Pause for everyone until they catch up</label>
            <label class="radio"><input type="radio" bind:group={s.bufferingPolicy} value="nowait" />Keep playing; they catch up on their own</label>
          </fieldset>
        </section>

        <section class="card">
          <h2>Streaming</h2>
          <div class="row">
            <div class="text">
              <label for="br" class="name">Maximum bitrate per viewer</label>
              <span class="hint">Files above this are transcoded to protect your upload speed, even if the browser could play them directly.</span>
            </div>
            <select id="br" class="input" bind:value={s.maxBitrateKbps}>
              <option value={0}>No limit</option>
              <option value={4000}>4 Mbps</option>
              <option value={8000}>8 Mbps</option>
              <option value={12000}>12 Mbps</option>
              <option value={20000}>20 Mbps</option>
              <option value={40000}>40 Mbps</option>
            </select>
          </div>
          <div class="row">
            <div class="text">
              <span id="fb" class="name">Allow fallbacks</span>
              <span class="hint">Remux, convert audio or transcode for browsers that can't play a file as is. When off, those viewers see an error instead.</span>
            </div>
            <button type="button" class="toggle" role="switch" aria-checked={s.allowFallbacks} aria-labelledby="fb" onclick={() => (s!.allowFallbacks = !s!.allowFallbacks)}></button>
          </div>
          <div class="row">
            <div class="text">
              <label for="cache" class="name">Fallback cache size (GB)</label>
              <span class="hint">Prepared copies are kept for reuse; the least recently played are deleted first.</span>
            </div>
            <input id="cache" class="input num" type="number" min="1" step="1" bind:value={s.cacheMaxGb} />
          </div>
          <div class="row">
            <div class="text">
              <span class="name">Hardware encoding</span>
              <span class="hint">Set with the WP_HWACCEL environment variable.</span>
            </div>
            <span class="muted">{HW[hwaccel] ?? hwaccel}</span>
          </div>
        </section>

        <section class="card">
          <h2>Metadata</h2>
          <div class="row">
            <div class="text">
              <span class="name">TMDB movie metadata</span>
              <span class="hint">Posters, backdrops, overviews, genres and ratings are fetched automatically when <span class="mono">WP_TMDB_API_KEY</span> or <span class="mono">WP_TMDB_READ_TOKEN</span> is set.</span>
            </div>
            <span class="chip {tmdb ? 'chip-green' : 'chip-neutral'}">{tmdb ? 'Enabled' : 'Off'}</span>
          </div>
        </section>

        <button class="btn btn-primary btn-lg" disabled={busy}>{busy ? 'Saving…' : 'Save settings'}</button>
      </form>
    {/if}
  </div>
</div>

<style>
  .content { flex: 1; width: 100%; max-width: 800px; margin: 0 auto; padding: 32px 24px; display: flex; flex-direction: column; gap: 24px; }
  h1 { font-size: 28px; }
  form { display: flex; flex-direction: column; gap: 20px; align-items: flex-start; }
  section { width: 100%; padding: 8px 20px 12px; }
  h2 { font-size: 16px; padding: 12px 0 4px; }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 14px 0; border-top: 1px solid var(--line); }
  h2 + .row { border-top: 0; }
  .row.col { flex-direction: column; align-items: flex-start; gap: 10px; border: 0; border-top: 1px solid var(--line); margin: 0; }
  fieldset { padding: 14px 0; }
  legend { float: left; width: 100%; margin-bottom: 4px; }
  .text { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
  .name { font-weight: 500; }
  .radio { display: flex; align-items: center; gap: 10px; color: var(--text-2); }
  .radio input { accent-color: var(--green); width: 16px; height: 16px; }
  select.input { min-width: 140px; }
  .num { width: 100px; }
</style>
