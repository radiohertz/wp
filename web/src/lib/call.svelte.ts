// livekit-client is loaded on demand, so people who never join a call don't download it.
import type { ConnectionState, Participant, RemoteTrack, Room, VideoTrack } from 'livekit-client';
type LK = typeof import('livekit-client');
import { api } from './api';

export interface Tile {
  identity: string;
  sessionId: number;
  name: string;
  isLocal: boolean;
  speaking: boolean;
  micOn: boolean;
  camOn: boolean;
  video: VideoTrack | null;
}

const PREFS = 'wp_call_prefs';
export function loadPrefs(): { mic: boolean; cam: boolean } {
  try {
    return { mic: true, cam: true, ...JSON.parse(localStorage.getItem(PREFS) ?? '{}') };
  } catch {
    return { mic: true, cam: true };
  }
}
export function savePrefs(p: { mic: boolean; cam: boolean }) {
  localStorage.setItem(PREFS, JSON.stringify(p));
}

/** Video/voice call over LiveKit (cloud or self-hosted). */
export class CallStore {
  state = $state<'idle' | 'connecting' | 'connected' | 'error'>('idle');
  error = $state<string | null>(null);
  tiles = $state<Tile[]>([]);
  micOn = $state(false);
  camOn = $state(false);
  /** Someone else is talking: the movie gets quieter. */
  othersSpeaking = $state(false);
  /** Lower the movie while people talk (local preference). */
  duck = $state(localStorage.getItem('wp_duck') !== '0');
  audioBlocked = $state(false);

  toggleDuck() {
    this.duck = !this.duck;
    localStorage.setItem('wp_duck', this.duck ? '1' : '0');
  }

  private room: Room | null = null;
  private lk: LK | null = null;
  private audioEls = new Map<string, HTMLMediaElement>();

  async join() {
    if (this.room) return;
    this.state = 'connecting';
    this.error = null;
    let info: { url: string; token: string };
    try {
      info = await api.get('/api/rtc/token');
    } catch (e: any) {
      this.state = 'error';
      this.error = e.message;
      return;
    }
    const lk = (this.lk ??= await import('livekit-client'));
    const { Room, RoomEvent, Track, VideoPresets } = lk;
    const room = new Room({
      adaptiveStream: true,
      dynacast: true,
      videoCaptureDefaults: { resolution: VideoPresets.h360.resolution },
      publishDefaults: { simulcast: true, videoSimulcastLayers: [VideoPresets.h180] },
      audioCaptureDefaults: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
    });
    this.room = room;
    const refresh = () => this.refresh();
    room
      .on(RoomEvent.ParticipantConnected, refresh)
      .on(RoomEvent.ParticipantDisconnected, refresh)
      .on(RoomEvent.TrackSubscribed, (track: RemoteTrack, _pub, p) => {
        if (track.kind === Track.Kind.Audio) {
          const el = track.attach();
          el.dataset.identity = p.identity;
          document.body.appendChild(el);
          this.audioEls.set(track.sid ?? p.identity, el);
        }
        refresh();
      })
      .on(RoomEvent.TrackUnsubscribed, (track: RemoteTrack) => {
        for (const el of track.detach()) el.remove();
        this.audioEls.delete(track.sid ?? '');
        refresh();
      })
      .on(RoomEvent.TrackMuted, refresh)
      .on(RoomEvent.TrackUnmuted, refresh)
      .on(RoomEvent.LocalTrackPublished, refresh)
      .on(RoomEvent.LocalTrackUnpublished, refresh)
      .on(RoomEvent.ActiveSpeakersChanged, refresh)
      .on(RoomEvent.AudioPlaybackStatusChanged, () => (this.audioBlocked = !room.canPlaybackAudio))
      .on(RoomEvent.ConnectionStateChanged, (s: ConnectionState) => {
        if (s === lk.ConnectionState.Disconnected) {
          this.state = 'idle';
          this.cleanup();
        }
      });
    try {
      await room.connect(info.url, info.token);
      this.state = 'connected';
      const prefs = loadPrefs();
      await this.setMic(prefs.mic);
      await this.setCam(prefs.cam);
      this.audioBlocked = !room.canPlaybackAudio;
      refresh();
    } catch (e: any) {
      this.state = 'error';
      this.error = e?.message ?? 'Could not join the call';
      this.cleanup();
    }
  }

  async leave() {
    await this.room?.disconnect();
    this.cleanup();
    this.state = 'idle';
  }

  async setMic(on: boolean) {
    if (!this.room) return;
    try {
      await this.room.localParticipant.setMicrophoneEnabled(on);
      this.micOn = on;
    } catch {
      this.micOn = false;
      this.error = 'Microphone permission was denied.';
    }
    savePrefs({ mic: this.micOn, cam: this.camOn });
    this.refresh();
  }

  async setCam(on: boolean) {
    if (!this.room) return;
    try {
      await this.room.localParticipant.setCameraEnabled(on);
      this.camOn = on;
    } catch {
      this.camOn = false;
      this.error = 'Camera permission was denied.';
    }
    savePrefs({ mic: this.micOn, cam: this.camOn });
    this.refresh();
  }

  /** Browsers block audio until a click; call this from one. */
  async unblockAudio() {
    await this.room?.startAudio();
    this.audioBlocked = false;
  }

  private refresh() {
    const room = this.room;
    const Track = this.lk?.Track;
    if (!room || !Track) {
      this.tiles = [];
      this.othersSpeaking = false;
      return;
    }
    const all: Participant[] = [room.localParticipant, ...room.remoteParticipants.values()];
    this.tiles = all.map((p) => {
      const cam = p.getTrackPublication(Track.Source.Camera);
      const video = cam && !cam.isMuted && cam.track ? (cam.track as VideoTrack) : null;
      return {
        identity: p.identity,
        sessionId: Number(p.identity.replace(/^s/, '')) || 0,
        name: p.name || p.identity,
        isLocal: p === room.localParticipant,
        speaking: p.isSpeaking,
        micOn: p.isMicrophoneEnabled,
        camOn: !!video,
        video,
      };
    });
    this.othersSpeaking = this.tiles.some((t) => !t.isLocal && t.speaking);
  }

  private cleanup() {
    for (const el of this.audioEls.values()) el.remove();
    this.audioEls.clear();
    this.room = null;
    this.tiles = [];
    this.micOn = this.camOn = false;
    this.othersSpeaking = false;
  }
}

export const call = new CallStore();
