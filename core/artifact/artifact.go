// Package artifact holds canvas items produced by the chat agent: tables, charts,
// lineage views and comparisons, plus CSV and XLSX export of any tabular item.
package artifact

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
)

// Bar is one bar in a simple chart.
type Bar struct {
	Label string
	Value float64
	Text  string // formatted value
}

// Flow is a left-to-right lineage diagram: sources feed a node.
type Flow struct {
	Sources []FlowNode
	Target  FlowNode
}

type FlowNode struct {
	Title, Sub, Kind string
}

// Artifact is one canvas item.
type Artifact struct {
	ID       string
	Owner    string // workspace id; only that workspace may read it
	Kind     string // table, chart, lineage, compare, catalog
	Title    string
	Subtitle string
	Columns  []string
	Rows     [][]string
	Links    []string // optional per-row link (same length as Rows), "" for none
	Bars     []Bar
	Flow     *Flow
	Note     string
	Created  time.Time
}

// Tabular reports whether the artifact can be downloaded as CSV/XLSX.
func (a *Artifact) Tabular() bool { return len(a.Columns) > 0 }

// CSV renders the table as RFC 4180 CSV. Cells starting with = + - @ are
// prefixed with a quote so spreadsheet apps do not run them as formulas.
func (a *Artifact) CSV() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\ufeff") // UTF-8 BOM so Excel opens accents correctly
	w := csv.NewWriter(&buf)
	if err := w.Write(a.Columns); err != nil {
		return nil, err
	}
	for _, r := range a.Rows {
		safe := make([]string, len(r))
		for i, c := range r {
			safe[i] = SafeCell(c)
		}
		if err := w.Write(safe); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// SafeCell neutralises spreadsheet formula injection.
func SafeCell(c string) string {
	if c != "" && (c[0] == '=' || c[0] == '+' || c[0] == '-' || c[0] == '@' || c[0] == '\t' || c[0] == '\r') {
		return "'" + c
	}
	return c
}

// XLSX renders the table as a one-sheet workbook with a bold header row.
func (a *Artifact) XLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "FastMDM"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"E4F3F1"}, Pattern: 1}})
	for i, c := range a.Columns {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellStr(sheet, cell, c)
		_ = f.SetCellStyle(sheet, cell, cell, bold)
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheet, col, col, 22)
	}
	for r, row := range a.Rows {
		for c, v := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			// SetCellStr writes a string cell, never a formula.
			_ = f.SetCellStr(sheet, cell, v)
		}
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Store keeps recent artifacts per workspace in memory (bounded).
type Store struct {
	mu      sync.Mutex
	byID    map[string]*Artifact
	order   []string
	Max     int
	counter int
}

func NewStore(max int) *Store {
	if max <= 0 {
		max = 500
	}
	return &Store{byID: map[string]*Artifact{}, Max: max}
}

// Put stores a and assigns its ID.
func (s *Store) Put(a *Artifact, newID func() string) *Artifact {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.ID == "" {
		a.ID = newID()
	}
	if a.Created.IsZero() {
		a.Created = time.Now().UTC()
	}
	s.byID[a.ID] = a
	s.order = append(s.order, a.ID)
	for len(s.order) > s.Max {
		delete(s.byID, s.order[0])
		s.order = s.order[1:]
	}
	return a
}

// Get returns the artifact if it belongs to owner.
func (s *Store) Get(owner, id string) (*Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.byID[id]
	if !ok || a.Owner != owner {
		return nil, fmt.Errorf("artifact not found")
	}
	return a, nil
}

// List returns the owner's artifacts, newest first (up to n).
func (s *Store) List(owner string, n int) []*Artifact {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Artifact
	for i := len(s.order) - 1; i >= 0 && len(out) < n; i-- {
		if a := s.byID[s.order[i]]; a != nil && a.Owner == owner {
			out = append(out, a)
		}
	}
	return out
}
