package core

import "testing"

func TestParseVersionFile(t *testing.T) {
	v, d, err := ParseVersionFile("# comment\n\n0.1.0\n2026-11-30\n")
	if err != nil {
		t.Fatal(err)
	}
	if v != "0.1.0" || d != "2026-11-30" {
		t.Fatalf("got %s %s", v, d)
	}
	if _, _, err := ParseVersionFile(versionFile); err != nil || Version == "" || Released == "" {
		t.Fatalf("embedded VERSION invalid: %q %q %v", Version, Released, err)
	}
}

func TestParseVersionFileRejects(t *testing.T) {
	if _, _, err := ParseVersionFile("1.0\n2026-11-30"); err == nil {
		t.Fatal("expected error")
	}
}
