// Package excel reads and writes counterparty workbooks and CSV files.
package excel

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/predictivelabsai/FastMDM/core/model"
)

// Canonical column names used in templates and mapping.
var Canonical = []string{
	"source", "legal_name", "trading_name", "country", "address_line", "city", "postcode",
	"lei", "bic", "registry_number", "registry_country", "parent_name",
}

var aliases = map[string]string{
	"source": "source", "source_system": "source", "system": "source", "feed": "source",
	"legal_name": "legal_name", "legal name": "legal_name", "name": "legal_name", "entity_name": "legal_name",
	"company": "legal_name", "company_name": "legal_name", "counterparty": "legal_name", "counterparty_name": "legal_name",
	"trading_name": "trading_name", "trading name": "trading_name", "trade_name": "trading_name", "aka": "trading_name",
	"country": "country", "country_code": "country", "iso_country": "country",
	"address_line": "address_line", "address": "address_line", "street": "address_line", "registered_address": "address_line",
	"city": "city", "town": "city",
	"postcode": "postcode", "postal_code": "postcode", "zip": "postcode", "zipcode": "postcode",
	"lei": "lei", "legal_entity_identifier": "lei",
	"bic": "bic", "swift": "bic", "swift_code": "bic", "bic_code": "bic",
	"registry_number": "registry_number", "reg_no": "registry_number", "registration_number": "registry_number",
	"company_number": "registry_number", "crn": "registry_number",
	"registry_country": "registry_country", "jurisdiction": "registry_country",
	"parent_name": "parent_name", "parent": "parent_name", "ultimate_parent": "parent_name",
}

// Table is a parsed spreadsheet: headers plus data rows (aligned to headers).
type Table struct {
	Headers  []string
	Rows     [][]string
	Checksum string
}

// GuessMap maps file headers onto canonical names (empty if no guess).
func GuessMap(headers []string) map[string]string {
	out := map[string]string{}
	used := map[string]bool{}
	for _, h := range headers {
		key := canonicalKey(h)
		if key != "" && !used[key] {
			out[h] = key
			used[key] = true
		}
	}
	return out
}

func canonicalKey(h string) string {
	s := strings.ToLower(strings.TrimSpace(h))
	s = strings.NewReplacer("-", "_", " ", "_").Replace(s)
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "_", " ")), " ")
	if v, ok := aliases[s]; ok {
		return v
	}
	s2 := strings.ReplaceAll(s, " ", "_")
	if v, ok := aliases[s2]; ok {
		return v
	}
	return ""
}

// ApplyMap turns a table plus a header->canonical map into model rows (not yet persisted).
func ApplyMap(t Table, colmap map[string]string, workspaceID, sourceID, sourceSlug, fileID string) ([]model.Row, error) {
	idx := map[string]int{}
	for i, h := range t.Headers {
		if can, ok := colmap[h]; ok && can != "" {
			idx[can] = i
		}
	}
	if _, ok := idx["legal_name"]; !ok {
		return nil, fmt.Errorf("map a column to legal_name")
	}
	var out []model.Row
	for n, rec := range t.Rows {
		get := func(k string) string {
			i, ok := idx[k]
			if !ok || i >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[i])
		}
		name := get("legal_name")
		if name == "" {
			continue
		}
		slug := sourceSlug
		if s := get("source"); s != "" {
			slug = normalizeSourceSlug(s)
		}
		row := model.Row{
			WorkspaceID:     workspaceID,
			SourceID:        sourceID,
			FileID:          fileID,
			SourceSlug:      slug,
			LegalName:       name,
			TradingName:     get("trading_name"),
			Country:         get("country"),
			AddressLine:     get("address_line"),
			City:            get("city"),
			Postcode:        get("postcode"),
			LEI:             get("lei"),
			BIC:             get("bic"),
			RegistryNumber:  get("registry_number"),
			RegistryCountry: get("registry_country"),
			ParentName:      get("parent_name"),
			Raw:             map[string]string{},
		}
		for i, h := range t.Headers {
			if i < len(rec) {
				row.Raw[h] = rec[i]
			}
		}
		_ = n
		out = append(out, row)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no data rows with a legal_name")
	}
	return out, nil
}

func normalizeSourceSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "_")
	switch {
	case strings.Contains(s, "kyc"):
		return model.SrcKYC
	case strings.Contains(s, "pay"):
		return model.SrcPayments
	case strings.Contains(s, "market"):
		return model.SrcMarkets
	case strings.Contains(s, "core") || strings.Contains(s, "bank"):
		return model.SrcCoreBanking
	default:
		if s == "" {
			return model.SrcUpload
		}
		return s
	}
}

