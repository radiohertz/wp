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
