<script lang="ts">
  import Icon from '../Icon.svelte';
  import { api } from '../../lib/api';
  import type { PickerDetails, PickerGame } from '../../lib/messages';
  import { avatarColor } from '../../lib/format';
  import { room } from '../../lib/room.svelte';
  import PosterTile from './PosterTile.svelte';
  import { fmtRuntime, initials, posterColor } from './util';

  // Server timings (internal/room/picker.go): the winner starts on its own
  // finalSpinMs + autoplayWaitMs after the final spin.
  const AUTOPLAY_AFTER = 2600 + 5000;

  let { game, autoplay }: { game: PickerGame; autoplay: boolean } = $props();

  const me = $derived(room.me?.sessionId ?? 0);
  const isHost = $derived(game.host.sessionId === me);
  const w = $derived(game.finalists[game.winner]);
  const inLibrary = $derived(!!w.movie.mediaId);

  let details = $state<PickerDetails | null>(null);
  let brokenBackdrop = $state(false);
  $effect(() => {
    const key = w.movie.key;
    details = null;
    brokenBackdrop = false;
    api.get<PickerDetails>(`/api/picker/details?key=${encodeURIComponent(key)}`).then((d) => (details = d)).catch(() => {});
  });

  let now = $state(room.clock.serverNow());
  $effect(() => {
    const t = setInterval(() => (now = room.clock.serverNow()), 250);
    return () => clearInterval(t);
  });
  const countdown = $derived(autoplay && game.finalAt ? Math.max(0, Math.ceil((game.finalAt + AUTOPLAY_AFTER - now) / 1000)) : null);

  const title = $derived(details?.title ?? w.movie.title);
  const year = $derived(details?.year ?? w.movie.year);
  const runtime = $derived(details?.runtime ?? w.movie.runtime);
  const rating = $derived(details?.rating ?? w.movie.rating);
  const genres = $derived(details?.genres?.length ? details.genres : w.movie.genres);
  const pickedBy = $derived(w.player.sessionId === me ? 'your' : `${w.player.name}'s`);
</script>

