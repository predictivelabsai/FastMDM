// Package normalize prepares legal-entity names and addresses for matching.
package normalize

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Longer tokens first so "PTY LTD" is removed before "LTD".
var legalForms = []string{
	"NATIONAL ASSOCIATION",
	"SPOLKA Z OGRANICZONA ODPOWIEDZIALNOSCIA",
	"SP Z O O",
	"SP ZOO",
	"Z O O",
	"PTY LTD",
	"S A R L",
	"SARL",
	"S P A",
	"S R L",
	"L L C",
	"L L P",
	"INCORPORATED",
	"CORPORATION",
	"LIMITED",
	"PUBLIC LIMITED COMPANY",
	"LTD",
	"LLC",
	"LLP",
	"PLC",
	"INC",
	"CORP",
	"GMBH",
	"S A",
	"SA",
	"SPA",
	"SRL",
	"B V",
	"BV",
	"N V",
	"NV",
	"A S",
	"ASA",
	"OYJ",
	"APS",
	"KFT",
	"OÜ",
	"OU",
	"UAB",
	"SIA",
	"OY",
	"AB",
	"AG",
	"AS",
	"PTY",
	"CO",
	"COMPANY",
	"NA",
	"N A",
}

var translit = map[rune]string{
	'õ': "o", 'ä': "a", 'ö': "o", 'ü': "u", 'š': "s", 'ž': "z", 'č': "c",
	'ā': "a", 'ē': "e", 'ī': "i", 'ū': "u", 'ņ': "n", 'ķ': "k", 'ļ': "l", 'ģ': "g",
	'ą': "a", 'ę': "e", 'ė': "e", 'į': "i", 'ų': "u",
	'ø': "o", 'æ': "ae", 'å': "a", 'ß': "ss", 'ł': "l", 'ń': "n", 'ś': "s", 'ź': "z", 'ż': "z",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'á': "a", 'à': "a", 'â': "a", 'ó': "o", 'ò': "o",
	'ô': "o", 'í': "i", 'ì': "i", 'î': "i", 'ú': "u", 'ù': "u", 'û': "u", 'ç': "c", 'ñ': "n",
}

// Name returns a comparable form of a legal or trading name: upper case, punctuation
// stripped, accents folded, legal-form suffixes removed, and whitespace collapsed.
func Name(s string) string {
	s = fold(s)
	tokens := strings.Fields(s)
	// Drop a leading THE.
	if len(tokens) > 0 && tokens[0] == "THE" {
		tokens = tokens[1:]
	}
	tokens = collapseInitials(tokens)
	tokens = expandAliases(tokens)
	tokens = stripLegalForms(tokens)
	return strings.Join(tokens, " ")
}

// collapseInitials joins runs of single-letter tokens: "J P MORGAN" -> "JP MORGAN".
func collapseInitials(tokens []string) []string {
	var out []string
	i := 0
	for i < len(tokens) {
		if len([]rune(tokens[i])) == 1 {
			var run []string
			for i < len(tokens) && len([]rune(tokens[i])) == 1 {
				run = append(run, tokens[i])
				i++
			}
			out = append(out, strings.Join(run, ""))
			continue
		}
		out = append(out, tokens[i])
		i++
	}
	return out
}

var tokenAliases = map[string]string{
	"JPMORGAN": "JP MORGAN",
	"JPM":      "JP MORGAN",
}

func expandAliases(tokens []string) []string {
	var out []string
	for _, t := range tokens {
		if alias, ok := tokenAliases[t]; ok {
			out = append(out, strings.Fields(alias)...)
			continue
		}
		out = append(out, t)
	}
	return out
}

// LegalForm returns the first recognised legal-form token in the original name,
// or empty if none is found.
func LegalForm(s string) string {
	folded := fold(s)
	tokens := strings.Fields(folded)
	joined := " " + strings.Join(tokens, " ") + " "
	for _, form := range legalForms {
		if strings.Contains(joined, " "+form+" ") {
			return form
		}
	}
	return ""
}

