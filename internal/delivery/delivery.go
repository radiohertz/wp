// Package delivery decides how each viewer gets a movie: the original file if
// their browser can play it, otherwise the cheapest fallback that works.
package delivery

import (
	"watchparty/internal/store"
)

type Level string

const (
	Direct     Level = "direct"    // serve the original file
	Remux      Level = "remux"     // same streams, repackaged as HLS
	AudioFix   Level = "audiofix"  // copy video, re-encode audio to AAC
	Transcode  Level = "transcode" // full re-encode to H.264
	Unplayable Level = "unplayable"
)

// Cost orders levels from cheapest to most expensive.
func (l Level) Cost() int {
	switch l {
	case Direct:
		return 0
	case Remux:
		return 1
	case AudioFix:
		return 2
	case Transcode:
		return 3
	}
	return 4
}

// Caps is what a browser reported it can play (see web/src/lib/caps.ts).
type Caps struct {
	MKV   bool            `json:"mkv"`
	MP4   bool            `json:"mp4"`
	WebM  bool            `json:"webm"`
	HLS   bool            `json:"hls"`
	Video map[string]bool `json:"video"` // h264, h264_10, hevc, hevc_10, vp9, av1
	Audio map[string]bool `json:"audio"` // aac, mp3, opus, flac, vorbis, ac3, eac3
}

type Decision struct {
	Level  Level  `json:"level"`
	Reason string `json:"reason"`
}

// VideoKey names a video stream the way Caps does.
func VideoKey(m *store.Media) string {
	switch m.VideoCodec {
	case "h264":
		if m.BitDepth > 8 {
			return "h264_10"
		}
		return "h264"
	case "hevc":
		if m.BitDepth > 8 {
			return "hevc_10"
		}
		return "hevc"
	}
	return m.VideoCodec
}

// Decide picks the cheapest level that this browser can play.
// audioIdx selects the audio track; maxKbps of 0 means no bitrate limit.
func Decide(m *store.Media, c Caps, audioIdx int, maxKbps int) Decision {
	if m.ProbeError != "" || m.VideoCodec == "" {
		return Decision{Unplayable, "the file could not be read"}
	}
	if maxKbps > 0 && m.BitrateKbps > maxKbps {
		return Decision{Transcode, "file bitrate is above the per-viewer limit"}
	}
	if !c.Video[VideoKey(m)] {
		return Decision{Transcode, "browser can't decode " + VideoKey(m) + " video"}
	}
	audioOK, audioCodec := true, ""
	if len(m.Audio) > 0 {
		if audioIdx < 0 || audioIdx >= len(m.Audio) {
			audioIdx = 0
		}
		audioCodec = m.Audio[audioIdx].Codec
		audioOK = c.Audio[audioCodec]
	}
	var containerOK bool
	var containerWhy string
	switch m.Container {
	case "mkv":
		containerOK = c.MKV && m.HasCues
		if !c.MKV {
			containerWhy = "browser can't open MKV files"
		} else if !m.HasCues {
			containerWhy = "file has no seek index"
		}
	case "mp4":
		containerOK, containerWhy = c.MP4, "browser can't open MP4 files"
	case "webm":
		containerOK, containerWhy = c.WebM, "browser can't open WebM files"
	default:
		containerWhy = "browser can't open ." + m.Container + " files"
	}
	firstAudio := audioIdx == 0 || len(m.Audio) == 0

	switch {
	case containerOK && audioOK && firstAudio:
		return Decision{Direct, "plays as is"}
	case !audioOK:
		return Decision{AudioFix, "browser can't play " + audioCodec + " audio"}
	case !firstAudio:
		return Decision{Remux, "browsers only play the first audio track of a file"}
	default:
		return Decision{Remux, containerWhy}
	}
}

// Presets describe typical current browsers, for library labels only.
// Real playback decisions always use the caps each viewer reports.
var Presets = map[string]Caps{
	"chrome": {MKV: true, MP4: true, WebM: true, HLS: true,
		Video: set("h264", "hevc", "hevc_10", "vp9", "av1"),
		Audio: set("aac", "mp3", "opus", "flac", "vorbis")},
	"firefox": {MKV: true, MP4: true, WebM: true, HLS: true,
		Video: set("h264", "vp9", "av1"),
		Audio: set("aac", "mp3", "opus", "flac", "vorbis")},
	"safari": {MKV: false, MP4: true, WebM: true, HLS: true,
		Video: set("h264", "hevc", "hevc_10"),
		Audio: set("aac", "mp3", "opus", "flac", "ac3", "eac3")},
}

var PresetOrder = []string{"chrome", "firefox", "safari"}

func set(keys ...string) map[string]bool {
	m := map[string]bool{}
	for _, k := range keys {
		m[k] = true
	}
	return m
}
