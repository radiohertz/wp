package room

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"watchparty/internal/delivery"
	"watchparty/internal/picker"
	"watchparty/internal/store"
	"watchparty/internal/transcode"
)

// Settings the admin can change; persisted in the settings table.
type Settings struct {
	GuestsCanControl bool    `json:"guestsCanControl"`
	BufferingPolicy  string  `json:"bufferingPolicy"` // wait | nowait
	MaxBitrateKbps   int     `json:"maxBitrateKbps"`  // 0 = no limit
	AllowFallbacks   bool    `json:"allowFallbacks"`
	CacheMaxGB       float64 `json:"cacheMaxGb"`
}

func DefaultSettings() Settings {
	return Settings{GuestsCanControl: true, BufferingPolicy: "wait", AllowFallbacks: true, CacheMaxGB: 100}
}

// Room owns all live state. Every mutation runs on the Run goroutine via do().
type Room struct {
	st  *store.Store
	tm  *transcode.Manager
	log *slog.Logger

	// OnKick removes a kicked person from the video call (optional).
	OnKick func(sessionID int64)

	ops      chan func()
	clients  map[*Client]struct{}
	pb       Playback
	media    *store.Media // the loaded movie
	settings Settings

	peopleDirty bool
	chatTimes   map[int64][]time.Time
	away        map[int64]time.Time // when a session's last tab left

	burst         *burst        // play/pause/seek commands not yet announced
	announceDelay time.Duration // quiet time before a burst is announced

	// PickerPool builds the movie slot machine's candidates (optional).
	PickerPool PoolFunc
	picker     pickerState
}

// rejoinGrace hides "left"/"joined" lines for reloads and brief disconnects.
const rejoinGrace = 15 * time.Second

func New(st *store.Store, tm *transcode.Manager, log *slog.Logger) *Room {
	r := &Room{st: st, tm: tm, log: log, ops: make(chan func(), 256),
		clients: map[*Client]struct{}{}, chatTimes: map[int64][]time.Time{}, away: map[int64]time.Time{},
		announceDelay: 2500 * time.Millisecond}
	r.settings = r.loadSettings()
	r.restore()
	return r
}

func nowMs() int64 { return time.Now().UnixMilli() }

// do runs f on the room goroutine and waits for it.
func (r *Room) do(f func()) {
	done := make(chan struct{})
	r.ops <- func() { f(); close(done) }
	<-done
}

// post runs f on the room goroutine without waiting.
func (r *Room) post(f func()) {
	select {
	case r.ops <- f:
	default:
		go func() { r.ops <- f }()
	}
}

func (r *Room) Run(ctx context.Context) {
	heartbeat := time.NewTicker(5 * time.Second)
	people := time.NewTicker(time.Second)
	defer heartbeat.Stop()
	defer people.Stop()
	for {
		select {
		case <-ctx.Done():
			r.persist()
			for c := range r.clients {
				c.close()
			}
			return
		case f := <-r.ops:
			f()
		case <-heartbeat.C:
			r.pb.CheckEnded(nowMs())
			if r.pb.MediaID != 0 {
				r.persist() // so a crash or restart resumes close to where we were
			}
			r.broadcastState()
		case <-people.C:
			if r.peopleDirty {
				r.peopleDirty = false
				r.broadcast(msg("people", map[string]any{"people": r.people()}))
			}
		}
	}
}

// ---------- settings & persistence ----------

func (r *Room) loadSettings() Settings {
	s := DefaultSettings()
	if raw := r.st.Setting(context.Background(), "room_settings", ""); raw != "" {
		json.Unmarshal([]byte(raw), &s)
	}
	if s.BufferingPolicy != "nowait" {
		s.BufferingPolicy = "wait"
	}
	return s
}

func (r *Room) Settings() Settings {
	var s Settings
	r.do(func() { s = r.settings })
	return s
}

// SettingsUnsafe reads settings from other goroutines for non-critical values.
func (r *Room) CacheMaxGB() float64 { return r.Settings().CacheMaxGB }
func (r *Room) MaxKbps() int        { return r.Settings().MaxBitrateKbps }

