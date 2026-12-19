package room

import "fmt"

// A burst of play/pause/seek commands becomes one chat line, posted once
// things have been quiet for a moment and describing only the net change.
// Pausing and resuming within the burst says nothing at all.

// burst remembers where playback was when the first command of a burst arrived.
type burst struct {
	startPlaying bool
	startPos     int64
	startAt      int64
	by           string // who sent the last command
	jumped       bool   // a seek of more than jumpMs happened
	gen          int    // invalidates older flush timers
}

const jumpMs = 15_000

// announcement describes what changed between the start of a burst and now,
// or returns "" when nothing worth mentioning happened.
func announcement(b *burst, pb *Playback, now int64) string {
	expected := b.startPos
	if b.startPlaying {
		expected += now - b.startAt
	}
	pos := pb.PositionAt(now)
	moved := pos - expected
	jumped := b.jumped && (moved > jumpMs || moved < -jumpMs)
	switch {
	case jumped && pb.Playing:
		return fmt.Sprintf("%s jumped to %s", b.by, fmtPos(pos))
	case jumped:
		return fmt.Sprintf("%s jumped to %s (paused)", b.by, fmtPos(pos))
	case pb.Playing && !b.startPlaying:
		return fmt.Sprintf("%s resumed at %s", b.by, fmtPos(pos))
	case !pb.Playing && b.startPlaying:
		return fmt.Sprintf("%s paused at %s", b.by, fmtPos(pos))
	}
	return ""
}
