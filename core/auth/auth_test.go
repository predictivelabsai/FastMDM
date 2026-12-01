package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$2") || strings.Contains(h, "correct horse") {
		t.Fatalf("not a bcrypt hash: %s", h)
	}
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong") || CheckPassword("", "x") {
		t.Fatal("check")
	}
}

func TestSession(t *testing.T) {
	s, ok := NewSigner("0123456789abcdef-secret", time.Hour)
	if !ok {
		t.Fatal("secret should be used")
	}
	now := time.Now()
	tok := s.Issue("Steward@Example.com", now)
	em, err := s.Verify(tok, now)
	if err != nil || em != "steward@example.com" {
		t.Fatalf("%q %v", em, err)
	}
	if _, err := s.Verify(tok, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired token accepted")
	}
	bad := tok[:len(tok)-1] + "0"
	if bad == tok {
		bad = tok[:len(tok)-1] + "1"
	}
	if _, err := s.Verify(bad, now); err == nil {
		t.Fatal("tampered token accepted")
	}
	other, _ := NewSigner("another-secret-0123456789", time.Hour)
	if _, err := other.Verify(tok, now); err == nil {
		t.Fatal("foreign key accepted")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !l.Allowed("ip", now) {
			t.Fatal("blocked early")
		}
		l.Fail("ip", now)
	}
	if l.Allowed("ip", now) {
		t.Fatal("not blocked")
	}
	if !l.Allowed("ip", now.Add(2*time.Minute)) {
		t.Fatal("window did not expire")
	}
	l.Reset("ip")
	if !l.Allowed("ip", now) {
		t.Fatal("reset")
	}
}
