<script lang="ts">
  import Icon from '../Icon.svelte';
  import type { ChristmasMode, PickerConfig, PickerList } from '../../lib/messages';
  import { avatarColor } from '../../lib/format';
  import { room } from '../../lib/room.svelte';
  import { initials, LISTS } from './util';

  const SAVED = 'wp_picker_setup';
  const saved: Partial<PickerConfig> = (() => {
    try {
      return JSON.parse(localStorage.getItem(SAVED) ?? '{}');
    } catch {
      return {};
    }
  })();

  const tmdbOn = $derived(!!room.me?.tmdb);
  let source = $state<'library' | 'tmdb'>(saved.source === 'tmdb' ? 'tmdb' : 'library');
  let list = $state<PickerList>(saved.list ?? 'trending');
  let christmas = $state<ChristmasMode>(saved.christmas ?? 'off');
  let respins = $state(saved.respins ?? 1);
  let turnSecs = $state<0 | 30 | 60>(saved.turnSecs ?? 30);
  let lateJoiners = $state(saved.lateJoiners ?? true);
  let order = $state<number[]>([]);
  let starting = $state(false);

  // Keep the order in step with who's here: newcomers go last.
  const people = $derived(room.people);
  const ordered = $derived.by(() => {
    const ids = people.map((p) => p.sessionId);
    const known = order.filter((id) => ids.includes(id));
    return [...known, ...ids.filter((id) => !known.includes(id))].map((id) => people.find((p) => p.sessionId === id)!);
  });

  function shuffle() {
    const ids = ordered.map((p) => p.sessionId);
    for (let i = ids.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [ids[i], ids[j]] = [ids[j], ids[i]];
    }
    order = ids;
  }

  function start() {
    const cfg: PickerConfig = {
      source: tmdbOn ? source : 'library',
      list: source === 'tmdb' ? list : undefined,
      christmas,
      respins,
      turnSecs,
      lateJoiners,
      order: ordered.map((p) => p.sessionId),
    };
    localStorage.setItem(SAVED, JSON.stringify({ source, list, christmas, respins, turnSecs, lateJoiners }));
    starting = true;
    room.pickerStart(cfg);
    setTimeout(() => (starting = false), 8000); // the server answers with the game or an error
  }

  const n = $derived(ordered.length);
  const xmasHint = $derived(
    christmas === 'off' ? 'No holiday slot on the reels.' : christmas === 'reel' ? 'The genre reel gets a Christmas slot (TMDB’s christmas keyword).' : 'Every reel spins Christmas movies only.',
  );
</script>

<div class="head">
  <div class="titles">
    <h2 id="picker-title">Movie slot machine</h2>
    <span class="muted">Everyone in the room takes a turn at the reels. Each turn adds one movie to the final round, and one last spin picks the winner.</span>
  </div>
</div>

