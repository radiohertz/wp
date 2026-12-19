// Package tmdb is a small client for The Movie Database (TMDB) API. It is
// only used for optional movie metadata: matching library titles to TMDB
// entries, and fetching poster/backdrop images.
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL      = "https://api.themoviedb.org/3"
	defaultImageBaseURL = "https://image.tmdb.org/t/p"
)

// ErrNotConfigured is returned when no API key or read token was set.
var ErrNotConfigured = errors.New("tmdb: not configured")

// Client talks to the TMDB API. Either an API key (v3) or a read access token
// (v4) is enough to enable it.
type Client struct {
	apiKey    string
	readToken string
	language  string
	baseURL   string
	imageBase string
	http      *http.Client
}

func New(apiKey, readToken, language string) *Client {
	if language == "" {
		language = "en-US"
	}
	return &Client{
		apiKey:    strings.TrimSpace(apiKey),
		readToken: strings.TrimSpace(readToken),
		language:  language,
		baseURL:   defaultBaseURL,
		imageBase: defaultImageBaseURL,
		http:      &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) Enabled() bool {
	return c != nil && (c.apiKey != "" || c.readToken != "")
}

// SearchResult is one entry from /search/movie.
type SearchResult struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	ReleaseDate string  `json:"release_date"`
	Overview    string  `json:"overview"`
	PosterPath  string  `json:"poster_path"`
	Backdrop    string  `json:"backdrop_path"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
}

// Movie is the subset of /movie/{id} we keep.
type Movie struct {
	ID           int64   `json:"id"`
	Title        string  `json:"title"`
	Tagline      string  `json:"tagline"`
	Overview     string  `json:"overview"`
	PosterPath   string  `json:"poster_path"`
	BackdropPath string  `json:"backdrop_path"`
	ReleaseDate  string  `json:"release_date"`
	VoteAverage  float64 `json:"vote_average"`
	VoteCount    int     `json:"vote_count"`
	Runtime      int     `json:"runtime"`
	IMDBID       string  `json:"imdb_id"`
	Genres       []Genre `json:"genres"`
}

type Genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Match searches for title (optionally narrowed to year) and returns the best
// matching movie with full details. It returns (nil, nil) when nothing
// plausible was found.
func (c *Client) Match(ctx context.Context, title string, year int) (*Movie, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, nil
	}
	results, err := c.search(ctx, title, year)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 && year > 0 {
		// Filenames sometimes carry a different year than TMDB (editions,
		// regional releases). Try once more without the year filter.
		results, err = c.search(ctx, title, 0)
		if err != nil {
			return nil, err
		}
	}
	if len(results) == 0 {
		return nil, nil
	}
	pick := bestMatch(results, title, year)
	m, err := c.details(ctx, pick.ID)
	if err != nil {
		return nil, err
	}
	return m, nil
}

func (c *Client) search(ctx context.Context, title string, year int) ([]SearchResult, error) {
	q := url.Values{}
	q.Set("query", title)
	q.Set("include_adult", "false")
	if year > 0 {
		q.Set("year", strconv.Itoa(year))
	}
	var out struct {
		Results []SearchResult `json:"results"`
	}
	if err := c.get(ctx, "/search/movie", q, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

func (c *Client) details(ctx context.Context, id int64) (*Movie, error) {
	var out Movie
	if err := c.get(ctx, "/movie/"+strconv.FormatInt(id, 10), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if !c.Enabled() {
		return ErrNotConfigured
	}
	u, err := url.Parse(c.baseURL + path)
	if err != nil {
		return err
	}
	if q == nil {
		q = url.Values{}
	}
	if c.language != "" {
		q.Set("language", c.language)
	}
	if c.readToken == "" {
		q.Set("api_key", c.apiKey)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.readToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.readToken)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tmdb request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("tmdb %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("tmdb response: %w", err)
	}
	return nil
}

var imagePathRe = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$`)

var imageSizes = map[string]bool{
	"w92": true, "w154": true, "w185": true, "w300": true, "w342": true,
	"w500": true, "w780": true, "w1280": true, "original": true,
}

// Image fetches a poster or backdrop. Path is the TMDB file path (for example
// "/abc123.jpg"), size one of TMDB's image widths.
func (c *Client) Image(ctx context.Context, size, path string) ([]byte, string, error) {
	if !imageSizes[size] {
		return nil, "", fmt.Errorf("tmdb: invalid image size %q", size)
	}
	if !imagePathRe.MatchString(path) {
		return nil, "", fmt.Errorf("tmdb: invalid image path %q", path)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.imageBase+"/"+size+path, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("tmdb image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("tmdb image: %s", resp.Status)
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "image/") {
		return nil, "", fmt.Errorf("tmdb image: unexpected content type %q", ct)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, "", fmt.Errorf("tmdb image: %w", err)
	}
	return b, ct, nil
}

func bestMatch(results []SearchResult, title string, year int) SearchResult {
	best := results[0]
	bestScore := matchScore(best, title, year)
	for _, r := range results[1:] {
		if s := matchScore(r, title, year); s > bestScore {
			best, bestScore = r, s
		}
	}
	return best
}

func matchScore(r SearchResult, title string, year int) int {
	score := 0
	if strings.EqualFold(strings.TrimSpace(r.Title), strings.TrimSpace(title)) {
		score += 4
	}
	if year > 0 && releaseYear(r.ReleaseDate) == year {
		score += 3
	}
	if r.VoteCount > 50 {
		score++
	}
	return score
}

func releaseYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}
