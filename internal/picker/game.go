// Package picker runs the movie slot machine: everyone in the room takes a
// turn at three reels (genre, decade, movie), each turn adds one finalist,
// and a final spin picks one of them.
//
// A Game is plain state with no locking: the room calls it from its own
// goroutine, and the server decides every spin so all browsers agree.
package picker

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// Candidate is one movie the reels can land on.
type Candidate struct {
	Key       string   `json:"key"`               // "m:<mediaId>" or "t:<tmdbId>"
	MediaID   int64    `json:"mediaId,omitempty"` // set when the movie is in the library
	TmdbID    int64    `json:"tmdbId,omitempty"`
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	Runtime   int      `json:"runtime,omitempty"` // minutes
	Rating    float64  `json:"rating,omitempty"`
	Genres    []string `json:"genres"`
	Christmas bool     `json:"christmas,omitempty"`
	Poster    string   `json:"poster,omitempty"` // URL the browser can load
}

// Decade is the reel label for the movie's release decade.
func (c *Candidate) Decade() string {
	if c.Year <= 0 {
		return Unknown
	}
	return fmt.Sprintf("%ds", c.Year/10*10)
}

const (
	Christmas = "Christmas" // the special slot on the genre reel
	Other     = "Other"     // genre for movies TMDB knows nothing about
	Unknown   = "Unknown"   // decade for movies with no year
)

// Christmas modes.
const (
	XmasOff  = "off"
	XmasReel = "reel" // a Christmas slot on the genre reel
	XmasOnly = "only" // only Christmas movies
)

// Config is what the host picks on the setup screen.
type Config struct {
	Source      string  `json:"source"` // library | tmdb
	List        string  `json:"list"`   // TMDB list when Source is tmdb
	Christmas   string  `json:"christmas"`
	Respins     int     `json:"respins"`  // extra spins per turn, 0–2
	TurnSecs    int     `json:"turnSecs"` // 0 = no timer
	LateJoiners bool    `json:"lateJoiners"`
	Order       []int64 `json:"order"` // session ids in turn order; others go last
}

// Normalize checks a config and fills defaults.
func (c *Config) Normalize() error {
	switch c.Source {
	case "", "library":
		c.Source, c.List = "library", ""
	case "tmdb":
		if c.List == "" {
			c.List = "trending"
		}
	default:
		return errors.New("Unknown movie source.")
	}
	switch c.Christmas {
	case "":
		c.Christmas = XmasOff
	case XmasOff, XmasReel, XmasOnly:
	default:
		return errors.New("Unknown Christmas setting.")
	}
	if c.Respins < 0 || c.Respins > 2 {
		return errors.New("Respins must be between 0 and 2.")
	}
	if c.TurnSecs != 0 && c.TurnSecs != 30 && c.TurnSecs != 60 {
		return errors.New("The turn timer must be off, 30 or 60 seconds.")
	}
	return nil
}

type Player struct {
	SessionID int64  `json:"sessionId"`
	Name      string `json:"name"`
}

type Finalist struct {
	Player Player    `json:"player"`
	Movie  Candidate `json:"movie"`
}

type Phase string

const (
	PhaseTurns Phase = "turns" // players take turns at the reels
	PhaseFinal Phase = "final" // waiting for the host to spin the final reel
	PhaseDone  Phase = "done"  // a winner was picked (or nobody locked anything in)
)

// Game is one round of the slot machine.
type Game struct {
	cfg     Config
	host    Player
	pool    []Candidate
	genres  []string // genre reel, in order
	decades []string // decade reel, in order
	strip   []Candidate

	players []Player
	present map[int64]bool
	phase   Phase

	turn     int // index into players
	turnSeq  int // goes up every turn, so timers can tell turns apart
	deadline int64
	genre    string
	decade   string
	movie    *Candidate
	held     [2]bool
	spins    int
	spinSeq  int
	spinAt   int64

	finalists []Finalist
	winner    int
	finalSeq  int
	finalAt   int64

	rng *rand.Rand
}

var (
	ErrNotYourTurn = errors.New("It's not your turn.")
	ErrHostOnly    = errors.New("Only the host can do that.")
	ErrWrongPhase  = errors.New("That can't be done right now.")
	ErrNoSpinsLeft = errors.New("No spins left this turn.")
	ErrSpinFirst   = errors.New("Spin first.")
	ErrEmptyPool   = errors.New("There are no movies to spin.")
)

