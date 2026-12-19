// Package api is the HTTP surface: JSON endpoints, media files, HLS, the
// WebSocket and the embedded single-page app.
package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"watchparty/internal/auth"
	"watchparty/internal/config"
	"watchparty/internal/delivery"
	"watchparty/internal/library"
	"watchparty/internal/room"
	"watchparty/internal/rtc"
	"watchparty/internal/store"
	"watchparty/internal/tmdb"
	"watchparty/internal/transcode"
)

type Server struct {
	Cfg      *config.Config
	St       *store.Store
	Auth     *auth.Auth
	Room     *room.Room
	Scanner  *library.Scanner
	Enricher *library.Enricher // nil when TMDB metadata is disabled
	TMDB     *tmdb.Client      // nil when TMDB metadata is disabled
	TM       *transcode.Manager
	LK       *rtc.LiveKit // nil when video calls aren't configured
	Log      *slog.Logger
	Web      fs.FS // built frontend (web/dist)
}

func init() {
	mime.AddExtensionType(".mkv", "video/x-matroska")
	mime.AddExtensionType(".m3u8", "application/vnd.apple.mpegurl")
	mime.AddExtensionType(".m4s", "video/iso.segment")
	mime.AddExtensionType(".vtt", "text/vtt; charset=utf-8")
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	sess := s.Auth.RequireSession
	admin := s.Auth.RequireAdmin
	h := func(f http.HandlerFunc) http.Handler { return f }

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/join/{token}", s.joinInfo)
	mux.HandleFunc("GET /api/join/{token}/poster", s.joinPoster)
	mux.HandleFunc("POST /api/join/{token}", s.join)

	mux.Handle("GET /api/library", sess(h(s.library)))
	mux.Handle("GET /api/chat", sess(h(s.chatHistory)))
	mux.Handle("GET /api/rtc/token", sess(h(s.rtcToken)))
	mux.Handle("GET /ws", sess(h(s.ws)))
	mux.Handle("GET /api/picker/details", sess(h(s.pickerDetails)))
	mux.Handle("GET /tmdb/img/{size}/{file}", sess(h(s.tmdbImage)))

	mux.Handle("POST /api/admin/rescan", admin(h(s.rescan)))
	mux.Handle("GET /api/admin/links", admin(h(s.listLinks)))
	mux.Handle("POST /api/admin/links", admin(h(s.createLink)))
	mux.Handle("POST /api/admin/links/{id}/revoke", admin(h(s.revokeLink)))
	mux.Handle("DELETE /api/admin/links/{id}", admin(h(s.deleteLink)))
	mux.Handle("GET /api/admin/settings", admin(h(s.getSettings)))
	mux.Handle("PUT /api/admin/settings", admin(h(s.putSettings)))
	mux.Handle("POST /api/admin/kick", admin(h(s.kick)))
	mux.Handle("POST /api/admin/metadata/refresh", admin(h(s.refreshMetadata)))

	mux.Handle("GET /media/{id}/raw", sess(h(s.rawFile)))
	mux.Handle("GET /media/{id}/poster", sess(h(s.poster)))
	mux.Handle("GET /media/{id}/backdrop", sess(h(s.backdrop)))
	mux.Handle("GET /media/{id}/subs/{file}", sess(h(s.subtitle)))
	mux.Handle("GET /hls/{id}/{rend}/{file}", sess(h(s.hls)))
	mux.Handle("GET /probe/sample.mkv", h(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, s.TM.SamplePath())
	}))

	mux.Handle("/", s.spa())
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
	return json.NewDecoder(r.Body).Decode(v)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// ---------- auth ----------

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password, Name string }
	if readJSON(r, &in) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	switch err := s.Auth.Login(w, r, in.Password, in.Name); {
	case errors.Is(err, auth.ErrRateLimited):
		writeErr(w, 429, err.Error())
	case errors.Is(err, auth.ErrBadPassword):
		writeErr(w, 401, err.Error())
	case err != nil:
		s.Log.Error("login", "err", err)
		writeErr(w, 500, "login failed")
	default:
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.Auth.Logout(w, r)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	se, err := s.Auth.SessionFrom(r)
	if err != nil {
		writeErr(w, 401, "not signed in")
		return
	}
	writeJSON(w, 200, map[string]any{
		"sessionId": se.ID, "name": se.DisplayName, "role": se.Role,
		"calls": s.LK != nil, "tmdb": s.TMDB.Enabled(),
	})
}

