<script lang="ts">
  import { api } from '../lib/api';
  import { avatarColor, clockTime, initial } from '../lib/format';
  import { attachVideo, members, statusLabel, type Member } from '../lib/people.svelte';
  import { room } from '../lib/room.svelte';
  import { toast } from '../lib/toast.svelte';
  import Icon from './Icon.svelte';

  let {
    variant = 'sidebar',
    unread = 0,
    onOpenChat,
  }: { variant?: 'sidebar' | 'stage'; unread?: number; onOpenChat?: () => void } = $props();

  const list = $derived(members());
  const stage = $derived(variant === 'stage');
  // Sidebar: 1–2 people in one big column, 3 or more in two.
  // Stage (no movie): spread out across the main area.
  let width = $state(0);
  const cols = $derived.by(() => {
    const n = list.length;
    if (!stage) return n <= 2 ? 1 : 2;
    const want = n <= 1 ? 1 : n <= 4 ? 2 : n <= 9 ? 3 : 4;
    // Phones: tiles get too small past two across.
    return width && width < 560 ? Math.min(want, 2) : want;
  });
  const rows = $derived(Math.max(1, Math.ceil(list.length / cols)));
  const latest = $derived([...room.messages].reverse().find((m) => m.kind === 'chat'));

  async function remove(m: Member) {
    if (!confirm(`Remove ${m.name} from the room?`)) return;
    try {
      await api.post('/api/admin/kick', { sessionId: m.sessionId });
    } catch (e: any) {
      toast.show(e.message);
    }
  }
</script>

<div class="wrap" class:stage bind:clientWidth={width}>
  <!-- On the stage, cap the width so every 16:9 row fits on screen. -->
  <div
    class="grid"
    style:grid-template-columns="repeat({cols}, minmax(0, 1fr))"
    style:max-width={stage ? `calc((100vh - 280px) * ${(16 * cols) / (9 * rows)})` : null}
  >
    {#each list as m (m.sessionId)}
      {@const st = statusLabel(m)}
      <div class="tile" class:speaking={m.speaking}>
        {#if m.video}
          <video use:attachVideo={m.video} autoplay playsinline muted class:mirror={m.isMe}></video>
        {:else}
          <span class="avatar" style:background={avatarColor(m.sessionId)}>{initial(m.name)}</span>
        {/if}
        <span class="status" class:bad={!st.ok}>{m.isHost ? 'Host' : st.text}</span>
        <span class="name">
          {m.isMe ? `${m.name} (you)` : m.name}
          {#if m.inCall && !m.micOn}<span class="muted-icon"><Icon name="micOff" size={12} stroke={2.4} label="muted" /></span>{/if}
          {#if !m.inCall && room.me?.calls}<span class="not-in-call">not in call</span>{/if}
        </span>
        {#if room.isAdmin && !m.isHost}
          <button class="remove" onclick={() => remove(m)} aria-label="Remove {m.name} from the room">Remove</button>
        {/if}
      </div>
    {/each}
  </div>

  {#if !stage}<span class="spacer"></span>{/if}

  {#if latest && !stage && onOpenChat}
    <button class="peek" onclick={onOpenChat}>
      <span class="peek-avatar" style:background={avatarColor(latest.sessionId)}>{initial(latest.name)}</span>
      <span class="peek-body">
        <span class="peek-meta"><b>{latest.name}</b> · {clockTime(latest.at)}{unread ? ` · ${unread} new` : ''}</span>
        <span class="peek-text">{latest.body}</span>
      </span>
      <span class="peek-open">Open chat</span>
    </button>
  {/if}
</div>

<style>
  .wrap { flex: 1; padding: 12px; display: flex; flex-direction: column; gap: 12px; min-height: 0; overflow-y: auto; }
  .grid { display: grid; gap: 10px; }
  .tile { position: relative; aspect-ratio: 4 / 3; border-radius: 12px; overflow: hidden; background: var(--surface-3); display: flex; align-items: center; justify-content: center; }
  .tile.speaking { box-shadow: inset 0 0 0 2px var(--green-dot); }
  .tile video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  .mirror { transform: scaleX(-1); }
  .avatar { width: 52px; height: 52px; border-radius: 50%; color: var(--bg); font-weight: 600; font-size: 20px; display: flex; align-items: center; justify-content: center; }
  .status { position: absolute; top: 6px; right: 6px; padding: 2px 7px; border-radius: 6px; font-size: 11px; font-weight: 500; background: rgba(18, 48, 31, 0.85); color: var(--green-text); }
  .status.bad { background: rgba(58, 28, 28, 0.9); color: var(--red-text); }
  .name {
    position: absolute; left: 6px; bottom: 6px; max-width: calc(100% - 12px); display: flex; align-items: center; gap: 5px;
    padding: 3px 7px; border-radius: 6px; background: rgba(0, 0, 0, 0.6); font-size: 12px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .muted-icon { color: #ff8a80; display: flex; }
  .not-in-call { color: var(--faint); font-size: 11px; }
  .remove {
    position: absolute; top: 6px; left: 6px; height: 28px; padding: 0 10px; border-radius: 6px; border: 0;
    background: rgba(0, 0, 0, 0.7); color: var(--text); font-size: 12px; opacity: 0; transition: opacity 0.15s;
  }
  .tile:hover .remove, .remove:focus-visible { opacity: 1; }
  .remove:hover { background: var(--red); }
  .spacer { flex: 1; }
  .peek { display: flex; gap: 10px; align-items: center; padding: 12px; border-radius: 12px; border: 1px solid var(--line); background: var(--surface-2); color: inherit; text-align: left; }
  .peek:hover { background: var(--surface-3); }
  .peek-avatar { width: 28px; height: 28px; flex: none; border-radius: 50%; color: var(--bg); font-weight: 600; font-size: 12px; display: flex; align-items: center; justify-content: center; }
  .peek-body { display: flex; flex-direction: column; gap: 2px; min-width: 0; flex: 1; }
  .peek-meta { font-size: 12px; color: var(--muted); }
  .peek-meta b { color: var(--text); font-weight: 600; }
  .peek-text { line-height: 1.4; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .peek-open { font-size: 12px; color: var(--green-text); white-space: nowrap; }
  @media (hover: none) { .remove { opacity: 1; } }

  .wrap.stage { padding: 0; justify-content: center; overflow: visible; }
  .stage .grid { width: 100%; min-width: min(100%, 320px); margin: 0 auto; gap: 12px; }
  .stage .tile { aspect-ratio: 16 / 9; border-radius: var(--radius-lg); container-type: inline-size; }
  /* Avatar scales with the tile: big on a wide stage, small on a phone. */
  .stage .avatar { width: clamp(40px, 22cqi, 88px); height: auto; aspect-ratio: 1; font-size: clamp(16px, 8.5cqi, 34px); }
  @container (min-width: 300px) {
    .stage .name { left: 10px; bottom: 10px; font-size: 13px; padding: 4px 9px; }
    .stage .status { top: 10px; right: 10px; font-size: 12px; }
    .stage .remove { top: 10px; left: 10px; }
  }
</style>
