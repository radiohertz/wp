<script lang="ts">
  import Icon from '../Icon.svelte';
  import type { Candidate, PickerGame } from '../../lib/messages';
  import { room } from '../../lib/room.svelte';
  import PosterTile from './PosterTile.svelte';
  import Reel from './Reel.svelte';
  import TurnRail from './TurnRail.svelte';
  import { aroundMovie, aroundWord, isFresh, movieMeta, sourceLabel } from './util';

  let { game }: { game: PickerGame } = $props();

  const me = $derived(room.me?.sessionId ?? 0);
  const isHost = $derived(game.host.sessionId === me);
  const current = $derived(game.turn >= 0 ? game.players[game.turn] : null);
  const mine = $derived(current?.sessionId === me);
  const r = $derived(game.reels);

  // A second-by-second clock for the turn timer.
  let now = $state(room.clock.serverNow());
  $effect(() => {
    const t = setInterval(() => (now = room.clock.serverNow()), 250);
    return () => clearInterval(t);
  });
  const secsLeft = $derived(game.deadline ? Math.max(0, Math.ceil((game.deadline - now) / 1000)) : null);

  // Animate only spins that just happened, not ones we're catching up on.
  const fresh = $derived(isFresh(r.spinAt, room.clock.serverNow()));
  let spin0 = $state(false);
  let spin1 = $state(false);
  let spin2 = $state(false);
  const busy = $derived(spin0 || spin1 || spin2);

  const genreAround = $derived(aroundWord(game.genres, r.genre));
  const decadeAround = $derived(aroundWord(game.decades, r.decade));
  const movieAround = $derived(aroundMovie(game.strip, r.movie, r.spinSeq));
  const spun = $derived(r.spins > 0);

  const turnNo = $derived(game.turn + 1);
  const heading = $derived(mine ? 'Your turn at the reels' : current ? `${current.name}'s turn` : 'Turns are over');
  const hint = $derived.by(() => {
    if (busy) return 'Reels stop left to right…';
    if (!spun) return mine ? 'Genre and decade narrow down the movie reel. After your first spin you can hold either one.' : `Waiting for ${current?.name ?? 'them'} to spin.`;
    const g = r.genre === 'Christmas' ? 'A Christmas movie' : `From ${r.genre}`;
    return `${g} · ${r.decade}`;
  });

  function hold(reel: 0 | 1) {
    room.pickerHold(reel, !r.held[reel]);
  }
</script>

