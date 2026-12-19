package picker

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func pool() []Candidate {
	return []Candidate{
		{Key: "m:1", MediaID: 1, Title: "Arrival", Year: 2016, Genres: []string{"Science Fiction", "Drama"}},
		{Key: "m:2", MediaID: 2, Title: "Home Alone", Year: 1990, Genres: []string{"Comedy", "Family"}, Christmas: true},
		{Key: "m:3", MediaID: 3, Title: "Heat", Year: 1995, Genres: []string{"Crime", "Thriller"}},
		{Key: "m:4", MediaID: 4, Title: "Die Hard", Year: 1988, Genres: []string{"Action", "Thriller"}, Christmas: true},
		{Key: "m:5", MediaID: 5, Title: "Alien", Year: 1979, Genres: []string{"Horror", "Science Fiction"}},
		{Key: "m:6", MediaID: 6, Title: "Home Movie", Genres: []string{}},
	}
}

var (
	host = Player{SessionID: 1, Name: "Host"}
	maya = Player{SessionID: 2, Name: "Maya"}
	sam  = Player{SessionID: 3, Name: "Sam"}
)

func newGame(t *testing.T, cfg Config, players ...Player) *Game {
	t.Helper()
	g, err := New(cfg, host, players, pool(), rand.New(rand.NewPCG(1, 2)), 1000)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestTurnsFinalistsAndFinalSpin(t *testing.T) {
	g := newGame(t, Config{Respins: 1, Order: []int64{2, 1}}, host, maya, sam)
	if p, _ := g.Current(); p != maya {
		t.Fatalf("order: first is %v, want Maya", p)
	}
	if err := g.Spin(host.SessionID, 0); err != ErrNotYourTurn {
		t.Fatalf("host spinning on Maya's turn: %v", err)
	}
	if err := g.Lock(maya.SessionID, 0); err != ErrSpinFirst {
		t.Fatalf("lock before spin: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := g.Spin(maya.SessionID, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Spin(maya.SessionID, 0); err != ErrNoSpinsLeft {
		t.Fatalf("third spin with one respin: %v", err)
	}
	mayaPick := g.View().Reels.Movie.Key
	if err := g.Lock(maya.SessionID, 0); err != nil {
		t.Fatal(err)
	}
	if p, _ := g.Current(); p != host {
		t.Fatalf("second turn: %v", p)
	}
	g.Spin(host.SessionID, 0)
	if g.View().Reels.Movie.Key == mayaPick {
		t.Fatal("a finalist came up again")
	}
	g.Lock(host.SessionID, 0)
	g.Spin(sam.SessionID, 0)
	g.Lock(sam.SessionID, 0)

	if g.Phase() != PhaseFinal || len(g.View().Finalists) != 3 {
		t.Fatalf("phase %s, %d finalists", g.Phase(), len(g.View().Finalists))
	}
	if err := g.FinalSpin(maya.SessionID, 0); err != ErrHostOnly {
		t.Fatalf("guest final spin: %v", err)
	}
	if err := g.FinalSpin(host.SessionID, 5000); err != nil {
		t.Fatal(err)
	}
	w, ok := g.Winner()
	if !ok || g.Phase() != PhaseDone || !slices.ContainsFunc(g.View().Finalists, func(f Finalist) bool { return f.Movie.Key == w.Movie.Key }) {
		t.Fatalf("winner %+v ok=%v phase=%s", w, ok, g.Phase())
	}
}

func TestHoldsNarrowTheMovieReel(t *testing.T) {
	g := newGame(t, Config{Respins: 2}, host)
	if err := g.Hold(host.SessionID, 0, true); err != ErrSpinFirst {
		t.Fatalf("hold before spin: %v", err)
	}
	g.Spin(host.SessionID, 0)
	v := g.View().Reels
	g.Hold(host.SessionID, 0, true)
	g.Hold(host.SessionID, 1, true)
	for i := 0; i < 2; i++ {
		g.Spin(host.SessionID, 0)
		got := g.View().Reels
		if got.Genre != v.Genre || got.Decade != v.Decade || got.Movie.Decade() != v.Decade || !g.hasGenre(got.Movie, v.Genre) {
			t.Fatalf("holds not kept: was %s/%s, got %s/%s %s", v.Genre, v.Decade, got.Genre, got.Decade, got.Movie.Title)
		}
	}
}

func TestChristmas(t *testing.T) {
	g := newGame(t, Config{Christmas: XmasReel}, host)
	if !slices.Contains(g.View().Genres, Christmas) {
		t.Fatalf("no Christmas slot: %v", g.View().Genres)
	}
	if !slices.Contains(g.View().Decades, Unknown) || !slices.Contains(g.View().Genres, Other) {
		t.Fatalf("movies without year/genres need reel slots: %v %v", g.View().Decades, g.View().Genres)
	}

	only := newGame(t, Config{Christmas: XmasOnly, Respins: 2}, host)
	if only.View().PoolSize != 2 {
		t.Fatalf("only Christmas: pool %d", only.View().PoolSize)
	}
	for i := 0; i < 3; i++ {
		only.Spin(host.SessionID, 0)
		if !only.View().Reels.Movie.Christmas {
			t.Fatal("spun a non-Christmas movie")
		}
	}

	none := []Candidate{{Key: "m:1", Title: "Heat"}}
	if _, err := New(Config{Christmas: XmasOnly}, host, []Player{host}, none, rand.New(rand.NewPCG(1, 2)), 0); err == nil {
		t.Fatal("expected an error with no Christmas movies")
	}
	// The Christmas slot only appears when there are Christmas movies.
	g2, _ := New(Config{Christmas: XmasReel}, host, []Player{host}, none, rand.New(rand.NewPCG(1, 2)), 0)
	if slices.Contains(g2.View().Genres, Christmas) {
		t.Fatal("Christmas slot without Christmas movies")
	}
}

func TestTimeoutSpinsAndLocks(t *testing.T) {
	g := newGame(t, Config{TurnSecs: 30}, host, maya)
	if g.Deadline() != 1000+30000 {
		t.Fatalf("deadline %d", g.Deadline())
	}
	seq := g.TurnSeq()
	if g.Timeout(seq+1, 0) {
		t.Fatal("a stale timer ended the turn")
	}
	if !g.AutoSpin(seq, 0) || g.AutoSpin(seq, 0) {
		t.Fatal("auto spin should spin exactly once")
	}
	if !g.Timeout(seq, 0) {
		t.Fatal("timeout did not lock")
	}
	if len(g.View().Finalists) != 1 {
		t.Fatal("timed-out spin not locked in")
	}
	if p, _ := g.Current(); p != maya {
		t.Fatalf("next turn: %v", p)
	}
}

func TestAbsentPlayersAndLateJoiners(t *testing.T) {
	g := newGame(t, Config{LateJoiners: true}, host, maya)
	g.SetPresent(maya.SessionID, false)
	g.Spin(host.SessionID, 0)
	g.Lock(host.SessionID, 0)
	// Maya left before her turn, so it's skipped; Sam arrives late and plays.
	if g.Phase() != PhaseFinal {
		t.Fatalf("absent player not skipped: %s", g.Phase())
	}

	g = newGame(t, Config{LateJoiners: true}, host)
	if !g.Join(sam) || g.Join(sam) {
		t.Fatal("late joiner should be added once")
	}
	g.Spin(host.SessionID, 0)
	g.Lock(host.SessionID, 0)
	if p, _ := g.Current(); p != sam {
		t.Fatalf("late joiner's turn: %v", p)
	}
	if err := g.Skip(sam.SessionID, 0); err != ErrHostOnly {
		t.Fatalf("guest skip: %v", err)
	}
	g.Skip(host.SessionID, 0)
	if g.Phase() != PhaseFinal || len(g.View().Finalists) != 1 {
		t.Fatalf("after skip: %s", g.Phase())
	}

	g = newGame(t, Config{}, host)
	if g.Join(sam) {
		t.Fatal("late joiners are off by default")
	}
}

func TestEveryoneSkippedEndsWithoutWinner(t *testing.T) {
	g := newGame(t, Config{}, host)
	g.Skip(host.SessionID, 0)
	if g.Phase() != PhaseDone {
		t.Fatalf("phase %s", g.Phase())
	}
	if _, ok := g.Winner(); ok {
		t.Fatal("winner with no finalists")
	}
}

func TestConfigValidation(t *testing.T) {
	for _, c := range []Config{{Source: "web"}, {Christmas: "always"}, {Respins: 3}, {TurnSecs: 45}} {
		if c.Normalize() == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	c := Config{Source: "tmdb"}
	if c.Normalize() != nil || c.List != "trending" || c.Christmas != XmasOff {
		t.Errorf("defaults: %+v", c)
	}
}
