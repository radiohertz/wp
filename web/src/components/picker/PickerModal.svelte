<script lang="ts">
  import Icon from '../Icon.svelte';
  import { room } from '../../lib/room.svelte';
  import PickerFinal from './PickerFinal.svelte';
  import PickerResult from './PickerResult.svelte';
  import PickerSetup from './PickerSetup.svelte';
  import PickerTurn from './PickerTurn.svelte';

  // The slot machine overlay: setup for the host, then turns, the final
  // round and the result for everyone.
  const p = $derived(room.picker);
  const g = $derived(p?.game ?? null);
  const isHost = $derived(!!g && g.host.sessionId === room.me?.sessionId);

  // Once the final reel has landed (or we joined after it did), show the pick.
  let landedSeq = $state(-1);
  const view = $derived.by(() => {
    if (!g) return 'setup';
    if (g.phase === 'turns') return 'turns';
    if (g.phase === 'done' && g.winner >= 0 && landedSeq === g.finalSeq) return 'result';
    if (g.phase === 'done' && g.winner < 0) return 'empty';
    return 'final';
  });

  function hide() {
    if (g) room.pickerHidden = true;
    else room.pickerSetup = false;
  }

  function end() {
    if (confirm('End the slot machine for everyone?')) room.pickerDo('close');
  }

  let dialog: HTMLDivElement | undefined = $state();
  $effect(() => {
    dialog?.focus();
  });
</script>

<div class="backdrop">
  <div
    class="dialog"
    role="dialog"
    aria-modal="true"
    aria-labelledby="picker-title"
    tabindex="-1"
    bind:this={dialog}
    onkeydown={(e) => e.key === 'Escape' && hide()}
  >
    <div class="tools">
      {#if g && isHost && view !== 'result'}
        <button class="end" onclick={end}>End game</button>
      {/if}
      <button class="icon-btn" aria-label={g ? 'Hide the slot machine' : 'Close'} title={g ? 'Hide (the game goes on)' : 'Close'} onclick={hide}><Icon name="close" size={18} /></button>
    </div>

    {#if view === 'setup'}
      <PickerSetup />
    {:else if view === 'turns' && g}
      <PickerTurn game={g} />
    {:else if view === 'final' && g}
      <PickerFinal game={g} onlanded={() => (landedSeq = g.finalSeq)} />
    {:else if view === 'result' && g && p}
      <PickerResult game={g} autoplay={p.autoplay} />
    {:else}
      <h2 id="picker-title">Nobody locked anything in</h2>
      <p class="muted">Every turn was skipped, so there's nothing for the final round.</p>
      {#if isHost}<div><button class="btn" onclick={() => room.pickerDo('close')}>Close the slot machine</button></div>{/if}
    {/if}
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; z-index: 40; background: rgba(0, 0, 0, 0.6); display: flex; align-items: flex-start; justify-content: center; padding: 32px 16px; overflow-y: auto; }
  .dialog { position: relative; width: min(980px, 100%); box-sizing: border-box; padding: 28px 32px; border-radius: 18px; background: var(--surface); border: 1px solid var(--line-2); box-shadow: 0 30px 80px rgba(0, 0, 0, 0.6); display: flex; flex-direction: column; gap: 20px; outline: none; overflow: hidden; }
  .tools { position: absolute; top: 20px; right: 20px; z-index: 2; display: flex; align-items: center; gap: 4px; }
  .end { border: 0; background: transparent; color: var(--muted); font-size: 13px; padding: 8px; }
  .end:hover { color: var(--red-text); }
  p { margin: 0; }
  /* Keep headers clear of the close button. */
  .dialog :global(.head) { padding-right: 140px; }
  @media (max-width: 720px) {
    .backdrop { padding: 0; }
    .dialog { min-height: 100vh; border-radius: 0; padding: 20px 16px; }
    .tools { top: 12px; right: 8px; }
    .dialog :global(.head) { padding-right: 100px; }
  }
</style>