<div class="grid">
  <section class="col" aria-labelledby="src-h">
    <h3 id="src-h">Spin from</h3>
    <div class="sources" role="radiogroup" aria-labelledby="src-h">
      <button class="src" role="radio" aria-checked={source === 'library'} onclick={() => (source = 'library')}>
        <span class="dot" aria-hidden="true"></span>
        <span><strong>Your library</strong><span class="muted">Posters, genres and ratings from TMDB. Whatever wins plays right away.</span></span>
      </button>
      <button class="src" role="radio" aria-checked={source === 'tmdb'} disabled={!tmdbOn} onclick={() => (source = 'tmdb')}>
        <span class="dot" aria-hidden="true"></span>
        <span><strong>A TMDB list</strong><span class="muted">{tmdbOn ? 'Spin through what the rest of the world is watching.' : 'Set a TMDB key on the server to use TMDB lists.'}</span></span>
      </button>
    </div>
    {#if source === 'tmdb' && tmdbOn}
      <div class="box">
        <span class="muted small">TMDB list</span>
        <div class="chips">
          {#each LISTS as l (l.id)}
            <button class="pick" aria-pressed={list === l.id} onclick={() => (list = l.id)}>{l.label}</button>
          {/each}
        </div>
        <span class="muted small">Movies that are also in your library can be played straight away. The rest are shown but can't be played.</span>
      </div>
    {/if}
  </section>

  <div class="col">
    <section aria-labelledby="order-h">
      <div class="row">
        <h3 id="order-h">Turn order</h3>
        <button class="btn btn-sm" onclick={shuffle}><Icon name="shuffle" size={14} />Shuffle</button>
      </div>
      <ol class="players">
        {#each ordered as p, i (p.sessionId)}
          <li>
            <span class="faint tabular n">{i + 1}</span>
            <span class="av" style:background={avatarColor(p.sessionId)}>{initials(p.name)}</span>
            <span class="nm">{p.sessionId === room.me?.sessionId ? `${p.name} (you)` : p.name}</span>
            {#if p.role === 'admin'}<span class="faint small">Host</span>{/if}
          </li>
        {/each}
      </ol>
      <label class="toggle-row">
        <button class="toggle" role="switch" aria-checked={lateJoiners} aria-label="People who join mid-game get a turn" onclick={() => (lateJoiners = !lateJoiners)}></button>
        People who join mid-game get a turn
      </label>
    </section>

    <section class="rules" aria-labelledby="rules-h">
      <h3 id="rules-h">Rules</h3>
      <div class="rule">
        <span id="respins-l">Respins per turn</span>
        <div class="seg" role="group" aria-labelledby="respins-l">
          {#each [0, 1, 2] as v}<button aria-pressed={respins === v} onclick={() => (respins = v)}>{v}</button>{/each}
        </div>
      </div>
      <div class="rule">
        <span id="timer-l">Turn timer</span>
        <div class="seg" role="group" aria-labelledby="timer-l">
          {#each [[0, 'Off'], [30, '30s'], [60, '60s']] as [v, l]}<button aria-pressed={turnSecs === v} onclick={() => (turnSecs = v as 0 | 30 | 60)}>{l}</button>{/each}
        </div>
      </div>
      <div class="rule">
        <span id="xmas-l" class="xl"><Icon name="snowflake" size={16} />Christmas</span>
        <div class="seg xmas" role="group" aria-labelledby="xmas-l">
          {#each [['off', 'Off'], ['reel', 'On the reel'], ['only', 'Only Christmas']] as [v, l]}<button aria-pressed={christmas === v} onclick={() => (christmas = v as ChristmasMode)}>{l}</button>{/each}
        </div>
      </div>
      <span class="muted small">{xmasHint}</span>
      {#if turnSecs}<span class="muted small">When the timer runs out, the reels spin for that person and the result is locked in.</span>{/if}
    </section>
  </div>
</div>

<div class="foot">
  <span class="muted">{n} {n === 1 ? 'player' : 'players'} → the final spin picks 1 of {n}</span>
  <button class="btn btn-primary btn-lg" onclick={start} disabled={starting || n === 0}>{starting ? 'Getting movies…' : 'Start the round'}</button>
</div>

<style>
  .head { display: flex; }
  .titles { display: flex; flex-direction: column; gap: 6px; max-width: 640px; }
  .titles .muted { line-height: 1.5; }
  h2 { font-size: 26px; }
  h3 { font-size: 16px; }
  .small { font-size: 12px; line-height: 1.45; }
  .grid { display: grid; grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr); gap: 28px; }
  .col { display: flex; flex-direction: column; gap: 20px; min-width: 0; }
  section { display: flex; flex-direction: column; gap: 10px; }
  .sources { display: flex; flex-direction: column; gap: 10px; }
  .src { text-align: left; padding: 16px; border-radius: 14px; border: 2px solid var(--line-2); background: var(--surface-2); display: flex; gap: 14px; align-items: flex-start; }
  .src > span:last-child { display: flex; flex-direction: column; gap: 4px; line-height: 1.45; }
  .src[aria-checked='true'] { border-color: var(--green-dot); background: var(--green-soft); }
  .dot { width: 18px; height: 18px; flex: none; margin-top: 2px; border-radius: 50%; border: 2px solid var(--line-3); box-sizing: border-box; }
  .src[aria-checked='true'] .dot { border-color: var(--green-dot); background: radial-gradient(var(--green-dot) 40%, transparent 45%); }
  .box { display: flex; flex-direction: column; gap: 10px; padding: 14px 16px; border-radius: 12px; background: var(--surface-2); }
  .chips { display: flex; gap: 8px; flex-wrap: wrap; }
  .pick { height: 34px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--line-2); background: var(--surface); color: var(--text-2); font-weight: 500; }
  .pick[aria-pressed='true'] { background: var(--text); color: var(--bg); border-color: var(--text); }
  .row { display: flex; align-items: center; justify-content: space-between; }
  .players { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 6px; }
  .players li { display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 10px; background: var(--surface-2); }
  .n { width: 18px; }
  .av { width: 28px; height: 28px; border-radius: 50%; color: var(--bg); font-size: 10px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; }
  .nm { flex: 1; }
  .toggle-row { display: flex; align-items: center; gap: 10px; font-size: 13px; color: var(--text-2); }
  .rule { display: flex; align-items: center; gap: 12px; }
  .rule > span { flex: 1; }
  .xl { display: inline-flex; align-items: center; gap: 6px; }
  .xl :global(svg) { color: var(--red-text); }
  .seg { display: inline-flex; border: 1px solid var(--line-2); border-radius: 10px; overflow: hidden; }
  .seg button { min-width: 44px; height: 34px; padding: 0 12px; border: 0; background: var(--surface-2); color: var(--text-2); font-weight: 500; white-space: nowrap; }
  .seg button[aria-pressed='true'] { background: var(--text); color: var(--bg); }
  .seg.xmas button[aria-pressed='true']:not(:first-child) { background: var(--red); color: #fff; }
  .foot { display: flex; align-items: center; gap: 12px; padding-top: 16px; border-top: 1px solid var(--line); flex-wrap: wrap; }
  .foot > span { flex: 1; }
  @media (max-width: 720px) {
    .grid { grid-template-columns: 1fr; }
    .rule { flex-wrap: wrap; }
    .seg.xmas { width: 100%; }
    .seg.xmas button { flex: 1; padding: 0 6px; }
  }
</style>
