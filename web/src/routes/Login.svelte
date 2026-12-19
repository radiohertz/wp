<script lang="ts">
  import Logo from '../components/Logo.svelte';
  import { api } from '../lib/api';

  let { onLoggedIn }: { onLoggedIn: () => void } = $props();
  let password = $state('');
  let name = $state(localStorage.getItem('wp_host_name') ?? '');
  let error = $state('');
  let busy = $state(false);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      await api.post('/api/login', { password, name: name.trim() });
      localStorage.setItem('wp_host_name', name.trim());
      onLoggedIn();
    } catch (err: any) {
      error = err.message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="wrap">
  <Logo />
  <form class="card" onsubmit={submit}>
    <h1>Host sign in</h1>
    <div class="field">
      <label for="hostname">Your name</label>
      <input id="hostname" class="input" bind:value={name} maxlength="32" placeholder="Host" autocomplete="nickname" />
      <span class="hint">Shown in chat and on your video tile.</span>
    </div>
    <div class="field">
      <label for="pw">Password</label>
      <!-- svelte-ignore a11y_autofocus -->
      <input id="pw" type="password" class="input" bind:value={password} autocomplete="current-password" required autofocus />
    </div>
    {#if error}<p class="error-text" role="alert">{error}</p>{/if}
    <button class="btn btn-primary btn-lg" disabled={busy || !password}>{busy ? 'Signing in…' : 'Sign in'}</button>
    <p class="hint">Guests join with an invite link from the host instead.</p>
  </form>
</div>

<style>
  .wrap { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 32px; padding: 24px; }
  form { width: 100%; max-width: 380px; padding: 28px; display: flex; flex-direction: column; gap: 18px; }
  h1 { font-size: 24px; }
  p { margin: 0; }
</style>
