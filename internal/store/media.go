package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type Media struct {
	ID           int64     `json:"id"`
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	Mtime        int64     `json:"-"`
	Title        string    `json:"title"`
	Year         int       `json:"year"`
	DurationMs   int64     `json:"durationMs"`
	Container    string    `json:"container"`
	BitrateKbps  int       `json:"bitrateKbps"`
	VideoCodec   string    `json:"videoCodec"`
	VideoProfile string    `json:"videoProfile"`
	BitDepth     int       `json:"bitDepth"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	HasCues      bool      `json:"hasCues"`
	ProbeError   string    `json:"probeError,omitempty"`
	Missing      bool      `json:"missing"`
	LastPlayedAt int64     `json:"lastPlayedAt"`
	TMDB         *Metadata `json:"tmdb,omitempty"`
	Audio        []Track   `json:"audio"`
	Subtitles    []Track   `json:"subtitles"`

	tmdbCheckedAt int64
}

// Metadata is movie information fetched from TMDB. It is stored as JSON so
// the schema does not need to grow with every field we decide to keep.
type Metadata struct {
	TmdbID       int64    `json:"tmdbId"`
	Title        string   `json:"title,omitempty"`
	Overview     string   `json:"overview,omitempty"`
	Tagline      string   `json:"tagline,omitempty"`
	PosterPath   string   `json:"posterPath,omitempty"`
	BackdropPath string   `json:"backdropPath,omitempty"`
	ReleaseDate  string   `json:"releaseDate,omitempty"`
	Rating       float64  `json:"rating,omitempty"`
	Votes        int      `json:"votes,omitempty"`
	Runtime      int      `json:"runtime,omitempty"` // minutes
	IMDBID       string   `json:"imdbId,omitempty"`
	Genres       []string `json:"genres,omitempty"`
	Christmas    bool     `json:"christmas,omitempty"` // tagged with TMDB's christmas keyword
	Directors    []string `json:"directors,omitempty"`
	Cast         []string `json:"cast,omitempty"` // top billed
}

// MetadataCandidate is a library row that has not been looked up yet.
type MetadataCandidate struct {
	ID    int64
	Title string
	Year  int
}

type Track struct {
	Kind        string `json:"kind"` // audio | subtitle | sidecar
	Idx         int    `json:"idx"`
	StreamIndex int    `json:"-"`
	Codec       string `json:"codec"`
	Channels    int    `json:"channels,omitempty"`
	Lang        string `json:"lang"`
	Title       string `json:"title"`
	Default     bool   `json:"default"`
	Path        string `json:"-"`
}

// TextSub reports whether a subtitle track can be converted to WebVTT.
func (t Track) TextSub() bool {
	if t.Kind == "sidecar" {
		return true
	}
	switch t.Codec {
	case "subrip", "ass", "ssa", "webvtt", "mov_text", "text":
		return true
	}
	return false
}

const mediaCols = `id,path,size,mtime,title,year,duration_ms,container,bitrate_kbps,video_codec,video_profile,
	bit_depth,width,height,has_cues,probe_error,missing,last_played_at,tmdb_json,tmdb_checked_at`

func scanMedia(sc interface{ Scan(...any) error }) (*Media, error) {
	var m Media
	var raw string
	err := sc.Scan(&m.ID, &m.Path, &m.Size, &m.Mtime, &m.Title, &m.Year, &m.DurationMs, &m.Container, &m.BitrateKbps,
		&m.VideoCodec, &m.VideoProfile, &m.BitDepth, &m.Width, &m.Height, &m.HasCues, &m.ProbeError, &m.Missing, &m.LastPlayedAt,
		&raw, &m.tmdbCheckedAt)
	if err != nil {
		return &m, err
	}
	if raw != "" {
		var md Metadata
		if json.Unmarshal([]byte(raw), &md) == nil {
			m.TMDB = &md
		}
	}
	return &m, nil
}

// FileStamp is what the scanner compares to decide whether to re-probe.
type FileStamp struct {
	ID      int64
	Size    int64
	Mtime   int64
	Missing bool
}

func (s *Store) FileStamps(ctx context.Context) (map[string]FileStamp, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,path,size,mtime,missing FROM media`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]FileStamp{}
	for rows.Next() {
		var p string
		var f FileStamp
		if err := rows.Scan(&f.ID, &p, &f.Size, &f.Mtime, &f.Missing); err != nil {
			return nil, err
		}
		out[p] = f
	}
	return out, rows.Err()
}

