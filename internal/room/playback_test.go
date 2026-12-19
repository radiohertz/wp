package room

import "testing"

func TestPlaybackClock(t *testing.T) {
	var p Playback
	p.Load(1000, 7, "Arrival", 60_000, 0, "")
	if p.PositionAt(5000) != 0 {
		t.Fatal("paused movie should not advance")
	}
	p.Play(1000)
	if got := p.PositionAt(11_000); got != 10_000 {
		t.Fatalf("after 10s playing: %d", got)
	}
	p.Pause(11_000)
	if got := p.PositionAt(50_000); got != 10_000 {
		t.Fatalf("paused should hold: %d", got)
	}
	p.SeekTo(50_000, 30_000)
	p.Play(50_000)
	if got := p.PositionAt(55_000); got != 35_000 {
		t.Fatalf("after seek+play: %d", got)
	}
	// Clamped to duration and stops at the end.
	if got := p.PositionAt(500_000); got != 60_000 {
		t.Fatalf("clamp: %d", got)
	}
	if !p.CheckEnded(500_000) || p.Playing {
		t.Fatal("should stop at end")
	}
	// Play at the end restarts from the beginning.
	p.Play(600_000)
	if p.PosMs != 0 {
		t.Fatalf("restart: %d", p.PosMs)
	}
}

func TestPlaybackStall(t *testing.T) {
	var p Playback
	p.Load(0, 1, "x", 100_000, 0, "")
	p.Play(0)
	if !p.SetStalled(4000, true) {
		t.Fatal("stall should change state")
	}
	if p.SetStalled(5000, true) {
		t.Fatal("second stall is a no-op")
	}
	if got := p.PositionAt(20_000); got != 4000 {
		t.Fatalf("stalled clock should hold at 4000, got %d", got)
	}
	if !p.Playing {
		t.Fatal("stall must not change what people asked for")
	}
	p.SetStalled(20_000, false)
	if got := p.PositionAt(21_000); got != 5000 {
		t.Fatalf("resume after stall: %d", got)
	}
}

func TestSeekClamps(t *testing.T) {
	var p Playback
	p.Load(0, 1, "x", 10_000, 0, "")
	p.SeekTo(0, -5)
	if p.PosMs != 0 {
		t.Fatal("negative seek")
	}
	p.SeekTo(0, 99_000)
	if p.PosMs != 10_000 {
		t.Fatal("past end seek")
	}
}

func TestFmtPos(t *testing.T) {
	if fmtPos(2_467_000) != "41:07" || fmtPos(4_212_000) != "1:10:12" {
		t.Fatal(fmtPos(2_467_000), fmtPos(4_212_000))
	}
}