func (s *Server) joinInfo(w http.ResponseWriter, r *http.Request) {
	l, err := s.St.LinkByHash(r.Context(), auth.HashToken(r.PathValue("token")))
	status := "invalid"
	if err == nil {
		status = l.Status(time.Now().UnixMilli())
	}
	title, watching := s.Room.NowPlaying()
	if status != "active" {
		writeJSON(w, 200, map[string]any{"valid": false, "status": status})
		return
	}
	var posterID int64
	if id := s.Room.CurrentMediaID(); id != 0 && s.TMDB.Enabled() {
		if m, err := s.St.MediaByID(r.Context(), id); err == nil && m.TMDB != nil && m.TMDB.PosterPath != "" {
			posterID = id
		}
	}
	writeJSON(w, 200, map[string]any{"valid": true, "status": status, "nowPlaying": title, "watching": watching,
		"calls": s.LK != nil, "poster": posterID != 0, "posterId": posterID})
}

// joinPoster serves the poster of the current movie to someone holding an
// active invite link, before they have a session of their own.
func (s *Server) joinPoster(w http.ResponseWriter, r *http.Request) {
	l, err := s.St.LinkByHash(r.Context(), auth.HashToken(r.PathValue("token")))
	if err != nil || l.Status(time.Now().UnixMilli()) != "active" {
		http.NotFound(w, r)
		return
	}
	id := s.Room.CurrentMediaID()
	if id == 0 {
		http.NotFound(w, r)
		return
	}
	s.serveTMDBImage(w, r, id, "w500", func(m *store.Metadata) string { return m.PosterPath })
}

func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if readJSON(r, &in) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	name, ok := auth.CleanName(in.Name)
	if !ok {
		writeErr(w, 400, "Pick a name between 1 and 32 characters.")
		return
	}
	if strings.EqualFold(name, "host") {
		writeErr(w, 400, "That name is reserved.")
		return
	}
	sess, err := s.Auth.Join(w, r, r.PathValue("token"), name)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 410, "This invite link no longer works.")
		return
	}
	if err != nil {
		s.Log.Error("join", "err", err)
		writeErr(w, 500, "could not join")
		return
	}
	writeJSON(w, 200, map[string]any{"sessionId": sess.ID, "name": sess.DisplayName, "role": sess.Role})
}

// ---------- library ----------

type libraryItem struct {
	*store.Media
	Label    delivery.Level               `json:"label"`
	Reason   string                       `json:"reason"`
	Browsers map[string]delivery.Decision `json:"browsers"`
	Prepared []string                     `json:"prepared"`
	// Pickable tracks, labelled the same way the player labels them.
	AudioOptions []room.AudioInfo `json:"audioOptions"`
	SubOptions   []room.SubInfo   `json:"subOptions"`
}

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	list, err := s.St.AllMedia(r.Context())
	if err != nil {
		writeErr(w, 500, "library unavailable")
		return
	}
	maxKbps := s.Room.MaxKbps()
	ready, _ := s.St.ReadyRenditionsLRU(r.Context())
	prepared := map[int64][]string{}
	var cache int64
	for _, rd := range ready {
		cache += rd.Size
		prepared[rd.MediaID] = append(prepared[rd.MediaID], rd.Level)
	}
	items := make([]libraryItem, 0, len(list))
	for _, m := range list {
		it := libraryItem{Media: m, Browsers: map[string]delivery.Decision{}, Prepared: prepared[m.ID]}
		for _, b := range delivery.PresetOrder {
			it.Browsers[b] = delivery.Decide(m, delivery.Presets[b], 0, maxKbps)
		}
		it.AudioOptions, it.SubOptions = room.TrackOptions(m)
		// The label is what Chrome/Edge, most people's browser, will need.
		it.Label, it.Reason = it.Browsers["chrome"].Level, it.Browsers["chrome"].Reason
		if m.ProbeError != "" {
			it.Reason = "The file could not be read."
		}
		items = append(items, it)
	}
	var lastScan int64
	if t := s.Scanner.LastScan(); !t.IsZero() {
		lastScan = t.UnixMilli()
	}
	writeJSON(w, 200, map[string]any{
		"items": items, "nowPlaying": s.Room.CurrentMediaID(), "lastScan": lastScan,
		"cacheBytes": cache, "cacheMaxGb": s.Room.CacheMaxGB(), "moviesDir": s.Cfg.MoviesDir,
		"tmdb": s.TMDB.Enabled(),
	})
}

func (s *Server) rescan(w http.ResponseWriter, r *http.Request) {
	s.Scanner.Trigger()
	writeJSON(w, 202, map[string]bool{"ok": true})
}

