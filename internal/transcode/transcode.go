// Package transcode prepares fallback HLS renditions, WebVTT subtitles and the
// small sample file browsers use to test MKV support.
package transcode

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"watchparty/internal/delivery"
	"watchparty/internal/store"
)

type Progress struct {
	MediaID  int64          `json:"mediaId"`
	Level    delivery.Level `json:"level"`
	AudioIdx int            `json:"audioIdx"`
	Status   string         `json:"status"` // preparing | ready | failed
	Progress float64        `json:"progress"`
	Error    string         `json:"error,omitempty"`
}

type Manager struct {
	FFmpeg     string
	DataDir    string
	HWAccel    string
	St         *store.Store
	Log        *slog.Logger
	OnProgress func(Progress)
	CacheMaxGB func() float64
	MaxKbps    func() int

	mu   sync.Mutex
	jobs map[string]context.CancelFunc
	slot chan struct{} // limits concurrent jobs

	subMu  sync.Mutex
	subRun map[string]*sync.Mutex
}

func (m *Manager) Init(ctx context.Context) error {
	m.jobs = map[string]context.CancelFunc{}
	m.subRun = map[string]*sync.Mutex{}
	m.slot = make(chan struct{}, 2)
	// Renditions a crash left half-written are thrown away.
	if err := m.St.MarkInterruptedRenditions(ctx); err != nil {
		return err
	}
	m.removeOrphans(ctx)
	if ready, err := m.St.ReadyRenditionsLRU(ctx); err == nil {
		for _, r := range ready {
			finalizePlaylist(filepath.Join(m.Dir(r.MediaID, delivery.Level(r.Level), r.AudioIdx), "index.m3u8"))
		}
	}
	return m.ensureSample()
}

// finalizePlaylist turns the growing EVENT playlist ffmpeg wrote into a closed
// VOD playlist. Without #EXT-X-ENDLIST players treat it as a live stream:
// they keep reloading it and can stall when seeking near segment edges.
func finalizePlaylist(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := strings.Replace(string(b), "#EXT-X-PLAYLIST-TYPE:EVENT", "#EXT-X-PLAYLIST-TYPE:VOD", 1)
	if !strings.Contains(s, "#EXT-X-ENDLIST") {
		s = strings.TrimRight(s, "\n") + "\n#EXT-X-ENDLIST\n"
	}
	if s == string(b) {
		return nil
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(s), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func key(mediaID int64, level delivery.Level, audioIdx int) string {
	return fmt.Sprintf("%d/%s-a%d", mediaID, level, audioIdx)
}

// Dir is where a rendition's playlist and segments live.
func (m *Manager) Dir(mediaID int64, level delivery.Level, audioIdx int) string {
	return filepath.Join(m.DataDir, "hls", key(mediaID, level, audioIdx))
}

// Ensure returns the rendition's state and starts preparing it if needed.
func (m *Manager) Ensure(ctx context.Context, media *store.Media, level delivery.Level, audioIdx int) Progress {
	p := Progress{MediaID: media.ID, Level: level, AudioIdx: audioIdx}
	if r, err := m.St.Rendition(ctx, media.ID, string(level), audioIdx); err == nil {
		p.Status, p.Progress, p.Error = r.Status, r.Progress, r.Error
		if r.Status != "failed" {
			if r.Status == "ready" {
				m.St.TouchRendition(ctx, media.ID, string(level), audioIdx)
			}
			return p
		}
	}
	m.mu.Lock()
	k := key(media.ID, level, audioIdx)
	if _, running := m.jobs[k]; running {
		m.mu.Unlock()
		p.Status = "preparing"
		return p
	}
	jctx, cancel := context.WithCancel(context.Background())
	m.jobs[k] = cancel
	m.mu.Unlock()

	p.Status, p.Progress, p.Error = "preparing", 0, ""
	m.St.PutRendition(ctx, &store.Rendition{MediaID: media.ID, Level: string(level), AudioIdx: audioIdx, Status: "preparing"})
	go m.run(jctx, media, level, audioIdx)
	return p
}

// CancelExcept stops jobs for every movie except keepID (the one now playing).
func (m *Manager) CancelExcept(keepID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := strconv.FormatInt(keepID, 10) + "/"
	for k, cancel := range m.jobs {
		if !strings.HasPrefix(k, prefix) {
			cancel()
		}
	}
}

func (m *Manager) run(ctx context.Context, media *store.Media, level delivery.Level, audioIdx int) {
	k := key(media.ID, level, audioIdx)
	defer func() {
		m.mu.Lock()
		delete(m.jobs, k)
		m.mu.Unlock()
	}()
	select {
	case m.slot <- struct{}{}:
		defer func() { <-m.slot }()
	case <-ctx.Done():
		m.St.DeleteRendition(context.Background(), media.ID, string(level), audioIdx)
		return
	}
	dir := m.Dir(media.ID, level, audioIdx)
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		m.fail(media.ID, level, audioIdx, err)
		return
	}
	args := m.args(media, level, audioIdx, dir)
	m.Log.Info("preparing rendition", "media", media.ID, "level", level, "audio", audioIdx)
	start := time.Now()
	err := m.ffmpeg(ctx, args, media.DurationMs, func(frac float64) {
		p := Progress{MediaID: media.ID, Level: level, AudioIdx: audioIdx, Status: "preparing", Progress: frac}
		m.St.PutRendition(context.Background(), &store.Rendition{MediaID: media.ID, Level: string(level), AudioIdx: audioIdx, Status: "preparing", Progress: frac})
		m.emit(p)
	})
	if ctx.Err() != nil {
		m.Log.Info("rendition cancelled", "media", media.ID, "level", level)
		os.RemoveAll(dir)
		m.St.DeleteRendition(context.Background(), media.ID, string(level), audioIdx)
		m.emit(Progress{MediaID: media.ID, Level: level, AudioIdx: audioIdx, Status: "cancelled"})
		return
	}
	if err != nil {
		m.fail(media.ID, level, audioIdx, err)
		return
	}
	if err := finalizePlaylist(filepath.Join(dir, "index.m3u8")); err != nil {
		m.fail(media.ID, level, audioIdx, err)
		return
	}
	size := dirSize(dir)
	m.St.PutRendition(context.Background(), &store.Rendition{MediaID: media.ID, Level: string(level), AudioIdx: audioIdx,
		Status: "ready", Progress: 1, Size: size})
	m.Log.Info("rendition ready", "media", media.ID, "level", level, "took", time.Since(start).Round(time.Second), "mb", size>>20)
	m.emit(Progress{MediaID: media.ID, Level: level, AudioIdx: audioIdx, Status: "ready", Progress: 1})
	m.evict(media.ID)
}

func (m *Manager) fail(id int64, level delivery.Level, audioIdx int, err error) {
	m.Log.Error("rendition failed", "media", id, "level", level, "err", err)
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[len(msg)-300:]
	}
	m.St.PutRendition(context.Background(), &store.Rendition{MediaID: id, Level: string(level), AudioIdx: audioIdx, Status: "failed", Error: msg})
	m.emit(Progress{MediaID: id, Level: level, AudioIdx: audioIdx, Status: "failed", Error: msg})
}

