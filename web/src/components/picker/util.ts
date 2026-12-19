import type { Candidate, PickerGame, PickerList } from '../../lib/messages';

export const LISTS: { id: PickerList; label: string }[] = [
  { id: 'trending', label: 'Trending this week' },
  { id: 'popular', label: 'Popular' },
  { id: 'top_rated', label: 'Top rated' },
  { id: 'now_playing', label: 'Now playing' },
  { id: 'upcoming', label: 'Upcoming' },
];

const POSTERS = ['#1e3328', '#3a1e22', '#2a2a2d', '#1b2e22', '#2e1a1c', '#202022', '#33201f', '#1f2420', '#2d2418', '#1c2430'];

/** A stable tile colour for movies without artwork. */
export function posterColor(key: string): string {
  let h = 0;
  for (const ch of key) h = (h * 31 + ch.charCodeAt(0)) | 0;
  return POSTERS[Math.abs(h) % POSTERS.length];
}

export function fmtRuntime(min?: number): string {
  if (!min) return '';
  return `${Math.floor(min / 60)}h ${String(min % 60).padStart(2, '0')}m`;
}

export function movieMeta(c: Candidate): string {
  return [c.year, fmtRuntime(c.runtime), c.rating ? `★ ${c.rating.toFixed(1)}` : '', c.christmas ? 'Christmas' : c.genres[0]]
    .filter(Boolean)
    .join(' · ');
}

/** The items above and below `value` on a word reel. */
export function aroundWord(list: string[], value: string | undefined): [string, string, string] {
  if (!list.length) return ['', value ?? '?', ''];
  const i = value ? list.indexOf(value) : -1;
  if (i < 0) return [list[0], value ?? '?', list[1 % list.length]];
  const n = list.length;
  return [list[(i - 1 + n) % n], list[i], list[(i + 1) % n]];
}

/** Neighbours for the movie reel, taken from the strip so they look random. */
export function aroundMovie(strip: Candidate[], movie: Candidate | undefined, salt: number): [Candidate | null, Candidate | null, Candidate | null] {
  const others = strip.filter((c) => c.key !== movie?.key);
  if (!others.length) return [null, movie ?? null, null];
  const a = others[salt % others.length];
  const b = others[(salt + 1 + Math.floor(others.length / 2)) % others.length];
  return [a, movie ?? null, b];
}

/** Is this spin recent enough to animate (not one we're catching up on)? */
export function isFresh(at: number | undefined, serverNow: number, windowMs = 1500): boolean {
  return !!at && serverNow - at < windowMs;
}

export function sourceLabel(g: PickerGame): string {
  if (g.config.christmas === 'only') return 'Christmas movies';
  if (g.config.source === 'tmdb') return `TMDB · ${LISTS.find((l) => l.id === g.config.list)?.label ?? 'list'}`;
  return 'your library';
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (!parts.length) return '?';
  return (parts.length === 1 ? parts[0].slice(0, 2) : parts[0][0] + parts[1][0]).toUpperCase();
}
