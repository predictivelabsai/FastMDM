package excel

import "testing"

func TestTemplateRoundTrip(t *testing.T) {
	raw, err := TemplateXLSX()
	if err != nil {
		t.Fatal(err)
	}
	tab, err := Parse("counterparties.xlsx", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(tab.Headers) < 8 || len(tab.Rows) < 3 {
		t.Fatalf("headers=%d rows=%d", len(tab.Headers), len(tab.Rows))
	}
	m := GuessMap(tab.Headers)
	if m["legal_name"] != "legal_name" {
		t.Fatalf("guess map: %+v", m)
	}
	rows, err := ApplyMap(tab, m, "ws", "src", "upload", "file")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 3 {
		t.Fatalf("rows %d", len(rows))
	}
	if rows[0].LegalName == "" {
		t.Fatal("empty legal name")
	}
}

func TestCSVAndGuess(t *testing.T) {
	data := []byte("Legal Name,Country,LEI\nNordTide Pank AS,Estonia,549300NORDTIDEE00001\n")
	tab, err := Parse("upload.csv", data)
	if err != nil {
		t.Fatal(err)
	}
	m := GuessMap(tab.Headers)
	if m["Legal Name"] != "legal_name" || m["LEI"] != "lei" {
		t.Fatalf("%+v", m)
	}
	rows, err := ApplyMap(tab, m, "ws", "src", "upload", "f")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].LegalName != "NordTide Pank AS" || rows[0].LEI == "" {
		t.Fatalf("%+v", rows[0])
	}
}