func (r *Room) UpdateSettings(s Settings) error {
	if s.BufferingPolicy != "wait" && s.BufferingPolicy != "nowait" {
		return fmt.Errorf("bufferingPolicy must be wait or nowait")
	}
	if s.MaxBitrateKbps < 0 || s.CacheMaxGB < 1 {
		return fmt.Errorf("invalid limits")
	}
	raw, _ := json.Marshal(s)
	if err := r.st.SetSetting(context.Background(), "room_settings", string(raw)); err != nil {
		return err
	}
	r.do(func() {
		r.settings = s
		r.broadcast(msg("settings", map[string]any{"settings": s}))
		r.recomputeStall()
		for c := range r.clients {
			r.sendSource(c) // bitrate limit or fallbacks may change sources
		}
	})
	return nil
}

// restore reloads the last movie after a restart, paused where it was.
func (r *Room) restore() {
	raw := r.st.Setting(context.Background(), "playback", "")
	if raw == "" {
		r.pb = Playback{Rate: 1}
		return
	}
	var pb Playback
	if json.Unmarshal([]byte(raw), &pb) != nil || pb.MediaID == 0 {
		r.pb = Playback{Rate: 1}
		return
	}
	m, err := r.st.MediaByID(context.Background(), pb.MediaID)
	if err != nil || m.Missing {
		r.pb = Playback{Rate: 1}
		return
	}
	// The snapshot's position is where the movie was when it was saved; time
	// spent with the server down doesn't count. Everyone resumes paused.
	r.media = m
	r.pb = pb
	if !validAudio(m, pb.AudioIdx) {
		r.pb.AudioIdx = defaultAudio(m)
	}
	if !validSub(m, pb.SubKey) {
		r.pb.SubKey = defaultSub(m)
	}
	r.pb.Playing, r.pb.Stalled, r.pb.UpdatedAt = false, false, nowMs()
}

// persist saves a snapshot with the position as of now.
func (r *Room) persist() {
	snap := r.pb
	now := nowMs()
	snap.PosMs, snap.UpdatedAt = snap.PositionAt(now), now
	raw, _ := json.Marshal(snap)
	r.st.SetSetting(context.Background(), "playback", string(raw))
}

// ---------- messages out ----------

func msg(t string, fields map[string]any) []byte {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["t"] = t
	b, _ := json.Marshal(fields)
	return b
}

func (r *Room) stateMsg() []byte {
	return msg("state", map[string]any{"state": r.pb, "serverNow": nowMs()})
}

func (r *Room) broadcast(b []byte) {
	for c := range r.clients {
		c.enqueue(b)
	}
}

func (r *Room) broadcastState() { r.broadcast(r.stateMsg()) }

func (r *Room) changed() {
	r.persist()
	r.broadcastState()
	r.peopleDirty = true
}

// system adds a system line to the chat.
func (r *Room) system(body string) {
	m := &store.Message{Kind: "system", DisplayName: "", Body: body}
	if err := r.st.AddMessage(context.Background(), m); err != nil {
		r.log.Error("save system message", "err", err)
		return
	}
	r.broadcast(msg("chat", map[string]any{"message": m}))
}

