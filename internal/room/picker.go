package room

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"watchparty/internal/picker"
)

// PoolFunc builds the movies a picker game spins through. It runs off the
// room goroutine because it may call TMDB.
type PoolFunc func(ctx context.Context, cfg picker.Config) ([]picker.Candidate, error)

// pickerState is the room's slot machine, if one is running.
type pickerState struct {
	game     *picker.Game
	gen      int  // bumps with every new game, so stale timers do nothing
	starting bool // a pool is being built
	autoplay bool // the winner starts playing on its own unless cancelled
}

// How long browsers spend animating, so timers don't cut animations short.
const (
	finalSpinMs    = 2600
	autoplayWaitMs = 5000
	timeoutLockMs  = 2500 // after an automatic spin, before locking it in
)

func (r *Room) pickerView() any {
	if r.picker.game == nil {
		return nil
	}
	v := r.picker.game.View()
	return map[string]any{"game": v, "autoplay": r.picker.autoplay}
}

func (r *Room) broadcastPicker() {
	r.broadcast(msg("picker", map[string]any{"picker": r.pickerView(), "serverNow": nowMs()}))
}

func (r *Room) pickerError(c *Client, err error) {
	c.enqueue(msg("error", map[string]any{"error": err.Error()}))
}

// handlePicker runs a slot machine command from a browser.
func (r *Room) handlePicker(c *Client, in *inMsg) {
	now := nowMs()
	g := r.picker.game
	sid := c.sess.ID
	var err error
	switch in.Action {
	case "start":
		r.startPicker(c, in.Picker)
		return
	case "close":
		if g == nil {
			return
		}
		if sid != g.Host().SessionID && c.sess.Role != "admin" {
			r.pickerError(c, picker.ErrHostOnly)
			return
		}
		r.picker.game, r.picker.autoplay = nil, false
		r.picker.gen++
		r.broadcastPicker()
		return
	}
	if g == nil {
		return
	}
	switch in.Action {
	case "spin":
		err = g.Spin(sid, now)
	case "hold":
		err = g.Hold(sid, in.Reel, in.Held)
	case "lock":
		err = g.Lock(sid, now)
	case "skip":
		err = g.Skip(sid, now)
	case "final":
		if err = g.FinalSpin(sid, now); err == nil {
			r.afterFinal()
		}
	case "cancel": // stop the countdown to autoplay
		if sid != g.Host().SessionID {
			err = picker.ErrHostOnly
		} else {
			r.picker.autoplay = false
		}
	case "play":
		if sid != g.Host().SessionID && c.sess.Role != "admin" {
			err = picker.ErrHostOnly
		} else {
			r.playWinner(c)
			return
		}
	default:
		return
	}
	if err != nil {
		r.pickerError(c, err)
		return
	}
	r.armTurnTimer()
	r.broadcastPicker()
}

func (r *Room) startPicker(c *Client, cfg *picker.Config) {
	if c.sess.Role != "admin" {
		r.pickerError(c, picker.ErrHostOnly)
		return
	}
	if r.PickerPool == nil {
		r.pickerError(c, fmt.Errorf("The movie picker isn't available."))
		return
	}
	if r.picker.starting {
		return
	}
	if g := r.picker.game; g != nil && g.Phase() != picker.PhaseDone {
		r.pickerError(c, fmt.Errorf("A game is already running."))
		return
	}
	if cfg == nil {
		cfg = &picker.Config{}
	}
	if err := cfg.Normalize(); err != nil {
		r.pickerError(c, err)
		return
	}
	conf := *cfg
	host := picker.Player{SessionID: c.sess.ID, Name: c.sess.DisplayName}
	r.picker.starting = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pool, err := r.PickerPool(ctx, conf)
		r.post(func() {
			r.picker.starting = false
			if err != nil {
				r.log.Warn("picker pool", "err", err)
				c.enqueue(msg("error", map[string]any{"error": "Couldn't get movies to spin: " + err.Error()}))
				return
			}
			g, err := picker.New(conf, host, r.pickerPlayers(), pool, rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0x5107)), nowMs())
			if err != nil {
				c.enqueue(msg("error", map[string]any{"error": err.Error()}))
				return
			}
			r.picker.game, r.picker.autoplay = g, false
			r.picker.gen++
			r.armTurnTimer()
			r.broadcastPicker()
			r.system(host.Name + " started the movie slot machine")
		})
	}()
}

