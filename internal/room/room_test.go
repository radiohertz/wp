package room

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"watchparty/internal/store"
	"watchparty/internal/transcode"
)

type harness struct {
	t    *testing.T
	room *Room
	srv  *httptest.Server
	st   *store.Store
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tm := &transcode.Manager{St: st, Log: log, DataDir: t.TempDir()}
	r := New(st, tm, log)
	r.announceDelay = 100 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Run(ctx)
	// Sessions come from ?id=&role=&name= in tests.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		id, _ := strconv.ParseInt(req.URL.Query().Get("id"), 10, 64)
		r.ServeWS(w, req, &store.Session{ID: id, Role: req.URL.Query().Get("role"), DisplayName: req.URL.Query().Get("name")}, nil)
	}))
	t.Cleanup(srv.Close)
	// A movie the browser can play directly, so no transcoding is involved.
	m := &store.Media{Path: "/movies/Test (2020).mkv", Title: "Test", Year: 2020, DurationMs: 600_000,
		Container: "mkv", VideoCodec: "h264", BitDepth: 8, HasCues: true}
	if _, err := st.UpsertMedia(context.Background(), m, []store.Track{{Kind: "audio", Codec: "aac"}}); err != nil {
		t.Fatal(err)
	}
	// A second movie with two audio tracks and two text subtitle tracks (media id 2).
	m2 := &store.Media{Path: "/movies/Multi (2021).mkv", Title: "Multi", Year: 2021, DurationMs: 600_000,
		Container: "mkv", VideoCodec: "h264", BitDepth: 8, HasCues: true}
	if _, err := st.UpsertMedia(context.Background(), m2, []store.Track{
		{Kind: "audio", Idx: 0, Codec: "aac", Channels: 2, Lang: "en", Default: true},
		{Kind: "audio", Idx: 1, Codec: "aac", Channels: 6, Lang: "fr"},
		{Kind: "subtitle", Idx: 0, Codec: "subrip", Lang: "en", Default: true},
		{Kind: "subtitle", Idx: 1, Codec: "subrip", Lang: "fr"},
	}); err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, room: r, srv: srv, st: st}
}

type wsClient struct {
	t    *testing.T
	conn *websocket.Conn
	msgs chan map[string]any
}

func (h *harness) connect(id int, role, name string) *wsClient {
	h.t.Helper()
	url := strings.Replace(h.srv.URL, "http", "ws", 1) + "/?id=" + strconv.Itoa(id) + "&role=" + role + "&name=" + name
	conn, _, err := websocket.Dial(context.Background(), url, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	c := &wsClient{t: h.t, conn: conn, msgs: make(chan map[string]any, 512)}
	go func() {
		for {
			_, b, err := conn.Read(context.Background())
			if err != nil {
				close(c.msgs)
				return
			}
			var m map[string]any
			json.Unmarshal(b, &m)
			c.msgs <- m
		}
	}()
	h.t.Cleanup(func() { conn.CloseNow() })
	c.send(map[string]any{"t": "caps", "caps": map[string]any{"mkv": true, "mp4": true, "hls": true,
		"video": map[string]bool{"h264": true}, "audio": map[string]bool{"aac": true}}})
	return c
}

func (c *wsClient) send(m map[string]any) {
	b, _ := json.Marshal(m)
	if err := c.conn.Write(context.Background(), websocket.MessageText, b); err != nil {
		c.t.Fatal(err)
	}
}

// waitFor returns the first message of type t that matches ok.
func (c *wsClient) waitFor(t string, ok func(map[string]any) bool) map[string]any {
	c.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case m, open := <-c.msgs:
			if !open {
				c.t.Fatalf("connection closed waiting for %s", t)
			}
			if m["t"] == t && (ok == nil || ok(m)) {
				return m
			}
		case <-timeout:
			c.t.Fatalf("timed out waiting for %s", t)
		}
	}
}

func state(m map[string]any) map[string]any { return m["state"].(map[string]any) }