{#snippet word(text: string, dim: boolean)}
  <div class="word" class:xmas={text === 'Christmas'} class:dim>
    {#if text === 'Christmas'}<Icon name="snowflake" size={18} />{/if}{text}
  </div>
{/snippet}

{#snippet movieTile(m: Candidate | null, dim: boolean)}
  <div class="mtile">
    <div class="mposter"><PosterTile movie={m} /></div>
    {#if m && !dim}
      <div class="minfo">
        <span class="mtitle">{m.title}</span>
        <span class="muted small">{movieMeta(m)}</span>
        {#if m.mediaId && game.config.source === 'tmdb'}<span class="chip chip-green">In your library</span>{/if}
      </div>
    {/if}
  </div>
{/snippet}

<div class="head">
  <div class="titles">
    <h2 id="picker-title">{heading}</h2>
    <span class="muted">Turn {turnNo} of {game.players.length} · spinning {sourceLabel(game)} · {game.poolSize} movies</span>
  </div>
  {#if secsLeft !== null}
    <span class="pill red tabular" role="timer" aria-live="off"><Icon name="clock" size={14} />0:{String(secsLeft).padStart(2, '0')} left</span>
  {/if}
  <span class="pill green">{r.spinsLeft > 0 ? `${r.spinsLeft} ${r.spinsLeft === 1 ? 'spin' : 'spins'} left` : 'No spins left'}</span>
</div>

<TurnRail {game} {me} />

<div class="machine">
  <div class="col">
    <span class="lbl">GENRE</span>
    <Reel label="Genre reel" around={genreAround} strip={game.genres} seq={r.spinSeq} animate={fresh} stopAfter={800} tileH={84} height={300} held={r.held[0]} ring={r.held[0] ? 'var(--red)' : undefined} tile={word} bind:spinning={spin0} />
    <button class="hold" class:on={r.held[0]} aria-pressed={r.held[0]} disabled={!mine || !spun || busy || r.spinsLeft === 0} onclick={() => hold(0)}>
      <Icon name="lock" size={14} />{r.held[0] ? `Held: ${r.genre}` : 'Hold genre'}
    </button>
  </div>
  <div class="col">
    <span class="lbl">DECADE</span>
    <Reel label="Decade reel" around={decadeAround} strip={game.decades} seq={r.spinSeq} animate={fresh} stopAfter={1350} tileH={84} height={300} held={r.held[1]} ring={r.held[1] ? 'var(--red)' : undefined} tile={word} bind:spinning={spin1} />
    <button class="hold" class:on={r.held[1]} aria-pressed={r.held[1]} disabled={!mine || !spun || busy || r.spinsLeft === 0} onclick={() => hold(1)}>
      <Icon name="lock" size={14} />{r.held[1] ? `Held: ${r.decade}` : 'Hold decade'}
    </button>
  </div>
  <div class="col wide">
    <span class="lbl">MOVIE</span>
    <Reel label="Movie reel" around={movieAround} strip={game.strip} seq={r.spinSeq} animate={fresh} stopAfter={1900} tileH={200} height={300} tile={movieTile} bind:spinning={spin2} />
    <span class="muted small hint" aria-live="polite">{hint}</span>
  </div>
  <div class="payline" aria-hidden="true"></div>
</div>

<div class="foot">
  <div class="fin">
    <span class="muted small">Finalists so far</span>
    <ul>
      {#each game.players as p (p.sessionId)}
        {@const f = game.finalists.find((x) => x.player.sessionId === p.sessionId)}
        <li>
          <div class="fposter" class:empty={!f} class:mine={!f && p.sessionId === current?.sessionId}>
            {#if f}<PosterTile movie={f.movie} small showTitle={false} />{/if}
          </div>
          <span class="ftxt">
            <span class="ftitle" class:faint={!f}>{f ? f.movie.title : p.sessionId === current?.sessionId ? 'Spinning…' : 'Waiting'}</span>
            <span class="faint small">{p.sessionId === me ? 'You' : p.name}</span>
          </span>
        </li>
      {/each}
    </ul>
  </div>
  <div class="actions">
    {#if isHost && !mine && current}
      <button class="btn" onclick={() => room.pickerDo('skip')} title="End {current.name}'s turn without a pick">Skip turn</button>
    {/if}
    {#if mine}
      <button class="btn btn-lg" onclick={() => room.pickerDo('spin')} disabled={busy || r.spinsLeft === 0}>
        <Icon name="refresh" size={16} />{!spun ? 'Spin' : r.spinsLeft > 0 ? 'Respin' : 'No respins left'}
      </button>
      <button class="btn btn-primary btn-lg" onclick={() => room.pickerDo('lock')} disabled={busy || !spun}>Lock it in</button>
    {:else if current}
      <span class="muted">Watching {current.name} spin…</span>
    {/if}
  </div>
</div>

<style>
  .head { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
  .titles { display: flex; flex-direction: column; gap: 4px; flex: 1 1 280px; }
  h2 { font-size: 26px; }
  .pill { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border-radius: 999px; font-weight: 600; font-size: 13px; }
  .pill.red { background: var(--red-soft); color: var(--red-text); }
  .pill.green { background: var(--green-soft); color: var(--green-text); }
  .small { font-size: 13px; }
  .machine { position: relative; display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1.5fr); gap: 14px; padding: 16px; border-radius: 16px; background: #0f0f10; border: 1px solid var(--line); }
  .col { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .lbl { font-size: 11px; font-weight: 600; letter-spacing: 0.08em; color: var(--faint); height: 16px; }
  .payline { position: absolute; left: 6px; right: 6px; top: 192px; border-top: 2px dashed rgba(196, 43, 43, 0.55); pointer-events: none; }
  .payline::before, .payline::after { content: ''; position: absolute; top: -10px; border-top: 9px solid transparent; border-bottom: 9px solid transparent; }
  .payline::before { left: -7px; border-left: 12px solid var(--red); }
  .payline::after { right: -7px; border-right: 12px solid var(--red); }
  .word { height: 100%; display: flex; align-items: center; justify-content: center; gap: 8px; background: var(--surface-2); font-family: var(--display); font-size: 20px; font-weight: 700; text-align: center; padding: 0 6px; }
  .word.dim { background: #141415; }
  .word.xmas { background: var(--red); color: #fff; }
  .mtile { height: 100%; display: flex; gap: 14px; }
  .mposter { width: 133px; flex: none; border-radius: 8px; }
  .minfo { display: flex; flex-direction: column; justify-content: center; gap: 6px; min-width: 0; }
  .mtitle { font-family: var(--display); font-size: 20px; font-weight: 600; line-height: 1.15; }
  .hold { height: 40px; border-radius: 10px; border: 1px solid var(--line-2); background: var(--surface-2); color: var(--text-2); display: inline-flex; align-items: center; justify-content: center; gap: 6px; font-weight: 500; white-space: nowrap; overflow: hidden; }
  .hold.on { background: var(--red-soft); border-color: var(--red); color: var(--red-text); }
  .hint { min-height: 40px; line-height: 1.4; }
  .foot { display: flex; align-items: flex-end; gap: 16px; padding-top: 16px; border-top: 1px solid var(--line); flex-wrap: wrap; }
  .fin { flex: 1 1 400px; display: flex; flex-direction: column; gap: 8px; min-width: 0; }
  .fin ul { margin: 0; padding: 0; list-style: none; display: flex; gap: 10px; overflow-x: auto; }
  .fin li { display: flex; align-items: center; gap: 8px; width: 136px; flex: none; }
  .fposter { width: 40px; height: 56px; flex: none; border-radius: 6px; overflow: hidden; }
  .fposter.empty { border: 1px dashed var(--line-3); }
  .fposter.mine { border-color: var(--red); }
  .ftxt { display: flex; flex-direction: column; min-width: 0; }
  .ftitle { font-size: 13px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .actions { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
  @media (max-width: 720px) {
    .machine { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) minmax(0, 1.3fr); gap: 8px; padding: 10px; }
    .word { font-size: 12px; padding: 0 2px; }
    .word :global(svg) { display: none; }
    .mtile { flex-direction: column; }
    .mposter { width: 100%; flex: 1; }
    .minfo { display: none; }
    .payline { top: 186px; }
    .hold { font-size: 12px; }
  }
</style>
