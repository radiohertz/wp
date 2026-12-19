<script lang="ts">
  import AdminHeader from '../components/AdminHeader.svelte';
  import Icon from '../components/Icon.svelte';
  import { api } from '../lib/api';
  import { fmtBytes, fmtTime, relDate } from '../lib/format';
  import type { Level, LibraryItem, Track } from '../lib/messages';
  import { room } from '../lib/room.svelte';
  import { router } from '../lib/router.svelte';
  import { toast } from '../lib/toast.svelte';

  type Lib = { items: LibraryItem[]; nowPlaying: number; lastScan: number; cacheBytes: number; cacheMaxGb: number; moviesDir: string; tmdb?: boolean };
  let lib = $state<Lib | null>(null);
  let error = $state('');
  let q = $state('');
  let filter = $state<'all' | Level>('all');
  let selectedId = $state<number | null>(null);
  let broken = $state<Record<string, boolean>>({});

  async function load() {
    try {
      lib = await api.get<Lib>('/api/library');
      error = '';
      if (selectedId === null || !lib.items.some((i) => i.id === selectedId)) {
        selectedId = lib.items.find((i) => i.id === lib!.nowPlaying)?.id ?? lib.items[0]?.id ?? null;
      }
    } catch (e: any) {
      error = e.message;
    }
  }

  $effect(() => {
    room.libraryVersion; // reload when the server says the folder changed
    load();
  });

  const items = $derived(
    (lib?.items ?? []).filter((i) => {
      if (filter !== 'all' && i.label !== filter) return false;
      const needle = q.trim().toLowerCase();
      if (!needle) return true;
      const hay = [i.title, i.tmdb?.title, i.tmdb?.overview, ...(i.tmdb?.genres ?? [])].filter(Boolean).join(' ').toLowerCase();
      return hay.includes(needle);
    }),
  );
  const sel = $derived(lib?.items.find((i) => i.id === selectedId) ?? null);

  const titleOf = (i: LibraryItem) => i.tmdb?.title || i.title;
  const yearOf = (i: LibraryItem) => Number(i.tmdb?.releaseDate?.slice(0, 4)) || i.year;
  const fail = (key: string) => (broken[key] = true);

  const LABELS: Record<Level, { text: string; cls: string }> = {
    direct: { text: 'Direct play', cls: 'chip-green' },
    remux: { text: 'Remux', cls: 'chip-neutral' },
    audiofix: { text: 'Audio fix', cls: 'chip-neutral' },
    transcode: { text: 'Needs transcode', cls: 'chip-neutral' },
    unplayable: { text: 'Failed', cls: 'chip-red' },
  };
  const BROWSERS: Record<string, string> = { chrome: 'Chrome / Edge', firefox: 'Firefox', safari: 'Safari / iPhone' };
  const POSTERS = ['#1e3328', '#3a1e22', '#2a2a2d', '#1b2e22', '#2e1a1c', '#202022', '#33201f', '#1f2420'];
  const poster = (id: number) => POSTERS[id % POSTERS.length];

  function videoDesc(i: LibraryItem) {
    const codec = i.videoCodec === 'hevc' ? 'HEVC' : i.videoCodec.toUpperCase();
    return `${codec}${i.bitDepth > 8 ? ` ${i.bitDepth}-bit` : ''} ${i.height ? `${i.height}p` : ''} · ${(i.bitrateKbps / 1000).toFixed(1)} Mbps`;
  }
  function trackDesc(t: Track) {
    const lang = t.lang ? t.lang.toUpperCase() : '';
    const codec = t.codec.toUpperCase();
    const ch = t.channels === 6 ? ' 5.1' : t.channels === 8 ? ' 7.1' : t.channels === 2 ? ' 2.0' : '';
    return [lang, t.title, `${codec}${ch}`].filter(Boolean).join(' · ');
  }
  function isTextSub(t: Track) {
    return t.kind === 'sidecar' || ['subrip', 'ass', 'ssa', 'webvtt', 'mov_text', 'text'].includes(t.codec);
  }

  // Track picker: shown when there is a real choice (several audio tracks or any text subtitles).
  let picking = $state(false);
  let pickAudio = $state(0);
  let pickSub = $state('');

  const hasChoice = (i: LibraryItem) => (i.audioOptions?.length ?? 0) > 1 || (i.subOptions?.length ?? 0) > 0;
  const defaultAudioOf = (i: LibraryItem) => (i.audioOptions?.find((a) => a.default) ?? i.audioOptions?.[0])?.idx ?? 0;
  const defaultSubOf = (i: LibraryItem) => i.subOptions?.find((s) => s.default)?.key ?? '';

  // Reset the picker whenever another movie is selected.
  $effect(() => {
    selectedId;
    picking = false;
  });

  function start(i: LibraryItem, audioIdx: number, subKey: string) {
    room.load(i.id, { audioIdx, subKey });
    toast.show(`Starting ${i.title}…`);
    router.go('/');
  }

  function play(i: LibraryItem) {
    if (!hasChoice(i)) return start(i, defaultAudioOf(i), '');
    pickAudio = defaultAudioOf(i);
    pickSub = defaultSubOf(i);
    picking = true;
  }

  async function rescan() {
    await api.post('/api/admin/rescan').catch((e) => toast.show(e.message));
    toast.show('Rescanning the movie folder…');
    setTimeout(load, 3000);
  }

  async function refreshMetadata() {
    try {
      await api.post('/api/admin/metadata/refresh');
      toast.show('Refreshing metadata from TMDB…');
      setTimeout(load, 4000);
    } catch (e: any) {
      toast.show(e.message);
    }
  }

  const cachePct = $derived(lib ? Math.min(100, (lib.cacheBytes / (lib.cacheMaxGb * 2 ** 30)) * 100) : 0);