// New starts a game. players are the people in the room, the host among
// them; cfg.Order decides who goes first.
func New(cfg Config, host Player, players []Player, pool []Candidate, rng *rand.Rand, now int64) (*Game, error) {
	if err := cfg.Normalize(); err != nil {
		return nil, err
	}
	if cfg.Christmas == XmasOnly {
		pool = slices.DeleteFunc(slices.Clone(pool), func(c Candidate) bool { return !c.Christmas })
	}
	if len(pool) == 0 {
		if cfg.Christmas == XmasOnly {
			return nil, errors.New("There are no Christmas movies to spin.")
		}
		return nil, ErrEmptyPool
	}
	if len(players) == 0 {
		return nil, errors.New("Nobody is here to play.")
	}
	g := &Game{cfg: cfg, host: host, pool: pool, rng: rng, present: map[int64]bool{}, phase: PhaseTurns, winner: -1}
	g.players = orderPlayers(players, cfg.Order)
	for _, p := range g.players {
		g.present[p.SessionID] = true
	}
	g.buildReels()
	g.strip = g.sample(12)
	g.startTurn(now)
	return g, nil
}

func orderPlayers(players []Player, order []int64) []Player {
	rank := map[int64]int{}
	for i, id := range order {
		if _, ok := rank[id]; !ok {
			rank[id] = i
		}
	}
	out := slices.Clone(players)
	slices.SortStableFunc(out, func(a, b Player) int {
		ra, okA := rank[a.SessionID]
		rb, okB := rank[b.SessionID]
		switch {
		case okA && okB:
			return ra - rb
		case okA:
			return -1
		case okB:
			return 1
		}
		return 0
	})
	return out
}

