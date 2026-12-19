<script lang="ts">
  import Hls from 'hls.js';
  import { onDestroy, onMount, untrack } from 'svelte';
  import { call } from '../lib/call.svelte';
  import { fmtTime, parseTime, TIMESTAMP_RE } from '../lib/format';
  import { room } from '../lib/room.svelte';
  import { link } from '../lib/router.svelte';
  import { correct, correctPaused, running, targetPos } from '../lib/sync/engine';
  import Icon from './Icon.svelte';

  let video: HTMLVideoElement | undefined = $state();
  let box: HTMLDivElement | undefined = $state();
  let hls: Hls | null = null;
  let loadedKey = ''; // not reactive on purpose
  let loaded = $state(false); // metadata is in
  let needsClick = $state(false); // browser blocked autoplay
  let mediaWaiting = $state(false); // <video> is buffering
  let currentMs = $state(0);
  let bufferedMs = $state(0);
  let scrubMs = $state<number | null>(null);
  let volume = $state(Number(localStorage.getItem('wp_volume') ?? '1'));
  let muted = $state(false);
  let captionsEl: HTMLDivElement | undefined = $state();
  let controlsH = $state(0);
  let tick: ReturnType<typeof setInterval>;
  let lastReport = 0;

  const st = $derived(room.state);
  const src = $derived(room.source);
  const duration = $derived(st.durationMs || src?.durationMs || 0);
  const isRunning = $derived(running(st));
  const displayMs = $derived(scrubMs ?? (loaded ? currentMs : targetNow()));

  function targetNow() {
    return room.clock.ready ? targetPos(st, room.clock.serverNow()) : st.posMs;
  }

  // ----- choosing and loading the source -----
  const hlsAvailableMs = $derived(src ? src.progress * src.durationMs : 0);
  const playable = $derived.by(() => {
    if (!src) return false;
    if (src.kind === 'file') return true;
    if (src.kind !== 'hls') return false;
    if (src.status === 'ready') return true;
    // A full transcode can start before it finishes, once it's comfortably ahead of us.
    return src.status === 'preparing' && src.progress > 0 && hlsAvailableMs > targetNow() + 30_000;
  });

  $effect(() => {
    const v = video;
    if (!v || !src) return;
    const key = playable ? `${src.kind}:${src.url}` : '';
    if (key === loadedKey) return;
    unload();
    loadedKey = key;
    if (!key) return;
    loaded = false;
    if (src.kind === 'hls' && Hls.isSupported()) {
      hls = new Hls({ startPosition: targetNow() / 1000, maxBufferLength: 30, backBufferLength: 60 });
      hls.on(Hls.Events.ERROR, (_e, data) => {
        if (!data.fatal) return;
        if (data.type === Hls.ErrorTypes.NETWORK_ERROR) hls?.startLoad();
        else if (data.type === Hls.ErrorTypes.MEDIA_ERROR) hls?.recoverMediaError();
      });
      hls.loadSource(src.url);
      hls.attachMedia(v);
    } else {
      v.src = src.url;
      v.load();
    }
  });

  function unload() {
    hls?.destroy();
    hls = null;
    if (video) {
      video.removeAttribute('src');
      video.load();
    }
    loaded = false;
  }

  // ----- telling the room when we're holding things up -----
  const holdingUp = $derived.by(() => {
    if (!st.mediaId || !src) return false;
    if (src.status === 'unplayable' || src.status === 'failed' || src.status === 'none') return false;
    if (!playable) return true; // still preparing
    if (needsClick) return false; // don't freeze everyone because of our autoplay block
    return !loaded || mediaWaiting;
  });
  let waitTimer: ReturnType<typeof setTimeout> | null = null;
  let reportedWaiting = false;
  $effect(() => {
    const w = holdingUp;
    if (waitTimer) clearTimeout(waitTimer);
    if (w === reportedWaiting) return;
    // Report recovery straight away; report stalls only if they last.
    const send = () => {
      reportedWaiting = w;
      room.send({ t: 'buffering', waiting: w });
    };
    if (!w) send();
    else waitTimer = setTimeout(send, 800);
  });

  // ----- the sync loop -----
  function syncTick() {
    renderSubs();
    const v = video;
    if (!v || !loaded || !st.mediaId || !room.clock.ready || v.seeking) return;
    const target = targetNow();
    const drift = v.currentTime * 1000 - target;
    if (isRunning) {
      if (v.paused && !needsClick) {
        v.play().catch((e) => {
          if (e?.name === 'NotAllowedError') needsClick = true;
        });
      }
      const c = correct(drift, target, v.playbackRate, st.rate || 1);
      if (c.kind === 'rate') v.playbackRate = c.rate;
      if (c.kind === 'seek') {
        v.currentTime = c.posMs / 1000;
        v.playbackRate = st.rate || 1;
      }
    } else {
      if (!v.paused) v.pause();
      v.playbackRate = st.rate || 1;
      const c = correctPaused(drift, target);
      if (c.kind === 'seek') v.currentTime = c.posMs / 1000;
    }
    if (Date.now() - lastReport > 3000) {
      lastReport = Date.now();
      room.send({ t: 'report', driftMs: Math.round(drift) });
    }
  }

  // React to every state change right away instead of waiting for the tick.
  $effect(() => {
    st.seq;
    st.stalled;
    untrack(syncTick);
  });

  onMount(() => {
    tick = setInterval(syncTick, 250);
  });
  onDestroy(() => {
    clearInterval(tick);
    if (waitTimer) clearTimeout(waitTimer);
    if (reportedWaiting) room.send({ t: 'buffering', waiting: false });
    unload();
  });

  async function startAfterClick() {
    needsClick = false;
    try {
      await video?.play();
    } catch {
      needsClick = true;
    }
    call.unblockAudio();
    syncTick();
  }

  // ----- volume & ducking -----
  let duckLevel = $state(1);
  $effect(() => {
    const target = call.duck && call.othersSpeaking ? 0.35 : 1;
    const id = setInterval(() => {
      const d = target - duckLevel;
      if (Math.abs(d) < 0.02) {
        duckLevel = target;
        clearInterval(id);
      } else duckLevel += d * 0.25;
    }, 40);
    return () => clearInterval(id);
  });
  $effect(() => {
    if (!video) return;
    video.volume = Math.max(0, Math.min(1, volume * duckLevel));
    video.muted = muted;
  });
  $effect(() => localStorage.setItem('wp_volume', String(volume)));

  // ----- subtitles -----
  // Tracks stay hidden (so the browser parses and times the cues) and the
  // active cues are drawn in our own layer anchored above the seek bar.
  let activeSubTrack: TextTrack | null = null;
  let renderedCues = '';

  function renderSubs() {
    const el = captionsEl;
    if (!el) return;
    const cues = activeSubTrack?.activeCues;
    let sig = activeSubTrack ? `t:${activeSubTrack.label ?? ''}` : 'off';
    if (cues) {
      for (let i = 0; i < cues.length; i++) {
        const c = cues[i] as VTTCue;
        sig += `|${c.startTime}:${c.endTime}:${c.text}`;
      }
    }
    if (sig === renderedCues) return;
    renderedCues = sig;
    el.replaceChildren();
    if (!cues) return;
    for (let i = 0; i < cues.length; i++) {
      const cue = cues[i] as VTTCue;
      const row = document.createElement('div');
      row.className = 'sub-cue';
      const text = document.createElement('span');
      text.className = 'sub-cue-text';
      if (typeof cue.getCueAsHTML === 'function') text.append(cue.getCueAsHTML());
      else text.textContent = cue.text;
      row.append(text);
      el.append(row);
    }
  }

  $effect(() => {
    const v = video;
    const subs = src?.subtitles ?? [];
    const subKey = st.subKey ?? '';
    loaded; // re-apply after a source reload
    if (!v) return;
    const onCue = () => renderSubs();
    const apply = () => {
      let selected: TextTrack | null = null;
      for (let i = 0; i < v.textTracks.length; i++) {
        const on = !!subs[i] && subs[i].key === subKey;
        v.textTracks[i].mode = on ? 'hidden' : 'disabled';
        if (on) selected = v.textTracks[i];
      }
      if (selected !== activeSubTrack) {
        activeSubTrack?.removeEventListener('cuechange', onCue);
        selected?.addEventListener('cuechange', onCue);
        activeSubTrack = selected;
        renderedCues = '';
      }
      renderSubs();
    };
    apply();
    v.textTracks.addEventListener('addtrack', apply);
    v.addEventListener('loadedmetadata', apply);
    return () => {
      v.textTracks.removeEventListener('addtrack', apply);
      v.removeEventListener('loadedmetadata', apply);
      activeSubTrack?.removeEventListener('cuechange', onCue);
      activeSubTrack = null;
    };
  });

  const captionsBottom = $derived((controlsH || 110) + 14);

  // ----- timeline -----
  function updateBuffered() {
    const v = video;
    if (!v) return;
    const t = v.currentTime;
    for (let i = 0; i < v.buffered.length; i++) {
      if (v.buffered.start(i) <= t + 0.5 && v.buffered.end(i) >= t) {
        bufferedMs = v.buffered.end(i) * 1000;
        return;
      }
    }
    bufferedMs = currentMs;
  }

  const markers = $derived.by(() => {
    if (!duration) return [];
    const out: { pos: number; label: string }[] = [];
    for (const m of room.messages) {
      if (m.kind !== 'chat') continue;
      for (const match of m.body.matchAll(TIMESTAMP_RE)) {
        const ms = parseTime(match[1]);
        if (ms !== null && ms <= duration) out.push({ pos: ms / duration, label: `${m.name} at ${match[1]}` });
      }
    }
    return out.slice(-30);
  });

  function onScrubInput(e: Event) {
    scrubMs = Number((e.target as HTMLInputElement).value);
  }
  function onScrubCommit(e: Event) {
    room.seek(Number((e.target as HTMLInputElement).value));
    scrubMs = null;
  }

  function togglePlay() {
    if (st.playing) room.pause();
    else room.play();
  }
  function skip(ms: number) {
    room.seek(Math.min(duration, Math.max(0, targetNow() + ms)));
  }
  function fullscreen() {
    if (document.fullscreenElement) document.exitFullscreen();
    else box?.requestFullscreen?.();
  }
  function onKey(e: KeyboardEvent) {
    if ((e.target as HTMLElement).closest('select, input')) return;
    if (e.key === ' ' || e.key === 'k') {
      e.preventDefault();
      togglePlay();
    } else if (e.key === 'ArrowLeft') skip(-10_000);
    else if (e.key === 'ArrowRight') skip(10_000);
    else if (e.key === 'f') fullscreen();
    else if (e.key === 'm') muted = !muted;
  }

  const waitingNames = $derived(
    room.people.filter((p) => p.status === 'buffering' || p.status === 'preparing').map((p) => p.name),
  );
  const levelLabel: Record<string, string> = {
    direct: 'Direct play',
    remux: 'Remuxed',
    audiofix: 'Audio converted',
    transcode: 'Transcoded',
  };
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div class="player" bind:this={box} tabindex="0" role="region" aria-label="Movie player" onkeydown={onKey}>
  <video
    bind:this={video}
    playsinline
    preload="auto"
    onloadedmetadata={() => {
      loaded = true;
      syncTick();
    }}
    ontimeupdate={() => {
      currentMs = (video?.currentTime ?? 0) * 1000;
      updateBuffered();
      renderSubs();
    }}
    onprogress={updateBuffered}
    onwaiting={() => (mediaWaiting = true)}
    onplaying={() => (mediaWaiting = false)}
    oncanplay={() => (mediaWaiting = false)}
    onseeked={() => {
      mediaWaiting = false;
      renderSubs();
    }}
    onclick={togglePlay}
  >
    {#each src?.subtitles ?? [] as s (s.key)}
      <track kind="subtitles" src={s.url} label={s.label} srclang={s.lang || undefined} />
    {/each}
  </video>

  <div
    class="captions"
    bind:this={captionsEl}
    style:bottom="{captionsBottom}px"
  ></div>

  {#if !st.mediaId}
    <div class="overlay">
      <Icon name="film" size={40} stroke={1.5} />
      {#if room.isAdmin}
        <p>Pick a movie to start the watch party.</p>
        <a href="/admin/library" use:link class="btn btn-primary">Open library</a>
      {:else}
        <p>Waiting for the host to pick a movie…</p>
      {/if}
    </div>
  {:else if src && (src.status === 'unplayable' || src.status === 'failed')}
    <div class="overlay">
      <p><strong>This movie can't play in your browser.</strong></p>
      <p class="muted small">{src.error || src.reason}</p>
    </div>
  {:else if src && !playable && src.kind === 'hls'}
    <div class="overlay">
      <p><strong>Preparing the movie for your browser… {Math.round(src.progress * 100)}%</strong></p>
      <div class="prep-bar"><div style:width="{Math.round(src.progress * 100)}%"></div></div>
      <p class="muted small">{src.reason}. Everyone waits until you're ready.</p>
    </div>
  {:else if needsClick}
    <div class="overlay">
      <button class="btn btn-primary btn-lg" onclick={startAfterClick}><Icon name="play" size={18} />Start watching</button>
      <p class="muted small">Your browser needs a click before it plays sound.</p>
    </div>
  {/if}

  {#if st.mediaId}
    <div class="badges">
      {#if st.stalled && waitingNames.length}
        <span class="badge">Waiting for {waitingNames.join(', ')}…</span>
      {/if}
      {#if src?.level && levelLabel[src.level]}
        <span class="badge" title={src.reason}>{levelLabel[src.level]}</span>
      {/if}
    </div>

    <div class="controls" bind:clientHeight={controlsH}>
      <div class="timeline">
        <div class="track"></div>
        <div class="buffered" style:width="{duration ? Math.min(100, (bufferedMs / duration) * 100) : 0}%"></div>
        <div class="played" style:width="{duration ? (displayMs / duration) * 100 : 0}%"></div>
        <div class="thumb" style:left="calc({duration ? (displayMs / duration) * 100 : 0}% - 7px)"></div>
        {#each markers as m}
          <div class="marker" style:left="{m.pos * 100}%" title={m.label}></div>
        {/each}
        <input
          type="range"
          min="0"
          max={duration}
          step="1000"
          value={displayMs}
          aria-label="Seek"
          aria-valuetext={fmtTime(displayMs)}
          oninput={onScrubInput}
          onchange={onScrubCommit}
        />
      </div>
      <div class="row">
        <button class="icon-btn" onclick={togglePlay} aria-label={st.playing ? 'Pause for everyone' : 'Play for everyone'}>
          <Icon name={st.playing ? 'pause' : 'play'} size={22} />
        </button>
        <button class="icon-btn" onclick={() => skip(-10_000)} aria-label="Back 10 seconds"><Icon name="back10" /></button>
        <button class="icon-btn" onclick={() => skip(10_000)} aria-label="Forward 10 seconds"><Icon name="fwd10" /></button>
        <button class="icon-btn" onclick={() => (muted = !muted)} aria-label={muted ? 'Unmute movie' : 'Mute movie'}>
          <Icon name={muted || volume === 0 ? 'volumeOff' : 'volume'} />
        </button>
        <input class="volume" type="range" min="0" max="1" step="0.05" bind:value={volume} aria-label="Movie volume" />
        <span class="time tabular">{fmtTime(displayMs)} / {fmtTime(duration)}</span>
        <span class="spacer"></span>
        {#if (src?.audio?.length ?? 0) > 1}
          <label class="sr-only" for="audio-pick">Audio track</label>
          <select
            id="audio-pick"
            class="pick"
            value={st.audioIdx}
            disabled={!room.canControl}
            title={room.canControl ? undefined : 'Only the host can change the audio track'}
            onchange={(e) => {
              room.chooseAudio(Number(e.currentTarget.value));
              e.currentTarget.value = String(st.audioIdx); // follows the room's state once it changes
            }}
          >
            {#each src?.audio ?? [] as a}
              <option value={a.idx}>Audio: {a.label}</option>
            {/each}
          </select>
        {/if}
        {#if (src?.subtitles?.length ?? 0) > 0}
          <label class="sr-only" for="sub-pick">Subtitles</label>
          <select
            id="sub-pick"
            class="pick"
            value={st.subKey}
            disabled={!room.canControl}
            title={room.canControl ? undefined : 'Only the host can change subtitles'}
            onchange={(e) => {
              room.chooseSubs(e.currentTarget.value);
              e.currentTarget.value = st.subKey;
            }}
          >
            <option value="">CC: Off</option>
            {#each src?.subtitles ?? [] as s}
              <option value={s.key}>CC: {s.label}</option>
            {/each}
          </select>
        {/if}
        <button class="icon-btn" onclick={fullscreen} aria-label="Fullscreen"><Icon name="fullscreen" /></button>
      </div>
    </div>
  {/if}
</div>

<style>
  .player { position: relative; width: 100%; aspect-ratio: 16 / 9; border-radius: var(--radius-lg); overflow: hidden; background: #050507; outline: none; container-type: inline-size; }
  .player:fullscreen { border-radius: 0; aspect-ratio: auto; }
  video { position: absolute; inset: 0; width: 100%; height: 100%; background: #000; }
  .captions {
    position: absolute; left: 5%; right: 5%; display: flex; flex-direction: column; align-items: center; gap: 4px;
    pointer-events: none; z-index: 2; text-align: center; color: #fff; font-family: var(--font);
    font-size: clamp(14px, 2.7cqw, 44px); line-height: 1.25;
  }
  .captions :global(.sub-cue) { max-width: 100%; }
  .captions :global(.sub-cue-text) {
    background: rgba(0, 0, 0, 0.6); color: #fff; padding: 1px 6px; border-radius: 2px;
    box-decoration-break: clone; -webkit-box-decoration-break: clone; white-space: pre-line;
  }
  .overlay {
    position: absolute; inset: 0; display: flex; flex-direction: column; align-items: center; justify-content: center;
    gap: 12px; padding: 24px; text-align: center; background: rgba(11, 11, 12, 0.88); color: var(--text-2); z-index: 2;
  }
  .overlay p { margin: 0; max-width: 460px; line-height: 1.5; }
  .small { font-size: 13px; }
  .prep-bar { width: min(320px, 80%); height: 6px; border-radius: 3px; background: var(--raised); overflow: hidden; }
  .prep-bar div { height: 100%; background: var(--red); transition: width 0.4s; }
  .badges { position: absolute; top: 14px; left: 14px; display: flex; gap: 8px; z-index: 3; flex-wrap: wrap; }
  .badge { padding: 5px 10px; border-radius: 8px; background: rgba(11, 11, 12, 0.75); font-size: 12px; color: var(--text); }
  .controls {
    position: absolute; left: 0; right: 0; bottom: 0; padding: 36px 14px 10px; z-index: 3;
    background: linear-gradient(transparent, rgba(5, 5, 7, 0.9) 45%); display: flex; flex-direction: column; gap: 6px;
    transition: opacity 0.25s;
  }
  .player:not(:hover):not(:focus-within) .controls { opacity: 0; }
  .timeline { position: relative; height: 18px; display: flex; align-items: center; }
  .timeline > div { position: absolute; left: 0; height: 4px; border-radius: 2px; pointer-events: none; }
  .track { right: 0; background: var(--line-3); }
  .buffered { background: #5c5c60; }
  .played { background: var(--red); }
  .thumb { width: 14px !important; height: 14px !important; border-radius: 50% !important; background: var(--red); box-shadow: 0 0 0 3px rgba(196, 43, 43, 0.35); }
  .marker { width: 3px; height: 14px !important; background: var(--text); top: 2px; }
  .timeline input { position: absolute; inset: 0; width: 100%; margin: 0; opacity: 0; cursor: pointer; }
  .row { display: flex; align-items: center; gap: 2px; flex-wrap: wrap; }
  .volume { width: 80px; accent-color: var(--text); }
  .time { color: var(--text-2); margin-left: 8px; font-size: 13px; }
  .spacer { flex: 1; }
  .pick { height: 32px; padding: 0 8px; border-radius: 8px; border: 1px solid var(--line-3); background: rgba(11, 11, 12, 0.6); color: var(--text); font-size: 12px; max-width: 200px; margin-left: 6px; }
  @media (prefers-reduced-motion: reduce) { .prep-bar div { transition: none; } }
</style>
