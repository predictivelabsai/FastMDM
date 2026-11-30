package normalize

import "testing"

func TestNameVariants(t *testing.T) {
	cases := []struct{ a, b string }{
		{"JPMorgan Chase Bank N.A.", "J.P. MORGAN CHASE BANK NA"},
		{"JP Morgan Chase Bank, National Association", "jpmorgan chase bank na"},
		{"AS Swedbank", "Swedbank AS"},
		{"NordTide Pank AS", "NordTide Pank"},
		{"Meridian Baltics UAB", "UAB Meridian Baltics"},
		{"OÜ Metsa Talu", "Metsa Talu OU"},
		{"Acme GmbH", "ACME G.m.b.H."},
		{"Société Générale S.A.", "Societe Generale SA"},
	}
	for _, c := range cases {
		if Name(c.a) != Name(c.b) {
			t.Errorf("Name(%q)=%q Name(%q)=%q", c.a, Name(c.a), c.b, Name(c.b))
		}
	}
}

func TestIdentifierAndCountry(t *testing.T) {
	if Identifier("LEI: 5493-00ABC") != "LEI549300ABC" && Identifier("5493-00ABC") != "549300ABC" {
		t.Fatalf("identifier: %s", Identifier("5493-00ABC"))
	}
	if Identifier("549300ABC") != "549300ABC" {
		t.Fatalf("got %s", Identifier("549300ABC"))
	}
	if Country("United States") != "US" || Country("ee") != "EE" {
		t.Fatalf("country mapping failed: %s %s", Country("United States"), Country("ee"))
	}
}

func TestLegalForm(t *testing.T) {
	if LegalForm("Swedbank AS") != "AS" {
		t.Fatalf("got %q", LegalForm("Swedbank AS"))
	}
	if LegalForm("Plain Name") != "" {
		t.Fatalf("unexpected form")
	}
}