func (s *Server) refreshMetadata(w http.ResponseWriter, r *http.Request) {
	if !s.TMDB.Enabled() || s.Enricher == nil {
		writeErr(w, 400, "TMDB metadata isn't configured.")
		return
	}
	if err := s.St.ResetMetadata(r.Context()); err != nil {
		s.Log.Error("reset metadata", "err", err)
		writeErr(w, 500, "could not refresh metadata")
		return
	}
	s.Enricher.Trigger()
	writeJSON(w, 202, map[string]bool{"ok": true})
}

// ---------- links ----------

type linkOut struct {
	*store.ShareLink
	Status string `json:"status"`
}

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	links, err := s.St.Links(r.Context())
	if err != nil {
		writeErr(w, 500, "could not load links")
		return
	}
	counts := s.Room.PeopleByLink()
	now := time.Now().UnixMilli()
	out := make([]linkOut, 0, len(links))
	for _, l := range links {
		l.InRoom = counts[l.ID]
		out = append(out, linkOut{l, l.Status(now)})
	}
	writeJSON(w, 200, map[string]any{"links": out})
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label          string
		ExpiresInHours float64
		MaxUses        int64
	}
	if readJSON(r, &in) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = "Invite"
	}
	if len(label) > 60 {
		writeErr(w, 400, "Label is too long.")
		return
	}
	var exp, max *int64
	if in.ExpiresInHours > 0 {
		t := time.Now().Add(time.Duration(in.ExpiresInHours * float64(time.Hour))).UnixMilli()
		exp = &t
	}
	if in.MaxUses > 0 {
		max = &in.MaxUses
	}
	tok, hash := auth.NewToken()
	l, err := s.St.CreateLink(r.Context(), hash, label, exp, max)
	if err != nil {
		writeErr(w, 500, "could not create link")
		return
	}
	writeJSON(w, 201, map[string]any{"link": linkOut{l, "active"}, "url": s.Cfg.PublicURL + "/join/" + tok})
}

func (s *Server) revokeLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var in struct{ KickSessions bool }
	if !ok || readJSON(r, &in) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if err := s.St.RevokeLink(r.Context(), id, in.KickSessions); err != nil {
		writeErr(w, 500, "could not revoke")
		return
	}
	if in.KickSessions {
		ids, _ := s.St.SessionIDsForLink(r.Context(), id)
		for _, sid := range ids {
			s.Room.Kick(sid, "The invite link you used was revoked.")
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeErr(w, 400, "bad request")
		return
	}
	if err := s.St.DeleteLink(r.Context(), id); err != nil {
		writeErr(w, 500, "could not delete")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- settings & moderation ----------

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"settings": s.Room.Settings(), "hwaccel": s.Cfg.HWAccel, "tmdb": s.TMDB.Enabled()})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in room.Settings
	if readJSON(r, &in) != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if err := s.Room.UpdateSettings(in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"settings": in})
}

func (s *Server) kick(w http.ResponseWriter, r *http.Request) {
	var in struct{ SessionID int64 }
	if readJSON(r, &in) != nil || in.SessionID <= 0 {
		writeErr(w, 400, "bad request")
		return
	}
	if in.SessionID == auth.FromContext(r.Context()).ID {
		writeErr(w, 400, "You can't remove yourself.")
		return
	}
	s.Room.Kick(in.SessionID, "The host removed you from the room.")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- chat, calls, websocket ----------

func (s *Server) chatHistory(w http.ResponseWriter, r *http.Request) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	msgs, err := s.St.Messages(r.Context(), before, 50)
	if err != nil {
		writeErr(w, 500, "could not load chat")
		return
	}
	if msgs == nil {
		msgs = []store.Message{}
	}
	writeJSON(w, 200, map[string]any{"messages": msgs})
}

func (s *Server) rtcToken(w http.ResponseWriter, r *http.Request) {
	if s.LK == nil {
		writeErr(w, 404, "Video calls aren't set up on this server.")
		return
	}
	se := auth.FromContext(r.Context())
	tok, err := s.LK.JoinToken(se.ID, se.DisplayName)
	if err != nil {
		writeErr(w, 500, "could not create call token")
		return
	}
	writeJSON(w, 200, map[string]string{"url": s.Cfg.LiveKitURL, "token": tok, "identity": rtc.Identity(se.ID)})
}

func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	var origins []string
	if s.Cfg.DevProxy != "" {
		if u, err := url.Parse(s.Cfg.DevProxy); err == nil {
			origins = append(origins, u.Host)
		}
	}
	if u, err := url.Parse(s.Cfg.PublicURL); err == nil {
		origins = append(origins, u.Host)
	}
	s.Room.ServeWS(w, r, auth.FromContext(r.Context()), origins)
}

