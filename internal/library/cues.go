package library

import (
	"bytes"
	"io"
	"os"
)

// Matroska element IDs.
var (
	cuesID        = []byte{0x1C, 0x53, 0xBB, 0x6B}
	seekEntryCues = []byte{0x53, 0xAB, 0x84, 0x1C, 0x53, 0xBB, 0x6B} // SeekID(size 4) = Cues
)

// hasMatroskaCues reports whether an MKV file has a seek index (Cues). Without
// one, browsers can't seek a directly played file efficiently, so we remux.
// It looks for a SeekHead entry pointing at Cues near the start, then for the
// Cues element itself near the end of the file.
func hasMatroskaCues(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true // can't tell; don't force a fallback
	}
	defer f.Close()
	head := make([]byte, 256<<10)
	n, _ := io.ReadFull(f, head)
	if bytes.Contains(head[:n], seekEntryCues) || bytes.Contains(head[:n], cuesID) {
		return true
	}
	st, err := f.Stat()
	if err != nil {
		return true
	}
	const tailSize = 8 << 20
	off := st.Size() - tailSize
	if off < int64(n) {
		off = int64(n)
	}
	if off >= st.Size() {
		return false
	}
	tail := make([]byte, st.Size()-off)
	m, _ := f.ReadAt(tail, off)
	return bytes.Contains(tail[:m], cuesID)
}
