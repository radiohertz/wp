package library

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"watchparty/internal/store"
	"watchparty/internal/tmdb"
)

type fakeSource struct {
	movies map[string]*tmdb.Movie
	err    error
	calls  int
}

func (f *fakeSource) Match(ctx context.Context, title string, year int) (*tmdb.Movie, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.movies[title], nil
}

func TestEnricherSavesMatchAndMarksMisses(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	md := func(title string, year int) *store.Media {
		return &store.Media{Path: "/movies/" + title + ".mkv", Title: title, Year: year, BitDepth: 8, HasCues: true}
	}
	arrivalID, _ := st.UpsertMedia(ctx, md("Arrival", 2016), nil)
	if _, err := st.UpsertMedia(ctx, md("Unknown Film", 2020), nil); err != nil {
		t.Fatal(err)
	}

	src := &fakeSource{movies: map[string]*tmdb.Movie{
		"Arrival": {ID: 329865, Title: "Arrival", Overview: "A linguist...", VoteAverage: 7.6, Runtime: 116,
			Genres: []tmdb.Genre{{Name: "Science Fiction"}, {Name: ""}}},
	}}
	e := NewEnricher(st, src, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.delay = 0
	changes := 0
	e.OnChange = func() { changes++ }
	e.process(ctx)

	got, err := st.MediaByID(ctx, arrivalID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TMDB == nil || got.TMDB.TmdbID != 329865 || got.TMDB.Title != "Arrival" || got.TMDB.Rating != 7.6 {
		t.Fatalf("metadata: %+v", got.TMDB)
	}
	if len(got.TMDB.Genres) != 1 || got.TMDB.Genres[0] != "Science Fiction" {
		t.Fatalf("genres: %v", got.TMDB.Genres)
	}
	if changes != 1 {
		t.Fatalf("changes=%d, want 1", changes)
	}
	pending, err := st.PendingMetadata(ctx, 10)
	if err != nil || len(pending) != 0 {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
	if src.calls != 2 {
		t.Fatalf("calls=%d, want 2", src.calls)
	}
}

func TestEnricherKeepsPendingOnError(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.UpsertMedia(ctx, &store.Media{Path: "/movies/A.mkv", Title: "A", BitDepth: 8, HasCues: true}, nil); err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{err: errors.New("network down")}
	e := NewEnricher(st, src, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.delay = 0
	e.process(ctx)
	pending, err := st.PendingMetadata(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending=%v err=%v, want retry later", pending, err)
	}
}