func fmtPos(ms int64) string {
	s := ms / 1000
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ---------- people ----------

type Person struct {
	SessionID int64          `json:"sessionId"`
	Name      string         `json:"name"`
	Role      string         `json:"role"`
	Status    string         `json:"status"` // in_sync | behind | buffering | preparing | unplayable | idle
	DriftMs   int            `json:"driftMs"`
	Level     delivery.Level `json:"level,omitempty"`
	Progress  float64        `json:"progress,omitempty"`
	Tabs      int            `json:"tabs"`
}

func (r *Room) people() []Person {
	by := map[int64]*Person{}
	for c := range r.clients {
		p := by[c.sess.ID]
		if p == nil {
			p = &Person{SessionID: c.sess.ID, Name: c.sess.DisplayName, Role: c.sess.Role}
			by[c.sess.ID] = p
		}
		p.Tabs++
		st := c.status()
		if p.Tabs == 1 || st != "in_sync" { // a struggling tab wins
			p.Status, p.DriftMs, p.Progress = st, c.driftMs, c.src.Progress
			p.Level = c.src.Level
		}
	}
	out := make([]Person, 0, len(by))
	for _, p := range by {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Role == "admin") != (out[j].Role == "admin") {
			return out[i].Role == "admin"
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out
}

// PeopleByLink counts people in the room for each share link (for the admin table).
func (r *Room) PeopleByLink() map[int64]int {
	out := map[int64]int{}
	r.do(func() {
		seen := map[int64]bool{}
		for c := range r.clients {
			if c.sess.ShareLinkID != nil && !seen[c.sess.ID] {
				seen[c.sess.ID] = true
				out[*c.sess.ShareLinkID]++
			}
		}
	})
	return out
}

// NowPlaying returns the current title and number of people (for the join page).
func (r *Room) NowPlaying() (title string, watching int) {
	r.do(func() {
		title = r.pb.Title
		seen := map[int64]bool{}
		for c := range r.clients {
			seen[c.sess.ID] = true
		}
		watching = len(seen)
	})
	return
}

func (r *Room) CurrentMediaID() int64 {
	var id int64
	r.do(func() { id = r.pb.MediaID })
	return id
}

// ---------- sources (how each viewer gets the movie) ----------

type SubInfo struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Lang    string `json:"lang"`
	URL     string `json:"url"`
	Default bool   `json:"default"`
}

type AudioInfo struct {
	Idx     int    `json:"idx"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}

type Source struct {
	MediaID    int64          `json:"mediaId"`
	Level      delivery.Level `json:"level"`
	Reason     string         `json:"reason"`
	Kind       string         `json:"kind"` // file | hls | none
	URL        string         `json:"url"`
	Status     string         `json:"status"` // ready | preparing | failed | unplayable | none
	Progress   float64        `json:"progress"`
	Error      string         `json:"error,omitempty"`
	AudioIdx   int            `json:"audioIdx"`
	Audio      []AudioInfo    `json:"audio"`
	Subtitles  []SubInfo      `json:"subtitles"`
	DurationMs int64          `json:"durationMs"`
}

func trackLabel(t store.Track) string {
	var parts []string
	if t.Lang != "" {
		parts = append(parts, langName(t.Lang))
	}
	if t.Title != "" && t.Kind != "sidecar" && !strings.EqualFold(t.Title, langName(t.Lang)) {
		parts = append(parts, t.Title)
	}
	if t.Kind == "audio" {
		parts = append(parts, audioDesc(t))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Track %d", t.Idx+1)
	}
	return strings.Join(parts, " · ")
}

func audioDesc(t store.Track) string {
	ch := ""
	switch t.Channels {
	case 1:
		ch = " mono"
	case 2:
		ch = " stereo"
	case 6:
		ch = " 5.1"
	case 8:
		ch = " 7.1"
	}
	return strings.ToUpper(t.Codec) + ch
}

var langNames = map[string]string{"en": "English", "eng": "English", "fr": "French", "fre": "French", "fra": "French",
	"de": "German", "ger": "German", "deu": "German", "es": "Spanish", "spa": "Spanish", "it": "Italian", "ita": "Italian",
	"ja": "Japanese", "jpn": "Japanese", "ko": "Korean", "kor": "Korean", "zh": "Chinese", "chi": "Chinese", "zho": "Chinese",
	"ru": "Russian", "rus": "Russian", "pt": "Portuguese", "por": "Portuguese", "nl": "Dutch", "dut": "Dutch", "nld": "Dutch",
	"sv": "Swedish", "swe": "Swedish", "hi": "Hindi", "hin": "Hindi", "ar": "Arabic", "ara": "Arabic", "pl": "Polish", "pol": "Polish"}

func langName(code string) string {
	if n, ok := langNames[strings.ToLower(code)]; ok {
		return n
	}
	return code
}

// TrackOptions lists the audio tracks and text subtitle tracks a viewer can pick,
// with the same labels and keys the player uses.
func TrackOptions(m *store.Media) ([]AudioInfo, []SubInfo) {
	var audio []AudioInfo
	var subs []SubInfo
	for _, t := range m.Audio {
		audio = append(audio, AudioInfo{Idx: t.Idx, Label: trackLabel(t), Default: t.Default})
	}
	for _, t := range m.Subtitles {
		if !t.TextSub() {
			continue
		}
		k := subKey(t)
		subs = append(subs, SubInfo{Key: k, Label: trackLabel(t), Lang: t.Lang, Default: t.Default,
			URL: fmt.Sprintf("/media/%d/subs/%s.vtt", m.ID, k)})
	}
	return audio, subs
}

func (r *Room) computeSource(c *Client) Source {
	m := r.media
	if m == nil || r.pb.MediaID == 0 {
		return Source{Kind: "none", Status: "none"}
	}
	src := Source{MediaID: m.ID, AudioIdx: r.pb.AudioIdx, DurationMs: m.DurationMs}
	src.Audio, src.Subtitles = TrackOptions(m)
	if c.caps == nil {
		src.Kind, src.Status = "none", "none" // waiting for the browser to report what it can play
		return src
	}
	d := delivery.Decide(m, *c.caps, r.pb.AudioIdx, r.settings.MaxBitrateKbps)
	src.Level, src.Reason = d.Level, d.Reason
	switch {
	case d.Level == delivery.Unplayable:
		src.Kind, src.Status = "none", "unplayable"
	case d.Level == delivery.Direct:
		src.Kind, src.Status, src.Progress = "file", "ready", 1
		src.URL = fmt.Sprintf("/media/%d/raw", m.ID)
	case !r.settings.AllowFallbacks:
		src.Kind, src.Status = "none", "unplayable"
		src.Reason = d.Reason + " (fallbacks are turned off)"
	default:
		p := r.tm.Ensure(context.Background(), m, d.Level, r.pb.AudioIdx)
		src.Kind, src.Status, src.Progress, src.Error = "hls", p.Status, p.Progress, p.Error
		src.URL = fmt.Sprintf("/hls/%d/%s-a%d/index.m3u8", m.ID, d.Level, r.pb.AudioIdx)
	}
	return src
}

func (r *Room) sendSource(c *Client) {
	c.src = r.computeSource(c)
	c.enqueue(msg("source", map[string]any{"source": c.src}))
	r.peopleDirty = true
}

// OnRenditionProgress is wired to the transcode manager.
func (r *Room) OnRenditionProgress(p transcode.Progress) {
	r.post(func() {
		for c := range r.clients {
			if c.src.MediaID == p.MediaID && c.src.Level == p.Level && c.src.AudioIdx == p.AudioIdx && c.src.Kind == "hls" {
				if p.Status == "cancelled" {
					continue
				}
				c.src.Status, c.src.Progress, c.src.Error = p.Status, p.Progress, p.Error
				c.enqueue(msg("source", map[string]any{"source": c.src}))
				r.peopleDirty = true
			}
		}
	})
}

// OnLibraryChange tells admins the library changed.
func (r *Room) OnLibraryChange() {
	r.post(func() {
		for c := range r.clients {
			if c.sess.Role == "admin" {
				c.enqueue(msg("library", nil))
			}
		}
	})
}

// ---------- commands ----------

func (r *Room) canControl(c *Client) bool {
	return c.sess.Role == "admin" || r.settings.GuestsCanControl
}

func (r *Room) recomputeStall() {
	waiting := false
	if r.settings.BufferingPolicy == "wait" && r.pb.Playing {
		for c := range r.clients {
			if c.waiting {
				waiting = true
				break
			}
		}
	}
	if r.pb.SetStalled(nowMs(), waiting) {
		r.changed()
	}
}

func (r *Room) handle(c *Client, in *inMsg) {
	now := nowMs()
	switch in.T {
	case "caps":
		if in.Caps != nil {
			c.caps = in.Caps
			r.sendSource(c)
		}
	case "audio":
		if r.media == nil || r.pb.MediaID == 0 {
			return
		}
		if !r.canControl(c) {
			c.enqueue(msg("error", map[string]any{"error": "Only the host can control playback right now."}))
			return
		}
		if in.AudioIdx == nil || !validAudio(r.media, *in.AudioIdx) || *in.AudioIdx == r.pb.AudioIdx {
			return
		}
		r.pb.SetAudio(now, *in.AudioIdx)
		r.changed()
		for o := range r.clients {
			r.sendSource(o)
		}
		for _, t := range r.media.Audio {
			if t.Idx == *in.AudioIdx {
				r.system(fmt.Sprintf("%s switched audio to %s", c.sess.DisplayName, trackLabel(t)))
			}
		}
	case "subs":
		if r.media == nil || r.pb.MediaID == 0 {
			return
		}
		if !r.canControl(c) {
			c.enqueue(msg("error", map[string]any{"error": "Only the host can control playback right now."}))
			return
		}
		if in.SubKey == nil || !validSub(r.media, *in.SubKey) || *in.SubKey == r.pb.SubKey {
			return
		}
		r.pb.SetSub(now, *in.SubKey)
		r.changed()
		if *in.SubKey == "" {
			r.system(c.sess.DisplayName + " turned subtitles off")
		} else {
			for _, t := range r.media.Subtitles {
				if t.TextSub() && subKey(t) == *in.SubKey {
					r.system(fmt.Sprintf("%s switched subtitles to %s", c.sess.DisplayName, trackLabel(t)))
				}
			}
		}
	case "play", "pause", "seek":
		if r.pb.MediaID == 0 {
			return
		}
		if !r.canControl(c) {
			c.enqueue(msg("error", map[string]any{"error": "Only the host can control playback right now."}))
			return
		}
		if (in.T == "play" && r.pb.Playing) || (in.T == "pause" && !r.pb.Playing) || (in.T == "seek" && in.PosMs == nil) {
			return
		}
		r.startBurst(now, c.sess.DisplayName)
		switch in.T {
		case "play":
			r.pb.Play(now)
		case "pause":
			r.pb.Pause(now)
		case "seek":
			from := r.pb.PositionAt(now)
			r.pb.SeekTo(now, *in.PosMs)
			if d := r.pb.PosMs - from; d > jumpMs || d < -jumpMs {
				r.burst.jumped = true
			}
		}
		r.changed()
		r.recomputeStall()
	case "load":
		if c.sess.Role != "admin" {
			return
		}
		r.load(c, in.MediaID, in.AudioIdx, in.SubKey)
	case "end":
		if c.sess.Role != "admin" {
			return
		}
		r.endMovie(c.sess.DisplayName)
	case "buffering":
		if c.waiting != in.Waiting {
			c.waiting = in.Waiting
			r.peopleDirty = true
			r.recomputeStall()
		}
	case "report":
		c.driftMs, c.reportAt = in.DriftMs, time.Now()
		r.peopleDirty = true
	case "chat":
		r.chat(c, in)
	case "picker":
		r.handlePicker(c, in)
	case "typing":
		for o := range r.clients {
			if o.sess.ID != c.sess.ID {
				o.enqueue(msg("typing", map[string]any{"sessionId": c.sess.ID, "name": c.sess.DisplayName}))
			}
		}
	}
}

func (r *Room) load(c *Client, id int64, audio *int, sub *string) {
	if e := r.loadAs(c.sess.DisplayName, id, audio, sub); e != "" {
		c.enqueue(msg("error", map[string]any{"error": e}))
	}
}

// loadAs starts a movie for everyone on behalf of by. It returns an error
// message for the person who asked, or "".
func (r *Room) loadAs(by string, id int64, audio *int, sub *string) string {
	m, err := r.st.MediaByID(context.Background(), id)
	if err != nil || m.Missing {
		return "That movie isn't available."
	}
	r.media = m
	r.burst = nil
	a, sk := defaultAudio(m), defaultSub(m)
	if audio != nil && validAudio(m, *audio) {
		a = *audio
	}
	if sub != nil && validSub(m, *sub) {
		sk = *sub
	}
	r.pb.Load(nowMs(), m.ID, displayTitle(m), m.DurationMs, a, sk)
	r.st.TouchPlayed(context.Background(), m.ID)
	r.tm.CancelExcept(m.ID)
	for o := range r.clients {
		o.waiting = false
		r.sendSource(o)
	}
	r.changed()
	r.system(fmt.Sprintf("%s started %s", by, displayTitle(m)))
	return ""
}

// endMovie stops the current movie for everyone and leaves the room empty.
func (r *Room) endMovie(by string) {
	if r.pb.MediaID == 0 {
		return
	}
	title := r.pb.Title
	r.pb.Clear(nowMs())
	r.media = nil
	r.burst = nil
	r.tm.CancelExcept(0)
	for o := range r.clients {
		o.waiting = false
		r.sendSource(o)
	}
	r.changed()
	r.system(fmt.Sprintf("%s ended %s", by, title))
}

func subKey(t store.Track) string { return t.Kind + "-" + strconv.Itoa(t.Idx) }

func validAudio(m *store.Media, idx int) bool {
	if len(m.Audio) == 0 {
		return idx == 0
	}
	for _, t := range m.Audio {
		if t.Idx == idx {
			return true
		}
	}
	return false
}

func validSub(m *store.Media, key string) bool {
	if key == "" {
		return true
	}
	for _, t := range m.Subtitles {
		if t.TextSub() && subKey(t) == key {
			return true
		}
	}
	return false
}

func defaultSub(m *store.Media) string {
	for _, t := range m.Subtitles {
		if t.TextSub() && t.Default {
			return subKey(t)
		}
	}
	return ""
}

func defaultAudio(m *store.Media) int {
	for _, t := range m.Audio {
		if t.Default {
			return t.Idx
		}
	}
	return 0
}

func displayTitle(m *store.Media) string {
	if m.Year > 0 {
		return fmt.Sprintf("%s (%d)", m.Title, m.Year)
	}
	return m.Title
}

func (r *Room) chat(c *Client, in *inMsg) {
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return
	}
	if utf8.RuneCountInString(body) > 1000 {
		c.enqueue(msg("error", map[string]any{"error": "Message is too long (1000 characters max)."}))
		return
	}
	// At most 8 messages per 10 seconds per person.
	cut := time.Now().Add(-10 * time.Second)
	recent := r.chatTimes[c.sess.ID][:0]
	for _, t := range r.chatTimes[c.sess.ID] {
		if t.After(cut) {
			recent = append(recent, t)
		}
	}
	if len(recent) >= 8 {
		r.chatTimes[c.sess.ID] = recent
		c.enqueue(msg("error", map[string]any{"error": "Slow down a little."}))
		return
	}
	r.chatTimes[c.sess.ID] = append(recent, time.Now())
	m := &store.Message{SessionID: c.sess.ID, DisplayName: c.sess.DisplayName, Kind: "chat", Body: body}
	if r.pb.MediaID != 0 {
		pos := r.pb.PositionAt(nowMs())
		m.MediaPosMs = &pos
	}
	if err := r.st.AddMessage(context.Background(), m); err != nil {
		r.log.Error("save chat", "err", err)
		return
	}
	r.broadcast(msg("chat", map[string]any{"message": m}))
}

// startBurst records the state before the first command of a burst and
// (re)arms the timer that posts one summary line once things go quiet.
func (r *Room) startBurst(now int64, by string) {
	if r.burst == nil {
		r.burst = &burst{startPlaying: r.pb.Playing, startPos: r.pb.PositionAt(now), startAt: now}
	}
	r.burst.by = by
	r.burst.gen++
	gen := r.burst.gen
	time.AfterFunc(r.announceDelay, func() {
		r.post(func() {
			if r.burst == nil || r.burst.gen != gen {
				return // more commands came in; a later timer will post
			}
			b := r.burst
			r.burst = nil
			if line := announcement(b, &r.pb, nowMs()); line != "" {
				r.system(line)
			}
		})
	})
}

// Kick disconnects a session and stops it from reconnecting.
func (r *Room) Kick(sessionID int64, reason string) {
	r.st.RevokeSession(context.Background(), sessionID)
	r.do(func() {
		name := ""
		for c := range r.clients {
			if c.sess.ID == sessionID {
				name = c.sess.DisplayName
				c.enqueue(msg("kicked", map[string]any{"reason": reason}))
				c.closeSoon()
			}
		}
		if name != "" {
			r.system(name + " was removed from the room")
		}
	})
	if r.OnKick != nil {
		go r.OnKick(sessionID)
	}
}

// ---------- joining & leaving ----------

func (r *Room) join(c *Client) {
	r.do(func() {
		first := true
		for o := range r.clients {
			if o.sess.ID == c.sess.ID {
				first = false
			}
		}
		r.clients[c] = struct{}{}
		c.enqueue(msg("hello", map[string]any{
			"you":       map[string]any{"sessionId": c.sess.ID, "name": c.sess.DisplayName, "role": c.sess.Role},
			"state":     r.pb,
			"serverNow": nowMs(),
			"settings":  r.settings,
			"people":    r.people(),
			"picker":    r.pickerView(),
		}))
		c.src = r.computeSource(c)
		c.enqueue(msg("source", map[string]any{"source": c.src}))
		if _, wasAway := r.away[c.sess.ID]; first && !wasAway {
			r.system(c.sess.DisplayName + " joined")
		}
		delete(r.away, c.sess.ID)
		r.peopleDirty = true
		if g := r.picker.game; g != nil && first {
			if g.Join(picker.Player{SessionID: c.sess.ID, Name: c.sess.DisplayName}) {
				r.broadcastPicker()
			}
		}
	})
}

func (r *Room) leave(c *Client) {
	r.do(func() {
		if _, ok := r.clients[c]; !ok {
			return
		}
		delete(r.clients, c)
		still := false
		for o := range r.clients {
			if o.sess.ID == c.sess.ID {
				still = true
			}
		}
		if !still {
			if g := r.picker.game; g != nil {
				g.SetPresent(c.sess.ID, false)
			}
		}
		if !still && !c.kicked {
			id, name, at := c.sess.ID, c.sess.DisplayName, time.Now()
			r.away[id] = at
			time.AfterFunc(rejoinGrace, func() {
				r.post(func() {
					if t, ok := r.away[id]; ok && t.Equal(at) {
						delete(r.away, id)
						r.system(name + " left")
					}
				})
			})
		}
		r.peopleDirty = true
		r.recomputeStall()
	})
}
