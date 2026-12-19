<script lang="ts">
  import { call } from '../lib/call.svelte';
  import { avatarColor, initial } from '../lib/format';
  import { members } from '../lib/people.svelte';
  import { room } from '../lib/room.svelte';
  import Icon from './Icon.svelte';

  const inCall = $derived(members().filter((m) => m.inCall));
  const talking = $derived(inCall.filter((m) => m.speaking && !m.isMe).map((m) => m.name));
  const connected = $derived(call.state === 'connected');
</script>

<div class="bar" aria-label="Video call">
  <div class="info">
    {#if connected}
      <div class="stack" aria-hidden="true">
        {#each inCall.slice(0, 6) as m, i (m.sessionId)}
          <span class="dot" class:speaking={m.speaking} style:background={avatarColor(m.sessionId)} style:margin-left={i ? '-8px' : '0'}>{initial(m.name)}</span>
        {/each}
      </div>
      <span class="text">In the call · {inCall.length}</span>
      {#if talking.length}
        <span class="sep">·</span><span class="talking">{talking.join(', ')} {talking.length > 1 ? 'are' : 'is'} talking</span>
      {/if}
    {:else if call.state === 'connecting'}
      <span class="text">Joining the call…</span>
    {:else if !room.me?.calls}
      <span class="faint">Video calls aren't set up on this server.</span>
    {:else}
      <span class="text">{call.error ?? "You're not in the video call."}</span>
      <button class="btn btn-primary btn-sm" onclick={() => call.join()}>Join call</button>
    {/if}
  </div>

  {#if call.audioBlocked}
    <button class="btn btn-sm" onclick={() => call.unblockAudio()}>Click to hear the call</button>
  {/if}

  <button
    class="ctl"
    class:off={connected && !call.micOn}
    disabled={!connected}
    onclick={() => call.setMic(!call.micOn)}
    aria-label={call.micOn ? 'Mute microphone' : 'Unmute microphone'}
    aria-pressed={connected && !call.micOn}
  ><Icon name={call.micOn || !connected ? 'mic' : 'micOff'} /></button>
  <button
    class="ctl"
    class:off={connected && !call.camOn}
    disabled={!connected}
    onclick={() => call.setCam(!call.camOn)}
    aria-label={call.camOn ? 'Turn camera off' : 'Turn camera on'}
    aria-pressed={connected && !call.camOn}
  ><Icon name={call.camOn || !connected ? 'cam' : 'camOff'} /></button>
  <button
    class="ctl"
    class:active={call.duck}
    onclick={() => call.toggleDuck()}
    aria-label="Lower the movie while people talk"
    aria-pressed={call.duck}
    title="Lower the movie while people talk"
  ><Icon name="duck" /></button>
  {#if connected}
    <button class="ctl leave" onclick={() => call.leave()} aria-label="Leave call" title="Leave call"><Icon name="leave" /></button>
  {/if}
</div>

<style>
  .bar { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding: 8px 8px 8px 16px; border-radius: 12px; background: var(--surface); }
  .info { display: flex; align-items: center; gap: 10px; flex: 1 1 220px; min-width: 0; }
  .stack { display: flex; }
  .dot {
    width: 26px; height: 26px; border-radius: 50%; border: 2px solid var(--surface); box-sizing: border-box; flex: none;
    color: var(--bg); font-size: 11px; font-weight: 600; display: flex; align-items: center; justify-content: center;
  }
  .dot.speaking { box-shadow: 0 0 0 2px var(--green-dot); position: relative; }
  .text { color: var(--text-2); white-space: nowrap; }
  .sep { color: var(--faint); }
  .talking { color: var(--green-text); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .ctl { width: 44px; height: 44px; border-radius: 12px; border: 0; background: var(--raised); color: var(--text); display: flex; align-items: center; justify-content: center; flex: none; }
  .ctl.off { background: var(--red); color: #fff; }
  .ctl.active { background: #1b3326; color: var(--green-text); }
  .ctl.leave { width: 56px; background: var(--red); color: #fff; }
</style>
