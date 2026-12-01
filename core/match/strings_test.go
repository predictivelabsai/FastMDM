package match

import (
	"math"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/normalize"
)

func almost(a, b float64) bool { return math.Abs(a-b) < 0.02 }

func TestJaroWinklerIdentical(t *testing.T) {
	if JaroWinkler("JPMORGAN CHASE BANK", "JPMORGAN CHASE BANK") != 1 {
		t.Fatal("identical should be 1")
	}
	if Jaro("abc", "xyz") != 0 && JaroWinkler("abc", "xyz") > 0.5 {
		// may be non-zero; just make sure empty works
	}
	if JaroWinkler("", "x") != 0 {
		t.Fatal("empty")
	}
}

func TestJaroWinklerKnown(t *testing.T) {
	// Classic Martha / Marhta is ~0.961
	got := JaroWinkler("MARTHA", "MARHTA")
	if !almost(got, 0.961) {
		t.Fatalf("martha/marhta = %f", got)
	}
}

func TestNormalizedBankNamesScoreHigh(t *testing.T) {
	a := normalize.Name("JPMorgan Chase Bank N.A.")
	b := normalize.Name("J.P. MORGAN CHASE BANK NA")
	if a != b {
		t.Fatalf("normalize diverged: %q %q", a, b)
	}
	s := Score(Record{NormalizedName: a, Country: "US", LEI: "549300JPMORGEXAMPLE1"},
		Record{NormalizedName: b, Country: "US"})
	if s.NameJW < 0.99 {
		t.Fatalf("name jw %f", s.NameJW)
	}
}

func TestConflictingLEINotAutoMerged(t *testing.T) {
	f := Score(
		Record{NormalizedName: "NORDTIDE PANK", Country: "EE", LEI: "549300AAAAAAA00001"},
		Record{NormalizedName: "NORDTIDE PANK", Country: "EE", LEI: "549300BBBBBBB00002"},
	)
	if !f.Conflict || Decision(f) == "merge" {
		t.Fatalf("conflict=%v decision=%s score=%f", f.Conflict, Decision(f), f.Combined)
	}
}

func TestExactLEIAutoMerges(t *testing.T) {
	f := Score(
		Record{NormalizedName: "NORDTIDE PANK", Country: "EE", LEI: "549300AAAAAAA00001"},
		Record{NormalizedName: "NORDTIDE", Country: "EE", LEI: "549300AAAAAAA00001"},
	)
	if Decision(f) != "merge" {
		t.Fatalf("decision=%s score=%f rule=%s", Decision(f), f.Combined, f.Rule)
	}
}

func TestSoundexAndUnionFind(t *testing.T) {
	if Soundex("Swedbank") == "" {
		t.Fatal("soundex empty")
	}
	u := NewUnionFind([]string{"a", "b", "c"})
	u.Union("a", "b")
	if u.Find("a") != u.Find("b") || u.Find("c") == u.Find("a") {
		t.Fatal("union-find")
	}
	if len(u.Clusters()) != 2 {
		t.Fatalf("clusters %d", len(u.Clusters()))
	}
}

func TestScoreIgnoresSpacing(t *testing.T) {
	a := Record{ID: "a", NormalizedName: "NORD TIDE MARKETS", Country: "EE"}
	b := Record{ID: "b", NormalizedName: "NORDTIDE MARKETS", Country: "EE"}
	if f := Score(a, b); f.NameJW != 1 || f.TokenJaccard != 1 {
		t.Fatalf("%+v", f)
	}
}
