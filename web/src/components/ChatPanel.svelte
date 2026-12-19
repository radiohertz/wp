<script lang="ts">
  import { tick } from 'svelte';
  import { avatarColor, clockTime, fmtTime, initial, parseTime, TIMESTAMP_RE } from '../lib/format';
  import type { ChatMessage } from '../lib/messages';
  import { room } from '../lib/room.svelte';
  import { targetPos } from '../lib/sync/engine';
  import Icon from './Icon.svelte';

  let list: HTMLDivElement | undefined = $state();
  let input: HTMLInputElement | undefined = $state();
  let text = $state('');
  let stick = true; // keep scrolled to the bottom unless the user scrolled up

  type Part = { text: string } | { stamp: string; ms: number };
  function parts(body: string): Part[] {
    const out: Part[] = [];
    let last = 0;
    for (const m of body.matchAll(TIMESTAMP_RE)) {
      const ms = parseTime(m[1]);
      if (ms === null) continue;
      if (m.index! > last) out.push({ text: body.slice(last, m.index) });
      out.push({ stamp: m[1], ms });
      last = m.index! + m[0].length;
    }
    if (last < body.length) out.push({ text: body.slice(last) });
    return out;
  }

  const typingNames = $derived(
    Object.entries(room.typing)
      .filter(([id]) => Number(id) !== room.me?.sessionId)
      .map(([, t]) => t.name),
  );

  $effect(() => {
    room.messages.length;
    if (stick) tick().then(() => list && (list.scrollTop = list.scrollHeight));
  });

  function onScroll() {
    if (!list) return;
    stick = list.scrollHeight - list.scrollTop - list.clientHeight < 60;
    if (list.scrollTop < 40 && room.hasOlder) {
      const h = list.scrollHeight;
      room.loadHistory().then(() => tick()).then(() => list && (list.scrollTop = list.scrollHeight - h));
    }
  }

  function send(e: SubmitEvent) {
    e.preventDefault();
    const body = text.trim();
    if (!body) return;
    room.chat(body);
    text = '';
    stick = true;
  }

  function insertTimestamp() {
    const pos = room.clock.ready ? targetPos(room.state, room.clock.serverNow()) : room.state.posMs;
    text = `${text}${text && !text.endsWith(' ') ? ' ' : ''}@${fmtTime(pos)} `;
    input?.focus();
  }

  function sameAuthor(a: ChatMessage | undefined, b: ChatMessage) {
    return a && a.kind === 'chat' && b.kind === 'chat' && a.sessionId === b.sessionId && b.at - a.at < 120_000;
  }
</script>

<div class="chat">
  <div class="list" bind:this={list} onscroll={onScroll} aria-live="polite">
    {#each room.messages as m, i (m.id)}
      {#if m.kind === 'system'}
        <div class="system">{m.body} · {clockTime(m.at)}</div>
      {:else}
        <div class="msg" class:cont={sameAuthor(room.messages[i - 1], m)}>
          {#if !sameAuthor(room.messages[i - 1], m)}
            <div class="avatar" style:background={avatarColor(m.sessionId)}>{initial(m.name)}</div>
          {:else}
            <div class="avatar-space"></div>
          {/if}
          <div class="body">
            {#if !sameAuthor(room.messages[i - 1], m)}
              <span class="meta"><b>{m.name}</b> · {clockTime(m.at)}</span>
            {/if}
            <span class="text">
              {#each parts(m.body) as p}
                {#if 'stamp' in p}
                  <button class="jump" onclick={() => room.seek(p.ms)} title="Jump everyone to {p.stamp}">
                    <Icon name="play" size={10} />{p.stamp}
                  </button>
                {:else}{p.text}{/if}
              {/each}
            </span>
          </div>
        </div>
      {/if}
    {:else}
      <div class="system">No messages yet. Say hi!</div>
    {/each}
    {#if typingNames.length}
      <div class="typing">{typingNames.join(', ')} {typingNames.length > 1 ? 'are' : 'is'} typing…</div>
    {/if}
  </div>
  <form onsubmit={send}>
    <label for="msg" class="sr-only">Message</label>
    <input
      id="msg"
      bind:this={input}
      bind:value={text}
      oninput={() => room.typingNow()}
      class="input"
      placeholder="Message everyone…"
      maxlength="1000"
      autocomplete="off"
    />
    <button type="button" class="icon-btn square" onclick={insertTimestamp} aria-label="Insert current timestamp" title="Insert current timestamp" disabled={!room.state.mediaId}>
      <Icon name="clock" size={18} />
    </button>
    <button type="submit" class="send" aria-label="Send"><Icon name="send" size={18} stroke={2.2} /></button>
  </form>
</div>

<style>
  .chat { flex: 1; display: flex; flex-direction: column; min-height: 0; }
  .list { flex: 1; overflow-y: auto; padding: 16px; display: flex; flex-direction: column; gap: 12px; min-height: 0; }
  .system { align-self: center; text-align: center; font-size: 12px; color: var(--faint); }
  .msg { display: flex; gap: 10px; }
  .msg.cont { margin-top: -8px; }
  .avatar, .avatar-space { width: 32px; height: 32px; flex: none; border-radius: 50%; }
  .avatar { color: var(--bg); font-weight: 600; display: flex; align-items: center; justify-content: center; }
  .body { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
  .meta { font-size: 12px; color: var(--muted); }
  .meta b { color: var(--text); font-weight: 600; }
  .text { line-height: 1.45; overflow-wrap: anywhere; white-space: pre-wrap; }
  .jump {
    display: inline-flex; align-items: center; gap: 4px; padding: 1px 7px; margin: 0 1px; border-radius: 6px; border: 0;
    background: #1b2a21; color: var(--green-text); font-size: 12px; font-variant-numeric: tabular-nums; vertical-align: 1px;
  }
  .jump:hover { background: #22392b; }
  .typing { font-size: 12px; color: var(--faint); font-style: italic; }
  form { display: flex; gap: 8px; padding: 12px; border-top: 1px solid var(--line); }
  form .input { flex: 1; }
  .square { width: 44px; height: 44px; border: 1px solid var(--line-2); }
  .send { width: 44px; height: 44px; border-radius: var(--radius); border: 0; background: var(--green); color: #fff; display: flex; align-items: center; justify-content: center; flex: none; }
  .send:hover { background: var(--green-hover); }
</style>
