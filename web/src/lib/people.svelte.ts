import type { VideoTrack } from 'livekit-client';
import { call } from './call.svelte';
import type { Person } from './messages';
import { room } from './room.svelte';

/** A person in the room, joined with their video-call tile if they're in the call. */
export interface Member {
  sessionId: number;
  name: string;
  isHost: boolean;
  isMe: boolean;
  status: Person['status'];
  driftMs: number;
  progress: number;
  inCall: boolean;
  speaking: boolean;
  micOn: boolean;
  video: VideoTrack | null;
}

export function members(): Member[] {
  const tiles = new Map(call.tiles.map((t) => [t.sessionId, t]));
  return room.people.map((p) => {
    const t = tiles.get(p.sessionId);
    return {
      sessionId: p.sessionId,
      name: p.name,
      isHost: p.role === 'admin',
      isMe: p.sessionId === room.me?.sessionId,
      status: p.status,
      driftMs: p.driftMs,
      progress: p.progress ?? 0,
      inCall: !!t,
      speaking: !!t?.speaking,
      micOn: !!t?.micOn,
      video: t?.video ?? null,
    };
  });
}

export function statusLabel(m: Member): { text: string; ok: boolean } {
  switch (m.status) {
    case 'in_sync':
      return { text: 'In sync', ok: true };
    case 'behind':
      return { text: `${(Math.abs(m.driftMs) / 1000).toFixed(1)}s ${m.driftMs < 0 ? 'behind' : 'ahead'}`, ok: false };
    case 'buffering':
      return { text: 'Buffering…', ok: false };
    case 'preparing':
      return { text: `Preparing ${Math.round(m.progress * 100)}%`, ok: false };
    case 'unplayable':
      return { text: "Can't play", ok: false };
    default:
      return { text: room.state.mediaId ? 'Not watching' : 'Here', ok: true };
  }
}

/** Svelte action: shows a LiveKit video track in a <video> element. */
export function attachVideo(el: HTMLVideoElement, track: VideoTrack | null) {
  let current = track;
  current?.attach(el);
  return {
    update(next: VideoTrack | null) {
      if (next === current) return;
      current?.detach(el);
      current = next;
      current?.attach(el);
    },
    destroy() {
      current?.detach(el);
    },
  };
}
