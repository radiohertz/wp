<script lang="ts">
  import { onMount } from 'svelte';
  import CallBar from '../components/CallBar.svelte';
  import CameraGrid from '../components/CameraGrid.svelte';
  import ChatPanel from '../components/ChatPanel.svelte';
  import Icon from '../components/Icon.svelte';
  import Logo from '../components/Logo.svelte';
  import Player from '../components/Player.svelte';
  import PickerModal from '../components/picker/PickerModal.svelte';
  import { call } from '../lib/call.svelte';
  import { avatarColor, initial } from '../lib/format';
  import { members } from '../lib/people.svelte';
  import { room } from '../lib/room.svelte';
  import { link } from '../lib/router.svelte';
  import { signOut } from '../lib/session';

  type Tab = 'chat' | 'cameras';
  const saved = localStorage.getItem('wp_sidebar') as Tab | null;
  let tab = $state<Tab>(saved ?? (room.me?.calls ? 'cameras' : 'chat'));
  $effect(() => localStorage.setItem('wp_sidebar', tab));

  // With no movie loaded the cameras take the main area and the sidebar is just chat.
  const hasMovie = $derived(!!room.state.mediaId);
  const chatShowing = $derived(!hasMovie || tab === 'chat');

  function endMovie() {
    if (confirm(`End ${room.state.title || 'the movie'} for everyone?`)) room.endMovie();
  }

  // Unread chat: messages from others that arrived while the chat wasn't showing.
  let seenAt = $state(room.clock.ready ? room.clock.serverNow() : Date.now());
  const chatMsgs = $derived(room.messages.filter((m) => m.kind === 'chat'));
  $effect(() => {
    const last = chatMsgs.at(-1)?.at ?? 0;
    if (chatShowing && last > seenAt) seenAt = last;
  });
  const unread = $derived(chatMsgs.filter((m) => m.at > seenAt && m.sessionId !== room.me?.sessionId).length);

  const list = $derived(members());

  onMount(() => {
    if (room.me?.calls && call.state === 'idle') call.join();
  });

  const watching = $derived(room.people.length);
  const pill = $derived.by(() => {
    if (room.status !== 'open') return { cls: 'bad', text: room.status === 'connecting' ? 'Connecting…' : 'Reconnecting…' };
    if (!room.state.mediaId) return { cls: 'idle', text: `${watching} here` };
    if (room.state.stalled) return { cls: 'warn', text: 'Waiting for someone to catch up' };
    const notSynced = room.people.filter((p) => p.status === 'behind' || p.status === 'buffering').length;
    if (notSynced) return { cls: 'warn', text: `${watching - notSynced} of ${watching} in sync` };
    return { cls: 'ok', text: `In sync · ${watching} watching` };
  });
</script>