func TestRoomSyncFlow(t *testing.T) {
	h := newHarness(t)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)

	// Guests can't pick the movie.
	guest.send(map[string]any{"t": "load", "mediaId": 1})
	host.send(map[string]any{"t": "load", "mediaId": 1})
	src := guest.waitFor("source", func(m map[string]any) bool {
		s := m["source"].(map[string]any)
		return s["mediaId"] == 1.0 && s["status"] != "none"
	})
	if s := src["source"].(map[string]any); s["level"] != "direct" || s["url"] != "/media/1/raw" {
		t.Fatalf("guest should get the original file: %v", s)
	}

	guest.send(map[string]any{"t": "play"}) // guests can control by default
	st := host.waitFor("state", func(m map[string]any) bool { return state(m)["playing"] == true })
	if state(st)["stalled"] == true {
		t.Fatal("should not be stalled")
	}

	// Someone buffers: with the default "wait" policy the room holds.
	guest.send(map[string]any{"t": "buffering", "waiting": true})
	host.waitFor("state", func(m map[string]any) bool { return state(m)["stalled"] == true })
	guest.send(map[string]any{"t": "buffering", "waiting": false})
	host.waitFor("state", func(m map[string]any) bool { return state(m)["stalled"] == false && state(m)["playing"] == true })

	// A buffering client that disconnects doesn't hold the room forever.
	guest.send(map[string]any{"t": "buffering", "waiting": true})
	host.waitFor("state", func(m map[string]any) bool { return state(m)["stalled"] == true })
	guest.conn.Close(websocket.StatusNormalClosure, "")
	host.waitFor("state", func(m map[string]any) bool { return state(m)["stalled"] == false })

	// Seek is applied and announced.
	host.send(map[string]any{"t": "seek", "posMs": 120_000})
	host.waitFor("state", func(m map[string]any) bool {
		p := state(m)["posMs"].(float64)
		return p >= 120_000 && p < 121_000
	})
	// Announced once, after a quiet moment.
	host.waitFor("chat", func(m map[string]any) bool {
		return strings.Contains(m["message"].(map[string]any)["body"].(string), "jumped to 2:00")
	})
}

func TestEndMovie(t *testing.T) {
	h := newHarness(t)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)
	host.send(map[string]any{"t": "load", "mediaId": 1})
	guest.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == 1.0 })

	// Guests can't end the movie; the host's end clears it for everyone.
	guest.send(map[string]any{"t": "end"})
	host.send(map[string]any{"t": "end"})
	guest.waitFor("source", func(m map[string]any) bool { return m["source"].(map[string]any)["status"] == "none" })
	st := guest.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == 0.0 })
	if s := state(st); s["playing"] == true || s["title"] != "" {
		t.Fatalf("room should be empty after ending: %v", s)
	}
	guest.waitFor("chat", func(m map[string]any) bool {
		return strings.Contains(m["message"].(map[string]any)["body"].(string), "Host ended")
	})

	// A new movie can be started afterwards.
	host.send(map[string]any{"t": "load", "mediaId": 2})
	guest.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == 2.0 })
}

func TestHostOnlyControl(t *testing.T) {
	h := newHarness(t)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)
	host.send(map[string]any{"t": "load", "mediaId": 1})
	guest.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == 1.0 })

	s := DefaultSettings()
	s.GuestsCanControl = false
	if err := h.room.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
	guest.waitFor("settings", nil)
	guest.send(map[string]any{"t": "play"})
	guest.waitFor("error", nil)
}

func TestChatAndKick(t *testing.T) {
	h := newHarness(t)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)

	guest.send(map[string]any{"t": "chat", "body": "  hello @0:42  "})
	m := host.waitFor("chat", func(m map[string]any) bool { return m["message"].(map[string]any)["kind"] == "chat" })
	if m["message"].(map[string]any)["body"] != "hello @0:42" {
		t.Fatalf("body: %v", m["message"])
	}
	for i := 0; i < 10; i++ {
		guest.send(map[string]any{"t": "chat", "body": "spam"})
	}
	guest.waitFor("error", func(m map[string]any) bool { return strings.Contains(m["error"].(string), "Slow down") })

	h.room.Kick(2, "bye")
	guest.waitFor("kicked", nil)
	host.waitFor("chat", func(m map[string]any) bool {
		return strings.Contains(m["message"].(map[string]any)["body"].(string), "removed")
	})
}