// pickerPlayers is everyone in the room, one entry per person.
func (r *Room) pickerPlayers() []picker.Player {
	var out []picker.Player
	for _, p := range r.people() {
		out = append(out, picker.Player{SessionID: p.SessionID, Name: p.Name})
	}
	return out
}

// armTurnTimer locks in the current turn when its timer runs out.
func (r *Room) armTurnTimer() {
	g := r.picker.game
	if g == nil || g.Phase() != picker.PhaseTurns || g.Deadline() == 0 {
		return
	}
	gen, seq, wait := r.picker.gen, g.TurnSeq(), time.Duration(g.Deadline()-nowMs())*time.Millisecond
	time.AfterFunc(max(wait, 0), func() {
		r.post(func() {
			g := r.picker.game
			if g == nil || r.picker.gen != gen || g.TurnSeq() != seq {
				return
			}
			// Spin for them first if they never did, so everyone sees what
			// they got before it's locked in.
			if g.AutoSpin(seq, nowMs()) {
				r.broadcastPicker()
				time.AfterFunc(timeoutLockMs*time.Millisecond, func() {
					r.post(func() { r.timeoutLock(gen, seq) })
				})
				return
			}
			r.timeoutLock(gen, seq)
		})
	})
}

func (r *Room) timeoutLock(gen, seq int) {
	g := r.picker.game
	if g == nil || r.picker.gen != gen {
		return
	}
	who, _ := g.Current()
	if !g.Timeout(seq, nowMs()) {
		return
	}
	r.system(fmt.Sprintf("%s ran out of time, so their spin was locked in", who.Name))
	r.armTurnTimer()
	r.broadcastPicker()
}

// afterFinal starts the winner automatically after a short countdown when
// it's in the library.
func (r *Room) afterFinal() {
	g := r.picker.game
	w, ok := g.Winner()
	if !ok {
		return
	}
	r.system(fmt.Sprintf("The slot machine picked %s (%s's pick)", w.Movie.Title, w.Player.Name))
	if w.Movie.MediaID == 0 {
		return
	}
	r.picker.autoplay = true
	gen := r.picker.gen
	time.AfterFunc((finalSpinMs+autoplayWaitMs)*time.Millisecond, func() {
		r.post(func() {
			if r.picker.game == nil || r.picker.gen != gen || !r.picker.autoplay {
				return
			}
			var host *Client
			for c := range r.clients {
				if c.sess.ID == g.Host().SessionID {
					host = c
					break
				}
			}
			r.playWinner(host)
		})
	})
}

// playWinner loads the winning movie for everyone and ends the game.
func (r *Room) playWinner(by *Client) {
	g := r.picker.game
	if g == nil {
		return
	}
	w, ok := g.Winner()
	if !ok {
		if by != nil {
			r.pickerError(by, picker.ErrWrongPhase)
		}
		return
	}
	if w.Movie.MediaID == 0 {
		if by != nil {
			r.pickerError(by, fmt.Errorf("%s isn't in the library.", w.Movie.Title))
		}
		return
	}
	name := g.Host().Name
	if by != nil {
		name = by.sess.DisplayName
	}
	if err := r.loadAs(name, w.Movie.MediaID, nil, nil); err != "" {
		if by != nil {
			r.pickerError(by, fmt.Errorf("%s", err))
		}
		return
	}
	r.picker.game, r.picker.autoplay = nil, false
	r.picker.gen++
	r.broadcastPicker()
}
