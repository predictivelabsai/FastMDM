package match

import (
	"strings"

	"github.com/predictivelabsai/FastMDM/core/normalize"
)

// Thresholds for automatic decisions. Mid-band pairs go to the LLM when
// configured, otherwise to the steward queue.
const (
	AutoMergeMin = 0.92
	ReviewMin    = 0.75
)

// Features is the per-pair score breakdown shown to a steward.
type Features struct {
	NameJW        float64 `json:"name_jw"`
	TokenJaccard  float64 `json:"token_jaccard"`
	AddressJW     float64 `json:"address_jw"`
	CountryAgree  float64 `json:"country_agree"`
	LegalFormSame float64 `json:"legal_form_same"`
	Identifier    float64 `json:"identifier"`
	Conflict      bool    `json:"conflict"`
	Combined      float64 `json:"combined"`
	Rule          string  `json:"rule"`
}

// Record is the matching view of a source row.
type Record struct {
	ID              string
	NormalizedName  string
	LegalForm       string
	Country         string
	Address         string
	LEI, BIC        string
	RegistryNumber  string
	RegistryCountry string
}

// Score compares two records and returns a feature vector plus a combined score.
func Score(a, b Record) Features {
	f := Features{
		NameJW:       JaroWinkler(a.NormalizedName, b.NormalizedName),
		TokenJaccard: TokenJaccard(a.NormalizedName, b.NormalizedName),
	}
	// "NORD TIDE" vs "NORDTIDE": compare with spaces removed too.
	sa, sb := strings.ReplaceAll(a.NormalizedName, " ", ""), strings.ReplaceAll(b.NormalizedName, " ", "")
	if sa != "" && sa == sb {
		f.NameJW, f.TokenJaccard = 1, 1
	} else if jw := JaroWinkler(sa, sb); jw > f.NameJW {
		f.NameJW = jw
	}
	if a.Address != "" && b.Address != "" {
		f.AddressJW = JaroWinkler(a.Address, b.Address)
	}
	if a.Country != "" && b.Country != "" && normalize.Country(a.Country) == normalize.Country(b.Country) {
		f.CountryAgree = 1
	}
	if a.LegalForm != "" && a.LegalForm == b.LegalForm {
		f.LegalFormSame = 1
	}

	// Deterministic identifier agreement or conflict.
	leiA, leiB := normalize.Identifier(a.LEI), normalize.Identifier(b.LEI)
	bicA, bicB := normalize.Identifier(a.BIC), normalize.Identifier(b.BIC)
	regA, regB := normalize.Identifier(a.RegistryNumber), normalize.Identifier(b.RegistryNumber)
	regCA, regCB := normalize.Country(a.RegistryCountry), normalize.Country(b.RegistryCountry)
	if regCA == "" {
		regCA = normalize.Country(a.Country)
	}
	if regCB == "" {
		regCB = normalize.Country(b.Country)
	}

	idHit := false
	if leiA != "" && leiA == leiB {
		idHit, f.Identifier, f.Rule = true, 1, "exact_lei"
	} else if bicA != "" && bicA == bicB {
		idHit, f.Identifier, f.Rule = true, 1, "exact_bic"
	} else if regA != "" && regA == regB && regCA != "" && regCA == regCB {
		idHit, f.Identifier, f.Rule = true, 1, "exact_registry"
	}

	if leiA != "" && leiB != "" && leiA != leiB {
		f.Conflict = true
		f.Rule = "conflicting_lei"
	}
	if regA != "" && regB != "" && regCA != "" && regCA == regCB && regA != regB {
		f.Conflict = true
		if f.Rule == "" {
			f.Rule = "conflicting_registry"
		}
	}

	// Weighted combination. An official-identifier hit dominates unless there is a conflict.
	f.Combined = 0.50*f.NameJW + 0.18*f.TokenJaccard + 0.16*f.AddressJW + 0.08*f.CountryAgree + 0.08*f.LegalFormSame
	if idHit && !f.Conflict {
		// Keep it clearly above AutoMergeMin, but not a raw 1.0 so the UI can still show name features.
		if f.Combined < 0.95 {
			f.Combined = 0.97
		}
		if f.Combined < AutoMergeMin {
			f.Combined = AutoMergeMin + 0.02
		}
	}
	if f.Conflict {
		// Never auto-merge a conflicting official identifier, even if the names are close.
		if f.Combined > ReviewMin-0.01 {
			f.Combined = ReviewMin - 0.01
		}
	}
	if f.Rule == "" {
		f.Rule = "fuzzy"
	}
	return f
}

// Decision is the automatic band for a combined score.
func Decision(f Features) string {
	if f.Conflict {
		return "review"
	}
	if f.Combined >= AutoMergeMin {
		return "merge"
	}
	if f.Combined >= ReviewMin {
		return "review"
	}
	return "reject"
}

// UnionFind clusters record IDs joined by merge decisions.
type UnionFind struct {
	parent map[string]string
}

func NewUnionFind(ids []string) *UnionFind {
	u := &UnionFind{parent: map[string]string{}}
	for _, id := range ids {
		u.parent[id] = id
	}
	return u
}

func (u *UnionFind) Find(x string) string {
	if _, ok := u.parent[x]; !ok {
		u.parent[x] = x
		return x
	}
	if u.parent[x] != x {
		u.parent[x] = u.Find(u.parent[x])
	}
	return u.parent[x]
}

func (u *UnionFind) Union(a, b string) {
	ra, rb := u.Find(a), u.Find(b)
	if ra != rb {
		u.parent[rb] = ra
	}
}

// Clusters returns member lists keyed by the representative ID.
func (u *UnionFind) Clusters() map[string][]string {
	out := map[string][]string{}
	for id := range u.parent {
		root := u.Find(id)
		out[root] = append(out[root], id)
	}
	return out
}