func TestRapidToggleIsQuiet(t *testing.T) {
	h := newHarness(t)
	host := h.connect(1, "admin", "Ann")
	host.waitFor("hello", nil)
	host.send(map[string]any{"t": "load", "mediaId": 1})
	host.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == 1.0 })
	host.send(map[string]any{"t": "play"})
	host.waitFor("chat", func(m map[string]any) bool {
		return m["message"].(map[string]any)["body"] == "Ann resumed at 0:00"
	})
	for i := 0; i < 3; i++ {
		host.send(map[string]any{"t": "pause"})
		host.send(map[string]any{"t": "play"})
	}
	host.send(map[string]any{"t": "pause"})
	// Only the net change is announced: one "paused" line, no resumes.
	m := host.waitFor("chat", func(m map[string]any) bool { return m["message"].(map[string]any)["kind"] == "system" })
	if body := m["message"].(map[string]any)["body"].(string); !strings.HasPrefix(body, "Ann paused at") {
		t.Fatalf("got %q", body)
	}
	time.Sleep(300 * time.Millisecond)
	for {
		select {
		case m := <-host.msgs:
			if m["t"] == "chat" {
				t.Fatalf("extra chat line: %v", m["message"])
			}
		default:
			return
		}
	}
}

func srcOf(m map[string]any) map[string]any { return m["source"].(map[string]any) }

func TestAudioAndSubsSyncAcrossClients(t *testing.T) {
	h := newHarness(t)
	noFallbacks(t, h)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)
	host.send(map[string]any{"t": "load", "mediaId": 2})
	// Defaults: first audio, default subtitle track.
	guest.waitFor("state", func(m map[string]any) bool {
		st := state(m)
		return st["mediaId"] == 2.0 && st["audioIdx"] == 0.0 && st["subKey"] == "subtitle-0"
	})

	// A guest (controls allowed) switches audio: everyone's source follows.
	guest.send(map[string]any{"t": "audio", "audioIdx": 1})
	for _, c := range []*wsClient{host, guest} {
		c.waitFor("state", func(m map[string]any) bool { return state(m)["audioIdx"] == 1.0 })
		c.waitFor("source", func(m map[string]any) bool { return srcOf(m)["audioIdx"] == 1.0 })
	}
	// Invalid index is ignored; valid subs change reaches everyone.
	host.send(map[string]any{"t": "audio", "audioIdx": 9})
	host.send(map[string]any{"t": "subs", "subKey": "bogus"})
	host.send(map[string]any{"t": "subs", "subKey": "subtitle-1"})
	for _, c := range []*wsClient{host, guest} {
		c.waitFor("state", func(m map[string]any) bool { return state(m)["subKey"] == "subtitle-1" && state(m)["audioIdx"] == 1.0 })
	}
	host.send(map[string]any{"t": "subs", "subKey": ""})
	guest.waitFor("state", func(m map[string]any) bool { return state(m)["subKey"] == "" })
}

func TestLoadWithOptions(t *testing.T) {
	h := newHarness(t)
	noFallbacks(t, h)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)
	host.send(map[string]any{"t": "load", "mediaId": 2, "audioIdx": 1, "subKey": ""})
	// load sends each client its source before the new state.
	guest.waitFor("source", func(m map[string]any) bool { return srcOf(m)["audioIdx"] == 1.0 })
	guest.waitFor("state", func(m map[string]any) bool {
		st := state(m)
		return st["mediaId"] == 2.0 && st["audioIdx"] == 1.0 && st["subKey"] == ""
	})
	// Invalid options fall back to defaults.
	host.send(map[string]any{"t": "load", "mediaId": 2, "audioIdx": 7, "subKey": "nope"})
	guest.waitFor("state", func(m map[string]any) bool {
		st := state(m)
		return st["audioIdx"] == 0.0 && st["subKey"] == "subtitle-0"
	})
}

func TestGuestsBlockedFromTrackChanges(t *testing.T) {
	h := newHarness(t)
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)
	host.send(map[string]any{"t": "load", "mediaId": 2})
	guest.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == 2.0 })
	s := DefaultSettings()
	s.GuestsCanControl = false
	if err := h.room.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
	guest.waitFor("settings", nil)
	guest.send(map[string]any{"t": "audio", "audioIdx": 1})
	guest.waitFor("error", nil)
	guest.send(map[string]any{"t": "subs", "subKey": ""})
	guest.waitFor("error", nil)
	var pb Playback
	h.room.do(func() { pb = h.room.pb })
	if pb.AudioIdx != 0 || pb.SubKey != "subtitle-0" {
		t.Fatalf("guest changed tracks: %+v", pb)
	}
}

// noFallbacks keeps non-default audio tracks from starting real transcodes in tests.
func noFallbacks(t *testing.T, h *harness) {
	s := DefaultSettings()
	s.AllowFallbacks = false
	if err := h.room.UpdateSettings(s); err != nil {
		t.Fatal(err)
	}
}
