package artifact

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestExport(t *testing.T) {
	a := &Artifact{Columns: []string{"name", "lei"}, Rows: [][]string{{"AS SEB Pank", "549300ND1MQ8SRL76U81"}, {"=HYPERLINK(\"x\")", "Société Générale"}}}
	b, err := a.CSV()
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "name,lei") || !strings.Contains(s, "'=HYPERLINK") || !strings.Contains(s, "Société") {
		t.Fatalf("csv %q", s)
	}
	x, err := a.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(x))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := f.GetCellValue("FastMDM", "A2")
	if v != "AS SEB Pank" {
		t.Fatalf("cell %q", v)
	}
	if fm, _ := f.GetCellFormula("FastMDM", "A3"); fm != "" {
		t.Fatalf("formula was written: %q", fm)
	}
}

func TestStoreOwnerAndBound(t *testing.T) {
	s := NewStore(2)
	n := 0
	id := func() string { n++; return string(rune('a' + n)) }
	a := s.Put(&Artifact{Owner: "w1", Title: "one"}, id)
	if _, err := s.Get("w2", a.ID); err == nil {
		t.Fatal("other workspace read it")
	}
	s.Put(&Artifact{Owner: "w1"}, id)
	s.Put(&Artifact{Owner: "w1"}, id)
	if _, err := s.Get("w1", a.ID); err == nil {
		t.Fatal("bound not enforced")
	}
	if len(s.List("w1", 10)) != 2 {
		t.Fatal("list")
	}
}
