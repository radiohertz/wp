package picker

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"watchparty/internal/store"
	"watchparty/internal/tmdb"
)

// Library lists the movies on disk.
type Library interface {
	AllMedia(ctx context.Context) ([]*store.Media, error)
}

// Lists fetches TMDB lists. *tmdb.Client implements it.
type Lists interface {
	Enabled() bool
	MovieList(ctx context.Context, list string, page int) ([]tmdb.ListMovie, error)
	ChristmasMovies(ctx context.Context, page int) ([]tmdb.ListMovie, error)
	GenreNames(ctx context.Context) (map[int]string, error)
}

// Pool builds the candidates for a game.
type Pool struct {
	Lib  Library
	TMDB Lists // nil when TMDB isn't configured
}

// listPages is how many pages (20 movies each) of a TMDB list to spin through.
const listPages = 3

// Build returns the movies the reels can land on for cfg.
func (p *Pool) Build(ctx context.Context, cfg Config) ([]Candidate, error) {
	media, err := p.Lib.AllMedia(ctx)
	if err != nil {
		return nil, fmt.Errorf("read library: %w", err)
	}
	if cfg.Source == "tmdb" {
		return p.fromTMDB(ctx, cfg, media)
	}
	var out []Candidate
	for _, m := range media {
		if m.Missing || m.ProbeError != "" {
			continue
		}
		out = append(out, FromMedia(m))
	}
	return out, nil
}

// xmasTitle catches Christmas movies TMDB hasn't tagged (or that were
// matched before keywords were stored).
var xmasTitle = regexp.MustCompile(`(?i)\b(christmas|xmas|santa|grinch|scrooge|nutcracker)\b`)

// FromMedia turns a library movie into a candidate, preferring TMDB's data.
func FromMedia(m *store.Media) Candidate {
	c := Candidate{Key: "m:" + strconv.FormatInt(m.ID, 10), MediaID: m.ID, Title: m.Title, Year: m.Year,
		Runtime: int(m.DurationMs / 60000), Genres: []string{}}
	if md := m.TMDB; md != nil {
		c.TmdbID = md.TmdbID
		if md.Title != "" {
			c.Title = md.Title
		}
		if y := yearOf(md.ReleaseDate); y > 0 {
			c.Year = y
		}
		if md.Runtime > 0 {
			c.Runtime = md.Runtime
		}
		c.Rating = md.Rating
		if md.Genres != nil {
			c.Genres = md.Genres
		}
		c.Christmas = md.Christmas
		if md.PosterPath != "" {
			c.Poster = fmt.Sprintf("/media/%d/poster", m.ID)
		}
	}
	c.Christmas = c.Christmas || xmasTitle.MatchString(c.Title)
	return c
}

func (p *Pool) fromTMDB(ctx context.Context, cfg Config, media []*store.Media) ([]Candidate, error) {
	if p.TMDB == nil || !p.TMDB.Enabled() {
		return nil, errors.New("TMDB isn't configured on this server.")
	}
	names, err := p.TMDB.GenreNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("tmdb genres: %w", err)
	}
	// Movies in the library can be played straight away.
	inLib := map[int64]*store.Media{}
	for _, m := range media {
		if m.TMDB != nil && m.TMDB.TmdbID != 0 && !m.Missing && m.ProbeError == "" {
			inLib[m.TMDB.TmdbID] = m
		}
	}
	seen := map[int64]int{}
	var out []Candidate
	add := func(list []tmdb.ListMovie, xmas bool) {
		for _, lm := range list {
			if i, ok := seen[lm.ID]; ok {
				out[i].Christmas = out[i].Christmas || xmas
				continue
			}
			c := Candidate{Key: "t:" + strconv.FormatInt(lm.ID, 10), TmdbID: lm.ID, Title: lm.Title,
				Year: lm.Year(), Rating: lm.VoteAverage, Genres: []string{}, Christmas: xmas || xmasTitle.MatchString(lm.Title)}
			for _, id := range lm.GenreIDs {
				if n := names[id]; n != "" {
					c.Genres = append(c.Genres, n)
				}
			}
			if lm.PosterPath != "" {
				c.Poster = "/tmdb/img/w342" + lm.PosterPath
			}
			if m := inLib[lm.ID]; m != nil {
				c.MediaID = m.ID
				c.Runtime = int(m.DurationMs / 60000)
			}
			seen[lm.ID] = len(out)
			out = append(out, c)
		}
	}
	if cfg.Christmas != XmasOnly {
		for page := 1; page <= listPages; page++ {
			list, err := p.TMDB.MovieList(ctx, cfg.List, page)
			if err != nil {
				if page == 1 {
					return nil, fmt.Errorf("tmdb list: %w", err)
				}
				break
			}
			add(list, false)
		}
	}
	if cfg.Christmas != XmasOff {
		pages := 1
		if cfg.Christmas == XmasOnly {
			pages = listPages
		}
		for page := 1; page <= pages; page++ {
			list, err := p.TMDB.ChristmasMovies(ctx, page)
			if err != nil {
				break
			}
			add(list, true)
		}
	}
	return out, nil
}

func yearOf(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}