// UpsertMedia inserts or replaces a media row and its tracks. Cached renditions
// for a changed file are dropped.
func (s *Store) UpsertMedia(ctx context.Context, m *Media, tracks []Track) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO media(path,size,mtime,title,year,duration_ms,container,bitrate_kbps,
			video_codec,video_profile,bit_depth,width,height,has_cues,probe_error,missing,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?)
		ON CONFLICT(path) DO UPDATE SET size=excluded.size,mtime=excluded.mtime,title=excluded.title,year=excluded.year,
			duration_ms=excluded.duration_ms,container=excluded.container,bitrate_kbps=excluded.bitrate_kbps,
			video_codec=excluded.video_codec,video_profile=excluded.video_profile,bit_depth=excluded.bit_depth,
			width=excluded.width,height=excluded.height,has_cues=excluded.has_cues,probe_error=excluded.probe_error,missing=0,
			-- A different title/year means a different movie: look it up again.
			tmdb_json=CASE WHEN media.title=excluded.title AND media.year=excluded.year THEN media.tmdb_json ELSE '' END,
			tmdb_checked_at=CASE WHEN media.title=excluded.title AND media.year=excluded.year THEN media.tmdb_checked_at ELSE 0 END
		RETURNING id`,
		m.Path, m.Size, m.Mtime, m.Title, m.Year, m.DurationMs, m.Container, m.BitrateKbps, m.VideoCodec, m.VideoProfile,
		m.BitDepth, m.Width, m.Height, m.HasCues, m.ProbeError, now()).Scan(&m.ID)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_tracks WHERE media_id=?`, m.ID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM renditions WHERE media_id=?`, m.ID); err != nil {
		return 0, err
	}
	for _, t := range tracks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_tracks(media_id,kind,idx,stream_index,codec,channels,lang,title,is_default,path)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, m.ID, t.Kind, t.Idx, t.StreamIndex, t.Codec, t.Channels, t.Lang, t.Title, t.Default, t.Path); err != nil {
			return 0, err
		}
	}
	return m.ID, tx.Commit()
}

func (s *Store) SetMissing(ctx context.Context, id int64, missing bool) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET missing=? WHERE id=?`, missing, id)
	return err
}

func (s *Store) TouchPlayed(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET last_played_at=? WHERE id=?`, now(), id)
	return err
}

// PendingMetadata lists visible movies whose TMDB lookup has not run yet.
func (s *Store) PendingMetadata(ctx context.Context, limit int) ([]MetadataCandidate, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,title,year FROM media
		WHERE missing=0 AND tmdb_checked_at=0 ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MetadataCandidate
	for rows.Next() {
		var c MetadataCandidate
		if err := rows.Scan(&c.ID, &c.Title, &c.Year); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetMediaMetadata saves a TMDB match. Passing nil records a completed lookup
// with no match, so the movie is not queried on every scan.
func (s *Store) SetMediaMetadata(ctx context.Context, id int64, md *Metadata) error {
	raw := ""
	if md != nil {
		b, err := json.Marshal(md)
		if err != nil {
			return err
		}
		raw = string(b)
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET tmdb_json=?,tmdb_checked_at=? WHERE id=?`, raw, now(), id)
	return err
}

// ResetMetadata queues every visible movie for another TMDB lookup.
func (s *Store) ResetMetadata(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET tmdb_checked_at=0 WHERE missing=0`)
	return err
}

func (s *Store) loadTracks(ctx context.Context, ms map[int64]*Media) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT media_id,kind,idx,stream_index,codec,channels,lang,title,is_default,path
		FROM media_tracks ORDER BY media_id,kind,idx`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var t Track
		if err := rows.Scan(&id, &t.Kind, &t.Idx, &t.StreamIndex, &t.Codec, &t.Channels, &t.Lang, &t.Title, &t.Default, &t.Path); err != nil {
			return err
		}
		m := ms[id]
		if m == nil {
			continue
		}
		if t.Kind == "audio" {
			m.Audio = append(m.Audio, t)
		} else {
			m.Subtitles = append(m.Subtitles, t)
		}
	}
	return rows.Err()
}

func (s *Store) AllMedia(ctx context.Context) ([]*Media, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+mediaCols+` FROM media WHERE missing=0 ORDER BY title COLLATE NOCASE, year`)
	if err != nil {
		return nil, err
	}
	var list []*Media
	byID := map[int64]*Media{}
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, m)
		byID[m.ID] = m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return list, s.loadTracks(ctx, byID)
}