func (m *Manager) emit(p Progress) {
	if m.OnProgress != nil {
		m.OnProgress(p)
	}
}

func (m *Manager) args(media *store.Media, level delivery.Level, audioIdx int, dir string) []string {
	a := []string{"-hide_banner", "-nostdin", "-v", "error", "-nostats", "-progress", "pipe:1", "-y"}
	if level == delivery.Transcode && m.HWAccel == "vaapi" {
		a = append(a, "-vaapi_device", "/dev/dri/renderD128")
	}
	a = append(a, "-i", media.Path, "-map", "0:v:0")
	if len(media.Audio) > 0 {
		if audioIdx < 0 || audioIdx >= len(media.Audio) {
			audioIdx = 0
		}
		a = append(a, "-map", fmt.Sprintf("0:a:%d", audioIdx))
	}
	a = append(a, "-sn", "-dn", "-map_metadata", "-1")
	switch level {
	case delivery.Remux:
		a = append(a, "-c:v", "copy", "-c:a", "copy")
		a = append(a, videoTag(media)...)
	case delivery.AudioFix:
		a = append(a, "-c:v", "copy")
		a = append(a, videoTag(media)...)
		a = append(a, "-c:a", "aac", "-b:a", "192k", "-ac", "2")
	default: // Transcode
		a = append(a, m.videoEncoder()...)
		if k := m.maxKbps(); k > 0 {
			a = append(a, "-maxrate", fmt.Sprintf("%dk", k), "-bufsize", fmt.Sprintf("%dk", 2*k))
		}
		a = append(a, "-force_key_frames", "expr:gte(t,n_forced*6)", "-c:a", "aac", "-b:a", "192k", "-ac", "2")
	}
	return append(a, "-f", "hls", "-hls_time", "6", "-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4",
		"-hls_segment_filename", filepath.Join(dir, "seg%05d.m4s"), filepath.Join(dir, "index.m3u8"))
}

func (m *Manager) maxKbps() int {
	if m.MaxKbps == nil {
		return 0
	}
	return m.MaxKbps()
}

// videoTag makes copied HEVC playable in Safari and MSE (hvc1, not hev1).
func videoTag(media *store.Media) []string {
	if media.VideoCodec == "hevc" {
		return []string{"-tag:v", "hvc1"}
	}
	return nil
}

func (m *Manager) videoEncoder() []string {
	scale := "scale='min(1920,iw)':-2"
	switch m.HWAccel {
	case "videotoolbox":
		return []string{"-vf", scale + ",format=yuv420p", "-c:v", "h264_videotoolbox", "-b:v", "6000k", "-profile:v", "high"}
	case "nvenc":
		return []string{"-vf", scale + ",format=yuv420p", "-c:v", "h264_nvenc", "-preset", "p5", "-cq", "23", "-profile:v", "high"}
	case "vaapi":
		return []string{"-vf", "format=nv12,hwupload,scale_vaapi=w='min(1920,iw)':h=-2", "-c:v", "h264_vaapi", "-qp", "22"}
	}
	return []string{"-vf", scale + ",format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-profile:v", "high"}
}

