<script lang="ts" generics="T">
  import { untrack, type Snippet } from 'svelte';

  // One slot-machine reel. It shows `around` (the item above, the result, the
  // item below) and, when `seq` goes up while `animate` is on, spins through
  // `strip` for `stopAfter` ms before landing on the result.
  let {
    around,
    strip,
    seq,
    animate,
    stopAfter,
    tileH,
    gap = 12,
    height,
    held = false,
    ring = 'var(--line)',
    label,
    tile,
    spinning = $bindable(false),
  }: {
    around: [T, T, T];
    strip: T[];
    seq: number;
    animate: boolean;
    stopAfter: number;
    tileH: number;
    gap?: number;
    height: number;
    held?: boolean;
    ring?: string;
    label: string;
    tile: Snippet<[T, boolean]>;
    spinning?: boolean;
  } = $props();

  const reduce = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
  let landed = $state(false);
  let lastSeq = untrack(() => seq);
  let timer: ReturnType<typeof setTimeout> | undefined;

  $effect(() => {
    const s = seq;
    untrack(() => {
      if (s === lastSeq) return;
      lastSeq = s;
      if (!animate || held || reduce) return;
      clearTimeout(timer);
      spinning = true;
      landed = false;
      timer = setTimeout(() => {
        spinning = false;
        landed = true;
      }, stopAfter);
    });
  });
  $effect(() => () => clearTimeout(timer));

  const step = $derived(tileH + gap);
  // The middle tile sits in the centre of the window.
  const offset = $derived((height - tileH) / 2 - step);
  const loop = $derived(strip.length ? [...strip, ...strip] : []);
</script>

<div class="window" class:held style:height="{height}px" style:border-color={ring} role="group" aria-label={label} aria-busy={spinning}>
  {#if spinning && loop.length}
    <div class="strip spin" style:--dur="{Math.max(0.35, strip.length * 0.05)}s">
      {#each loop as item, i (i)}
        <div class="cell" style:height="{tileH}px" style:margin-bottom="{gap}px">{@render tile(item, true)}</div>
      {/each}
    </div>
  {:else}
    <div class="strip" class:land={landed} style:--t="{offset}px" style:--step="{step}px" style:transform="translateY({offset}px)">
      {#each around as item, i (i)}
        <div class="cell" class:dim={i !== 1} style:height="{tileH}px" style:margin-bottom="{gap}px" aria-hidden={i !== 1}>
          {@render tile(item, i !== 1)}
        </div>
      {/each}
    </div>
  {/if}
  <div class="fade top" aria-hidden="true"></div>
  <div class="fade bottom" aria-hidden="true"></div>
  {#if held}<span class="held-tag">HELD</span>{/if}
</div>

<style>
  .window { position: relative; overflow: hidden; border-radius: 12px; background: var(--bg); border: 2px solid; }
  .strip { padding: 0 8px; }
  .cell { overflow: hidden; border-radius: 10px; }
  .cell.dim { opacity: 0.4; }
  .spin { animation: reelspin var(--dur) linear infinite; filter: blur(1.5px); }
  .land { animation: land 0.45s cubic-bezier(0.2, 0.8, 0.3, 1.2); }
  @keyframes reelspin { from { transform: translateY(0); } to { transform: translateY(-50%); } }
  @keyframes land {
    from { transform: translateY(calc(var(--t) - var(--step) * 2)); }
    70% { transform: translateY(calc(var(--t) + 10px)); }
    to { transform: translateY(var(--t)); }
  }
  .fade { position: absolute; left: 0; right: 0; height: 22%; pointer-events: none; }
  .fade.top { top: 0; background: linear-gradient(var(--bg), transparent); }
  .fade.bottom { bottom: 0; background: linear-gradient(transparent, var(--bg)); }
  .held-tag { position: absolute; top: 8px; right: 8px; padding: 2px 7px; border-radius: 5px; background: var(--red); color: #fff; font-size: 11px; font-weight: 700; letter-spacing: 0.04em; }
</style>