<div class="page">
  <header>
    <Logo />
    <div class="divider"></div>
    <div class="now">
      <span class="label">Now playing</span>
      <span class="title">{room.state.title || 'Nothing yet'}</span>
    </div>
    <div class="pill {pill.cls}" role="status"><span class="dot"></span>{pill.text}</div>
    {#if room.isAdmin && hasMovie}
      <button class="btn" onclick={endMovie} title="Stop the movie for everyone"><Icon name="stop" size={14} />End movie</button>
    {/if}
    {#if room.picker && room.pickerHidden}
      <button class="btn slot" onclick={() => (room.pickerHidden = false)}><Icon name="dice" size={16} />Slot machine</button>
    {:else if room.isAdmin && !room.picker}
      <button class="btn" onclick={() => (room.pickerSetup = true)} title="Everyone takes a turn at the reels"><Icon name="dice" size={16} />Pick a movie</button>
    {/if}
    {#if room.isAdmin}
      <a href="/admin/links" use:link class="btn btn-primary"><Icon name="link" size={16} stroke={2.2} />Invite</a>
      <a href="/admin/library" use:link class="icon-btn" aria-label="Library and admin" title="Library and admin"><Icon name="grid" /></a>
    {/if}
    <button class="signout" onclick={signOut}>Sign out</button>
  </header>

  <div class="content">
    <main>
      <!-- Kept mounted while hidden so it's ready the moment a movie loads. -->
      <div class="player" class:hidden={!hasMovie}><Player /></div>
      {#if !hasMovie}
        <div class="empty">
          <Icon name="film" size={20} stroke={1.6} />
          {#if room.isAdmin}
            <span>Pick a movie to start the watch party.</span>
            <a href="/admin/library" use:link class="btn btn-sm btn-primary">Open library</a>
          {:else}
            <span>Waiting for the host to pick a movie…</span>
          {/if}
        </div>
        <CameraGrid variant="stage" />
      {/if}
      <CallBar />
    </main>

    <aside>
      {#if !hasMovie}
        <ChatPanel />
      {:else}
        <div role="tablist" aria-label="Sidebar" class="tabs">
          <button role="tab" aria-selected={tab === 'chat'} onclick={() => (tab = 'chat')}>
            Chat
            {#if unread && tab !== 'chat'}<span class="badge" aria-label="{unread} unread">{unread > 99 ? '99+' : unread}</span>{/if}
          </button>
          <button role="tab" aria-selected={tab === 'cameras'} onclick={() => (tab = 'cameras')}>Cameras · {watching}</button>
        </div>
        {#if tab === 'chat'}
          {#if list.length > 1}
            <button class="mini" onclick={() => (tab = 'cameras')} aria-label="Show camera grid">
              {#each list.slice(0, 8) as m (m.sessionId)}
                <span class="mini-dot" class:speaking={m.speaking} style:background={avatarColor(m.sessionId)} title={m.name}>{initial(m.name)}</span>
              {/each}
              <span class="spacer"></span>
              <span class="faint small">Show cameras</span>
            </button>
          {/if}
          <ChatPanel />
        {:else}
          <CameraGrid {unread} onOpenChat={() => (tab = 'chat')} />
        {/if}
      {/if}
    </aside>
  </div>
</div>

{#if (room.picker && !room.pickerHidden) || (room.pickerSetup && !room.picker)}
  <PickerModal />
{/if}

<style>
  header { display: flex; flex-wrap: wrap; align-items: center; gap: 16px; padding: 12px 24px; border-bottom: 1px solid var(--line); }
  .divider { height: 24px; width: 1px; background: var(--raised); }
  .now { display: flex; flex-direction: column; flex: 1 1 200px; min-width: 0; }
  .label { font-size: 12px; color: var(--muted); }
  .title { font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .pill { display: flex; align-items: center; gap: 8px; padding: 6px 12px; border-radius: 999px; font-size: 13px; font-weight: 500; }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: currentColor; }
  .pill.ok { background: var(--green-soft); color: var(--green-text); }
  .pill.ok .dot { background: var(--green-dot); }
  .pill.warn, .pill.bad { background: var(--red-soft); color: var(--red-text); }
  .pill.idle { background: var(--neutral-chip); color: var(--neutral-chip-text); }
  .content { flex: 1; display: flex; flex-wrap: wrap; gap: 16px; padding: 16px 24px 24px; min-height: 0; }
  main { flex: 999 1 640px; min-width: 0; display: flex; flex-direction: column; gap: 12px; }
  aside {
    flex: 1 1 380px; max-width: 100%; display: flex; flex-direction: column; border-radius: var(--radius-lg);
    background: var(--surface); overflow: hidden; height: calc(100vh - 106px); min-height: 480px; position: sticky; top: 16px;
  }
  .player { display: contents; }
  .player.hidden { display: none; }
  .empty { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 10px 14px; border-radius: var(--radius-lg); background: var(--surface); color: var(--muted); }
  .empty span { flex: 1 1 200px; }
  .slot { border-color: var(--red); color: var(--red-text); }
  .signout { border: 0; background: transparent; color: var(--muted); font-size: 13px; padding: 8px 4px; }
  .signout:hover { color: var(--text); }
  .tabs { display: flex; gap: 4px; padding: 8px; border-bottom: 1px solid var(--line); }
  .tabs button { flex: 1; height: 40px; border-radius: 8px; border: 0; background: transparent; color: var(--muted); font-weight: 500; display: flex; align-items: center; justify-content: center; gap: 8px; }
  .badge { min-width: 20px; height: 20px; padding: 0 6px; border-radius: 999px; background: var(--red); color: #fff; font-size: 11px; font-weight: 600; display: inline-flex; align-items: center; justify-content: center; }
  .mini { display: flex; align-items: center; gap: 8px; padding: 10px 12px; border: 0; border-bottom: 1px solid var(--line); background: transparent; text-align: left; }
  .mini:hover { background: var(--surface-2); }
  .mini-dot { width: 32px; height: 32px; flex: none; border-radius: 50%; color: var(--bg); font-size: 12px; font-weight: 600; display: flex; align-items: center; justify-content: center; }
  .mini-dot.speaking { box-shadow: 0 0 0 2px var(--surface), 0 0 0 4px var(--green-dot); }
  .spacer { flex: 1; }
  .small { font-size: 12px; }
  .tabs button[aria-selected='true'] { background: var(--raised); color: var(--text); }
  @media (max-width: 1040px) {
    aside { height: 560px; position: static; }
  }
  @media (max-width: 600px) {
    header, .content { padding-left: 12px; padding-right: 12px; }
    .divider { display: none; }
  }
</style>
