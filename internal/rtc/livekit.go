// Package rtc issues LiveKit access tokens and removes kicked participants.
// It works the same with LiveKit Cloud and a self-hosted LiveKit server.
package rtc

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const RoomName = "main"

type LiveKit struct {
	URL, Key, Secret string
	http             *http.Client
}

func New(url, key, secret string) *LiveKit {
	return &LiveKit{URL: url, Key: key, Secret: secret, http: &http.Client{Timeout: 10 * time.Second}}
}

type videoGrant struct {
	Room           string `json:"room,omitempty"`
	RoomJoin       bool   `json:"roomJoin,omitempty"`
	RoomAdmin      bool   `json:"roomAdmin,omitempty"`
	CanPublish     *bool  `json:"canPublish,omitempty"`
	CanSubscribe   *bool  `json:"canSubscribe,omitempty"`
	CanPublishData *bool  `json:"canPublishData,omitempty"`
}

type claims struct {
	Iss   string     `json:"iss"`
	Sub   string     `json:"sub,omitempty"`
	Name  string     `json:"name,omitempty"`
	Nbf   int64      `json:"nbf"`
	Exp   int64      `json:"exp"`
	Jti   string     `json:"jti,omitempty"`
	Video videoGrant `json:"video"`
}

// Identity is the LiveKit identity for one of our sessions.
func Identity(sessionID int64) string { return "s" + strconv.FormatInt(sessionID, 10) }

// JoinToken lets a session join the call room for six hours.
func (l *LiveKit) JoinToken(sessionID int64, name string) (string, error) {
	t := true
	now := time.Now()
	return l.sign(claims{
		Iss: l.Key, Sub: Identity(sessionID), Jti: Identity(sessionID), Name: name,
		Nbf: now.Add(-10 * time.Second).Unix(), Exp: now.Add(6 * time.Hour).Unix(),
		Video: videoGrant{Room: RoomName, RoomJoin: true, CanPublish: &t, CanSubscribe: &t, CanPublishData: &t},
	})
}

func (l *LiveKit) sign(c claims) (string, error) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	payload := header + "." + base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, []byte(l.Secret))
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// RemoveParticipant disconnects someone from the call (used when kicking).
func (l *LiveKit) RemoveParticipant(ctx context.Context, sessionID int64) error {
	now := time.Now()
	tok, err := l.sign(claims{Iss: l.Key, Nbf: now.Add(-10 * time.Second).Unix(), Exp: now.Add(time.Minute).Unix(),
		Video: videoGrant{Room: RoomName, RoomAdmin: true}})
	if err != nil {
		return err
	}
	base := l.URL
	base = strings.Replace(base, "wss://", "https://", 1)
	base = strings.Replace(base, "ws://", "http://", 1)
	body, _ := json.Marshal(map[string]string{"room": RoomName, "identity": Identity(sessionID)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(base, "/")+"/twirp/livekit.RoomService/RemoveParticipant", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	res, err := l.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		if strings.Contains(string(b), "not_found") {
			return nil // they weren't in the call
		}
		return fmt.Errorf("livekit: %s: %s", res.Status, b)
	}
	return nil
}
