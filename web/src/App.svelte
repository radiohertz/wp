<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from './components/Icon.svelte';
  import Logo from './components/Logo.svelte';
  import { api } from './lib/api';
  import type { Me } from './lib/messages';
  import { room } from './lib/room.svelte';
  import { link, router } from './lib/router.svelte';
  import { toast } from './lib/toast.svelte';
  import Join from './routes/Join.svelte';
  import Library from './routes/Library.svelte';
  import Links from './routes/Links.svelte';
  import Login from './routes/Login.svelte';
  import Room from './routes/Room.svelte';
  import Settings from './routes/Settings.svelte';

  let me = $state<Me | null>(null);
  let checked = $state(false);

  async function loadMe() {
    try {
      me = await api.get<Me>('/api/me');
    } catch {
      me = null;
    }
    checked = true;
    if (me && !room.me) room.connect(me);
  }

  onMount(loadMe);

  function onJoined(m: Me) {
    me = m;
    room.connect(m);
    router.go('/', true);
  }

  const joinToken = $derived(router.path.startsWith('/join/') ? decodeURIComponent(router.path.slice(6)) : null);
  const adminPage = $derived(router.path.startsWith('/admin/'));

  // Signed-in people opening an invite again just go to the room; guests can't open admin pages.
  $effect(() => {
    if (!checked || !me) return;
    if (joinToken !== null || router.path === '/login') router.go('/', true);
    else if (adminPage && me.role !== 'admin') router.go('/', true);
  });
</script>

{#if room.kicked}
  <div class="center">
    <Logo />
    <div class="card notice">
      <h1>You've left the room</h1>
      <p class="muted">{room.kicked}</p>
    </div>
  </div>
{:else if joinToken !== null && checked && !me}
  <Join token={joinToken} {onJoined} />
{:else if router.path === '/login' && checked && !me}
  <Login onLoggedIn={loadMe} />
{:else if !checked}
  <div class="center"><span class="muted">Loading…</span></div>
{:else if !me}
  <div class="center">
    <Logo />
    <div class="card notice">
      <Icon name="link" size={28} />
      <h1>You need an invite</h1>
      <p class="muted">Ask the host for an invite link to join the watch party.</p>
      <a href="/login" use:link class="faint small">Host? Sign in</a>
    </div>
  </div>
{:else if router.path === '/admin/library'}
  <Library />
{:else if router.path === '/admin/links'}
  <Links />
{:else if router.path === '/admin/settings'}
  <Settings />
{:else}
  <Room />
{/if}

{#if toast.message}
  <div class="toast" role="status">{toast.message}</div>
{/if}

<style>
  .center { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 32px; padding: 24px; }
  .notice { max-width: 420px; padding: 32px; display: flex; flex-direction: column; align-items: center; gap: 12px; text-align: center; }
  .notice h1 { font-size: 24px; }
  .notice p { margin: 0; line-height: 1.5; }
  .small { font-size: 13px; margin-top: 8px; }
</style>
