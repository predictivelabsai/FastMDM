package catalog

import (
	"context"
	"math/big"
	"strings"

	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/store"
)

// ValidLEIFormat reports 20 upper-case alphanumerics.
func ValidLEIFormat(lei string) bool {
	if len(lei) != 20 {
		return false
	}
	for _, r := range lei {
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// ValidLEIChecksum applies ISO 7064 mod 97-10 to the 20 characters.
func ValidLEIChecksum(lei string) bool {
	if !ValidLEIFormat(lei) {
		return false
	}
	var digits strings.Builder
	for _, r := range lei {
		if r >= 'A' && r <= 'Z' {
			digits.WriteString(big.NewInt(int64(r - 'A' + 10)).String())
		} else {
			digits.WriteRune(r)
		}
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	if !ok {
		return false
	}
	return new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

// ValidBIC checks the ISO 9362 shape.
func ValidBIC(bic string) bool {
	if len(bic) != 8 && len(bic) != 11 {
		return false
	}
	for i, r := range bic {
		letter := r >= 'A' && r <= 'Z'
		digit := r >= '0' && r <= '9'
		if i < 6 && !letter {
			return false
		}
		if i >= 6 && !letter && !digit {
			return false
		}
	}
	return true
}

// RuleResult is a quality rule outcome over one workspace.
type RuleResult struct {
	Rule     Rule
	Checked  int
	Passed   int
	Failures []string // up to 5 example values
}

func (r RuleResult) Rate() float64 {
	if r.Checked == 0 {
		return 1
	}
	return float64(r.Passed) / float64(r.Checked)
}

// RunQuality evaluates every rule over the workspace's source rows.
func RunQuality(rows []model.Row) []RuleResult {
	out := make([]RuleResult, len(rules))
	for i, ru := range rules {
		out[i].Rule = ru
	}
	fail := func(i int, v string) {
		if len(out[i].Failures) < 5 {
			out[i].Failures = append(out[i].Failures, v)
		}
	}
	for _, r := range rows {
		for i, ru := range rules {
			switch ru.Key {
			case "name_present":
				out[i].Checked++
				if strings.TrimSpace(r.LegalName+r.TradingName) != "" {
					out[i].Passed++
				} else {
					fail(i, r.ID)
				}
			case "country_iso2":
				out[i].Checked++
				if len(r.Country) == 2 {
					out[i].Passed++
				} else {
					fail(i, r.LegalName+": "+r.Country)
				}
			case "lei_format":
				if r.LEI == "" {
					continue
				}
				out[i].Checked++
				if ValidLEIFormat(r.LEI) {
					out[i].Passed++
				} else {
					fail(i, r.LEI)
				}
			case "lei_checksum":
				if r.LEI == "" {
					continue
				}
				out[i].Checked++
				if ValidLEIChecksum(r.LEI) {
					out[i].Passed++
				} else {
					fail(i, r.LEI)
				}
			case "bic_format":
				if r.BIC == "" {
					continue
				}
				out[i].Checked++
				if ValidBIC(r.BIC) {
					out[i].Passed++
				} else {
					fail(i, r.BIC)
				}
			}
		}
	}
	return out
}

// Value is a computed metric.
type Value struct {
	Metric Metric
	Value  float64
	Note   string
}

// Compute evaluates every semantic-layer metric for one workspace.
func Compute(ctx context.Context, st store.Store, workspaceID string) ([]Value, error) {
	rows, err := st.ListRows(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	goldens, err := st.ListGoldens(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	cands, err := st.ListCandidates(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	open, err := st.ListTasks(ctx, workspaceID, "open")
	if err != nil {
		return nil, err
	}
	rep, _ := eval.Run(ctx, st, workspaceID)
	q := RunQuality(rows)
	ratio := func(a, b int) float64 {
		if b == 0 {
			return 0
		}
		return float64(a) / float64(b)
	}
	auto := 0
	for _, c := range cands {
		if c.Status != "queued" && c.DecidedBy != "steward" {
			auto++
		}
	}
	lei, parents := 0, 0
	for _, g := range goldens {
		if g.LEI != "" {
			lei++
		}
		if g.ParentGoldenID != "" {
			parents++
		}
	}
	var out []Value
	for _, m := range metrics {
		v := Value{Metric: m}
		switch m.Key {
		case "golden_records":
			v.Value = float64(len(goldens))
		case "source_rows":
			v.Value = float64(len(rows))
		case "duplicate_rate":
			if len(rows) > 0 {
				v.Value = 1 - ratio(len(goldens), len(rows))
			}
		case "avg_sources_per_golden":
			v.Value = ratio(len(rows), len(goldens))
		case "auto_merge_rate":
			v.Value = ratio(auto, len(cands))
		case "steward_backlog":
			v.Value = float64(len(open))
		case "lei_coverage":
			v.Value = ratio(lei, len(goldens))
		case "parent_link_rate":
			v.Value = float64(parents)
		case "lei_valid_rate":
			for _, r := range q {
				if r.Rule.Key == "lei_checksum" {
					v.Value = r.Rate()
				}
			}
		case "pair_precision":
			v.Value = rep.PairPrecision
			if !rep.Available {
				v.Note = "no ground truth"
			}
		case "pair_recall":
			v.Value = rep.PairRecall
			if !rep.Available {
				v.Note = "no ground truth"
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// LiveCounts returns source-row counts per demo source slug, for catalogue cards.
func LiveCounts(rows []model.Row) map[string]int {
	m := map[string]int{}
	for _, r := range rows {
		m[r.SourceSlug]++
	}
	return m
}
