package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"watchparty/internal/delivery"
	"watchparty/internal/picker"
	"watchparty/internal/store"
)

// inMsg is any message a browser sends; fields are used per type.
type inMsg struct {
	T        string         `json:"t"`
	C0       float64        `json:"c0"`
	PosMs    *int64         `json:"posMs"`
	MediaID  int64          `json:"mediaId"`
	Waiting  bool           `json:"waiting"`
	Body     string         `json:"body"`
	Caps     *delivery.Caps `json:"caps"`
	AudioIdx *int           `json:"audioIdx"`
	SubKey   *string        `json:"subKey"`
	DriftMs  int            `json:"driftMs"`

	// Movie picker ("picker" messages).
	Action string         `json:"action"`
	Picker *picker.Config `json:"picker"`
	Reel   int            `json:"reel"`
	Held   bool           `json:"held"`
}

// Client is one browser tab. Fields other than send/conn are owned by the room goroutine.
type Client struct {
	sess *store.Session
	conn *websocket.Conn
	send chan []byte

	caps     *delivery.Caps
	src      Source
	waiting  bool
	driftMs  int
	reportAt time.Time
	kicked   bool

	closeOnce sync.Once
	done      chan struct{}
}

func (c *Client) status() string {
	switch {
	case c.src.Status == "unplayable" || c.src.Status == "failed":
		return "unplayable"
	case c.src.Status == "preparing":
		return "preparing"
	case c.src.Status == "none":
		return "idle"
	case c.waiting:
		return "buffering"
	case time.Since(c.reportAt) > 15*time.Second:
		return "idle"
	case c.driftMs > 1000 || c.driftMs < -1000:
		return "behind"
	}
	return "in_sync"
}

// enqueue never blocks the room: a client that can't keep up is dropped.
func (c *Client) enqueue(b []byte) {
	select {
	case c.send <- b:
	default:
		c.close()
	}
}

func (c *Client) close() {
	c.closeOnce.Do(func() { close(c.done) })
}

// closeSoon lets queued messages (like "kicked") flush first.
func (c *Client) closeSoon() {
	c.kicked = true
	time.AfterFunc(300*time.Millisecond, c.close)
}

// ServeWS upgrades the request and runs the connection until it closes.
func (r *Room) ServeWS(w http.ResponseWriter, req *http.Request, sess *store.Session, originPatterns []string) {
	conn, err := websocket.Accept(w, req, &websocket.AcceptOptions{OriginPatterns: originPatterns})
	if err != nil {
		return
	}
	conn.SetReadLimit(64 << 10)
	c := &Client{sess: sess, conn: conn, send: make(chan []byte, 256), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()

	go c.writeLoop(ctx)
	r.join(c)
	defer r.leave(c)

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			break
		}
		var in inMsg
		if json.Unmarshal(data, &in) != nil {
			continue
		}
		if in.T == "ping" {
			// Answer straight away, off the room goroutine, for accurate clock sync.
			c.enqueue(msg("pong", map[string]any{"c0": in.C0, "s": nowMs()}))
			continue
		}
		r.do(func() { r.handle(c, &in) })
		select {
		case <-c.done:
			conn.Close(websocket.StatusPolicyViolation, "closed")
			return
		default:
		}
	}
	c.close()
}

func (c *Client) writeLoop(ctx context.Context) {
	defer c.conn.CloseNow()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.done:
			// Flush what's queued (e.g. a "kicked" notice), then close.
			for {
				select {
				case b := <-c.send:
					wctx, cancel := context.WithTimeout(ctx, time.Second)
					c.conn.Write(wctx, websocket.MessageText, b)
					cancel()
				default:
					c.conn.Close(websocket.StatusNormalClosure, "bye")
					return
				}
			}
		case b := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					c.close()
				}
				return
			}
		}
	}
}