func (s *Store) MediaByID(ctx context.Context, id int64) (*Media, error) {
	m, err := scanMedia(s.DB.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT kind,idx,stream_index,codec,channels,lang,title,is_default,path
		FROM media_tracks WHERE media_id=? ORDER BY kind,idx`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t Track
		if err := rows.Scan(&t.Kind, &t.Idx, &t.StreamIndex, &t.Codec, &t.Channels, &t.Lang, &t.Title, &t.Default, &t.Path); err != nil {
			return nil, err
		}
		if t.Kind == "audio" {
			m.Audio = append(m.Audio, t)
		} else {
			m.Subtitles = append(m.Subtitles, t)
		}
	}
	return m, rows.Err()
}

// ---------- renditions (cached fallbacks) ----------

type Rendition struct {
	MediaID    int64
	Level      string
	AudioIdx   int
	Status     string
	Progress   float64
	Size       int64
	Error      string
	LastUsedAt int64
}

func (s *Store) Rendition(ctx context.Context, mediaID int64, level string, audioIdx int) (*Rendition, error) {
	r := Rendition{MediaID: mediaID, Level: level, AudioIdx: audioIdx}
	err := s.DB.QueryRowContext(ctx, `SELECT status,progress,size,error,last_used_at FROM renditions
		WHERE media_id=? AND level=? AND audio_idx=?`, mediaID, level, audioIdx).
		Scan(&r.Status, &r.Progress, &r.Size, &r.Error, &r.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

func (s *Store) PutRendition(ctx context.Context, r *Rendition) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO renditions(media_id,level,audio_idx,status,progress,size,error,last_used_at)
		VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(media_id,level,audio_idx) DO UPDATE SET status=excluded.status,
		progress=excluded.progress,size=excluded.size,error=excluded.error,last_used_at=excluded.last_used_at`,
		r.MediaID, r.Level, r.AudioIdx, r.Status, r.Progress, r.Size, r.Error, now())
	return err
}

func (s *Store) TouchRendition(ctx context.Context, mediaID int64, level string, audioIdx int) {
	s.DB.ExecContext(ctx, `UPDATE renditions SET last_used_at=? WHERE media_id=? AND level=? AND audio_idx=?`,
		now(), mediaID, level, audioIdx)
}

func (s *Store) DeleteRendition(ctx context.Context, mediaID int64, level string, audioIdx int) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM renditions WHERE media_id=? AND level=? AND audio_idx=?`, mediaID, level, audioIdx)
	return err
}

// ReadyRenditionsLRU lists finished renditions, least recently used first.
func (s *Store) ReadyRenditionsLRU(ctx context.Context) ([]Rendition, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT media_id,level,audio_idx,size,last_used_at FROM renditions
		WHERE status='ready' ORDER BY last_used_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rendition
	for rows.Next() {
		var r Rendition
		if err := rows.Scan(&r.MediaID, &r.Level, &r.AudioIdx, &r.Size, &r.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkInterruptedRenditions resets renditions left "preparing" by a crash.
func (s *Store) MarkInterruptedRenditions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM renditions WHERE status='preparing'`)
	return err
}

// ---------- chat ----------

type Message struct {
	ID          int64  `json:"id"`
	SessionID   int64  `json:"sessionId"`
	DisplayName string `json:"name"`
	Kind        string `json:"kind"`
	Body        string `json:"body"`
	MediaPosMs  *int64 `json:"mediaPosMs,omitempty"`
	CreatedAt   int64  `json:"at"`
}

func (s *Store) AddMessage(ctx context.Context, m *Message) error {
	m.CreatedAt = now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO messages(session_id,display_name,kind,body,media_pos_ms,created_at)
		VALUES(?,?,?,?,?,?)`, m.SessionID, m.DisplayName, m.Kind, m.Body, m.MediaPosMs, m.CreatedAt)
	if err != nil {
		return err
	}
	m.ID, _ = res.LastInsertId()
	return nil
}

// Messages returns up to limit messages older than beforeID (0 = newest), oldest first.
func (s *Store) Messages(ctx context.Context, beforeID int64, limit int) ([]Message, error) {
	if beforeID <= 0 {
		beforeID = 1 << 62
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,COALESCE(session_id,0),display_name,kind,body,media_pos_ms,created_at
		FROM messages WHERE id < ? ORDER BY id DESC LIMIT ?`, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var pos sql.NullInt64
		if err := rows.Scan(&m.ID, &m.SessionID, &m.DisplayName, &m.Kind, &m.Body, &pos, &m.CreatedAt); err != nil {
			return nil, err
		}
		if pos.Valid {
			m.MediaPosMs = &pos.Int64
		}
		out = append(out, m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}
