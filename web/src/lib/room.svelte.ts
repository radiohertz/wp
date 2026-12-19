import { api } from './api';
import { detectCaps } from './caps';
import type { ChatMessage, ClientMsg, Me, Person, PickerConfig, PickerState, Playback, ServerMsg, Settings, Source } from './messages';
import { ClockSync } from './sync/engine';
import { toast } from './toast.svelte';
import { Socket } from './ws';

const EMPTY: Playback = { mediaId: 0, title: '', durationMs: 0, playing: false, stalled: false, posMs: 0, rate: 1, updatedAt: 0, seq: 0, audioIdx: 0, subKey: '' };

/** Live room state shared by every screen. One per signed-in tab. */
export class RoomStore {
  me = $state<Me | null>(null);
  status = $state<'connecting' | 'open' | 'closed'>('connecting');
  state = $state<Playback>(EMPTY);
  source = $state<Source | null>(null);
  people = $state<Person[]>([]);
  settings = $state<Settings | null>(null);
  messages = $state<ChatMessage[]>([]);
  hasOlder = $state(true);
  typing = $state<Record<number, { name: string; until: number }>>({});
  kicked = $state<string | null>(null);
  libraryVersion = $state(0);
  /** The movie slot machine, when a game is running. */
  picker = $state<PickerState | null>(null);
  /** This tab closed the picker overlay (the game goes on). */
  pickerHidden = $state(false);
  /** The host has the setup screen open. */
  pickerSetup = $state(false);

  readonly clock = new ClockSync();
  private socket: Socket | null = null;
  private pingTimer: ReturnType<typeof setInterval> | null = null;
  private caps: Awaited<ReturnType<typeof detectCaps>> | null = null;

  get isAdmin() {
    return this.me?.role === 'admin';
  }

  get canControl() {
    return this.isAdmin || !!this.settings?.guestsCanControl;
  }

  async connect(me: Me) {
    this.me = me;
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    this.socket = new Socket(`${proto}//${location.host}/ws`, (m) => this.onMessage(m), (s) => this.onStatus(s));
    this.socket.connect();
    this.loadHistory();
    this.caps = await detectCaps();
    this.send({ t: 'caps', caps: this.caps });
  }

  disconnect() {
    this.socket?.close();
    this.socket = null;
    if (this.pingTimer) clearInterval(this.pingTimer);
  }

  send(m: ClientMsg) {
    this.socket?.send(m);
  }

  private onStatus(s: 'connecting' | 'open' | 'closed') {
    this.status = s;
    if (s === 'open') {
      if (this.caps) this.send({ t: 'caps', caps: this.caps });
      // A burst of pings for a quick clock estimate, then one every 10s.
      for (let i = 0; i < 6; i++) setTimeout(() => this.ping(), i * 250);
      if (this.pingTimer) clearInterval(this.pingTimer);
      this.pingTimer = setInterval(() => this.ping(), 10_000);
    }
  }

  private ping() {
    this.send({ t: 'ping', c0: Date.now() });
  }

  private onMessage(m: ServerMsg) {
    switch (m.t) {
      case 'hello':
        this.me = { ...this.me, ...m.you }; // keep flags from /api/me (calls, tmdb)
        this.state = m.state;
        this.settings = m.settings;
        this.people = m.people;
        this.setPicker(m.picker ?? null);
        break;
      case 'picker':
        this.setPicker(m.picker);
        break;
      case 'state':
        if (m.state.seq >= this.state.seq || m.state.mediaId !== this.state.mediaId) this.state = m.state;
        break;
      case 'source':
        this.source = m.source;
        break;
      case 'people':
        this.people = m.people;
        break;
      case 'settings':
        this.settings = m.settings;
        break;
      case 'chat':
        if (!this.messages.some((x) => x.id === m.message.id)) this.messages.push(m.message);
        if (m.message.kind === 'chat') delete this.typing[m.message.sessionId];
        break;
      case 'typing':
        this.typing[m.sessionId] = { name: m.name, until: Date.now() + 4000 };
        setTimeout(() => {
          const t = this.typing[m.sessionId];
          if (t && t.until <= Date.now()) delete this.typing[m.sessionId];
        }, 4100);
        break;
      case 'pong':
        this.clock.add(m.c0, m.s, Date.now());
        break;
      case 'library':
        this.libraryVersion++;
        break;
      case 'kicked':
        this.kicked = m.reason;
        this.disconnect();
        break;
      case 'error':
        toast.show(m.error);
        break;
    }
  }

  private setPicker(p: PickerState | null) {
    // A new game (or a new phase) brings the overlay back for everyone.
    if (p && (!this.picker || p.game.phase !== this.picker.game.phase)) this.pickerHidden = false;
    if (p) this.pickerSetup = false;
    this.picker = p;
  }

  async loadHistory() {
    const before = this.messages[0]?.id ?? 0;
    const res = await api.get<{ messages: ChatMessage[] }>(`/api/chat?before=${before}`).catch(() => null);
    if (!res) return;
    const known = new Set(this.messages.map((x) => x.id));
    this.messages = [...res.messages.filter((x) => !known.has(x.id)), ...this.messages];
    this.hasOlder = res.messages.length === 50;
  }

  // ----- actions -----
  play() {
    this.guard() && this.send({ t: 'play' });
  }
  pause() {
    this.guard() && this.send({ t: 'pause' });
  }
  seek(posMs: number) {
    this.guard() && this.send({ t: 'seek', posMs: Math.max(0, Math.round(posMs)) });
  }
  load(mediaId: number, opts: { audioIdx?: number; subKey?: string } = {}) {
    this.send({ t: 'load', mediaId, ...opts });
  }
  endMovie() {
    this.send({ t: 'end' });
  }
  chooseAudio(idx: number) {
    this.guard() && this.send({ t: 'audio', audioIdx: idx });
  }
  chooseSubs(subKey: string) {
    this.guard() && this.send({ t: 'subs', subKey });
  }
  pickerStart(config: PickerConfig) {
    this.send({ t: 'picker', action: 'start', picker: config });
  }
  pickerHold(reel: 0 | 1, held: boolean) {
    this.send({ t: 'picker', action: 'hold', reel, held });
  }
  pickerDo(action: 'spin' | 'lock' | 'skip' | 'final' | 'cancel' | 'play' | 'close') {
    this.send({ t: 'picker', action });
  }
  chat(body: string) {
    this.send({ t: 'chat', body });
  }
  private lastTyping = 0;
  typingNow() {
    if (Date.now() - this.lastTyping > 2500) {
      this.lastTyping = Date.now();
      this.send({ t: 'typing' });
    }
  }

  private guard() {
    if (!this.canControl) {
      toast.show('Only the host can control playback right now.');
      return false;
    }
    if (!this.state.mediaId) return false;
    return true;
  }
}

export const room = new RoomStore();
