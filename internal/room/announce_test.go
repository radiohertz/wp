package room

import "testing"

func TestAnnouncement(t *testing.T) {
	mk := func(playing bool, pos int64) *Playback {
		p := &Playback{MediaID: 1, DurationMs: 7_200_000, Rate: 1, Playing: playing, PosMs: pos, UpdatedAt: 10_000}
		return p
	}
	cases := []struct {
		name string
		b    burst
		pb   *Playback
		want string
	}{
		{"pause", burst{startPlaying: true, startPos: 60_000, startAt: 10_000, by: "Ann"}, mk(false, 61_000), "Ann paused at 1:01"},
		{"resume", burst{startPlaying: false, startPos: 61_000, startAt: 10_000, by: "Ann"}, mk(true, 61_000), "Ann resumed at 1:01"},
		{"pause then play says nothing", burst{startPlaying: true, startPos: 60_000, startAt: 10_000, by: "Ann"}, mk(true, 60_000), ""},
		{"play then pause says nothing", burst{startPlaying: false, startPos: 60_000, startAt: 10_000, by: "Ann"}, mk(false, 60_500), ""},
		{"jump while playing", burst{startPlaying: true, startPos: 60_000, startAt: 10_000, by: "Bo", jumped: true}, mk(true, 600_000), "Bo jumped to 10:00"},
		{"jump while paused", burst{startPlaying: false, startPos: 60_000, startAt: 10_000, by: "Bo", jumped: true}, mk(false, 600_000), "Bo jumped to 10:00 (paused)"},
		{"jump there and back says nothing", burst{startPlaying: true, startPos: 60_000, startAt: 10_000, by: "Bo", jumped: true}, mk(true, 60_000), ""},
		{"small nudges say nothing", burst{startPlaying: true, startPos: 60_000, startAt: 10_000, by: "Bo"}, mk(true, 70_000), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := announcement(&c.b, c.pb, 10_000); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}