</script>

<div class="page">
  <AdminHeader>
    {#if lib}
      <div class="cache">
        <span>Fallback cache · {fmtBytes(lib.cacheBytes)} of {lib.cacheMaxGb} GB</span>
        <div class="bar"><div style:width="{cachePct}%"></div></div>
      </div>
    {/if}
  </AdminHeader>

  <div class="content">
    <main>
      <div class="toolbar">
        <div class="heading">
          <h1>Library</h1>
          {#if lib}
            <span class="muted">{lib.items.length} movies in {lib.moviesDir}{lib.lastScan ? ` · last scan ${relDate(lib.lastScan)}` : ''}</span>
          {/if}
        </div>
        <label for="q" class="sr-only">Search movies</label>
        <input id="q" class="input search" placeholder="Search titles…" bind:value={q} />
        <label for="f" class="sr-only">Filter by status</label>
        <select id="f" class="input" bind:value={filter}>
          <option value="all">All statuses</option>
          {#each Object.entries(LABELS) as [k, v]}<option value={k}>{v.text}</option>{/each}
        </select>
        <button class="btn" onclick={rescan}><Icon name="refresh" size={16} />Rescan</button>
        {#if lib?.tmdb}
          <button class="btn" onclick={refreshMetadata} title="Fetch fresh titles, artwork and ratings from TMDB"><Icon name="film" size={16} />Refresh metadata</button>
        {/if}
      </div>

      {#if error}
        <p class="error-text">{error}</p>
      {:else if lib && lib.items.length === 0}
        <div class="empty card">
          <p><strong>No movies found.</strong></p>
          <p class="muted">Put .mkv or .mp4 files in <span class="mono">{lib.moviesDir}</span>. New files show up automatically.</p>
        </div>
      {/if}

      <div class="grid">
        {#each items as i (i.id)}
          <button class="movie" class:selected={i.id === selectedId} aria-pressed={i.id === selectedId} onclick={() => (selectedId = i.id)}>
            <div class="poster" style:background={poster(i.id)}>
              {#if i.tmdb?.posterPath && !broken[`p-${i.id}`]}
                <img class="poster-img" src={`/media/${i.id}/poster`} alt="" loading="lazy" onerror={() => fail(`p-${i.id}`)} />
              {:else}
                <span class="poster-title">{titleOf(i)}</span>
              {/if}
              {#if i.id === lib?.nowPlaying}<span class="chip chip-brand now">Now playing</span>{/if}
            </div>
            <div class="info">
              <span class="movie-title">{titleOf(i)}</span>
              <span class="meta">{yearOf(i) || '—'} · {fmtTime(i.durationMs)}{#if i.tmdb?.rating} · ★ {i.tmdb.rating.toFixed(1)}{/if}</span>
              <span class="chip {LABELS[i.label].cls}">{LABELS[i.label].text}</span>
            </div>
          </button>
        {/each}
      </div>
    </main>

    {#if sel}
      <aside class="card detail">
        <div class="hero" style:background={poster(sel.id)}>
          {#if sel.tmdb?.backdropPath && !broken[`b-${sel.id}`]}
            <img class="hero-img" src={`/media/${sel.id}/backdrop`} alt="" onerror={() => fail(`b-${sel.id}`)} />
          {/if}
        </div>
        <div>
          <h2>{titleOf(sel)}</h2>
          <span class="muted">{yearOf(sel) || 'Year unknown'} · {fmtTime(sel.durationMs)} · {fmtBytes(sel.size)}</span>
          {#if sel.tmdb?.rating || sel.tmdb?.genres?.length}
            <div class="meta-row">
              {#if sel.tmdb?.rating}<span class="rating">★ {sel.tmdb.rating.toFixed(1)}<span class="muted"> / 10</span></span>{/if}
              {#each sel.tmdb?.genres ?? [] as g}<span class="chip chip-neutral">{g}</span>{/each}
            </div>
          {/if}
        </div>
        <span class="chip {LABELS[sel.label].cls}">{LABELS[sel.label].text}</span>
        {#if sel.tmdb?.tagline}<p class="tagline">{sel.tmdb.tagline}</p>{/if}
        {#if sel.tmdb?.overview}<p class="overview">{sel.tmdb.overview}</p>{/if}
        <p class="reason">{sel.probeError ? sel.probeError : sel.label === 'direct' ? 'Plays as is in most browsers. No processing needed.' : sel.reason}</p>

        {#if !sel.probeError}
          <div class="box">
            <span class="box-title">Tracks</span>
            <div class="kv"><span>Video</span><span class="muted">{videoDesc(sel)}</span></div>
            {#each sel.audio ?? [] as a}
              <div class="kv"><span>Audio {a.idx + 1}</span><span class="muted">{trackDesc(a)}</span></div>
            {:else}
              <div class="kv"><span>Audio</span><span class="muted">None</span></div>
            {/each}
            {#each sel.subtitles ?? [] as s}
              <div class="kv"><span>Subtitles</span><span class="muted">{trackDesc(s)}{isTextSub(s) ? '' : ' (image, not shown)'}</span></div>
            {/each}
          </div>

          <div class="box">
            <span class="box-title">How each browser gets it</span>
            {#each Object.entries(sel.browsers) as [b, d]}
              <div class="kv" title={d.reason}><span>{BROWSERS[b] ?? b}</span><span class="chip {LABELS[d.level].cls}">{LABELS[d.level].text}</span></div>
            {/each}
            {#if sel.prepared?.length}<span class="hint">Already prepared: {sel.prepared.join(', ')}</span>{/if}
          </div>
        {/if}

        <span class="path mono">{sel.path}</span>
        {#if picking && hasChoice(sel)}
          <div class="box">
            <span class="box-title">Start with</span>
            {#if (sel.audioOptions?.length ?? 0) > 1}
              <label class="field" for="pick-audio">Audio</label>
              <select id="pick-audio" class="input" bind:value={pickAudio}>
                {#each sel.audioOptions ?? [] as a (a.idx)}<option value={a.idx}>{a.label}</option>{/each}
              </select>
            {/if}
            {#if (sel.subOptions?.length ?? 0) > 0}
              <label class="field" for="pick-sub">Subtitles</label>
              <select id="pick-sub" class="input" bind:value={pickSub}>
                <option value="">Off</option>
                {#each sel.subOptions ?? [] as s (s.key)}<option value={s.key}>{s.label}</option>{/each}
              </select>
            {/if}
            <div class="actions">
              <button class="btn" onclick={() => (picking = false)}>Cancel</button>
              <button class="btn btn-primary" onclick={() => start(sel!, pickAudio, pickSub)}>Start</button>
            </div>
          </div>
        {:else}
          <button class="btn btn-primary btn-lg" onclick={() => play(sel!)} disabled={sel.label === 'unplayable'}>
            {sel.id === lib?.nowPlaying ? 'Restart in room' : 'Play in room'}
          </button>
        {/if}
        <span class="hint">Everyone sees it load. Anyone whose browser needs a converted copy gets one prepared, and playback waits for them.</span>
      </aside>
    {/if}
  </div>
</div>

<style>
  .cache { display: flex; flex-direction: column; gap: 4px; min-width: 200px; font-size: 12px; color: var(--muted); }
  .bar { height: 6px; border-radius: 3px; background: var(--raised); }
  .bar div { height: 6px; border-radius: 3px; background: var(--red); }
  .content { flex: 1; display: flex; flex-wrap: wrap; gap: 24px; padding: 24px; }
  main { flex: 999 1 640px; min-width: 0; display: flex; flex-direction: column; gap: 20px; }
  .toolbar { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 12px; }
  .heading { display: flex; flex-direction: column; gap: 4px; margin-right: auto; min-width: 0; }
  .heading h1 { font-size: 28px; }
  .heading .muted { overflow-wrap: anywhere; }
  .toolbar .input { height: 40px; background: var(--surface); border-color: var(--line-2); }
  .search { width: 240px; max-width: 100%; }
  .grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 16px; }
  .movie { display: flex; flex-direction: column; padding: 8px; border-radius: var(--radius-lg); background: var(--surface); color: inherit; text-align: left; border: 2px solid transparent; }
  .movie:hover { background: var(--surface-2); }
  .movie.selected { border-color: var(--red); }
  .poster { position: relative; width: 100%; aspect-ratio: 2 / 3; border-radius: var(--radius); overflow: hidden; display: flex; align-items: flex-end; padding: 12px; }
  .poster-img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; display: block; }
  .poster-title { font-family: var(--display); font-weight: 600; font-size: 18px; line-height: 1.1; color: #f4f4f7; overflow-wrap: anywhere; }
  .now { position: absolute; top: 8px; left: 8px; font-size: 11px; }
  .info { display: flex; flex-direction: column; gap: 6px; padding: 10px 2px 2px; }
  .movie-title { font-size: 13px; font-weight: 500; line-height: 1.3; overflow-wrap: anywhere; }
  .meta { font-size: 12px; color: var(--muted); }
  .empty { padding: 24px; display: flex; flex-direction: column; gap: 8px; }
  .empty p { margin: 0; }
  .detail { flex: 1 1 320px; max-width: 100%; align-self: flex-start; padding: 20px; display: flex; flex-direction: column; gap: 16px; position: sticky; top: 16px; }
  .hero { position: relative; width: 100%; aspect-ratio: 16 / 9; border-radius: var(--radius); overflow: hidden; }
  .hero-img { width: 100%; height: 100%; object-fit: cover; display: block; }
  h2 { font-size: 22px; margin-bottom: 4px; }
  .meta-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 8px; }
  .rating { font-size: 13px; font-weight: 600; color: #f5c451; }
  .tagline { margin: 0; color: var(--text-2); font-style: italic; }
  .overview { margin: 0; color: var(--text-2); line-height: 1.5; font-size: 14px; }
  .reason { margin: 0; color: var(--text-2); line-height: 1.5; }
  .box { display: flex; flex-direction: column; gap: 8px; padding: 12px; border-radius: var(--radius); background: var(--surface-3); }
  .box-title { font-size: 12px; color: var(--muted); font-weight: 500; }
  .kv { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
  .kv > span:last-child { text-align: right; }
  .field { font-size: 12px; color: var(--muted); }
  .actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 4px; }
  .path { font-size: 12px; color: var(--faint); word-break: break-all; }
</style>
