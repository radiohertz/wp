package library

import (
	"encoding/json"
	"testing"
)

func TestParseTitle(t *testing.T) {
	cases := map[string]struct {
		title string
		year  int
	}{
		"/m/Arrival (2016).mkv":                      {"Arrival", 2016},
		"/m/Blade.Runner.2049.2017.1080p.BluRay.mkv": {"Blade Runner 2049", 2017},
		"/m/Heat [1995] Remastered.mkv":              {"Heat", 1995},
		"/m/Some_Home_Video.mp4":                     {"Some Home Video", 0},
	}
	for in, want := range cases {
		title, year := ParseTitle(in)
		if title != want.title || year != want.year {
			t.Errorf("%s: got %q %d, want %q %d", in, title, year, want.title, want.year)
		}
	}
}

func TestFromProbe(t *testing.T) {
	raw := `{"format":{"format_name":"matroska,webm","duration":"7260.5","bit_rate":"12000000"},
	"streams":[
	 {"index":0,"codec_type":"video","codec_name":"hevc","profile":"Main 10","pix_fmt":"yuv420p10le","width":3840,"height":1600},
	 {"index":1,"codec_type":"audio","codec_name":"truehd","channels":8,"tags":{"language":"eng"},"disposition":{"default":1}},
	 {"index":2,"codec_type":"audio","codec_name":"ac3","channels":6,"tags":{"language":"fre","title":"VF"}},
	 {"index":3,"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"eng"}},
	 {"index":4,"codec_type":"subtitle","codec_name":"hdmv_pgs_subtitle","tags":{"language":"und"}},
	 {"index":5,"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}}
	]}`
	var p ffProbe
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	m, tracks := FromProbe(&p, "/m/Heat (1995).mkv")
	if m.Container != "mkv" || m.VideoCodec != "hevc" || m.BitDepth != 10 || m.Width != 3840 {
		t.Fatalf("video: %+v", m)
	}
	if m.DurationMs != 7_260_500 || m.BitrateKbps != 12000 {
		t.Fatalf("format: %d %d", m.DurationMs, m.BitrateKbps)
	}
	if len(tracks) != 4 {
		t.Fatalf("tracks: %d", len(tracks))
	}
	if tracks[1].Kind != "audio" || tracks[1].Idx != 1 || tracks[1].StreamIndex != 2 || tracks[1].Lang != "fre" {
		t.Fatalf("second audio: %+v", tracks[1])
	}
	if !tracks[2].TextSub() || tracks[3].TextSub() || tracks[3].Lang != "" {
		t.Fatalf("subs: %+v %+v", tracks[2], tracks[3])
	}
}

func TestSidecarLang(t *testing.T) {
	if l := sidecarLang("/m/Arrival (2016).mkv", "/m/Arrival (2016).en.srt"); l != "en" {
		t.Fatal(l)
	}
	if l := sidecarLang("/m/Arrival (2016).mkv", "/m/Arrival (2016).srt"); l != "" {
		t.Fatal(l)
	}
}
