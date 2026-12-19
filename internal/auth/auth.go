// Package auth handles the admin password, share links and session cookies.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"watchparty/internal/store"
)

const (
	CookieName  = "wp_session"
	SessionTTL  = 30 * 24 * time.Hour
	adminPwdKey = "admin_password_hash"
)

var ErrNoAdminPassword = errors.New("no admin password: set WP_ADMIN_PASSWORD on first run")

type Auth struct {
	st     *store.Store
	secure bool

	mu       sync.Mutex
	failures map[string][]time.Time // login attempts per IP
}

func New(st *store.Store, secureCookies bool) *Auth {
	return &Auth{st: st, secure: secureCookies, failures: map[string][]time.Time{}}
}

// InitAdmin stores a bcrypt hash of the configured password, or checks one exists.
func (a *Auth) InitAdmin(ctx context.Context, password string) error {
	if password != "" {
		if len(password) < 8 {
			return errors.New("WP_ADMIN_PASSWORD must be at least 8 characters")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		return a.st.SetSetting(ctx, adminPwdKey, string(h))
	}
	if a.st.Setting(ctx, adminPwdKey, "") == "" {
		return ErrNoAdminPassword
	}
	return nil
}

// NewToken returns a random URL-safe token and its storage hash.
func NewToken() (token, hash string) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token)
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CleanName validates a display name.
func CleanName(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	n := utf8.RuneCountInString(s)
	return s, n >= 1 && n <= 32
}

// ---------- login ----------

func (a *Auth) allowLogin(ip string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cut := time.Now().Add(-15 * time.Minute)
	recent := a.failures[ip][:0]
	for _, t := range a.failures[ip] {
		if t.After(cut) {
			recent = append(recent, t)
		}
	}
	a.failures[ip] = recent
	return len(recent) < 10
}

func (a *Auth) recordFailure(ip string) {
	a.mu.Lock()
	a.failures[ip] = append(a.failures[ip], time.Now())
	a.mu.Unlock()
}

var ErrRateLimited = errors.New("too many attempts, try again later")
var ErrBadPassword = errors.New("wrong password")

// Login checks the admin password and sets a session cookie. name is what
// the host is called in chat and on their video tile.
func (a *Auth) Login(w http.ResponseWriter, r *http.Request, password, name string) error {
	ip := clientIP(r)
	if !a.allowLogin(ip) {
		return ErrRateLimited
	}
	hash := a.st.Setting(r.Context(), adminPwdKey, "")
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		a.recordFailure(ip)
		return ErrBadPassword
	}
	tok, th := NewToken()
	if n, ok := CleanName(name); ok {
		name = n
	} else {
		name = "Host"
	}
	if _, err := a.st.CreateSession(r.Context(), th, "admin", name, SessionTTL.Milliseconds()); err != nil {
		return err
	}
	a.setCookie(w, tok)
	return nil
}

// Join consumes a share link and sets a guest session cookie.
func (a *Auth) Join(w http.ResponseWriter, r *http.Request, linkToken, name string) (*store.Session, error) {
	tok, th := NewToken()
	sess, err := a.st.UseLink(r.Context(), HashToken(linkToken), th, name, SessionTTL.Milliseconds())
	if err != nil {
		return nil, err
	}
	a.setCookie(w, tok)
	return sess, nil
}

func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		a.st.RevokeSessionByHash(r.Context(), HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
}

func (a *Auth) setCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: tok, Path: "/", MaxAge: int(SessionTTL.Seconds()),
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode,
	})
}

// ---------- middleware ----------

type ctxKey struct{}

func (a *Auth) SessionFrom(r *http.Request) (*store.Session, error) {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil, store.ErrNotFound
	}
	return a.st.SessionByHash(r.Context(), HashToken(c.Value))
}

func FromContext(ctx context.Context) *store.Session {
	s, _ := ctx.Value(ctxKey{}).(*store.Session)
	return s
}

func (a *Auth) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := a.SessionFrom(r)
		if err != nil {
			http.Error(w, `{"error":"not signed in"}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, s)))
	})
}

func (a *Auth) RequireAdmin(next http.Handler) http.Handler {
	return a.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if FromContext(r.Context()).Role != "admin" {
			http.Error(w, `{"error":"admin only"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func clientIP(r *http.Request) string {
	// Behind Caddy the real address is the first X-Forwarded-For entry.
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		return strings.TrimSpace(strings.Split(xf, ",")[0])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return host
}
