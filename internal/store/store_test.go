package store

import (
	"context"
	"errors"
	"testing"
)

func TestShareLinkLifecycle(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	one := int64(1)
	l, err := st.CreateLink(ctx, "linkhash", "Sam only", nil, &one)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.UseLink(ctx, "linkhash", "sesshash", "Sam", 3600_000)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Role != "guest" || sess.ShareLinkID == nil || *sess.ShareLinkID != l.ID {
		t.Fatalf("session: %+v", sess)
	}
	if _, err := st.UseLink(ctx, "linkhash", "sesshash2", "Eve", 3600_000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("used-up link should be refused, got %v", err)
	}
	got, err := st.SessionByHash(ctx, "sesshash")
	if err != nil || got.DisplayName != "Sam" {
		t.Fatalf("lookup: %v %+v", err, got)
	}
	if err := st.RevokeLink(ctx, l.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash(ctx, "sesshash"); !errors.Is(err, ErrNotFound) {
		t.Fatal("revoking with sessions should sign the guest out")
	}
	links, _ := st.Links(ctx)
	if links[0].Status(now()) != "revoked" {
		t.Fatalf("status %s", links[0].Status(now()))
	}
}

func TestExpiredLink(t *testing.T) {
	st, _ := Open(t.TempDir())
	defer st.Close()
	ctx := context.Background()
	past := now() - 1000
	st.CreateLink(ctx, "h", "old", &past, nil)
	if _, err := st.UseLink(ctx, "h", "s", "x", 1000); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired link must not work")
	}
}

func TestMediaMetadataRoundtrip(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	m := &Media{Path: "/movies/Arrival (2016).mkv", Title: "Arrival", Year: 2016, BitDepth: 8, HasCues: true}
	id, err := st.UpsertMedia(ctx, m, nil)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := st.PendingMetadata(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].Title != "Arrival" || pending[0].Year != 2016 {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	if err := st.SetMediaMetadata(ctx, id, &Metadata{TmdbID: 329865, Title: "Arrival", Rating: 7.6, Genres: []string{"Science Fiction"}}); err != nil {
		t.Fatal(err)
	}
	got, err := st.MediaByID(ctx, id)
	if err != nil || got.TMDB == nil || got.TMDB.TmdbID != 329865 || got.TMDB.Rating != 7.6 {
		t.Fatalf("got=%+v err=%v", got.TMDB, err)
	}
	if pending, _ := st.PendingMetadata(ctx, 10); len(pending) != 0 {
		t.Fatalf("checked media still pending: %v", pending)
	}
	// Re-probing the same movie keeps its metadata.
	if _, err := st.UpsertMedia(ctx, &Media{Path: m.Path, Title: "Arrival", Year: 2016, BitDepth: 8, HasCues: true}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = st.MediaByID(ctx, id)
	if got.TMDB == nil || got.TMDB.TmdbID != 329865 {
		t.Fatalf("metadata lost on rescan: %+v", got.TMDB)
	}
	// A file replaced by a different movie is queued again and old metadata cleared.
	if _, err := st.UpsertMedia(ctx, &Media{Path: m.Path, Title: "Other Film", Year: 2018, BitDepth: 8, HasCues: true}, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = st.MediaByID(ctx, id)
	if got.TMDB != nil {
		t.Fatalf("stale metadata kept: %+v", got.TMDB)
	}
	if pending, _ := st.PendingMetadata(ctx, 10); len(pending) != 1 {
		t.Fatalf("changed movie should be queued again: %v", pending)
	}
	// Explicit refresh queues checked movies too.
	st.SetMediaMetadata(ctx, id, nil)
	if pending, _ := st.PendingMetadata(ctx, 10); len(pending) != 0 {
		t.Fatalf("checked movie still pending: %v", pending)
	}
	if err := st.ResetMetadata(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, _ := st.PendingMetadata(ctx, 10); len(pending) != 1 {
		t.Fatalf("reset did not queue movie: %v", pending)
	}
}

func TestMessagesOrder(t *testing.T) {
	st, _ := Open(t.TempDir())
	defer st.Close()
	ctx := context.Background()
	for _, b := range []string{"a", "b", "c"} {
		st.AddMessage(ctx, &Message{Kind: "chat", DisplayName: "x", Body: b})
	}
	msgs, err := st.Messages(ctx, 0, 2)
	if err != nil || len(msgs) != 2 || msgs[0].Body != "b" || msgs[1].Body != "c" {
		t.Fatalf("%v %+v", err, msgs)
	}
	older, _ := st.Messages(ctx, msgs[0].ID, 10)
	if len(older) != 1 || older[0].Body != "a" {
		t.Fatalf("%+v", older)
	}
}
