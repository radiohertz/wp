import Hls from 'hls.js';
import type { Caps } from './messages';

// Works out what this browser can play, so the server can send the original
// file when possible and a fallback only when needed.

function canPlay(video: HTMLVideoElement, type: string): boolean {
  const mse: any = (window as any).ManagedMediaSource ?? window.MediaSource;
  try {
    if (mse?.isTypeSupported?.(type)) return true;
  } catch {
    /* ignore */
  }
  return video.canPlayType(type) !== '';
}

/** Tries to load a 1-second MKV sample; codec checks alone can't tell us about the container. */
function probeMkv(): Promise<boolean> {
  const cached = sessionStorage.getItem('wp_mkv');
  if (cached !== null) return Promise.resolve(cached === '1');
  return new Promise((resolve) => {
    const v = document.createElement('video');
    v.muted = true;
    v.preload = 'auto';
    let done = false;
    const finish = (ok: boolean) => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      v.removeAttribute('src');
      v.load();
      sessionStorage.setItem('wp_mkv', ok ? '1' : '0');
      resolve(ok);
    };
    const timer = setTimeout(() => finish(false), 5000);
    v.addEventListener('loadeddata', () => finish(v.videoWidth > 0), { once: true });
    v.addEventListener('error', () => finish(false), { once: true });
    v.src = '/probe/sample.mkv';
  });
}

export async function detectCaps(): Promise<Caps> {
  const v = document.createElement('video');
  const c = (t: string) => canPlay(v, t);
  const caps: Caps = {
    mkv: await probeMkv(),
    mp4: c('video/mp4; codecs="avc1.42E01E"'),
    webm: c('video/webm; codecs="vp9"') || c('video/webm; codecs="vp8"'),
    hls: Hls.isSupported() || v.canPlayType('application/vnd.apple.mpegurl') !== '',
    video: {
      h264: c('video/mp4; codecs="avc1.640028"'),
      h264_10: c('video/mp4; codecs="avc1.6E0028"'),
      hevc: c('video/mp4; codecs="hvc1.1.6.L120.90"'),
      hevc_10: c('video/mp4; codecs="hvc1.2.4.L120.90"'),
      vp9: c('video/webm; codecs="vp9"') || c('video/mp4; codecs="vp09.00.10.08"'),
      av1: c('video/mp4; codecs="av01.0.08M.08"'),
    },
    audio: {
      aac: c('audio/mp4; codecs="mp4a.40.2"'),
      mp3: c('audio/mpeg') || c('audio/mp4; codecs="mp4a.6B"'),
      opus: c('audio/webm; codecs="opus"') || c('audio/mp4; codecs="opus"'),
      flac: c('audio/mp4; codecs="flac"') || c('audio/flac'),
      vorbis: c('audio/webm; codecs="vorbis"'),
      ac3: c('audio/mp4; codecs="ac-3"'),
      eac3: c('audio/mp4; codecs="ec-3"'),
    },
  };
  // Handy for testing fallbacks: localStorage.wp_force = 'hls'
  if (localStorage.getItem('wp_force') === 'hls') {
    caps.mkv = false;
    caps.mp4 = false;
    caps.webm = false;
  }
  return caps;
}