func (g *Game) buildReels() {
	genres, decades := map[string]bool{}, map[string]bool{}
	xmas := false
	for i := range g.pool {
		c := &g.pool[i]
		if len(c.Genres) == 0 {
			genres[Other] = true
		}
		for _, gn := range c.Genres {
			genres[gn] = true
		}
		decades[c.Decade()] = true
		xmas = xmas || c.Christmas
	}
	g.genres = sortedKeys(genres)
	if g.cfg.Christmas == XmasReel && xmas {
		// Put the special slot near the middle so it shows up while spinning.
		at := len(g.genres) / 2
		g.genres = slices.Insert(g.genres, at, Christmas)
	}
	g.decades = sortedKeys(decades)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b string) int {
		// "Other" and "Unknown" go last.
		if (a == Other || a == Unknown) != (b == Other || b == Unknown) {
			if a == Other || a == Unknown {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	return out
}

func (g *Game) sample(n int) []Candidate {
	idx := g.rng.Perm(len(g.pool))
	if len(idx) > n {
		idx = idx[:n]
	}
	out := make([]Candidate, len(idx))
	for i, j := range idx {
		out[i] = g.pool[j]
	}
	return out
}

// ---------- turns ----------

func (g *Game) startTurn(now int64) {
	for g.turn < len(g.players) && !g.present[g.players[g.turn].SessionID] {
		g.turn++
	}
	g.turnSeq++
	g.held = [2]bool{}
	g.spins = 0
	g.movie = nil
	g.genre, g.decade = "", ""
	if g.turn >= len(g.players) {
		g.deadline = 0
		if len(g.finalists) == 0 {
			g.phase = PhaseDone
		} else {
			g.phase = PhaseFinal
		}
		return
	}
	g.deadline = 0
	if g.cfg.TurnSecs > 0 {
		g.deadline = now + int64(g.cfg.TurnSecs)*1000
	}
}

// Phase is where the game is.
func (g *Game) Phase() Phase { return g.phase }

// TurnSeq identifies the current turn; it changes whenever the turn does.
func (g *Game) TurnSeq() int { return g.turnSeq }

// Deadline is when the current turn times out (server ms), or 0.
func (g *Game) Deadline() int64 { return g.deadline }

// Host is the person who started the game.
func (g *Game) Host() Player { return g.host }

// Current is whose turn it is, if anyone's.
func (g *Game) Current() (Player, bool) {
	if g.phase != PhaseTurns || g.turn >= len(g.players) {
		return Player{}, false
	}
	return g.players[g.turn], true
}

func (g *Game) checkTurn(sid int64) error {
	if g.phase != PhaseTurns {
		return ErrWrongPhase
	}
	if p, ok := g.Current(); !ok || p.SessionID != sid {
		return ErrNotYourTurn
	}
	return nil
}

// Spin spins the reels that aren't held.
func (g *Game) Spin(sid int64, now int64) error {
	if err := g.checkTurn(sid); err != nil {
		return err
	}
	if g.spins >= 1+g.cfg.Respins {
		return ErrNoSpinsLeft
	}
	g.spin(now)
	return nil
}

func (g *Game) spin(now int64) {
	taken := map[string]bool{}
	for _, f := range g.finalists {
		taken[f.Movie.Key] = true
	}
	cur := ""
	if g.movie != nil {
		cur = g.movie.Key
	}
	held := g.held
	match := func(c *Candidate, avoidCur, holds, avoidTaken bool) bool {
		if avoidTaken && taken[c.Key] {
			return false
		}
		if avoidCur && c.Key == cur {
			return false
		}
		if holds && held[0] && !g.hasGenre(c, g.genre) {
			return false
		}
		if holds && held[1] && c.Decade() != g.decade {
			return false
		}
		return true
	}
	// Loosen the rules step by step until something matches.
	var opts []int
	for _, rules := range [][3]bool{{true, true, true}, {false, true, true}, {false, false, true}, {false, false, false}} {
		for i := range g.pool {
			if match(&g.pool[i], rules[0], rules[1], rules[2]) {
				opts = append(opts, i)
			}
		}
		if len(opts) > 0 {
			if !rules[1] {
				g.held = [2]bool{} // the holds couldn't be kept
			}
			break
		}
	}
	c := g.pool[opts[g.rng.IntN(len(opts))]]
	g.movie = &c
	if !g.held[0] {
		g.genre = g.genreFor(&c)
	}
	g.decade = c.Decade()
	g.spins++
	g.spinSeq++
	g.spinAt = now
}

func (g *Game) hasGenre(c *Candidate, genre string) bool {
	switch genre {
	case Christmas:
		return c.Christmas
	case Other:
		return len(c.Genres) == 0
	}
	return slices.Contains(c.Genres, genre)
}

// genreFor picks which of the movie's genres the genre reel lands on.
func (g *Game) genreFor(c *Candidate) string {
	if c.Christmas && slices.Contains(g.genres, Christmas) && g.rng.Float64() < 0.6 {
		return Christmas
	}
	if len(c.Genres) == 0 {
		return Other
	}
	return c.Genres[g.rng.IntN(len(c.Genres))]
}

// Hold keeps the genre (reel 0) or decade (reel 1) for the next spin.
func (g *Game) Hold(sid int64, reel int, on bool) error {
	if err := g.checkTurn(sid); err != nil {
		return err
	}
	if reel != 0 && reel != 1 {
		return errors.New("Only the genre and decade reels can be held.")
	}
	if g.spins == 0 {
		return ErrSpinFirst
	}
	g.held[reel] = on
	return nil
}

// Lock adds the current movie to the finalists and moves to the next turn.
func (g *Game) Lock(sid int64, now int64) error {
	if err := g.checkTurn(sid); err != nil {
		return err
	}
	if g.movie == nil {
		return ErrSpinFirst
	}
	g.lock(now)
	return nil
}

func (g *Game) lock(now int64) {
	g.finalists = append(g.finalists, Finalist{Player: g.players[g.turn], Movie: *g.movie})
	g.turn++
	g.startTurn(now)
}

// Skip ends the current turn without a finalist (host only), for someone
// who wandered off.
func (g *Game) Skip(sid int64, now int64) error {
	if sid != g.host.SessionID {
		return ErrHostOnly
	}
	if g.phase != PhaseTurns {
		return ErrWrongPhase
	}
	g.turn++
	g.startTurn(now)
	return nil
}

// AutoSpin spins for a player whose timer ran out before they spun at all.
// It reports whether it spun.
func (g *Game) AutoSpin(turnSeq int, now int64) bool {
	if g.phase != PhaseTurns || turnSeq != g.turnSeq || g.movie != nil {
		return false
	}
	g.spin(now)
	return true
}

// Timeout ends a turn whose timer ran out: the reels spin for the player if
// they haven't yet, and the result is locked in. turnSeq must still match.
func (g *Game) Timeout(turnSeq int, now int64) bool {
	if g.phase != PhaseTurns || turnSeq != g.turnSeq {
		return false
	}
	if g.movie == nil {
		g.spin(now)
	}
	g.lock(now)
	return true
}

// SetPresent records whether someone has the room open. Absent players are
// skipped when their turn comes.
func (g *Game) SetPresent(sid int64, on bool) {
	g.present[sid] = on
}

// Join adds someone who arrived mid-game, if the host allowed late joiners.
func (g *Game) Join(p Player) bool {
	g.present[p.SessionID] = true
	if !g.cfg.LateJoiners || g.phase != PhaseTurns {
		return false
	}
	for _, o := range g.players {
		if o.SessionID == p.SessionID {
			return false
		}
	}
	g.players = append(g.players, p)
	return true
}

// ---------- final round ----------

// FinalSpin picks the winner among the finalists (host only).
func (g *Game) FinalSpin(sid int64, now int64) error {
	if sid != g.host.SessionID {
		return ErrHostOnly
	}
	if g.phase != PhaseFinal {
		return ErrWrongPhase
	}
	g.winner = g.rng.IntN(len(g.finalists))
	g.finalSeq++
	g.finalAt = now
	g.phase = PhaseDone
	return nil
}

// Winner is the movie the final spin picked.
func (g *Game) Winner() (Finalist, bool) {
	if g.winner < 0 {
		return Finalist{}, false
	}
	return g.finalists[g.winner], true
}

// ---------- view ----------

// View is what every browser gets. It is the same for everyone.
type View struct {
	Config    Config      `json:"config"`
	Host      Player      `json:"host"`
	Phase     Phase       `json:"phase"`
	Players   []PlayerOut `json:"players"`
	Turn      int         `json:"turn"` // index into Players, -1 when no one's turn
	TurnSeq   int         `json:"turnSeq"`
	Deadline  int64       `json:"deadline,omitempty"`
	Genres    []string    `json:"genres"`
	Decades   []string    `json:"decades"`
	Strip     []Candidate `json:"strip"` // posters to show while the movie reel spins
	PoolSize  int         `json:"poolSize"`
	Reels     ReelsOut    `json:"reels"`
	Finalists []Finalist  `json:"finalists"`
	Winner    int         `json:"winner"` // index into Finalists, -1 until picked
	FinalSeq  int         `json:"finalSeq"`
	FinalAt   int64       `json:"finalAt,omitempty"`
}

type PlayerOut struct {
	Player
	Present bool `json:"present"`
}

type ReelsOut struct {
	Genre     string     `json:"genre,omitempty"`
	Decade    string     `json:"decade,omitempty"`
	Movie     *Candidate `json:"movie,omitempty"`
	Held      [2]bool    `json:"held"`
	Spins     int        `json:"spins"`     // used this turn
	SpinsLeft int        `json:"spinsLeft"` // this turn
	SpinSeq   int        `json:"spinSeq"`
	SpinAt    int64      `json:"spinAt,omitempty"`
}

func (g *Game) View() View {
	v := View{Config: g.cfg, Host: g.host, Phase: g.phase, Turn: -1, TurnSeq: g.turnSeq, Deadline: g.deadline,
		Genres: g.genres, Decades: g.decades, Strip: g.strip, PoolSize: len(g.pool),
		Finalists: g.finalists, Winner: g.winner, FinalSeq: g.finalSeq, FinalAt: g.finalAt}
	if v.Finalists == nil {
		v.Finalists = []Finalist{}
	}
	for _, p := range g.players {
		v.Players = append(v.Players, PlayerOut{Player: p, Present: g.present[p.SessionID]})
	}
	if _, ok := g.Current(); ok {
		v.Turn = g.turn
	}
	v.Reels = ReelsOut{Genre: g.genre, Decade: g.decade, Movie: g.movie, Held: g.held, Spins: g.spins,
		SpinsLeft: max(0, 1+g.cfg.Respins-g.spins), SpinSeq: g.spinSeq, SpinAt: g.spinAt}
	return v
}
