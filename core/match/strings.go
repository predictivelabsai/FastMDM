package match

import (
	"strings"
	"unicode"
)

// Jaro returns the Jaro similarity of two strings, 0..1.
func Jaro(s1, s2 string) float64 {
	if s1 == s2 {
		return 1
	}
	if s1 == "" || s2 == "" {
		return 0
	}
	r1 := []rune(s1)
	r2 := []rune(s2)
	n1, n2 := len(r1), len(r2)
	matchDist := max(n1, n2)/2 - 1
	if matchDist < 0 {
		matchDist = 0
	}
	m1 := make([]bool, n1)
	m2 := make([]bool, n2)
	matches := 0
	for i := 0; i < n1; i++ {
		lo := max(0, i-matchDist)
		hi := min(n2-1, i+matchDist)
		for j := lo; j <= hi; j++ {
			if m2[j] || r1[i] != r2[j] {
				continue
			}
			m1[i], m2[j] = true, true
			matches++
			break
		}
	}
	if matches == 0 {
		return 0
	}
	var transpositions float64
	k := 0
	for i := 0; i < n1; i++ {
		if !m1[i] {
			continue
		}
		for !m2[k] {
			k++
		}
		if r1[i] != r2[k] {
			transpositions++
		}
		k++
	}
	m := float64(matches)
	return (m/float64(n1) + m/float64(n2) + (m-transpositions/2)/m) / 3
}

// JaroWinkler returns the Jaro-Winkler similarity, 0..1, with prefix scale 0.1 and max prefix 4.
func JaroWinkler(s1, s2 string) float64 {
	j := Jaro(s1, s2)
	if j < 0.7 {
		return j
	}
	r1, r2 := []rune(s1), []rune(s2)
	limit := min(4, min(len(r1), len(r2)))
	p := 0
	for p < limit && r1[p] == r2[p] {
		p++
	}
	return j + float64(p)*0.1*(1-j)
}

// TokenJaccard is the Jaccard index of whitespace-separated tokens.
func TokenJaccard(s1, s2 string) float64 {
	a := tokenSet(s1)
	b := tokenSet(s2)
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for t := range a {
		if b[t] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

// Soundex returns the English Soundex code (letter + 3 digits) of s.
func Soundex(s string) string {
	var letters []rune
	for _, r := range strings.ToUpper(s) {
		if r >= 'A' && r <= 'Z' {
			letters = append(letters, r)
		}
	}
	if len(letters) == 0 {
		return ""
	}
	code := []rune{letters[0], '0', '0', '0'}
	j := 1
	prev := soundexMap(letters[0])
	for i := 1; i < len(letters) && j < 4; i++ {
		d := soundexMap(letters[i])
		if d == 0 || d == prev {
			if d == 0 {
				prev = 0
			}
			continue
		}
		code[j] = rune('0' + d)
		j++
		prev = d
	}
	return string(code)
}

func soundexMap(r rune) int {
	switch r {
	case 'B', 'F', 'P', 'V':
		return 1
	case 'C', 'G', 'J', 'K', 'Q', 'S', 'X', 'Z':
		return 2
	case 'D', 'T':
		return 3
	case 'L':
		return 4
	case 'M', 'N':
		return 5
	case 'R':
		return 6
	default:
		return 0
	}
}

func tokenSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, t := range strings.Fields(s) {
		out[t] = true
	}
	return out
}

// BlockKey is a coarse key used to avoid comparing every record with every other record.
func BlockKey(normalizedName, country, soundex string) string {
	prefix := normalizedName
	if len([]rune(prefix)) > 3 {
		prefix = string([]rune(prefix)[:3])
	}
	return country + "|" + soundex + "|" + prefix
}

// HasLetter reports whether s contains a letter (used to skip empty names).
func HasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}
