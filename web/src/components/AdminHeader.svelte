<script lang="ts">
  import type { Snippet } from 'svelte';
  import { link, router } from '../lib/router.svelte';
  import { signOut } from '../lib/session';
  import Icon from './Icon.svelte';

  let { children }: { children?: Snippet } = $props();
  const tabs = [
    { href: '/admin/library', label: 'Library' },
    { href: '/admin/links', label: 'Share links' },
    { href: '/admin/settings', label: 'Settings' },
  ];
</script>

<header>
  <a href="/" use:link class="back"><Icon name="back" size={18} />Back to room</a>
  <nav aria-label="Admin">
    {#each tabs as t}
      <a href={t.href} use:link aria-current={router.path === t.href ? 'page' : undefined}>{t.label}</a>
    {/each}
  </nav>
  <span class="spacer"></span>
  {@render children?.()}
  <button class="signout" onclick={signOut}>Sign out</button>
</header>

<style>
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 16px; padding: 12px 24px; border-bottom: 1px solid var(--line); }
  .back { display: flex; align-items: center; gap: 8px; color: var(--text-2); text-decoration: none; height: 40px; }
  .back:hover { color: var(--text); }
  nav { display: flex; gap: 4px; padding: 4px; border-radius: var(--radius); background: var(--surface); }
  nav a { padding: 8px 14px; border-radius: 8px; color: var(--muted); text-decoration: none; font-weight: 500; }
  nav a:hover { color: var(--text); }
  nav a[aria-current='page'] { background: var(--raised); color: var(--text); }
  .spacer { flex: 1; }
  .signout { border: 0; background: transparent; color: var(--muted); font-size: 13px; padding: 8px 4px; }
  .signout:hover { color: var(--text); }
</style>
