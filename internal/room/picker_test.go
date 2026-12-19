package room

import (
	"testing"

	"watchparty/internal/picker"
)

func game(m map[string]any) map[string]any {
	p, _ := m["picker"].(map[string]any)
	if p == nil {
		return nil
	}
	return p["game"].(map[string]any)
}

func TestPickerFlow(t *testing.T) {
	h := newHarness(t)
	pool := &picker.Pool{Lib: h.st}
	h.room.do(func() { h.room.PickerPool = pool.Build })
	host := h.connect(1, "admin", "Host")
	guest := h.connect(2, "guest", "Sam")
	host.waitFor("hello", nil)
	guest.waitFor("hello", nil)
	host.waitFor("people", func(m map[string]any) bool { return len(m["people"].([]any)) == 2 })

	// Only the host can start a game.
	guest.send(map[string]any{"t": "picker", "action": "start", "picker": map[string]any{}})
	guest.waitFor("error", nil)

	host.send(map[string]any{"t": "picker", "action": "start", "picker": map[string]any{"respins": 1, "order": []int{2, 1}}})
	g := game(guest.waitFor("picker", func(m map[string]any) bool { return game(m) != nil }))
	if g["phase"] != "turns" || g["turn"] != 0.0 || g["poolSize"] != 2.0 {
		t.Fatalf("new game: phase=%v turn=%v pool=%v", g["phase"], g["turn"], g["poolSize"])
	}

	// Sam goes first; the host can't spin for him.
	host.send(map[string]any{"t": "picker", "action": "spin"})
	host.waitFor("error", nil)
	guest.send(map[string]any{"t": "picker", "action": "spin"})
	guest.waitFor("picker", func(m map[string]any) bool { return game(m)["reels"].(map[string]any)["spins"] == 1.0 })
	guest.send(map[string]any{"t": "picker", "action": "lock"})
	host.waitFor("picker", func(m map[string]any) bool { return game(m)["turn"] == 1.0 })

	host.send(map[string]any{"t": "picker", "action": "spin"})
	host.waitFor("picker", func(m map[string]any) bool { return game(m)["reels"].(map[string]any)["spins"] == 1.0 })
	host.send(map[string]any{"t": "picker", "action": "lock"})
	g = game(guest.waitFor("picker", func(m map[string]any) bool { return game(m)["phase"] == "final" }))
	if len(g["finalists"].([]any)) != 2 {
		t.Fatalf("finalists: %v", g["finalists"])
	}

	guest.send(map[string]any{"t": "picker", "action": "final"})
	guest.waitFor("error", nil)
	host.send(map[string]any{"t": "picker", "action": "final"})
	g = game(guest.waitFor("picker", func(m map[string]any) bool { return game(m)["phase"] == "done" }))
	w := g["finalists"].([]any)[int(g["winner"].(float64))].(map[string]any)["movie"].(map[string]any)

	// Playing the winner loads it for everyone and ends the game.
	host.send(map[string]any{"t": "picker", "action": "play"})
	guest.waitFor("state", func(m map[string]any) bool { return state(m)["mediaId"] == w["mediaId"] })
	guest.waitFor("picker", func(m map[string]any) bool { return m["picker"] == nil })
}
