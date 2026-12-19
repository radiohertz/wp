// Package config loads server configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Addr          string // listen address, e.g. ":8080"
	MoviesDir     string // read-only movie folder
	DataDir       string // database, caches
	PublicURL     string // used to build share links, e.g. https://movies.example.com
	AdminPassword string // required on first run; later runs may omit it
	SecureCookies bool

	FFmpeg  string
	FFprobe string
	HWAccel string // none | videotoolbox | nvenc | vaapi

	LiveKitURL    string // wss://xyz.livekit.cloud or wss://your.domain:7880
	LiveKitKey    string
	LiveKitSecret string

	// TMDB metadata (optional). Either a v3 API key or a v4 read access token
	// enables automatic posters, overviews and ratings.
	TMDBAPIKey    string
	TMDBReadToken string
	TMDBLanguage  string

	DevProxy string // if set, non-API requests are proxied here (Vite dev server)
}

func Load() (*Config, error) {
	c := &Config{
		Addr:          env("WP_ADDR", ":8080"),
		MoviesDir:     env("WP_MOVIES_DIR", "./movies"),
		DataDir:       env("WP_DATA_DIR", "./data"),
		PublicURL:     strings.TrimRight(env("WP_PUBLIC_URL", "http://localhost:8080"), "/"),
		AdminPassword: os.Getenv("WP_ADMIN_PASSWORD"),
		FFmpeg:        env("WP_FFMPEG", "ffmpeg"),
		FFprobe:       env("WP_FFPROBE", "ffprobe"),
		HWAccel:       env("WP_HWACCEL", "none"),
		LiveKitURL:    os.Getenv("LIVEKIT_URL"),
		LiveKitKey:    os.Getenv("LIVEKIT_API_KEY"),
		LiveKitSecret: os.Getenv("LIVEKIT_API_SECRET"),
		TMDBAPIKey:    firstEnv("WP_TMDB_API_KEY", "TMDB_API_KEY"),
		TMDBReadToken: firstEnv("WP_TMDB_READ_TOKEN", "TMDB_READ_TOKEN", "TMDB_READ_ACCESS_TOKEN"),
		TMDBLanguage:  env("WP_TMDB_LANGUAGE", "en-US"),
		DevProxy:      os.Getenv("WP_DEV_PROXY"),
	}
	c.SecureCookies = boolEnv("WP_SECURE_COOKIES", strings.HasPrefix(c.PublicURL, "https://"))

	var err error
	if c.MoviesDir, err = filepath.Abs(c.MoviesDir); err != nil {
		return nil, err
	}
	if c.DataDir, err = filepath.Abs(c.DataDir); err != nil {
		return nil, err
	}
	if st, err := os.Stat(c.MoviesDir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("WP_MOVIES_DIR %q is not a readable folder", c.MoviesDir)
	}
	if err := os.MkdirAll(c.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	switch c.HWAccel {
	case "none", "videotoolbox", "nvenc", "vaapi":
	default:
		return nil, errors.New("WP_HWACCEL must be none, videotoolbox, nvenc or vaapi")
	}
	return c, nil
}

func (c *Config) LiveKitEnabled() bool {
	return c.LiveKitURL != "" && c.LiveKitKey != "" && c.LiveKitSecret != ""
}

// TMDBEnabled reports whether movie metadata lookups are configured.
func (c *Config) TMDBEnabled() bool {
	return c.TMDBAPIKey != "" || c.TMDBReadToken != ""
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func boolEnv(k string, def bool) bool {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
