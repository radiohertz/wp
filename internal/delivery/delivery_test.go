package delivery

import (
	"testing"

	"watchparty/internal/store"
)

func movie(container, video string, depth int, audio ...string) *store.Media {
	m := &store.Media{Container: container, VideoCodec: video, BitDepth: depth, HasCues: true, BitrateKbps: 8000}
	for i, a := range audio {
		m.Audio = append(m.Audio, store.Track{Kind: "audio", Idx: i, Codec: a})
	}
	return m
}

func TestDecide(t *testing.T) {
	chrome, firefox, safari := Presets["chrome"], Presets["firefox"], Presets["safari"]
	noCues := movie("mkv", "h264", 8, "aac")
	noCues.HasCues = false
	broken := movie("mkv", "", 8)
	broken.ProbeError = "boom"

	cases := []struct {
		name  string
		m     *store.Media
		caps  Caps
		audio int
		max   int
		want  Level
	}{
		{"h264 aac mkv in chrome plays directly", movie("mkv", "h264", 8, "aac"), chrome, 0, 0, Direct},
		{"h264 aac mkv in firefox plays directly", movie("mkv", "h264", 8, "aac"), firefox, 0, 0, Direct},
		{"h264 aac mkv in safari needs remux", movie("mkv", "h264", 8, "aac"), safari, 0, 0, Remux},
		{"h264 aac mp4 in safari plays directly", movie("mp4", "h264", 8, "aac"), safari, 0, 0, Direct},
		{"ac3 audio in chrome needs audio fix", movie("mkv", "h264", 8, "ac3"), chrome, 0, 0, AudioFix},
		{"dts audio in safari needs audio fix", movie("mkv", "h264", 8, "dts"), safari, 0, 0, AudioFix},
		{"ac3 audio in safari only needs remux", movie("mkv", "h264", 8, "ac3"), safari, 0, 0, Remux},
		{"hevc in firefox needs transcode", movie("mkv", "hevc", 8, "aac"), firefox, 0, 0, Transcode},
		{"hevc 10-bit in chrome plays directly", movie("mkv", "hevc", 10, "aac"), chrome, 0, 0, Direct},
		{"h264 10-bit needs transcode", movie("mkv", "h264", 10, "aac"), chrome, 0, 0, Transcode},
		{"second audio track needs remux", movie("mkv", "h264", 8, "aac", "aac"), chrome, 1, 0, Remux},
		{"second audio track with dts needs audio fix", movie("mkv", "h264", 8, "aac", "dts"), chrome, 1, 0, AudioFix},
		{"no seek index needs remux", noCues, chrome, 0, 0, Remux},
		{"over bitrate limit transcodes", movie("mkv", "h264", 8, "aac"), chrome, 0, 5000, Transcode},
		{"under bitrate limit plays directly", movie("mkv", "h264", 8, "aac"), chrome, 0, 20000, Direct},
		{"avi container needs remux", movie("avi", "h264", 8, "mp3"), chrome, 0, 0, Remux},
		{"no audio plays directly", movie("mp4", "h264", 8), firefox, 0, 0, Direct},
		{"unreadable file", broken, chrome, 0, 0, Unplayable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Decide(c.m, c.caps, c.audio, c.max)
			if got.Level != c.want {
				t.Fatalf("got %s (%s), want %s", got.Level, got.Reason, c.want)
			}
			if got.Reason == "" {
				t.Fatal("missing reason")
			}
		})
	}
}
