<script lang="ts">
  import type { Candidate, PickerGame } from '../../lib/messages';
  import { avatarColor } from '../../lib/format';
  import { room } from '../../lib/room.svelte';
  import PosterTile from './PosterTile.svelte';
  import Reel from './Reel.svelte';
  import { initials, isFresh, movieMeta } from './util';

  // The final round: one reel through the finalists. `onlanded` fires once
  // the reel has stopped on the winner.
  let { game, onlanded }: { game: PickerGame; onlanded: () => void } = $props();

  const me = $derived(room.me?.sessionId ?? 0);
  const isHost = $derived(game.host.sessionId === me);
  const n = $derived(game.finalists.length);
  const done = $derived(game.winner >= 0);
  const at = $derived(done ? game.winner : 0);
  const movies = $derived(game.finalists.map((f) => f.movie));
  const around = $derived<[Candidate, Candidate, Candidate]>([movies[(at - 1 + n) % n], movies[at], movies[(at + 1) % n]]);
  const fresh = $derived(isFresh(game.finalAt, room.clock.serverNow(), 2000));
  const strip = $derived(Array.from({ length: Math.max(3, Math.ceil(12 / Math.max(n, 1))) }, () => movies).flat());

  const reduce = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
  let spinning = $state(false);
  let started = false;
  $effect(() => {
    if (spinning) started = true;
    else if (done && (started || !fresh || reduce)) {
      const t = setTimeout(onlanded, started ? 1400 : 0);
      return () => clearTimeout(t);
    }
  });
</script>

{#snippet tile(m: Candidate, dim: boolean)}
  <div class="ftile">
    <PosterTile movie={m} showTitle={false} />
    {#if !dim}
      <div class="cap">
        <span class="t">{m.title}</span>
        <span class="small">{movieMeta(m)}</span>
      </div>
    {/if}
  </div>
{/snippet}

<div class="head">
  <div class="titles">
    <h2 id="picker-title">Final round</h2>
    <span class="muted">Everyone has had a turn. One spin picks 1 of {n}.</span>
  </div>
  <span class="badge tabular">1 OF {n}</span>
</div>

<div class="body">
  <div class="reelbox">
    <Reel label="Final reel" {around} {strip} seq={game.finalSeq} animate={fresh} stopAfter={2400} tileH={240} gap={16} height={440} ring={done && !spinning ? 'var(--green-dot)' : undefined} {tile} bind:spinning />
    <div class="arrow l" aria-hidden="true"></div>
    <div class="arrow r" aria-hidden="true"></div>
  </div>
  <div class="list">
    <h3>The finalists</h3>
    <ol>
      {#each game.finalists as f, i (f.movie.key)}
        {@const win = done && !spinning && i === game.winner}
        <li class:win>
          <div class="p"><PosterTile movie={f.movie} small showTitle={false} /></div>
          <div class="txt">
            <span class="t">{f.movie.title}</span>
            <span class="muted small">{movieMeta(f.movie)}</span>
          </div>
          <span class="who"><span class="av" style:background={avatarColor(f.player.sessionId)}>{initials(f.player.name)}</span>{f.player.sessionId === me ? 'You' : f.player.name}</span>
          {#if win}<span class="chip chip-brand">Winner</span>{/if}
        </li>
      {/each}
    </ol>
    <p class="muted small">Every finalist has the same odds. The host spins, and everyone sees the same reel.</p>
  </div>
</div>

<div class="foot">
  <span class="muted" aria-live="polite">{spinning ? 'Everyone is watching the same reel…' : done ? `${movies[game.winner].title} wins!` : isHost ? 'Spin when everyone is ready.' : `Waiting for ${game.host.name} to spin.`}</span>
  {#if isHost && !done}
    <button class="btn btn-lg spin" onclick={() => room.pickerDo('final')}>Spin the final reel</button>
  {/if}
</div>

<style>
  .head { display: flex; align-items: center; gap: 12px; }
  .titles { display: flex; flex-direction: column; gap: 4px; flex: 1; }
  h2 { font-size: 26px; }
  h3 { font-size: 16px; }
  .badge { padding: 8px 14px; border-radius: 999px; background: var(--red); color: #fff; font-weight: 700; letter-spacing: 0.04em; }
  .small { font-size: 13px; }
  .body { display: flex; gap: 28px; align-items: flex-start; flex-wrap: wrap; }
  .reelbox { position: relative; flex: 0 1 400px; min-width: 260px; padding: 16px; border-radius: 16px; background: #0f0f10; border: 1px solid var(--line); }
  .arrow { position: absolute; top: 228px; border-top: 10px solid transparent; border-bottom: 10px solid transparent; }
  .arrow.l { left: -1px; border-left: 14px solid var(--red); }
  .arrow.r { right: -1px; border-right: 14px solid var(--red); }
  .ftile { position: relative; height: 100%; border-radius: 10px; overflow: hidden; }
  .cap { position: absolute; inset: auto 0 0 0; padding: 40px 16px 14px; background: linear-gradient(transparent, rgba(0, 0, 0, 0.85)); display: flex; flex-direction: column; gap: 4px; }
  .cap .t { font-family: var(--display); font-size: 26px; font-weight: 700; line-height: 1.05; }
  .list { flex: 1 1 360px; display: flex; flex-direction: column; gap: 12px; min-width: 0; }
  ol { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 8px; }
  li { display: flex; align-items: center; gap: 14px; padding: 10px 12px; border-radius: 12px; background: var(--surface-2); border: 1px solid var(--line); }
  li.win { background: var(--green-soft); border-color: var(--green); }
  .p { width: 48px; height: 68px; flex: none; border-radius: 6px; overflow: hidden; }
  .txt { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; }
  .txt .t { font-weight: 600; font-size: 15px; }
  .who { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; color: var(--text-2); white-space: nowrap; }
  .av { width: 26px; height: 26px; border-radius: 50%; color: var(--bg); font-size: 10px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; }
  p { margin: 0; line-height: 1.5; }
  .foot { display: flex; align-items: center; gap: 12px; padding-top: 16px; border-top: 1px solid var(--line); }
  .foot > span { flex: 1; }
  .spin { background: var(--red); border-color: var(--red); color: #fff; font-weight: 600; }
  .spin:hover:not(:disabled) { background: #d63a3a; }
</style>
