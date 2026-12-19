// Shared types. Keep in step with internal/room (Go).

export type Level = 'direct' | 'remux' | 'audiofix' | 'transcode' | 'unplayable';

export interface Playback {
  mediaId: number;
  title: string;
  durationMs: number;
  playing: boolean;
  stalled: boolean;
  posMs: number;
  rate: number;
  updatedAt: number;
  seq: number;
  audioIdx: number;
  subKey: string; // '' = subtitles off
}

export interface Settings {
  guestsCanControl: boolean;
  bufferingPolicy: 'wait' | 'nowait';
  maxBitrateKbps: number;
  allowFallbacks: boolean;
  cacheMaxGb: number;
}

export interface Person {
  sessionId: number;
  name: string;
  role: 'admin' | 'guest';
  status: 'in_sync' | 'behind' | 'buffering' | 'preparing' | 'unplayable' | 'idle';
  driftMs: number;
  level?: Level;
  progress?: number;
  tabs: number;
}

export interface SubInfo { key: string; label: string; lang: string; url: string; default: boolean }
export interface AudioInfo { idx: number; label: string; default: boolean }

export interface Source {
  mediaId: number;
  level: Level;
  reason: string;
  kind: 'file' | 'hls' | 'none';
  url: string;
  status: 'ready' | 'preparing' | 'failed' | 'unplayable' | 'none';
  progress: number;
  error?: string;
  audioIdx: number;
  audio: AudioInfo[] | null;
  subtitles: SubInfo[] | null;
  durationMs: number;
}

export interface ChatMessage {
  id: number;
  sessionId: number;
  name: string;
  kind: 'chat' | 'system';
  body: string;
  mediaPosMs?: number;
  at: number;
}

export interface Me { sessionId: number; name: string; role: 'admin' | 'guest'; calls?: boolean; tmdb?: boolean }

export interface Caps {
  mkv: boolean;
  mp4: boolean;
  webm: boolean;
  hls: boolean;
  video: Record<string, boolean>;
  audio: Record<string, boolean>;
}

export type ServerMsg =
  | { t: 'hello'; you: Me; state: Playback; serverNow: number; settings: Settings; people: Person[]; picker: PickerState | null }
  | { t: 'state'; state: Playback; serverNow: number }
  | { t: 'source'; source: Source }
  | { t: 'people'; people: Person[] }
  | { t: 'chat'; message: ChatMessage }
  | { t: 'typing'; sessionId: number; name: string }
  | { t: 'settings'; settings: Settings }
  | { t: 'pong'; c0: number; s: number }
  | { t: 'library' }
  | { t: 'picker'; picker: PickerState | null; serverNow: number }
  | { t: 'kicked'; reason: string }
  | { t: 'error'; error: string };

export type ClientMsg =
  | { t: 'ping'; c0: number }
  | { t: 'caps'; caps: Caps }
  | { t: 'audio'; audioIdx: number }
  | { t: 'play' }
  | { t: 'pause' }
  | { t: 'seek'; posMs: number }
  | { t: 'subs'; subKey: string }
  | { t: 'load'; mediaId: number; audioIdx?: number; subKey?: string }
  | { t: 'end' }
  | { t: 'buffering'; waiting: boolean }
  | { t: 'report'; driftMs: number }
  | { t: 'chat'; body: string }
  | { t: 'typing' }
  | { t: 'picker'; action: 'start'; picker: PickerConfig }
  | { t: 'picker'; action: 'hold'; reel: 0 | 1; held: boolean }
  | { t: 'picker'; action: 'spin' | 'lock' | 'skip' | 'final' | 'cancel' | 'play' | 'close' };

// Movie slot machine. Keep in step with internal/picker (Go).
export type PickerList = 'trending' | 'popular' | 'top_rated' | 'now_playing' | 'upcoming';
export type ChristmasMode = 'off' | 'reel' | 'only';

export interface PickerConfig {
  source: 'library' | 'tmdb';
  list?: PickerList;
  christmas: ChristmasMode;
  respins: number;
  turnSecs: 0 | 30 | 60;
  lateJoiners: boolean;
  order: number[];
}

export interface Candidate {
  key: string;
  mediaId?: number;
  tmdbId?: number;
  title: string;
  year?: number;
  runtime?: number;
  rating?: number;
  genres: string[];
  christmas?: boolean;
  poster?: string;
}

export interface PickerPlayer { sessionId: number; name: string; present: boolean }
export interface Finalist { player: { sessionId: number; name: string }; movie: Candidate }

export interface PickerGame {
  config: PickerConfig;
  host: { sessionId: number; name: string };
  phase: 'turns' | 'final' | 'done';
  players: PickerPlayer[];
  turn: number; // -1 when it's nobody's turn
  turnSeq: number;
  deadline?: number;
  genres: string[];
  decades: string[];
  strip: Candidate[];
  poolSize: number;
  reels: {
    genre?: string;
    decade?: string;
    movie?: Candidate;
    held: [boolean, boolean];
    spins: number;
    spinsLeft: number;
    spinSeq: number;
    spinAt?: number;
  };
  finalists: Finalist[];
  winner: number; // -1 until picked
  finalSeq: number;
  finalAt?: number;
}

export interface PickerState { game: PickerGame; autoplay: boolean }

export interface PickerDetails {
  key: string;
  mediaId?: number;
  title: string;
  year?: number;
  tagline?: string;
  overview?: string;
  rating?: number;
  votes?: number;
  runtime?: number;
  genres: string[];
  directors: string[];
  cast: string[];
  poster?: string;
  backdrop?: string;
  audio: string[];
  subtitles: string[];
}

// Library (GET /api/library)
export interface Track { kind: string; idx: number; codec: string; channels?: number; lang: string; title: string; default: boolean }
export interface Decision { level: Level; reason: string }
export interface LibraryItem {
  id: number;
  path: string;
  size: number;
  title: string;
  year: number;
  durationMs: number;
  container: string;
  bitrateKbps: number;
  videoCodec: string;
  videoProfile: string;
  bitDepth: number;
  width: number;
  height: number;
  hasCues: boolean;
  probeError?: string;
  audio: Track[] | null;
  subtitles: Track[] | null;
  label: Level;
  reason: string;
  browsers: Record<string, Decision>;
  prepared: string[] | null;
  audioOptions: AudioInfo[] | null;
  subOptions: SubInfo[] | null;
  tmdb?: TmdbMetadata;
}

export interface TmdbMetadata {
  tmdbId: number;
  title?: string;
  overview?: string;
  tagline?: string;
  posterPath?: string;
  backdropPath?: string;
  releaseDate?: string;
  rating?: number;
  votes?: number;
  runtime?: number;
  imdbId?: string;
  genres?: string[];
}

export interface ShareLink {
  id: number;
  label: string;
  expiresAt: number | null;
  maxUses: number | null;
  uses: number;
  revokedAt: number | null;
  createdAt: number;
  inRoom: number;
  status: 'active' | 'expired' | 'used_up' | 'revoked';
}
