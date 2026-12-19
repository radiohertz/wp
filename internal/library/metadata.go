package library

import (
	"context"
	"log/slog"
	"time"

	"watchparty/internal/store"
	"watchparty/internal/tmdb"
)

// MetadataSource matches a filename title and year to a movie. It is an
// interface so the enricher can be tested without network access.
type MetadataSource interface {
	Match(ctx context.Context, title string, year int) (*tmdb.Movie, error)
}

// Enricher fills in TMDB metadata for movies in the background, a few at a
// time to stay well inside TMDB's rate limit.
type Enricher struct {
	st  *store.Store
	src MetadataSource
	log *slog.Logger

	trigger  chan struct{}
	delay    time.Duration
	OnChange func()
}

func NewEnricher(st *store.Store, src MetadataSource, log *slog.Logger) *Enricher {
	return &Enricher{st: st, src: src, log: log, trigger: make(chan struct{}, 1),
		delay: 250 * time.Millisecond}
}

// Trigger asks for metadata work soon (non-blocking).
func (e *Enricher) Trigger() {
	select {
	case e.trigger <- struct{}{}:
	default:
	}
}

// Run enriches on start, after scans, and periodically to retry failures.
func (e *Enricher) Run(ctx context.Context) {
	e.Trigger()
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.trigger:
			e.process(ctx)
		case <-ticker.C:
			e.process(ctx)
		}
	}
}

func (e *Enricher) process(ctx context.Context) {
	const batch = 50
	for ctx.Err() == nil {
		pending, err := e.st.PendingMetadata(ctx, batch)
		if err != nil {
			e.log.Error("metadata queue", "err", err)
			return
		}
		if len(pending) == 0 {
			break
		}
		saved := false
		for _, c := range pending {
			if ctx.Err() != nil {
				return
			}
			movie, err := e.src.Match(ctx, c.Title, c.Year)
			if err != nil {
				// Leave the movie queued and try again on the next trigger.
				e.log.Warn("metadata lookup failed", "title", c.Title, "year", c.Year, "err", err)
				if saved && e.OnChange != nil {
					e.OnChange()
				}
				return
			}
			var md *store.Metadata
			if movie != nil {
				md = metadataFrom(movie)
			}
			if err := e.st.SetMediaMetadata(ctx, c.ID, md); err != nil {
				e.log.Error("save metadata", "id", c.ID, "err", err)
				continue
			}
			saved = true
			if e.delay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(e.delay):
				}
			}
		}
		if saved && e.OnChange != nil {
			e.OnChange()
		}
		if !saved {
			// Nothing could be saved (database error); don't spin re-querying.
			return
		}
	}
}

func metadataFrom(m *tmdb.Movie) *store.Metadata {
	genres := make([]string, 0, len(m.Genres))
	for _, g := range m.Genres {
		if g.Name != "" {
			genres = append(genres, g.Name)
		}
	}
	return &store.Metadata{
		TmdbID:       m.ID,
		Title:        m.Title,
		Overview:     m.Overview,
		Tagline:      m.Tagline,
		PosterPath:   m.PosterPath,
		BackdropPath: m.BackdropPath,
		ReleaseDate:  m.ReleaseDate,
		Rating:       m.VoteAverage,
		Votes:        m.VoteCount,
		Runtime:      m.Runtime,
		IMDBID:       m.IMDBID,
		Genres:       genres,
		Christmas:    m.IsChristmas(),
		Directors:    m.Directors(),
		Cast:         m.TopCast(4),
	}
}