// ffmpeg runs a command, reporting progress (0..1) about every two seconds.
func (m *Manager) ffmpeg(ctx context.Context, args []string, durationMs int64, onProgress func(float64)) error {
	cmd := exec.CommandContext(ctx, m.FFmpeg, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &limitWriter{w: &stderr, n: 8 << 10}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	last := time.Time{}
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "out_time_us="); ok && durationMs > 0 && onProgress != nil {
			us, err := strconv.ParseInt(v, 10, 64)
			if err == nil && time.Since(last) > 2*time.Second {
				last = time.Now()
				frac := float64(us/1000) / float64(durationMs)
				onProgress(min(max(frac, 0), 0.99))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		q := p
		if len(q) > l.n {
			q = q[:l.n]
		}
		l.n -= len(q)
		l.w.Write(q)
	}
	return len(p), nil
}

// evict deletes the least recently used renditions until the cache fits.
func (m *Manager) evict(keepID int64) {
	if m.CacheMaxGB == nil {
		return
	}
	limit := int64(m.CacheMaxGB() * (1 << 30))
	if limit <= 0 {
		return
	}
	ctx := context.Background()
	list, err := m.St.ReadyRenditionsLRU(ctx)
	if err != nil {
		return
	}
	var total int64
	for _, r := range list {
		total += r.Size
	}
	for _, r := range list {
		if total <= limit {
			break
		}
		if r.MediaID == keepID {
			continue
		}
		os.RemoveAll(m.Dir(r.MediaID, delivery.Level(r.Level), r.AudioIdx))
		m.St.DeleteRendition(ctx, r.MediaID, r.Level, r.AudioIdx)
		total -= r.Size
		m.Log.Info("evicted rendition", "media", r.MediaID, "level", r.Level)
	}
}

// removeOrphans deletes rendition folders the database no longer knows about.
func (m *Manager) removeOrphans(ctx context.Context) {
	root := filepath.Join(m.DataDir, "hls")
	ids, _ := os.ReadDir(root)
	for _, idDir := range ids {
		id, err := strconv.ParseInt(idDir.Name(), 10, 64)
		subs, _ := os.ReadDir(filepath.Join(root, idDir.Name()))
		for _, sub := range subs {
			lvl, a, ok := strings.Cut(sub.Name(), "-a")
			ai, aerr := strconv.Atoi(a)
			if err == nil && ok && aerr == nil {
				if _, rerr := m.St.Rendition(ctx, id, lvl, ai); rerr == nil {
					continue
				}
			}
			os.RemoveAll(filepath.Join(root, idDir.Name(), sub.Name()))
		}
	}
}

func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// ---------- subtitles ----------

// Subtitle returns the path of a WebVTT file for a text subtitle track,
// extracting it the first time it's asked for.
func (m *Manager) Subtitle(ctx context.Context, media *store.Media, t store.Track) (string, error) {
	if !t.TextSub() {
		return "", errors.New("image subtitles can't be shown as text")
	}
	out := filepath.Join(m.DataDir, "subs", strconv.FormatInt(media.ID, 10), fmt.Sprintf("%s-%d.vtt", t.Kind, t.Idx))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	m.subMu.Lock()
	lk := m.subRun[out]
	if lk == nil {
		lk = &sync.Mutex{}
		m.subRun[out] = lk
	}
	m.subMu.Unlock()
	lk.Lock()
	defer lk.Unlock()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
		return "", err
	}
	tmp := out + ".tmp.vtt"
	var args []string
	if t.Kind == "sidecar" {
		args = []string{"-hide_banner", "-nostdin", "-v", "error", "-y", "-i", t.Path, "-c:s", "webvtt", tmp}
	} else {
		args = []string{"-hide_banner", "-nostdin", "-v", "error", "-y", "-i", media.Path,
			"-map", fmt.Sprintf("0:%d", t.StreamIndex), "-c:s", "webvtt", tmp}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if out2, err := exec.CommandContext(ctx, m.FFmpeg, args...).CombinedOutput(); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("extract subtitles: %v: %s", err, strings.TrimSpace(string(out2)))
	}
	return out, os.Rename(tmp, out)
}

// ---------- MKV support probe ----------

// SamplePath is a one-second H.264/AAC MKV that browsers try to load to find
// out whether they can open Matroska files at all.
func (m *Manager) SamplePath() string { return filepath.Join(m.DataDir, "probe", "sample.mkv") }

func (m *Manager) ensureSample() error {
	p := m.SamplePath()
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp := p + ".tmp.mkv"
	out, err := exec.Command(m.FFmpeg, "-hide_banner", "-nostdin", "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=160x90:rate=10", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-profile:v", "high", "-c:a", "aac", tmp).CombinedOutput()
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("create MKV probe sample (is ffmpeg installed with libx264?): %v: %s", err, out)
	}
	return os.Rename(tmp, p)
}
