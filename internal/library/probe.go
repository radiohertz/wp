package library

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"watchparty/internal/store"
)

type ffStream struct {
	Index       int               `json:"index"`
	CodecType   string            `json:"codec_type"`
	CodecName   string            `json:"codec_name"`
	Profile     string            `json:"profile"`
	PixFmt      string            `json:"pix_fmt"`
	BitsPerRaw  string            `json:"bits_per_raw_sample"`
	Width       int               `json:"width"`
	Height      int               `json:"height"`
	Channels    int               `json:"channels"`
	Tags        map[string]string `json:"tags"`
	Disposition map[string]int    `json:"disposition"`
}

type ffFormat struct {
	FormatName string `json:"format_name"`
	Duration   string `json:"duration"`
	BitRate    string `json:"bit_rate"`
}

type ffProbe struct {
	Streams []ffStream `json:"streams"`
	Format  ffFormat   `json:"format"`
}

// Probe runs ffprobe and fills media fields and tracks.
func Probe(ctx context.Context, ffprobe, path string) (*store.Media, []store.Track, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, ffprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, nil, fmt.Errorf("ffprobe: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	var p ffProbe
	if err := json.Unmarshal(out.Bytes(), &p); err != nil {
		return nil, nil, fmt.Errorf("ffprobe json: %w", err)
	}
	m, tracks := FromProbe(&p, path)
	if m.Container == "mkv" {
		m.HasCues = hasMatroskaCues(path)
	}
	return m, tracks, nil
}

// FromProbe converts ffprobe output into our model (pure; unit-tested).
func FromProbe(p *ffProbe, path string) (*store.Media, []store.Track) {
	m := &store.Media{Path: path, BitDepth: 8, HasCues: true}
	m.Title, m.Year = ParseTitle(path)
	m.Container = containerOf(p.Format.FormatName, path)
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil {
		m.DurationMs = int64(d * 1000)
	}
	if br, err := strconv.Atoi(p.Format.BitRate); err == nil {
		m.BitrateKbps = br / 1000
	}
	var tracks []store.Track
	nAudio, nSub := 0, 0
	for _, s := range p.Streams {
		lang := s.Tags["language"]
		if lang == "und" {
			lang = ""
		}
		switch s.CodecType {
		case "video":
			if m.VideoCodec != "" || s.Disposition["attached_pic"] == 1 {
				continue
			}
			m.VideoCodec, m.VideoProfile = s.CodecName, s.Profile
			m.Width, m.Height = s.Width, s.Height
			m.BitDepth = bitDepth(s)
		case "audio":
			tracks = append(tracks, store.Track{Kind: "audio", Idx: nAudio, StreamIndex: s.Index, Codec: s.CodecName,
				Channels: s.Channels, Lang: lang, Title: s.Tags["title"], Default: s.Disposition["default"] == 1})
			nAudio++
		case "subtitle":
			tracks = append(tracks, store.Track{Kind: "subtitle", Idx: nSub, StreamIndex: s.Index, Codec: s.CodecName,
				Lang: lang, Title: s.Tags["title"], Default: s.Disposition["default"] == 1})
			nSub++
		}
	}
	return m, tracks
}

func containerOf(formatName, path string) string {
	switch {
	case strings.Contains(formatName, "matroska"):
		if strings.EqualFold(filepath.Ext(path), ".webm") {
			return "webm"
		}
		return "mkv"
	case strings.Contains(formatName, "mp4") || strings.Contains(formatName, "mov"):
		return "mp4"
	case strings.Contains(formatName, "avi"):
		return "avi"
	}
	return formatName
}

func bitDepth(s ffStream) int {
	if n, err := strconv.Atoi(s.BitsPerRaw); err == nil && n > 0 {
		return n
	}
	switch {
	case strings.Contains(s.PixFmt, "12"):
		return 12
	case strings.Contains(s.PixFmt, "10"):
		return 10
	}
	return 8
}

var yearRe = regexp.MustCompile(`(?:19|20)\d{2}`)

func isSep(b byte) bool { return strings.IndexByte("()[]. _-", b) >= 0 }

// ParseTitle turns "Arrival (2016) 1080p.mkv" into ("Arrival", 2016). The
// last year-like number wins, so "Blade.Runner.2049.2017" is 2017.
func ParseTitle(path string) (string, int) {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	year, cut := 0, -1
	for _, loc := range yearRe.FindAllStringIndex(name, -1) {
		if loc[0] == 0 || !isSep(name[loc[0]-1]) || (loc[1] < len(name) && !isSep(name[loc[1]])) {
			continue
		}
		year, _ = strconv.Atoi(name[loc[0]:loc[1]])
		cut = loc[0] - 1
	}
	if cut > 0 {
		name = name[:cut]
	}
	name = strings.NewReplacer(".", " ", "_", " ").Replace(name)
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		name = filepath.Base(path)
	}
	return name, year
}
