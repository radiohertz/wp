// Package room is the single watch room: playback state, sync, chat and presence.
package room

// Playback is the authoritative playback state. Positions are in milliseconds
// of movie time; UpdatedAt is in server wall-clock milliseconds.
type Playback struct {
	MediaID    int64   `json:"mediaId"`
	Title      string  `json:"title"`
	DurationMs int64   `json:"durationMs"`
	Playing    bool    `json:"playing"` // what people asked for
	Stalled    bool    `json:"stalled"` // held paused while someone buffers
	PosMs      int64   `json:"posMs"`   // position at UpdatedAt
	Rate       float64 `json:"rate"`
	UpdatedAt  int64   `json:"updatedAt"`
	Seq        int64   `json:"seq"` // bumps on every change
	AudioIdx   int     `json:"audioIdx"`
	SubKey     string  `json:"subKey"` // "" = subtitles off
}

// Running reports whether the movie clock is advancing.
func (p *Playback) Running() bool { return p.Playing && !p.Stalled && p.MediaID != 0 }

// PositionAt is where the movie is at server time now.
func (p *Playback) PositionAt(now int64) int64 {
	pos := p.PosMs
	if p.Running() {
		pos += int64(float64(now-p.UpdatedAt) * p.Rate)
	}
	return p.clamp(pos)
}

func (p *Playback) clamp(pos int64) int64 {
	if pos < 0 {
		return 0
	}
	if p.DurationMs > 0 && pos > p.DurationMs {
		return p.DurationMs
	}
	return pos
}

// freeze rebases the state at now so a change can be applied.
func (p *Playback) freeze(now int64) {
	p.PosMs = p.PositionAt(now)
	p.UpdatedAt = now
	p.Seq++
}

func (p *Playback) Play(now int64) {
	p.freeze(now)
	if p.DurationMs > 0 && p.PosMs >= p.DurationMs-1000 {
		p.PosMs = 0 // play again from the start
	}
	p.Playing = true
}

func (p *Playback) Pause(now int64) {
	p.freeze(now)
	p.Playing = false
}

func (p *Playback) SeekTo(now, pos int64) {
	p.freeze(now)
	p.PosMs = p.clamp(pos)
}

func (p *Playback) SetStalled(now int64, stalled bool) bool {
	if p.Stalled == stalled {
		return false
	}
	p.freeze(now)
	p.Stalled = stalled
	return true
}

func (p *Playback) Load(now int64, id int64, title string, durationMs int64, audioIdx int, subKey string) {
	*p = Playback{MediaID: id, Title: title, DurationMs: durationMs, Rate: 1, UpdatedAt: now, Seq: p.Seq + 1,
		AudioIdx: audioIdx, SubKey: subKey}
}

// Clear empties the room: no movie loaded.
func (p *Playback) Clear(now int64) {
	*p = Playback{Rate: 1, UpdatedAt: now, Seq: p.Seq + 1}
}

// SetAudio changes the room-wide audio track.
func (p *Playback) SetAudio(now int64, idx int) {
	p.freeze(now)
	p.AudioIdx = idx
}

// SetSub changes the room-wide subtitle track ("" = off).
func (p *Playback) SetSub(now int64, key string) {
	p.freeze(now)
	p.SubKey = key
}

// CheckEnded stops playback when the movie runs out.
func (p *Playback) CheckEnded(now int64) bool {
	if p.Running() && p.DurationMs > 0 && p.PositionAt(now) >= p.DurationMs {
		p.freeze(now)
		p.Playing = false
		return true
	}
	return false
}