<div class="hero" style:background={posterColor(w.movie.key)}>
  {#if details?.backdrop && !brokenBackdrop}
    <img class="bd" src={details.backdrop} alt="" onerror={() => (brokenBackdrop = true)} />
  {/if}
  <div class="shade" aria-hidden="true"></div>
  <span class="won">WON THE FINAL ROUND · 1 OF {game.finalists.length}</span>
  <div class="over">
    <div class="poster"><PosterTile movie={w.movie} /></div>
    <div class="ttl">
      <h2 id="picker-title">{title}</h2>
      {#if details?.tagline}<span class="tag">{details.tagline}</span>{/if}
      <div class="meta">
        {#if rating}<span class="rate">★ {rating.toFixed(1)}<span class="muted"> / 10{details?.votes ? ` · ${(details.votes / 1000).toFixed(1)}k votes` : ''}</span></span>{/if}
        <span class="muted">{[year, fmtRuntime(runtime)].filter(Boolean).join(' · ')}</span>
        {#if w.movie.christmas}<span class="chip chip-red"><Icon name="snowflake" size={12} />Christmas</span>{/if}
        {#each genres.slice(0, 3) as g}<span class="chip chip-neutral">{g}</span>{/each}
        {#if !inLibrary}<span class="chip chip-red">Not in your library</span>{:else if game.config.source === 'tmdb'}<span class="chip chip-green">In your library</span>{/if}
      </div>
    </div>
  </div>
</div>

<div class="body">
  <div class="about">
    {#if details?.overview}<p class="ov">{details.overview}</p>{:else if !details}<p class="muted">Loading details…</p>{/if}
    <dl>
      {#if details?.directors.length}<div><dt>Director</dt><dd>{details.directors.join(', ')}</dd></div>{/if}
      {#if details?.cast.length}<div><dt>Starring</dt><dd>{details.cast.slice(0, 3).join(', ')}</dd></div>{/if}
      {#if details?.audio.length}<div><dt>Audio</dt><dd>{details.audio.slice(0, 2).join(', ')}</dd></div>{/if}
      {#if details?.subtitles.length}<div><dt>Subtitles</dt><dd>{details.subtitles.slice(0, 3).join(', ')}</dd></div>{/if}
    </dl>
  </div>

  <div class="side">
    <span class="muted small">Final round</span>
    <ul>
      {#each game.finalists as f, i (f.movie.key)}
        <li>
          <span class="av" style:background={avatarColor(f.player.sessionId)}>{initials(f.player.name)}</span>
          <span class="nm">{f.player.sessionId === me ? 'You' : f.player.name}</span>
          <span class="pk" class:win={i === game.winner}>{f.movie.title}{i === game.winner ? ' · winner' : ''}</span>
        </li>
      {/each}
    </ul>
    {#if inLibrary}
      <div class="count">
        {#if countdown !== null}
          <span class="num tabular">{countdown}</span>
          <span class="muted small">Starting {pickedBy} pick for everyone in {countdown} second{countdown === 1 ? '' : 's'}</span>
        {:else}
          <span class="muted small">{isHost ? 'Start it when everyone is ready.' : `Waiting for ${game.host.name} to start it.`}</span>
        {/if}
      </div>
      {#if isHost}
        <div class="btns">
          {#if countdown !== null}<button class="btn btn-danger" onclick={() => room.pickerDo('cancel')}>Cancel</button>{/if}
          <button class="btn btn-primary grow" onclick={() => room.pickerDo('play')}><Icon name="play" size={14} />Play now</button>
        </div>
      {/if}
    {:else}
      <p class="muted small">This one isn't in your library yet. Add the file to your movies folder and it will show up in Library.</p>
      {#if isHost}<button class="btn" onclick={() => room.pickerDo('close')}>Close the slot machine</button>{/if}
    {/if}
  </div>
</div>

<style>
  .hero { position: relative; height: 300px; margin: -28px -32px 0; overflow: hidden; }
  .bd { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .shade { position: absolute; inset: 0; background: linear-gradient(rgba(22, 22, 23, 0.1), var(--surface) 95%); }
  .won { position: absolute; left: 32px; top: 24px; padding: 8px 14px; border-radius: 999px; background: var(--red); color: #fff; font-weight: 700; letter-spacing: 0.04em; font-size: 13px; }
  .over { position: absolute; left: 32px; right: 32px; bottom: 16px; display: flex; align-items: flex-end; gap: 24px; }
  .poster { width: 130px; height: 195px; flex: none; border-radius: 10px; overflow: hidden; box-shadow: 0 10px 30px rgba(0, 0, 0, 0.5); }
  .ttl { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  h2 { font-size: 40px; font-weight: 700; line-height: 1; letter-spacing: -0.02em; }
  .tag { color: var(--text-2); font-style: italic; }
  .meta { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .rate { font-weight: 600; }
  .body { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); gap: 32px; }
  .ov { margin: 0 0 16px; color: var(--text-2); line-height: 1.6; font-size: 15px; }
  dl { margin: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px 24px; }
  dt { color: var(--faint); font-size: 12px; }
  dd { margin: 2px 0 0; }
  .side { display: flex; flex-direction: column; gap: 12px; padding: 18px; border-radius: 14px; background: var(--surface-2); border: 1px solid var(--line); }
  .small { font-size: 13px; }
  ul { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 8px; }
  li { display: flex; align-items: center; gap: 10px; }
  .av { width: 28px; height: 28px; flex: none; border-radius: 50%; color: var(--bg); font-size: 10px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; }
  .nm { flex: 1; }
  .pk { color: var(--muted); font-size: 12px; text-align: right; }
  .pk.win { color: var(--green-text); font-weight: 600; }
  .count { display: flex; align-items: center; gap: 12px; padding-top: 12px; border-top: 1px solid var(--line-2); }
  .num { font-family: var(--display); font-size: 32px; font-weight: 700; width: 28px; }
  .btns { display: flex; gap: 8px; }
  .grow { flex: 1; }
  p { margin: 0; line-height: 1.5; }
  @media (max-width: 720px) {
    .hero { margin: -20px -16px 0; height: 340px; }
    .over { left: 16px; right: 16px; flex-direction: column; align-items: flex-start; gap: 12px; }
    .poster { width: 90px; height: 135px; }
    h2 { font-size: 28px; }
    .won { left: 16px; top: 16px; font-size: 11px; }
    .body { grid-template-columns: 1fr; }
  }
</style>
