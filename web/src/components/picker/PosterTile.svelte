<script lang="ts">
  import type { Candidate } from '../../lib/messages';
  import { posterColor } from './util';

  // A poster, or a coloured card with the title when there's no artwork.
  let { movie, small = false, showTitle = true }: { movie: Candidate | null; small?: boolean; showTitle?: boolean } = $props();
  let broken = $state(false);
  $effect(() => {
    movie?.poster;
    broken = false;
  });
</script>

<div class="poster" class:small style:background={movie ? posterColor(movie.key) : 'var(--surface-2)'}>
  {#if movie?.poster && !broken}
    <img src={movie.poster} alt="" loading="lazy" onerror={() => (broken = true)} />
  {:else if movie && showTitle}
    <span class="name">{movie.title}</span>
  {/if}
</div>

<style>
  .poster { position: relative; width: 100%; height: 100%; border-radius: inherit; overflow: hidden; display: flex; align-items: flex-end; border: 1px solid rgba(255, 255, 255, 0.08); box-sizing: border-box; }
  img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .name { padding: 10px; font-family: var(--display); font-weight: 700; font-size: 15px; line-height: 1.1; }
  .small .name { padding: 6px; font-size: 11px; }
</style>