// Parse reads an .xlsx or .csv file (detected by filename or content).
func Parse(filename string, data []byte) (Table, error) {
	sum := sha256.Sum256(data)
	check := hex.EncodeToString(sum[:])
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".csv") || looksCSV(data) && !strings.HasSuffix(lower, ".xlsx") && !strings.HasSuffix(lower, ".xls") {
		t, err := parseCSV(data)
		t.Checksum = check
		return t, err
	}
	t, err := parseXLSX(data)
	t.Checksum = check
	return t, err
}

func looksCSV(data []byte) bool {
	s := string(data)
	if len(s) > 400 {
		s = s[:400]
	}
	return strings.Contains(s, ",") && !bytes.HasPrefix(data, []byte("PK"))
}

func parseCSV(data []byte) (Table, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	all, err := r.ReadAll()
	if err != nil {
		return Table{}, err
	}
	if len(all) == 0 {
		return Table{}, fmt.Errorf("empty csv")
	}
	headers := all[0]
	return Table{Headers: headers, Rows: all[1:]}, nil
}

func parseXLSX(data []byte) (Table, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return Table{}, fmt.Errorf("excel: %w", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return Table{}, fmt.Errorf("excel: no sheets")
	}
	// Prefer a sheet named Counterparties or the first sheet.
	name := sheets[0]
	for _, s := range sheets {
		if strings.EqualFold(s, "counterparties") || strings.EqualFold(s, "legal entities") {
			name = s
			break
		}
	}
	raw, err := f.GetRows(name)
	if err != nil {
		return Table{}, err
	}
	if len(raw) == 0 {
		return Table{}, fmt.Errorf("excel: empty sheet %q", name)
	}
	return Table{Headers: raw[0], Rows: raw[1:]}, nil
}

// TemplateXLSX returns a workbook with a header row, a few example lines, and a column dictionary.
func TemplateXLSX() ([]byte, error) {
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Counterparties")
	for i, h := range Canonical {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue("Counterparties", cell, h)
	}
	examples := [][]string{
		{"kyc", "JPMorgan Chase Bank, National Association", "JPMorgan Chase Bank", "US", "270 Park Avenue", "New York", "10017", "8I5DZWZKMRC4RZ2Z5P55", "CHASUS33", "021000021", "US", ""},
		{"payments", "J.P. MORGAN CHASE BANK NA", "JPMORGAN", "US", "270 Park Ave", "New York", "10017", "", "CHASUS33", "", "US", ""},
		{"markets", "J.P. Morgan Securities plc", "J.P. Morgan Securities", "GB", "25 Bank Street, Canary Wharf", "London", "E14 5JP", "K6Q0W1PS1L1O4IQL9C32", "JPMSGB2L", "02711006", "GB", "JPMorgan Chase Bank, National Association"},
		{"kyc", "NordTide Pank AS", "NordTide", "EE", "Narva mnt 7", "Tallinn", "10117", "549300NORDTIDEE00001", "NTIDEE22", "14857301", "EE", ""},
	}
	for r, rec := range examples {
		for c, v := range rec {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			_ = f.SetCellValue("Counterparties", cell, v)
		}
	}
	_, _ = f.NewSheet("Dictionary")
	_ = f.SetCellValue("Dictionary", "A1", "column")
	_ = f.SetCellValue("Dictionary", "B1", "meaning")
	defs := [][2]string{
		{"source", "Optional feed name: kyc, core_banking, payments, markets, or upload"},
		{"legal_name", "Registered or legal name (required)"},
		{"trading_name", "Short or trading-as name"},
		{"country", "ISO 3166-1 alpha-2 or a country name"},
		{"address_line", "Street and building"},
		{"city", "City or town"},
		{"postcode", "Postal or ZIP code"},
		{"lei", "20-character Legal Entity Identifier"},
		{"bic", "SWIFT BIC"},
		{"registry_number", "Company registry number"},
		{"registry_country", "Jurisdiction of the registry number"},
		{"parent_name", "Name of a parent legal entity, if known"},
	}
	for i, d := range defs {
		_ = f.SetCellValue("Dictionary", fmt.Sprintf("A%d", i+2), d[0])
		_ = f.SetCellValue("Dictionary", fmt.Sprintf("B%d", i+2), d[1])
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ChecksumString is a short display form of a sha256.
func ChecksumString(sum string) string {
	if len(sum) > 12 {
		return sum[:12]
	}
	return sum
}
