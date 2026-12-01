// Package auth holds password hashing, signed session tokens and a login rate limiter.
// Sessions are stateless HMAC-signed cookies so a restart does not log people out
// as long as SESSION_SECRET stays the same.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Cost is the bcrypt work factor for stored password hashes.
const Cost = 12

var ErrBadSession = errors.New("auth: invalid session")

// HashPassword returns a bcrypt hash of pw.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), Cost)
	return string(b), err
}

// CheckPassword reports whether pw matches the bcrypt hash.
func CheckPassword(hash, pw string) bool {
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// NormalizeEmail lower-cases and trims an email address.
func NormalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// Signer issues and verifies session tokens of the form email|expiry|nonce|mac.
type Signer struct {
	key []byte
	TTL time.Duration
}

// NewSigner uses secret when it is at least 16 bytes; otherwise a random key
// (sessions then reset when the process restarts).
func NewSigner(secret string, ttl time.Duration) (*Signer, bool) {
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	if len(secret) >= 16 {
		return &Signer{key: []byte(secret), TTL: ttl}, true
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return &Signer{key: k, TTL: ttl}, false
}

func (s *Signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

// Issue returns a token for email valid for TTL from now.
func (s *Signer) Issue(email string, now time.Time) string {
	nonce := make([]byte, 9)
	_, _ = rand.Read(nonce)
	payload := base64.RawURLEncoding.EncodeToString([]byte(NormalizeEmail(email))) + "." +
		strconv.FormatInt(now.Add(s.TTL).Unix(), 10) + "." + base64.RawURLEncoding.EncodeToString(nonce)
	return payload + "." + s.mac(payload)
}

// Verify returns the email in a valid, unexpired token.
func (s *Signer) Verify(tok string, now time.Time) (string, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 4 {
		return "", ErrBadSession
	}
	payload := strings.Join(parts[:3], ".")
	if !hmac.Equal([]byte(s.mac(payload)), []byte(parts[3])) {
		return "", ErrBadSession
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || now.Unix() > exp {
		return "", ErrBadSession
	}
	em, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(em) == 0 {
		return "", ErrBadSession
	}
	return string(em), nil
}

// Limiter allows at most Max failed attempts per key within Window.
type Limiter struct {
	Max    int
	Window time.Duration
	mu     sync.Mutex
	fails  map[string][]time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{Max: max, Window: window, fails: map[string][]time.Time{}}
}

func (l *Limiter) prune(key string, now time.Time) []time.Time {
	var keep []time.Time
	for _, t := range l.fails[key] {
		if now.Sub(t) < l.Window {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.fails, key)
	} else {
		l.fails[key] = keep
	}
	return keep
}

// Allowed reports whether key may try again.
func (l *Limiter) Allowed(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.prune(key, now)) < l.Max
}

// Fail records one failed attempt.
func (l *Limiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.prune(key, now), now)
	if len(l.fails) > 10000 { // bound memory under a spray of keys
		l.fails = map[string][]time.Time{}
	}
}

// Reset clears failures for key after a successful login.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
