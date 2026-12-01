package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/predictivelabsai/FastMDM/core/agent"
	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/catalog"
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

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func firstID(as []*artifact.Artifact) string {
	if len(as) == 0 {
		return ""
	}
	return as[0].ID
}

func joinTitles(ss []string) string { return strings.Join(ss, ", ") }

func barWidth(bars []artifact.Bar, v float64) templ.SafeCSS {
	max := 0.0
	for _, b := range bars {
		if b.Value > max {
			max = b.Value
		}
	}
	if max <= 1 {
		max = 1
	}
	w := v / max * 100
	if w < 0 {
		w = 0
	}
	return templ.SafeCSS(fmt.Sprintf("width:%.1f%%", w))
}

func linkAt(links []string, i int) string {
	if i < len(links) {
		l := links[i]
		if strings.HasPrefix(l, "/") && !strings.HasPrefix(l, "//") {
			return l
		}
	}
	return ""
}

func cellClass(cols []string, j int) string {
	if j >= len(cols) {
		return ""
	}
	switch strings.ToLower(cols[j]) {
	case "lei", "bic", "registry", "task_id", "golden_id", "expression":
		return "mono small"
	case "score", "value", "pass rate":
		return "score"
	}
	return ""
}

func metricText(v catalog.Value, has bool) string {
	if !has {
		return "—"
	}
	return agent.FormatMetric(v)
}

func layerName(l string) string {
	switch l {
	case "source":
		return "Source systems"
	case "mdm":
		return "FastMDM"
	case "consumption":
		return "Consumers"
	}
	return l
}

func platformClass(p string) string {
	return strings.ToLower(strings.ReplaceAll(p, " ", ""))
}

func termName(k string) string {
	if t, ok := catalog.TermByKey(k); ok {
		return t.Name
	}
	return k
}

func assetName(k string) string {
	if a, ok := catalog.AssetByKey(k); ok {
		return a.Name
	}
	return k
}

func capName(k string) string {
	switch k {
	case "read":
		return "Read sources"
	case "write_back":
		return "Write back"
	case "metadata":
		return "Metadata"
	case "lineage":
		return "Lineage"
	case "cdc":
		return "Incremental (CDC)"
	}
	return k
}
