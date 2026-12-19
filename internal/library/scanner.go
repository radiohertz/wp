// Package library scans the movie folder and keeps the database in step with it.
package library

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"watchparty/internal/store"
)

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".webm": true, ".mov": true, ".avi": true}
var subExt = map[string]bool{".srt": true, ".vtt": true, ".ass": true, ".ssa": true}

type Scanner struct {
	dir      string
	ffprobe  string
	st       *store.Store
	log      *slog.Logger
	OnChange func() // called after a scan that changed something

	trigger  chan struct{}
	mu       sync.Mutex
	lastScan time.Time
}

func NewScanner(dir, ffprobe string, st *store.Store, log *slog.Logger) *Scanner {
	return &Scanner{dir: dir, ffprobe: ffprobe, st: st, log: log, trigger: make(chan struct{}, 1)}
}

func (s *Scanner) LastScan() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastScan
}

// Trigger asks for a rescan soon (non-blocking).
func (s *Scanner) Trigger() {
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

// Run scans on start, on file changes (debounced) and every 10 minutes.
func (s *Scanner) Run(ctx context.Context) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		s.log.Warn("file watcher unavailable; relying on periodic rescans", "err", err)
	} else {
		defer w.Close()
		s.watchTree(w, s.dir)
	}
	var events <-chan fsnotify.Event
	if w != nil {
		events = w.Events
	}
	s.scan(ctx)
	periodic := time.NewTicker(10 * time.Minute)
	defer periodic.Stop()
	var debounce <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			if ev.Op&fsnotify.Create != 0 {
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
					s.watchTree(w, ev.Name)
				}
			}
			// Large files take a while to copy; wait for things to settle.
			debounce = time.After(5 * time.Second)
		case <-debounce:
			debounce = nil
			s.scan(ctx)
		case <-s.trigger:
			s.scan(ctx)
		case <-periodic.C:
			s.scan(ctx)
		}
	}
}

func (s *Scanner) watchTree(w *fsnotify.Watcher, root string) {
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != root {
				return filepath.SkipDir
			}
			if err := w.Add(p); err != nil {
				s.log.Warn("watch", "dir", p, "err", err)
			}
		}
		return nil
	})
}

type found struct {
	path     string
	size     int64
	mtime    int64
	sidecars []string
}

func (s *Scanner) walk() (map[string]*found, error) {
	files := map[string]*found{}
	subsByDir := map[string][]string{}
	err := filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entry: skip it
		}
		if strings.HasPrefix(d.Name(), ".") && p != s.dir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if subExt[ext] {
			subsByDir[filepath.Dir(p)] = append(subsByDir[filepath.Dir(p)], p)
			return nil
		}
		if !videoExt[ext] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files[p] = &found{path: p, size: info.Size(), mtime: info.ModTime().UnixMilli()}
		return nil
	})
	// Attach sidecar subtitles: "Movie.srt", "Movie.en.srt", "Movie.English.forced.srt".
	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f.path), filepath.Ext(f.path))
		for _, sp := range subsByDir[filepath.Dir(f.path)] {
			b := filepath.Base(sp)
			if b == stem+filepath.Ext(sp) || strings.HasPrefix(b, stem+".") {
				f.sidecars = append(f.sidecars, sp)
				if st, err := os.Stat(sp); err == nil && st.ModTime().UnixMilli() > f.mtime {
					f.mtime = st.ModTime().UnixMilli() // a new sidecar counts as a change
				}
			}
		}
	}
	return files, err
}

func (s *Scanner) scan(ctx context.Context) {
	start := time.Now()
	files, err := s.walk()
	if err != nil {
		s.log.Error("scan", "err", err)
		return
	}
	known, err := s.st.FileStamps(ctx)
	if err != nil {
		s.log.Error("scan", "err", err)
		return
	}
	changed := 0
	for p, f := range files {
		k, ok := known[p]
		if ok && !k.Missing && k.Size == f.size && k.Mtime == f.mtime {
			continue
		}
		if ok && k.Missing && k.Size == f.size && k.Mtime == f.mtime {
			s.st.SetMissing(ctx, k.ID, false)
			changed++
			continue
		}
		m, tracks, perr := Probe(ctx, s.ffprobe, p)
		if perr != nil {
			s.log.Warn("probe failed", "file", p, "err", perr)
			m = &store.Media{Path: p, ProbeError: perr.Error(), BitDepth: 8, HasCues: true}
			m.Title, m.Year = ParseTitle(p)
		}
		m.Size, m.Mtime = f.size, f.mtime
		for i, sp := range f.sidecars {
			tracks = append(tracks, store.Track{Kind: "sidecar", Idx: i, StreamIndex: -1,
				Codec: strings.TrimPrefix(strings.ToLower(filepath.Ext(sp)), "."), Lang: sidecarLang(f.path, sp),
				Title: filepath.Base(sp), Path: sp})
		}
		if _, err := s.st.UpsertMedia(ctx, m, tracks); err != nil {
			s.log.Error("save media", "file", p, "err", err)
			continue
		}
		changed++
	}
	for p, k := range known {
		if _, ok := files[p]; !ok && !k.Missing {
			s.st.SetMissing(ctx, k.ID, true)
			changed++
		}
	}
	s.mu.Lock()
	s.lastScan = time.Now()
	s.mu.Unlock()
	s.log.Info("library scan", "files", len(files), "changed", changed, "took", time.Since(start).Round(time.Millisecond))
	if changed > 0 && s.OnChange != nil {
		s.OnChange()
	}
}

// sidecarLang reads "en" out of "Movie.en.srt".
func sidecarLang(moviePath, subPath string) string {
	stem := strings.TrimSuffix(filepath.Base(moviePath), filepath.Ext(moviePath))
	rest := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(subPath), stem), filepath.Ext(subPath))
	parts := strings.Split(strings.Trim(rest, "."), ".")
	if len(parts) > 0 && len(parts[0]) >= 2 && len(parts[0]) <= 3 {
		return strings.ToLower(parts[0])
	}
	return ""
}
