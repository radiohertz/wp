<script lang="ts">
  import Icon from './Icon.svelte';
</script>

<div class="logo">
  <span class="mark"><Icon name="film" size={18} stroke={2.2} /></span>
  <span class="word">Watch Party</span>
</div>

<style>
  .logo { display: flex; align-items: center; gap: 10px; }
  .mark { width: 32px; height: 32px; border-radius: 8px; background: var(--red); color: #fff; display: flex; align-items: center; justify-content: center; }
  .word { font-family: var(--display); font-weight: 600; font-size: 18px; white-space: nowrap; }
</style>
