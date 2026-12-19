package picker

import (
	"context"
	"testing"

	"watchparty/internal/store"
	"watchparty/internal/tmdb"
)

type fakeLib []*store.Media

func (f fakeLib) AllMedia(context.Context) ([]*store.Media, error) { return f, nil }

type fakeLists struct{ pages int }

func (f *fakeLists) Enabled() bool { return true }
func (f *fakeLists) GenreNames(context.Context) (map[int]string, error) {
	return map[int]string{35: "Comedy", 878: "Science Fiction"}, nil
}
func (f *fakeLists) MovieList(_ context.Context, list string, page int) ([]tmdb.ListMovie, error) {
	f.pages++
	if page > 1 {
		return nil, nil
	}
	return []tmdb.ListMovie{
		{ID: 329865, Title: "Arrival", ReleaseDate: "2016-11-10", GenreIDs: []int{878}, PosterPath: "/a.jpg"},
		{ID: 771, Title: "Home Alone", ReleaseDate: "1990-11-16", GenreIDs: []int{35}},
	}, nil
}
func (f *fakeLists) ChristmasMovies(context.Context, int) ([]tmdb.ListMovie, error) {
	return []tmdb.ListMovie{{ID: 771, Title: "Home Alone"}, {ID: 9479, Title: "The Nightmare Before Christmas"}}, nil
}

func TestPoolFromLibrary(t *testing.T) {
	lib := fakeLib{
		{ID: 1, Title: "arrival", Year: 2016, DurationMs: 116 * 60000, TMDB: &store.Metadata{TmdbID: 329865, Title: "Arrival",
			ReleaseDate: "2016-11-10", Genres: []string{"Science Fiction"}, PosterPath: "/a.jpg", Rating: 7.6}},
		{ID: 2, Title: "Elf", Year: 2003},
		{ID: 3, Title: "Gone", Missing: true},
		{ID: 4, Title: "Broken", ProbeError: "bad file"},
	}
	got, err := (&Pool{Lib: lib}).Build(context.Background(), Config{Source: "library"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 playable movies, got %d", len(got))
	}
	if a := got[0]; a.Key != "m:1" || a.Poster != "/media/1/poster" || a.Runtime != 116 || a.Christmas {
		t.Fatalf("arrival: %+v", a)
	}
	if e := got[1]; e.Poster != "" || e.Christmas {
		t.Fatalf("elf: %+v", e)
	}
	if !FromMedia(&store.Media{Title: "Elf: A Christmas Story"}).Christmas {
		t.Fatal("title fallback for Christmas")
	}
}

func TestPoolFromTMDB(t *testing.T) {
	lib := fakeLib{{ID: 7, Title: "Arrival", DurationMs: 116 * 60000, TMDB: &store.Metadata{TmdbID: 329865}}}
	lists := &fakeLists{}
	p := &Pool{Lib: lib, TMDB: lists}
	got, err := p.Build(context.Background(), Config{Source: "tmdb", List: "popular", Christmas: XmasReel})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 movies (deduped), got %d: %+v", len(got), got)
	}
	by := map[string]Candidate{}
	for _, c := range got {
		by[c.Title] = c
	}
	if a := by["Arrival"]; a.MediaID != 7 || a.Poster != "/tmdb/img/w342/a.jpg" || a.Genres[0] != "Science Fiction" {
		t.Fatalf("arrival should be playable from the library: %+v", a)
	}
	if !by["Home Alone"].Christmas || !by["The Nightmare Before Christmas"].Christmas || by["Arrival"].Christmas {
		t.Fatalf("christmas flags: %+v", by)
	}

	only, _ := p.Build(context.Background(), Config{Source: "tmdb", List: "popular", Christmas: XmasOnly})
	if len(only) != 2 {
		t.Fatalf("only Christmas should skip the list: %+v", only)
	}
	if _, err := (&Pool{Lib: lib}).Build(context.Background(), Config{Source: "tmdb"}); err == nil {
		t.Fatal("TMDB source without TMDB should fail")
	}
}
