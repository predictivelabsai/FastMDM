package core

import (
	"bufio"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed VERSION
var versionFile string

// Version is the product semver (x.y.z). Released is the date of that version (YYYY-MM-DD).
var (
	Version  = ""
	Released = ""
)

func init() {
	v, d, err := ParseVersionFile(versionFile)
	if err != nil {
		panic("core/VERSION: " + err.Error())
	}
	Version = v
	Released = d
}

// ParseVersionFile reads a VERSION file: comments (#) and blank lines are ignored, then the
// semver and the release date.
func ParseVersionFile(text string) (version, released string, err error) {
	var lines []string
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	if err := sc.Err(); err != nil {
		return "", "", err
	}
	if len(lines) < 2 {
		return "", "", fmt.Errorf("want a semver and a YYYY-MM-DD date, got %q", text)
	}
	if err := checkSemver(lines[0]); err != nil {
		return "", "", err
	}
	if err := checkDate(lines[1]); err != nil {
		return "", "", err
	}
	return lines[0], lines[1], nil
}

func checkSemver(v string) error {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return fmt.Errorf("version %q is not x.y.z", v)
	}
	for _, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return fmt.Errorf("version %q is not x.y.z", v)
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return fmt.Errorf("version %q is not x.y.z", v)
			}
		}
	}
	return nil
}

func checkDate(d string) error {
	if len(d) != 10 || d[4] != '-' || d[7] != '-' {
		return fmt.Errorf("date %q is not YYYY-MM-DD", d)
	}
	for i, c := range d {
		if i == 4 || i == 7 {
			continue
		}
		if c < '0' || c > '9' {
			return fmt.Errorf("date %q is not YYYY-MM-DD", d)
		}
	}
	return nil
}

// Display is the version chip shown in the UI, e.g. "v0.1.0 · 2026-11-30".
func Display() string {
	return "v" + Version + " · " + Released
}