// ---------- media ----------

func (s *Server) rawFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	m, err := s.St.MediaByID(r.Context(), id)
	if err != nil || m.Missing {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(m.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	// ServeContent handles Range requests, which is what lets browsers seek.
	http.ServeContent(w, r, filepath.Base(m.Path), st.ModTime(), f)
}

// ---------- tmdb images ----------

func (s *Server) poster(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.serveTMDBImage(w, r, id, "w500", func(m *store.Metadata) string { return m.PosterPath })
}

func (s *Server) backdrop(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.serveTMDBImage(w, r, id, "w1280", func(m *store.Metadata) string { return m.BackdropPath })
}

func (s *Server) serveTMDBImage(w http.ResponseWriter, r *http.Request, id int64, size string, pick func(*store.Metadata) string) {
	if !s.TMDB.Enabled() {
		http.NotFound(w, r)
		return
	}
	m, err := s.St.MediaByID(r.Context(), id)
	if err != nil || m.TMDB == nil {
		http.NotFound(w, r)
		return
	}
	imgPath := pick(m.TMDB)
	if imgPath == "" {
		http.NotFound(w, r)
		return
	}
	data, ct, err := s.TMDB.Image(r.Context(), size, imgPath)
	if err != nil {
		s.Log.Warn("tmdb image", "media", id, "path", imgPath, "err", err)
		http.NotFound(w, r)
		return
	}
	if ct == "" {
		ct = mime.TypeByExtension(strings.ToLower(filepath.Ext(imgPath)))
	}
	if ct == "" {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

var subFileRe = regexp.MustCompile(`^(subtitle|sidecar)-(\d+)\.vtt$`)

func (s *Server) subtitle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	mm := subFileRe.FindStringSubmatch(r.PathValue("file"))
	if !ok || mm == nil {
		http.NotFound(w, r)
		return
	}
	m, err := s.St.MediaByID(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	idx, _ := strconv.Atoi(mm[2])
	for _, t := range m.Subtitles {
		if t.Kind == mm[1] && t.Idx == idx {
			p, err := s.TM.Subtitle(r.Context(), m, t)
			if err != nil {
				s.Log.Warn("subtitle", "media", id, "err", err)
				http.Error(w, "subtitles unavailable", http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
			w.Header().Set("Cache-Control", "private, max-age=86400")
			http.ServeFile(w, r, p)
			return
		}
	}
	http.NotFound(w, r)
}

var (
	rendRe    = regexp.MustCompile(`^(remux|audiofix|transcode)-a(\d+)$`)
	hlsFileRe = regexp.MustCompile(`^(index\.m3u8|init\.mp4|seg\d{5}\.m4s)$`)
)

func (s *Server) hls(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	rm := rendRe.FindStringSubmatch(r.PathValue("rend"))
	file := r.PathValue("file")
	if !ok || rm == nil || !hlsFileRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	audio, _ := strconv.Atoi(rm[2])
	p := filepath.Join(s.TM.Dir(id, delivery.Level(rm[1]), audio), file)
	if file == "index.m3u8" {
		w.Header().Set("Cache-Control", "no-cache") // grows while preparing
	} else {
		w.Header().Set("Cache-Control", "private, max-age=86400")
	}
	http.ServeFile(w, r, p)
}

// ---------- single-page app ----------

func (s *Server) spa() http.Handler {
	if s.Cfg.DevProxy != "" {
		u, err := url.Parse(s.Cfg.DevProxy)
		if err == nil {
			return httputil.NewSingleHostReverseProxy(u)
		}
	}
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if f, err := s.Web.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			if strings.Contains(path.Base(p), ".") {
				http.NotFound(w, r)
				return
			}
		}
		// App routes (/join/..., /admin/...) all get index.html.
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", csp(s.Cfg.LiveKitURL))
		http.ServeFileFS(w, r, s.Web, "index.html")
	})
}

func csp(livekitURL string) string {
	connect := "'self'"
	if livekitURL != "" {
		if u, err := url.Parse(livekitURL); err == nil {
			connect += " wss://" + u.Host + " https://" + u.Host + " ws://" + u.Host
			// LiveKit Cloud also uses regional hosts under the same domain.
			if parts := strings.SplitN(u.Host, ".", 2); len(parts) == 2 {
				connect += " wss://*." + parts[1] + " https://*." + parts[1]
			}
		}
	}
	return "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
		"media-src 'self' blob:; worker-src 'self' blob:; font-src 'self'; connect-src " + connect +
		"; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
}
