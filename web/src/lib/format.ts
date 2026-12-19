export function fmtTime(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${m}:${pad(sec)}`;
}

/** Parses "1:10:12" or "41:07" into milliseconds. */
export function parseTime(t: string): number | null {
  const parts = t.split(':').map(Number);
  if (parts.some((n) => !Number.isFinite(n)) || parts.length < 2 || parts.length > 3) return null;
  let s = 0;
  for (const p of parts) s = s * 60 + p;
  return s * 1000;
}

/** Timestamp tokens people put in chat, e.g. "@1:10:12". */
export const TIMESTAMP_RE = /@((?:\d{1,2}:)?\d{1,2}:\d{2})\b/g;

export function clockTime(at: number): string {
  return new Date(at).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
}

export function relDate(ms: number, now = Date.now()): string {
  const diff = ms - now;
  const abs = Math.abs(diff);
  const day = 86_400_000;
  if (abs < 3_600_000) return diff > 0 ? `in ${Math.max(1, Math.round(abs / 60_000))} min` : `${Math.round(abs / 60_000)} min ago`;
  if (abs < day) return diff > 0 ? `in ${Math.round(abs / 3_600_000)} hours` : `${Math.round(abs / 3_600_000)} hours ago`;
  if (abs < 14 * day) return diff > 0 ? `in ${Math.round(abs / day)} days` : `${Math.round(abs / day)} days ago`;
  return new Date(ms).toLocaleDateString([], { month: 'short', day: 'numeric' });
}

export function fmtBytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GB`;
  if (n >= 1 << 20) return `${Math.round(n / (1 << 20))} MB`;
  return `${Math.round(n / 1024)} KB`;
}

export function initial(name: string): string {
  return (name.trim()[0] ?? '?').toUpperCase();
}

const AVATAR = ['#f28b82', '#a8d5b5', '#e8e8e4', '#d9a3a3', '#8fc9a3', '#c9c9c4'];
export function avatarColor(id: number): string {
  return AVATAR[Math.abs(id) % AVATAR.length];
}
