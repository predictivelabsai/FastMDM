package views

import (
	"fmt"
	"time"

	"github.com/predictivelabsai/FastMDM/core/model"
)

func fmtInt(n int) string { return fmt.Sprintf("%d", n) }

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2 Jan 2006 15:04")
}

func fmtPct(v float64) string {
	return fmt.Sprintf("%.1f%%", v*100)
}

func min12(s string) int {
	if len(s) < 12 {
		return len(s)
	}
	return 12
}

func previewCell(rec []string, headers []string, h string) string {
	for i, x := range headers {
		if x == h {
			if i < len(rec) {
				return rec[i]
			}
			return ""
		}
	}
	return ""
}

func lineageRowName(rows map[string]model.Row, id string) string {
	if r, ok := rows[id]; ok && r.LegalName != "" {
		return r.LegalName
	}
	return id
}

func emptyDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
