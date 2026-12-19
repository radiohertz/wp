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
	"sync"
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

	genreMu sync.Mutex
	genres  map[int]string // movie genre names by id, fetched once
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

	// Filled by append_to_response on the details call.
	Keywords struct {
		Keywords []Keyword `json:"keywords"`
	} `json:"keywords"`
	Credits struct {
		Cast []struct {
			Name  string `json:"name"`
			Order int    `json:"order"`
		} `json:"cast"`
		Crew []struct {
			Name string `json:"name"`
			Job  string `json:"job"`
		} `json:"crew"`
	} `json:"credits"`
}

type Keyword struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ChristmasKeywordID is TMDB's "christmas" keyword.
const ChristmasKeywordID = 207317

// IsChristmas reports whether TMDB tags the movie with the christmas keyword.
func (m *Movie) IsChristmas() bool {
	for _, k := range m.Keywords.Keywords {
		if k.ID == ChristmasKeywordID || strings.EqualFold(k.Name, "christmas") {
			return true
		}
	}
	return false
}

// Directors lists the people credited as director.
func (m *Movie) Directors() []string {
	var out []string
	for _, c := range m.Credits.Crew {
		if c.Job == "Director" && c.Name != "" {
			out = append(out, c.Name)
		}
	}
	return out
}

// TopCast lists the first n billed actors.
func (m *Movie) TopCast(n int) []string {
	var out []string
	for _, c := range m.Credits.Cast {
		if len(out) == n {
			break
		}
		if c.Name != "" {
			out = append(out, c.Name)
		}
	}
	return out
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
	q := url.Values{}
	q.Set("append_to_response", "keywords,credits")
	if err := c.get(ctx, "/movie/"+strconv.FormatInt(id, 10), q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Details fetches one movie with keywords and credits.
func (c *Client) Details(ctx context.Context, id int64) (*Movie, error) {
	return c.details(ctx, id)
}

// ListMovie is one entry of a TMDB movie list or discover result.
type ListMovie struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	ReleaseDate string  `json:"release_date"`
	Overview    string  `json:"overview"`
	PosterPath  string  `json:"poster_path"`
	Backdrop    string  `json:"backdrop_path"`
	VoteAverage float64 `json:"vote_average"`
	VoteCount   int     `json:"vote_count"`
	GenreIDs    []int   `json:"genre_ids"`
	Adult       bool    `json:"adult"`
}

// Year is the release year, or 0 when unknown.
func (m ListMovie) Year() int { return releaseYear(m.ReleaseDate) }

// Lists are the TMDB movie lists the picker can spin through.
var Lists = map[string]string{
	"trending":    "/trending/movie/week",
	"popular":     "/movie/popular",
	"top_rated":   "/movie/top_rated",
	"now_playing": "/movie/now_playing",
	"upcoming":    "/movie/upcoming",
}

// MovieList returns one page (1-based) of a list named in Lists.
func (c *Client) MovieList(ctx context.Context, list string, page int) ([]ListMovie, error) {
	path, ok := Lists[list]
	if !ok {
		return nil, fmt.Errorf("tmdb: unknown list %q", list)
	}
	q := url.Values{}
	q.Set("page", strconv.Itoa(page))
	return c.listPage(ctx, path, q)
}

// ChristmasMovies returns one page of popular movies tagged christmas.
func (c *Client) ChristmasMovies(ctx context.Context, page int) ([]ListMovie, error) {
	q := url.Values{}
	q.Set("with_keywords", strconv.Itoa(ChristmasKeywordID))
	q.Set("sort_by", "popularity.desc")
	q.Set("include_adult", "false")
	q.Set("vote_count.gte", "50")
	q.Set("page", strconv.Itoa(page))
	return c.listPage(ctx, "/discover/movie", q)
}

func (c *Client) listPage(ctx context.Context, path string, q url.Values) ([]ListMovie, error) {
	var out struct {
		Results []ListMovie `json:"results"`
	}
	if err := c.get(ctx, path, q, &out); err != nil {
		return nil, err
	}
	res := out.Results[:0]
	for _, m := range out.Results {
		if !m.Adult && m.Title != "" {
			res = append(res, m)
		}
	}
	return res, nil
}

// GenreNames maps TMDB movie genre ids to names. It is fetched once.
func (c *Client) GenreNames(ctx context.Context) (map[int]string, error) {
	c.genreMu.Lock()
	defer c.genreMu.Unlock()
	if c.genres != nil {
		return c.genres, nil
	}
	var out struct {
		Genres []Genre `json:"genres"`
	}
	if err := c.get(ctx, "/genre/movie/list", nil, &out); err != nil {
		return nil, err
	}
	m := make(map[int]string, len(out.Genres))
	for _, g := range out.Genres {
		m[g.ID] = g.Name
	}
	c.genres = m
	return m, nil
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
