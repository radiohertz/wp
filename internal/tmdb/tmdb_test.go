package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMatchSearchAndDetails(t *testing.T) {
	var gotYear, gotKey, gotLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			gotYear = r.URL.Query().Get("year")
			gotKey = r.URL.Query().Get("api_key")
			gotLang = r.URL.Query().Get("language")
			json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 1, "title": "The Arrival", "release_date": "1996-01-01", "vote_count": 10},
				{"id": 329865, "title": "Arrival", "release_date": "2016-11-10", "vote_count": 15000},
			}})
		case "/movie/329865":
			json.NewEncoder(w).Encode(map[string]any{
				"id": 329865, "title": "Arrival", "overview": "A linguist works with the military.",
				"tagline": "Why are they here?", "poster_path": "/poster.jpg", "backdrop_path": "/backdrop.jpg",
				"release_date": "2016-11-10", "vote_average": 7.6, "vote_count": 15000, "runtime": 116,
				"imdb_id": "tt2543164", "genres": []map[string]any{{"id": 878, "name": "Science Fiction"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("test-key", "", "")
	c.baseURL = srv.URL
	c.http = srv.Client()

	m, err := c.Match(context.Background(), "Arrival", 2016)
	if err != nil {
		t.Fatal(err)
	}
	if m == nil {
		t.Fatal("expected a match")
	}
	if m.ID != 329865 || m.Title != "Arrival" || m.Runtime != 116 || len(m.Genres) != 1 || m.Genres[0].Name != "Science Fiction" {
		t.Fatalf("unexpected movie: %+v", m)
	}
	if gotYear != "2016" || gotKey != "test-key" || gotLang != "en-US" {
		t.Fatalf("search query year=%q key=%q lang=%q", gotYear, gotKey, gotLang)
	}
}

func TestMatchBearerAndYearFallback(t *testing.T) {
	var years []string
	sawBearer := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			if r.Header.Get("Authorization") == "Bearer secret-token" {
				sawBearer = true
			}
			if r.URL.Query().Get("api_key") != "" {
				t.Errorf("api_key should not be sent with a read token")
			}
			y := r.URL.Query().Get("year")
			years = append(years, y)
			if y != "" {
				json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 438631, "title": "Dune", "release_date": "2021-09-15"},
			}})
		case "/movie/438631":
			json.NewEncoder(w).Encode(map[string]any{"id": 438631, "title": "Dune", "runtime": 155})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New("", "secret-token", "")
	c.baseURL = srv.URL
	c.http = srv.Client()

	m, err := c.Match(context.Background(), "Dune", 2020)
	if err != nil || m == nil || m.ID != 438631 {
		t.Fatalf("match: %v %+v", err, m)
	}
	if !sawBearer {
		t.Fatal("expected bearer token")
	}
	if len(years) != 2 || years[0] != "2020" || years[1] != "" {
		t.Fatalf("year filters: %v", years)
	}
}

func TestMatchNoResultsIsNotAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
	}))
	defer srv.Close()
	c := New("key", "", "")
	c.baseURL = srv.URL
	c.http = srv.Client()
	m, err := c.Match(context.Background(), "Nonexistent", 0)
	if err != nil || m != nil {
		t.Fatalf("got %v %v, want nil nil", m, err)
	}
}

func TestImage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w500/poster.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("jpeg-bytes"))
	}))
	defer srv.Close()

	c := New("key", "", "")
	c.imageBase = srv.URL
	c.http = srv.Client()

	data, ct, err := c.Image(context.Background(), "w500", "/poster.jpg")
	if err != nil || string(data) != "jpeg-bytes" || ct != "image/jpeg" {
		t.Fatalf("image: %q %q %v", data, ct, err)
	}
	if _, _, err := c.Image(context.Background(), "w500", "https://evil.example/x.jpg"); err == nil {
		t.Fatal("expected invalid path to be rejected")
	}
	if _, _, err := c.Image(context.Background(), "huge", "/poster.jpg"); err == nil {
		t.Fatal("expected invalid size to be rejected")
	}
}

func TestListsGenresAndCredits(t *testing.T) {
	genreCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/popular":
			json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 1, "title": "Ok", "genre_ids": []int{35}},
				{"id": 2, "title": "Nope", "adult": true},
			}})
		case "/discover/movie":
			if r.URL.Query().Get("with_keywords") != "207317" {
				t.Errorf("christmas keyword: %v", r.URL.Query())
			}
			json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"id": 771, "title": "Home Alone"}}})
		case "/genre/movie/list":
			genreCalls++
			json.NewEncoder(w).Encode(map[string]any{"genres": []map[string]any{{"id": 35, "name": "Comedy"}}})
		case "/movie/771":
			if r.URL.Query().Get("append_to_response") != "keywords,credits" {
				t.Errorf("details should append keywords and credits")
			}
			json.NewEncoder(w).Encode(map[string]any{"id": 771, "title": "Home Alone",
				"keywords": map[string]any{"keywords": []map[string]any{{"id": 207317, "name": "christmas"}}},
				"credits": map[string]any{
					"cast": []map[string]any{{"name": "Macaulay Culkin", "order": 0}, {"name": "Joe Pesci", "order": 1}},
					"crew": []map[string]any{{"name": "Chris Columbus", "job": "Director"}, {"name": "John Hughes", "job": "Writer"}},
				}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New("k", "", "")
	c.baseURL, c.http = srv.URL, srv.Client()
	ctx := context.Background()

	list, err := c.MovieList(ctx, "popular", 1)
	if err != nil || len(list) != 1 || list[0].Title != "Ok" {
		t.Fatalf("list %v %v", list, err)
	}
	if _, err := c.MovieList(ctx, "bogus", 1); err == nil {
		t.Fatal("unknown list accepted")
	}
	if x, err := c.ChristmasMovies(ctx, 1); err != nil || len(x) != 1 {
		t.Fatalf("christmas %v %v", x, err)
	}
	c.GenreNames(ctx)
	if g, _ := c.GenreNames(ctx); g[35] != "Comedy" || genreCalls != 1 {
		t.Fatalf("genres %v calls=%d", g, genreCalls)
	}
	m, err := c.Details(ctx, 771)
	if err != nil || !m.IsChristmas() || m.Directors()[0] != "Chris Columbus" || len(m.TopCast(1)) != 1 {
		t.Fatalf("details %+v %v", m, err)
	}
}
