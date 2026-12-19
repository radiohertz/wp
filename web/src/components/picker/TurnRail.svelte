<script lang="ts">
  import Icon from '../Icon.svelte';
  import type { PickerGame } from '../../lib/messages';
  import { avatarColor } from '../../lib/format';
  import { initials } from './util';

  let { game, me }: { game: PickerGame; me: number } = $props();

  const rows = $derived(
    game.players.map((p, i) => {
      const fin = game.finalists.find((f) => f.player.sessionId === p.sessionId);
      const now = i === game.turn;
      let state = 'Waiting';
      if (fin) state = `Locked in ${fin.movie.title}`;
      else if (now) state = 'Spinning now';
      else if (i < game.turn || game.turn < 0) state = p.present ? 'Skipped' : 'Left';
      else if (!p.present) state = 'Away';
      else if (i === game.turn + 1) state = 'Up next';
      return { ...p, now, done: !!fin, state, you: p.sessionId === me };
    }),
  );
</script>

<ol class="rail" aria-label="Turn order">
  {#each rows as p (p.sessionId)}
    <li class:now={p.now} aria-current={p.now ? 'step' : undefined}>
      <span class="av" style:background={avatarColor(p.sessionId)}>{initials(p.name)}</span>
      <span class="txt">
        <span class="nm">{p.you ? 'You' : p.name}</span>
        <span class="st" class:ok={p.now} class:done={p.done}>{p.state}</span>
      </span>
    </li>
  {/each}
  <li class="final"><Icon name="flag" size={14} />Final · 1 of {Math.max(game.finalists.length, game.players.length)}</li>
</ol>

<style>
  .rail { margin: 0; padding: 0; list-style: none; display: flex; gap: 8px; overflow-x: auto; }
  li { flex: 1 1 0; min-width: 140px; display: flex; align-items: center; gap: 10px; padding: 8px 10px; border-radius: 12px; background: var(--surface-2); border: 1px solid var(--line); }
  li.now { background: var(--green-soft); border-color: var(--green); }
  .av { width: 30px; height: 30px; flex: none; border-radius: 50%; color: var(--bg); font-size: 11px; font-weight: 700; display: inline-flex; align-items: center; justify-content: center; }
  .txt { display: flex; flex-direction: column; min-width: 0; }
  .nm { font-weight: 600; font-size: 13px; }
  .st { font-size: 12px; color: var(--faint); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .st.ok { color: var(--green-text); }
  .st.done { color: var(--text-2); }
  .final { flex: 0 0 auto; min-width: 0; gap: 8px; border-style: dashed; border-color: var(--line-3); background: transparent; color: var(--muted); font-size: 13px; white-space: nowrap; }
</style>
