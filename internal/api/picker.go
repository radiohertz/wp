package api

import (
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"watchparty/internal/picker"
	"watchparty/internal/room"
	"watchparty/internal/store"
	"watchparty/internal/tmdb"
)

// tmdbImgRe limits the image proxy to TMDB's own file names and the sizes the
// picker uses.
var (
	tmdbImgRe    = regexp.MustCompile(`^[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$`)
	tmdbImgSizes = map[string]bool{"w342": true, "w780": true, "w1280": true}
)

// tmdbImage proxies a TMDB poster or backdrop for movies that aren't in the
// library (the picker's TMDB lists), so browsers never call TMDB directly.
func (s *Server) tmdbImage(w http.ResponseWriter, r *http.Request) {
	size, file := r.PathValue("size"), r.PathValue("file")
	if !s.TMDB.Enabled() || !tmdbImgSizes[size] || !tmdbImgRe.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	data, ct, err := s.TMDB.Image(r.Context(), size, "/"+file)
	if err != nil {
		s.Log.Warn("tmdb image", "file", file, "err", err)
		http.NotFound(w, r)
		return
	}
	if ct == "" {
		ct = mime.TypeByExtension(strings.ToLower(filepath.Ext(file)))
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// pickerDetails is what the picker's result screen shows about the winner.
type pickerDetails struct {
	Key       string   `json:"key"`
	MediaID   int64    `json:"mediaId,omitempty"`
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	Tagline   string   `json:"tagline,omitempty"`
	Overview  string   `json:"overview,omitempty"`
	Rating    float64  `json:"rating,omitempty"`
	Votes     int      `json:"votes,omitempty"`
	Runtime   int      `json:"runtime,omitempty"`
	Genres    []string `json:"genres"`
	Directors []string `json:"directors"`
	Cast      []string `json:"cast"`
	Poster    string   `json:"poster,omitempty"`
	Backdrop  string   `json:"backdrop,omitempty"`
	Audio     []string `json:"audio"`
	Subtitles []string `json:"subtitles"`
}

var detailsCache sync.Map // tmdb id -> *tmdb.Movie

// pickerDetails returns details for a candidate key ("m:<id>" or "t:<id>").
func (s *Server) pickerDetails(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	kind, rawID, ok := strings.Cut(key, ":")
	id, err := strconv.ParseInt(rawID, 10, 64)
	if !ok || err != nil || id <= 0 {
		writeErr(w, 400, "bad key")
		return
	}
	switch kind {
	case "m":
		m, err := s.St.MediaByID(r.Context(), id)
		if err != nil {
			writeErr(w, 404, "not found")
			return
		}
		writeJSON(w, 200, s.mediaDetails(key, m))
	case "t":
		// A TMDB movie may still be in the library.
		if all, err := s.St.AllMedia(r.Context()); err == nil {
			for _, m := range all {
				if m.TMDB != nil && m.TMDB.TmdbID == id && !m.Missing {
					writeJSON(w, 200, s.mediaDetails(key, m))
					return
				}
			}
		}
		if !s.TMDB.Enabled() {
			writeErr(w, 404, "not found")
			return
		}
		var mv *tmdb.Movie
		if v, ok := detailsCache.Load(id); ok {
			mv = v.(*tmdb.Movie)
		} else if mv, err = s.TMDB.Details(r.Context(), id); err != nil {
			s.Log.Warn("tmdb details", "id", id, "err", err)
			writeErr(w, 502, "TMDB is unavailable")
			return
		} else {
			detailsCache.Store(id, mv)
		}
		d := pickerDetails{Key: key, Title: mv.Title, Year: yearFrom(mv.ReleaseDate), Tagline: mv.Tagline, Overview: mv.Overview,
			Rating: mv.VoteAverage, Votes: mv.VoteCount, Runtime: mv.Runtime, Directors: mv.Directors(), Cast: mv.TopCast(4),
			Genres: []string{}, Audio: []string{}, Subtitles: []string{}}
		for _, g := range mv.Genres {
			d.Genres = append(d.Genres, g.Name)
		}
		if mv.PosterPath != "" {
			d.Poster = "/tmdb/img/w342" + mv.PosterPath
		}
		if mv.BackdropPath != "" {
			d.Backdrop = "/tmdb/img/w1280" + mv.BackdropPath
		}
		writeJSON(w, 200, d)
	default:
		writeErr(w, 400, "bad key")
	}
}

func (s *Server) mediaDetails(key string, m *store.Media) pickerDetails {
	c := picker.FromMedia(m)
	d := pickerDetails{Key: key, MediaID: m.ID, Title: c.Title, Year: c.Year, Runtime: c.Runtime, Rating: c.Rating,
		Genres: c.Genres, Poster: c.Poster, Directors: []string{}, Cast: []string{}, Audio: []string{}, Subtitles: []string{}}
	if md := m.TMDB; md != nil {
		d.Tagline, d.Overview, d.Votes = md.Tagline, md.Overview, md.Votes
		if md.Directors != nil {
			d.Directors = md.Directors
		}
		if md.Cast != nil {
			d.Cast = md.Cast
		}
		if md.BackdropPath != "" {
			d.Backdrop = fmt.Sprintf("/media/%d/backdrop", m.ID)
		}
	}
	audio, subs := roomTrackOptions(m)
	d.Audio, d.Subtitles = audio, subs
	return d
}

func yearFrom(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func roomTrackOptions(m *store.Media) (audio, subs []string) {
	a, s := room.TrackOptions(m)
	audio, subs = []string{}, []string{}
	for _, t := range a {
		audio = append(audio, t.Label)
	}
	for _, t := range s {
		subs = append(subs, t.Label)
	}
	return
}
