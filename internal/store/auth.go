package store

import (
	"context"
	"database/sql"
	"errors"
)

type ShareLink struct {
	ID        int64  `json:"id"`
	Label     string `json:"label"`
	ExpiresAt *int64 `json:"expiresAt"`
	MaxUses   *int64 `json:"maxUses"`
	Uses      int64  `json:"uses"`
	RevokedAt *int64 `json:"revokedAt"`
	CreatedAt int64  `json:"createdAt"`
	InRoom    int    `json:"inRoom"` // filled by API layer
}

// Status returns active | expired | used_up | revoked.
func (l *ShareLink) Status(nowMs int64) string {
	switch {
	case l.RevokedAt != nil:
		return "revoked"
	case l.ExpiresAt != nil && *l.ExpiresAt <= nowMs:
		return "expired"
	case l.MaxUses != nil && l.Uses >= *l.MaxUses:
		return "used_up"
	}
	return "active"
}

type Session struct {
	ID          int64
	Role        string // admin | guest
	DisplayName string
	ShareLinkID *int64
	ExpiresAt   int64
}

func (s *Store) CreateLink(ctx context.Context, tokenHash, label string, expiresAt, maxUses *int64) (*ShareLink, error) {
	t := now()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO share_links(token_hash,label,expires_at,max_uses,created_at) VALUES(?,?,?,?,?)`,
		tokenHash, label, expiresAt, maxUses, t)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &ShareLink{ID: id, Label: label, ExpiresAt: expiresAt, MaxUses: maxUses, CreatedAt: t}, nil
}

const linkCols = `id,label,expires_at,max_uses,uses,revoked_at,created_at`

func scanLink(sc interface{ Scan(...any) error }) (*ShareLink, error) {
	var l ShareLink
	var exp, max, rev sql.NullInt64
	if err := sc.Scan(&l.ID, &l.Label, &exp, &max, &l.Uses, &rev, &l.CreatedAt); err != nil {
		return nil, err
	}
	if exp.Valid {
		l.ExpiresAt = &exp.Int64
	}
	if max.Valid {
		l.MaxUses = &max.Int64
	}
	if rev.Valid {
		l.RevokedAt = &rev.Int64
	}
	return &l, nil
}

func (s *Store) Links(ctx context.Context) ([]*ShareLink, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+linkCols+` FROM share_links ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ShareLink
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) LinkByHash(ctx context.Context, hash string) (*ShareLink, error) {
	l, err := scanLink(s.DB.QueryRowContext(ctx, `SELECT `+linkCols+` FROM share_links WHERE token_hash=?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return l, err
}

// UseLink atomically consumes one use of an active link and creates a guest session.
func (s *Store) UseLink(ctx context.Context, linkHash, sessionHash, name string, sessionTTLms int64) (*Session, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t := now()
	res, err := tx.ExecContext(ctx, `UPDATE share_links SET uses=uses+1
		WHERE token_hash=? AND revoked_at IS NULL
		AND (expires_at IS NULL OR expires_at > ?)
		AND (max_uses IS NULL OR uses < max_uses)`, linkHash, t)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	var linkID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM share_links WHERE token_hash=?`, linkHash).Scan(&linkID); err != nil {
		return nil, err
	}
	sess, err := createSession(ctx, tx, sessionHash, "guest", name, &linkID, t+sessionTTLms)
	if err != nil {
		return nil, err
	}
	return sess, tx.Commit()
}

func (s *Store) RevokeLink(ctx context.Context, id int64, alsoSessions bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := now()
	if _, err := tx.ExecContext(ctx, `UPDATE share_links SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, t, id); err != nil {
		return err
	}
	if alsoSessions {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE share_link_id=? AND revoked_at IS NULL`, t, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteLink(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM share_links WHERE id=?`, id)
	return err
}

func (s *Store) SessionIDsForLink(ctx context.Context, linkID int64) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM sessions WHERE share_link_id=?`, linkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func createSession(ctx context.Context, db execer, hash, role, name string, linkID *int64, expiresAt int64) (*Session, error) {
	res, err := db.ExecContext(ctx,
		`INSERT INTO sessions(token_hash,role,display_name,share_link_id,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		hash, role, name, linkID, now(), expiresAt)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Session{ID: id, Role: role, DisplayName: name, ShareLinkID: linkID, ExpiresAt: expiresAt}, nil
}

func (s *Store) CreateSession(ctx context.Context, hash, role, name string, ttlMs int64) (*Session, error) {
	return createSession(ctx, s.DB, hash, role, name, nil, now()+ttlMs)
}

func (s *Store) SessionByHash(ctx context.Context, hash string) (*Session, error) {
	var se Session
	var link sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT id,role,display_name,share_link_id,expires_at FROM sessions
		WHERE token_hash=? AND revoked_at IS NULL AND expires_at > ?`, hash, now()).
		Scan(&se.ID, &se.Role, &se.DisplayName, &link, &se.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if link.Valid {
		se.ShareLinkID = &link.Int64
	}
	return &se, nil
}

func (s *Store) RevokeSession(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE id=? AND revoked_at IS NULL`, now(), id)
	return err
}

func (s *Store) RevokeSessionByHash(ctx context.Context, hash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=? WHERE token_hash=?`, now(), hash)
	return err
}

func (s *Store) PurgeExpiredSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ? OR revoked_at < ?`, now(), now()-7*24*3600*1000)
	return err
}