// Address returns a comparable address line (no legal-form stripping).
func Address(s string) string {
	return strings.Join(strings.Fields(fold(s)), " ")
}

// Identifier keeps only letters and digits, upper-cased, for LEI / BIC / registry numbers.
func Identifier(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Country returns an upper-case ISO-like code or name, trimmed.
func Country(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	switch s {
	case "UNITED STATES", "UNITED STATES OF AMERICA", "USA", "US OF AMERICA":
		return "US"
	case "UNITED KINGDOM", "GREAT BRITAIN", "ENGLAND", "GBR":
		return "GB"
	case "ESTONIA", "EESTI":
		return "EE"
	case "LATVIA", "LATVIJA":
		return "LV"
	case "LITHUANIA", "LIETUVA":
		return "LT"
	case "GERMANY", "DEUTSCHLAND":
		return "DE"
	case "FRANCE":
		return "FR"
	case "NETHERLANDS", "THE NETHERLANDS", "HOLLAND":
		return "NL"
	case "SWEDEN", "SVERIGE":
		return "SE"
	case "FINLAND", "SUOMI":
		return "FI"
	case "DENMARK", "DANMARK":
		return "DK"
	case "NORWAY", "NORGE":
		return "NO"
	case "IRELAND":
		return "IE"
	case "SWITZERLAND":
		return "CH"
	case "SPAIN", "ESPANA", "ESPAÑA":
		return "ES"
	case "ITALY", "ITALIA":
		return "IT"
	case "POLAND", "POLSKA":
		return "PL"
	case "JAPAN":
		return "JP"
	case "CANADA":
		return "CA"
	case "AUSTRALIA":
		return "AU"
	case "SINGAPORE":
		return "SG"
	}
	if len(s) == 2 {
		return s
	}
	return s
}

func splitCamel(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			// "NordTide" (lower then upper, not a trailing letter of GmbH).
			if unicode.IsLower(prev) && i != len(runes)-1 {
				b.WriteByte(' ')
			}
			// "JPMorgan": two uppers followed by a lower, split before the last upper.
			if unicode.IsUpper(prev) && nextLower {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

var dottedForms = []struct{ from, to string }{
	{"g.m.b.h.", "gmbh"},
	{"g.m.b.h", "gmbh"},
	{"s.a.r.l.", "sarl"},
	{"s.a.r.l", "sarl"},
	{"n.a.", "na"},
	{"s.a.", "sa"},
	{"s.p.a.", "spa"},
	{"s.r.l.", "srl"},
	{"b.v.", "bv"},
	{"n.v.", "nv"},
	{"a/s", "as"},
	{"l.l.c.", "llc"},
	{"l.l.p.", "llp"},
	{"p.l.c.", "plc"},
}

func rewriteDottedForms(s string) string {
	lower := strings.ToLower(s)
	for _, p := range dottedForms {
		lower = strings.ReplaceAll(lower, p.from, " "+p.to+" ")
	}
	return lower
}

func fold(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = splitCamel(s)
	s = rewriteDottedForms(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsUpper(r) {
			r = unicode.ToLower(r)
		}
		if repl, ok := translit[r]; ok {
			b.WriteString(repl)
			continue
		}
		b.WriteRune(r)
	}
	// Decompose remaining accents and drop marks.
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, _ := transform.String(t, b.String())
	var out strings.Builder
	for _, r := range folded {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			out.WriteRune(unicode.ToUpper(r))
		case unicode.IsSpace(r) || r == '-' || r == '/' || r == '&':
			out.WriteByte(' ')
		default:
			// punctuation (including '.') becomes a space so J.P. -> J P, later joined.
			out.WriteByte(' ')
		}
	}
	return out.String()
}

func stripLegalForms(tokens []string) []string {
	if len(tokens) == 0 {
		return tokens
	}
	joined := " " + strings.Join(tokens, " ") + " "
	for _, form := range legalForms {
		needle := " " + form + " "
		for strings.Contains(joined, needle) {
			joined = strings.Replace(joined, needle, " ", 1)
		}
	}
	return strings.Fields(joined)
}
