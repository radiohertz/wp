package transcode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFinalizePlaylist(t *testing.T) {
	p := filepath.Join(t.TempDir(), "index.m3u8")
	os.WriteFile(p, []byte("#EXTM3U\n#EXT-X-PLAYLIST-TYPE:EVENT\n#EXTINF:6.0,\nseg00000.m4s\n"), 0o644)
	if err := finalizePlaylist(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if !strings.Contains(s, "#EXT-X-PLAYLIST-TYPE:VOD") || !strings.HasSuffix(s, "seg00000.m4s\n#EXT-X-ENDLIST\n") {
		t.Fatalf("not finalized:\n%s", s)
	}
	if err := finalizePlaylist(p); err != nil { // idempotent
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(p)
	if strings.Count(string(b2), "ENDLIST") != 1 {
		t.Fatal("ENDLIST added twice")
	}
}
