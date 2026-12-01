// Package synth builds a seeded, bank-shaped world of legal entities and noisy source rows.
package synth

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"strings"

	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/normalize"
)

// DefaultSeed is the demo seed. Changing it changes the generated world.
const DefaultSeed int64 = 20261130

type entity struct {
	Key            string
	LegalName      string
	TradingName    string
	Country        string
	Address        string
	City           string
	Postcode       string
	LEI            string
	BIC            string
	RegistryNumber string
	ParentKey      string
}

func catalog() []entity {
	// A mix of well-known public banks (for a recognisable walkthrough) and
	// invented counterparties so the demo is not a single-group exercise.
	return []entity{
		{Key: "jpm-bank", LegalName: "JPMorgan Chase Bank, National Association", TradingName: "JPMorgan Chase Bank", Country: "US", Address: "270 Park Avenue", City: "New York", Postcode: "10017", LEI: "8I5DZWZKMRC4RZ2Z5P55", BIC: "CHASUS33", RegistryNumber: "021000021"},
		{Key: "jpm-sec", LegalName: "J.P. Morgan Securities plc", TradingName: "J.P. Morgan Securities", Country: "GB", Address: "25 Bank Street, Canary Wharf", City: "London", Postcode: "E14 5JP", LEI: "K6Q0W1PS1L1O4IQL9C32", BIC: "JPMSGB2L", RegistryNumber: "02711006", ParentKey: "jpm-bank"},
		{Key: "swedbank", LegalName: "Swedbank AS", TradingName: "Swedbank", Country: "EE", Address: "Liivalaia 8", City: "Tallinn", Postcode: "15040", LEI: "549300FX7BJY6FOJT186", BIC: "HABAEE2X", RegistryNumber: "10060701"},
		{Key: "seb-ee", LegalName: "AS SEB Pank", TradingName: "SEB", Country: "EE", Address: "Tornimäe 2", City: "Tallinn", Postcode: "15010", LEI: "549300ND1MQ8SRL76U81", BIC: "EEUHEE2X", RegistryNumber: "10237979"},
		{Key: "lhv", LegalName: "AS LHV Pank", TradingName: "LHV", Country: "EE", Address: "Tartu mnt 2", City: "Tallinn", Postcode: "10145", LEI: "529900J8JZC4A2C8E654", BIC: "LHVBEE22", RegistryNumber: "10539549"},
		{Key: "nordtide", LegalName: "NordTide Pank AS", TradingName: "NordTide", Country: "EE", Address: "Narva mnt 7", City: "Tallinn", Postcode: "10117", LEI: "549300NORDTIDEE00001", BIC: "NTIDEE22", RegistryNumber: "14857301"},
		{Key: "meridian", LegalName: "UAB Meridian Baltics", TradingName: "Meridian Baltics", Country: "LT", Address: "Konstitucijos pr. 21A", City: "Vilnius", Postcode: "08130", LEI: "549300MERIDIANLT0002", BIC: "MRDILT22", RegistryNumber: "304987321"},
		{Key: "rigakraft", LegalName: "SIA Riga Kraft", TradingName: "Riga Kraft", Country: "LV", Address: "Elizabetes iela 15", City: "Riga", Postcode: "LV-1010", LEI: "549300RIGAKRAFTLV003", RegistryNumber: "40103999876"},
		{Key: "metsa", LegalName: "OÜ Metsa Talu", TradingName: "Metsa Talu", Country: "EE", Address: "Pärnu mnt 141", City: "Tallinn", Postcode: "11314", RegistryNumber: "12499811"},
		{Key: "barclays", LegalName: "Barclays Bank PLC", TradingName: "Barclays", Country: "GB", Address: "1 Churchill Place", City: "London", Postcode: "E14 5HP", LEI: "G5GSEF7VJP5I7OUK5573", BIC: "BARCGB22", RegistryNumber: "01026167"},
		{Key: "hsbc", LegalName: "HSBC Bank plc", TradingName: "HSBC", Country: "GB", Address: "8 Canada Square", City: "London", Postcode: "E14 5HQ", LEI: "MP61S1C2UQE7J4W0N013", BIC: "MIDLGB22", RegistryNumber: "00014259"},
		{Key: "db", LegalName: "Deutsche Bank AG", TradingName: "Deutsche Bank", Country: "DE", Address: "Taunusanlage 12", City: "Frankfurt am Main", Postcode: "60325", LEI: "7LTWFZYICNSX8D621K86", BIC: "DEUTDEFF", RegistryNumber: "HRB30000"},
		{Key: "socgen", LegalName: "Société Générale S.A.", TradingName: "Societe Generale", Country: "FR", Address: "29 boulevard Haussmann", City: "Paris", Postcode: "75009", LEI: "O2RNE8IBXP4R0TD8DW31", BIC: "SOGEFRPP", RegistryNumber: "552120222"},
		{Key: "ing", LegalName: "ING Bank N.V.", TradingName: "ING", Country: "NL", Address: "Bijlmerdreef 106", City: "Amsterdam", Postcode: "1102 CT", LEI: "3TK20IVIUJ8J3ZU0QE75", BIC: "INGBNL2A", RegistryNumber: "33031431"},
		{Key: "nordea", LegalName: "Nordea Bank Abp", TradingName: "Nordea", Country: "FI", Address: "Satamaradankatu 5", City: "Helsinki", Postcode: "00020", LEI: "529900ODI3047E2LIV03", BIC: "NDEAFIHH", RegistryNumber: "2858394-9"},
		{Key: "danske", LegalName: "Danske Bank A/S", TradingName: "Danske Bank", Country: "DK", Address: "Holmens Kanal 2-12", City: "Copenhagen", Postcode: "1092", LEI: "MAES062Z21O4RZ2U7M96", BIC: "DABADKKK", RegistryNumber: "61126228"},
		{Key: "dnb", LegalName: "DNB Bank ASA", TradingName: "DNB", Country: "NO", Address: "Dronning Eufemias gate 30", City: "Oslo", Postcode: "0191", LEI: "549300GKFG0RYRRQ1414", BIC: "DNBANOKK", RegistryNumber: "984851006"},
		{Key: "ubs", LegalName: "UBS AG", TradingName: "UBS", Country: "CH", Address: "Bahnhofstrasse 45", City: "Zurich", Postcode: "8001", LEI: "BFM8T61CT2L1QCEMIK50", BIC: "UBSWCHZH80A", RegistryNumber: "CHE101329562"},
		{Key: "citi", LegalName: "Citibank N.A.", TradingName: "Citi", Country: "US", Address: "388 Greenwich Street", City: "New York", Postcode: "10013", LEI: "E57CA65ELTW7Q52FFE16", BIC: "CITIUS33", RegistryNumber: "021000089"},
		{Key: "bofa", LegalName: "Bank of America, National Association", TradingName: "Bank of America", Country: "US", Address: "100 North Tryon Street", City: "Charlotte", Postcode: "28255", LEI: "B4TYDEB6GKMZO031MB27", BIC: "BOFAUS3N", RegistryNumber: "111000025"},
		{Key: "goldman", LegalName: "Goldman Sachs Bank USA", TradingName: "Goldman Sachs", Country: "US", Address: "200 West Street", City: "New York", Postcode: "10282", LEI: "FOR8UP27PHTHYVLBNY22", BIC: "GOLDUS33", RegistryNumber: "026009593"},
		{Key: "ms-sec", LegalName: "Morgan Stanley & Co. International plc", TradingName: "Morgan Stanley", Country: "GB", Address: "25 Cabot Square", City: "London", Postcode: "E14 4QA", LEI: "4PQUHN3JPFGFNF3BB653", BIC: "MSLNGB2X", RegistryNumber: "02068222"},
		{Key: "bnp", LegalName: "BNP Paribas S.A.", TradingName: "BNP Paribas", Country: "FR", Address: "16 boulevard des Italiens", City: "Paris", Postcode: "75009", LEI: "R0MUWSFPU8MPRO8K5P83", BIC: "BNPAFRPP", RegistryNumber: "662042449"},
		{Key: "ca-cib", LegalName: "Crédit Agricole Corporate and Investment Bank", TradingName: "CACIB", Country: "FR", Address: "12 place des États-Unis", City: "Montrouge", Postcode: "92127", LEI: "1VUV7VQFKUOQSJ21A208", BIC: "BSUIFRPP", RegistryNumber: "304187701"},
		{Key: "unicredit", LegalName: "UniCredit S.p.A.", TradingName: "UniCredit", Country: "IT", Address: "Piazza Gae Aulenti 3", City: "Milan", Postcode: "20154", LEI: "549300TRUWO2CD2G5692", BIC: "UNCRITMM", RegistryNumber: "00348170101"},
		{Key: "santander", LegalName: "Banco Santander S.A.", TradingName: "Santander", Country: "ES", Address: "Paseo de Pereda 9-12", City: "Santander", Postcode: "39004", LEI: "5493006QMFDDMYWIAM13", BIC: "BSCHESMM", RegistryNumber: "A39000013"},
		{Key: "bbva", LegalName: "Banco Bilbao Vizcaya Argentaria S.A.", TradingName: "BBVA", Country: "ES", Address: "Plaza de San Nicolás 4", City: "Bilbao", Postcode: "48005", LEI: "K8MS7FD7N5Z2WQ51AZ71", BIC: "BBVAESMM", RegistryNumber: "A48265169"},
		{Key: "intesa", LegalName: "Intesa Sanpaolo S.p.A.", TradingName: "Intesa Sanpaolo", Country: "IT", Address: "Piazza San Carlo 156", City: "Turin", Postcode: "10121", LEI: "2W8N8UU78PMDQKZENC08", BIC: "BCITITMM", RegistryNumber: "00799960158"},
		{Key: "rbi", LegalName: "Raiffeisen Bank International AG", TradingName: "RBI", Country: "AT", Address: "Am Stadtpark 9", City: "Vienna", Postcode: "1030", LEI: "9ZHRYM6F437SQJ6OUG95", BIC: "RZBAATWW", RegistryNumber: "FN122119m"},
		{Key: "erstegroup", LegalName: "Erste Group Bank AG", TradingName: "Erste Group", Country: "AT", Address: "Am Belvedere 1", City: "Vienna", Postcode: "1100", LEI: "PQOH26KWDF7CG10L6792", BIC: "GIBAATWG", RegistryNumber: "FN33209m"},
		{Key: "pkobp", LegalName: "Powszechna Kasa Oszczędności Bank Polski S.A.", TradingName: "PKO Bank Polski", Country: "PL", Address: "ul. Puławska 15", City: "Warsaw", Postcode: "02-515", LEI: "P4GTT6GF1G9XETU8RV91", BIC: "BPKOPLPW", RegistryNumber: "0000026438"},
		{Key: "swed-se", LegalName: "Swedbank AB (publ)", TradingName: "Swedbank Sweden", Country: "SE", Address: "Landsvägen 40", City: "Sundbyberg", Postcode: "172 63", LEI: "M312WZV08Y7LYUC71685", BIC: "SWEDSESS", RegistryNumber: "502017-7753"},
		{Key: "handels", LegalName: "Svenska Handelsbanken AB (publ)", TradingName: "Handelsbanken", Country: "SE", Address: "Kungsträdgårdsgatan 2", City: "Stockholm", Postcode: "106 70", LEI: "NHBDILHZTYCNBV5UYZ31", BIC: "HANDSESS", RegistryNumber: "502007-7862"},
		{Key: "op-fi", LegalName: "OP Corporate Bank plc", TradingName: "OP Corporate Bank", Country: "FI", Address: "Gebhardinaukio 1", City: "Helsinki", Postcode: "00510", LEI: "213800EWDN8S6Y9F6937", BIC: "OKOYFIHH", RegistryNumber: "01999297"},
		{Key: "anora", LegalName: "Baltic Cedar Trading UAB", TradingName: "Baltic Cedar", Country: "LT", Address: "Jogailos g. 9", City: "Vilnius", Postcode: "01116", RegistryNumber: "305112233"},
		{Key: "amber", LegalName: "Amber Port Logistics SIA", TradingName: "Amber Port", Country: "LV", Address: "Eksporta iela 6", City: "Riga", Postcode: "LV-1045", RegistryNumber: "40203322110"},
		{Key: "kalaranna", LegalName: "Kalaranna Holdings OÜ", TradingName: "Kalaranna Holdings", Country: "EE", Address: "Kalaranna 8", City: "Tallinn", Postcode: "10415", RegistryNumber: "14600221"},
		{Key: "saare", LegalName: "Saare Shipping AS", TradingName: "Saare Shipping", Country: "EE", Address: "Sadama 1", City: "Kuressaare", Postcode: "93813", RegistryNumber: "10988711", ParentKey: "kalaranna"},
		{Key: "vilnius-it", LegalName: "UAB Neris Systems", TradingName: "Neris Systems", Country: "LT", Address: "Upės g. 23", City: "Vilnius", Postcode: "08128", RegistryNumber: "302998877"},
		{Key: "kaunas-it", LegalName: "UAB Neris Systems Kaunas", TradingName: "Neris Kaunas", Country: "LT", Address: "K. Donelaičio g. 60", City: "Kaunas", Postcode: "44248", RegistryNumber: "303111222", ParentKey: "vilnius-it"},
		{Key: "helix", LegalName: "Helix Capital Partners LLP", TradingName: "Helix Capital", Country: "GB", Address: "1 Angel Court", City: "London", Postcode: "EC2R 7HJ", LEI: "549300HELIXCAPITAL04", RegistryNumber: "OC432198"},
		{Key: "pinegate", LegalName: "Pinegate Asset Management Ltd", TradingName: "Pinegate", Country: "GB", Address: "33 King William Street", City: "London", Postcode: "EC4R 9AT", RegistryNumber: "11887766"},
		{Key: "rheinwerk", LegalName: "Rheinwerk Industrie GmbH", TradingName: "Rheinwerk", Country: "DE", Address: "Kaiserstraße 50", City: "Düsseldorf", Postcode: "40479", RegistryNumber: "HRB98421"},
		{Key: "alpen", LegalName: "Alpen Werkstoffe AG", TradingName: "Alpen Werkstoffe", Country: "CH", Address: "Bahnhofplatz 1", City: "Bern", Postcode: "3011", RegistryNumber: "CHE114998221"},
		{Key: "lumi", LegalName: "Lumi Energy OÜ", TradingName: "Lumi Energy", Country: "EE", Address: "Maakri 19", City: "Tallinn", Postcode: "10145", RegistryNumber: "14777332"},
		{Key: "lumi-lv", LegalName: "SIA Lumi Energy Latvija", TradingName: "Lumi Energy LV", Country: "LV", Address: "Skanstes iela 50", City: "Riga", Postcode: "LV-1013", RegistryNumber: "40203455667", ParentKey: "lumi"},
		{Key: "orbis", LegalName: "Orbis Payments Limited", TradingName: "Orbis Payments", Country: "IE", Address: "2 Grand Canal Square", City: "Dublin", Postcode: "D02 A342", LEI: "549300ORBISPAYIE0005", BIC: "ORBSIE2D", RegistryNumber: "612345"},
		{Key: "northsea", LegalName: "North Sea Fuels AS", TradingName: "North Sea Fuels", Country: "NO", Address: "Dokkveien 1", City: "Oslo", Postcode: "0250", RegistryNumber: "912334455"},
		{Key: "fjord", LegalName: "Fjord Marine ASA", TradingName: "Fjord Marine", Country: "NO", Address: "Bergenhus 4", City: "Bergen", Postcode: "5003", RegistryNumber: "987665544"},
		{Key: "saimaa", LegalName: "Saimaa Timber Oy", TradingName: "Saimaa Timber", Country: "FI", Address: "Kauppakatu 10", City: "Lappeenranta", Postcode: "53100", RegistryNumber: "2345678-1"},
		{Key: "tokai", LegalName: "Tokai Trading Co., Ltd.", TradingName: "Tokai Trading", Country: "JP", Address: "1-1 Marunouchi", City: "Tokyo", Postcode: "100-0005", RegistryNumber: "0100-01-123456"},
		{Key: "maple", LegalName: "Maple Harbour Credit Union", TradingName: "Maple Harbour", Country: "CA", Address: "100 King Street West", City: "Toronto", Postcode: "M5X 1A9", RegistryNumber: "123456789"},
		{Key: "sydney-am", LegalName: "Harbour Bridge Asset Pty Ltd", TradingName: "Harbour Bridge Asset", Country: "AU", Address: "1 Macquarie Place", City: "Sydney", Postcode: "2000", RegistryNumber: "ACN 650 112 334"},
		{Key: "singtrade", LegalName: "Lion City Trade Pte. Ltd.", TradingName: "Lion City Trade", Country: "SG", Address: "1 Raffles Place", City: "Singapore", Postcode: "048616", RegistryNumber: "201912345A"},
		{Key: "near-nordtide", LegalName: "NordTide Markets AS", TradingName: "NordTide Markets", Country: "EE", Address: "Narva mnt 9", City: "Tallinn", Postcode: "10117", LEI: "549300NORDTIDEMKT002", RegistryNumber: "14857399"},
		{Key: "near-jpm", LegalName: "JPM Advisory Group LLC", TradingName: "JPM Advisory", Country: "US", Address: "200 Park Avenue", City: "New York", Postcode: "10166", RegistryNumber: "800555123"},
	}
}

// World is the generated dataset for one workspace.
type World struct {
	Seed    int64
	Sources []model.Source
	Rows    []model.Row
	Truth   []model.EvalTruth
}

// Generate builds sources, noisy rows and hidden ground truth. workspaceID is applied to every row.
func Generate(workspaceID string, seed int64) World {
	if seed == 0 {
		seed = DefaultSeed
	}
	rng := rand.New(rand.NewSource(seed))
	ents := catalog()
	sources := []model.Source{
		{ID: workspaceID + "-src-core", WorkspaceID: workspaceID, Slug: model.SrcCoreBanking, Name: "Core banking", Description: "Customer master from the core ledger"},
		{ID: workspaceID + "-src-pay", WorkspaceID: workspaceID, Slug: model.SrcPayments, Name: "Payments", Description: "SWIFT / correspondent counterparty feed"},
		{ID: workspaceID + "-src-kyc", WorkspaceID: workspaceID, Slug: model.SrcKYC, Name: "KYC onboarding", Description: "Legal name, LEI and registered address"},
		{ID: workspaceID + "-src-mkt", WorkspaceID: workspaceID, Slug: model.SrcMarkets, Name: "Markets book", Description: "Trading counterparties and child entities"},
	}
	srcBySlug := map[string]model.Source{}
	for _, s := range sources {
		srcBySlug[s.Slug] = s
	}

	parentName := map[string]string{}
	for _, e := range ents {
		parentName[e.Key] = e.LegalName
	}

	var rows []model.Row
	var truth []model.EvalTruth
	n := 0
	add := func(e entity, slug string, mutate func(*model.Row)) {
		n++
		src := srcBySlug[slug]
		parent := ""
		if e.ParentKey != "" {
			parent = parentName[e.ParentKey]
		}
		row := model.Row{
			ID:              fmt.Sprintf("%s-row-%04d", workspaceID, n), // ids are global primary keys in Postgres
			WorkspaceID:     workspaceID,
			SourceID:        src.ID,
			SourceSlug:      slug,
			LegalName:       e.LegalName,
			TradingName:     e.TradingName,
			Country:         e.Country,
			AddressLine:     e.Address,
			City:            e.City,
			Postcode:        e.Postcode,
			LEI:             e.LEI,
			BIC:             e.BIC,
			RegistryNumber:  e.RegistryNumber,
			RegistryCountry: e.Country,
			ParentName:      parent,
			Raw:             map[string]string{},
		}
		if mutate != nil {
			mutate(&row)
		}
		row.NormalizedName = normalize.Name(row.LegalName)
		if row.NormalizedName == "" {
			row.NormalizedName = normalize.Name(row.TradingName)
		}
		row.LegalForm = normalize.LegalForm(row.LegalName)
		row.Country = normalize.Country(row.Country)
		row.NormalizedAddr = normalize.Address(strings.TrimSpace(row.AddressLine + " " + row.City + " " + row.Postcode))
		row.LEI = normalize.Identifier(row.LEI)
		row.BIC = normalize.Identifier(row.BIC)
		row.RegistryNumber = normalize.Identifier(row.RegistryNumber)
		row.RegistryCountry = normalize.Country(row.RegistryCountry)
		rows = append(rows, row)
		truth = append(truth, model.EvalTruth{WorkspaceID: workspaceID, RowID: row.ID, ClusterKey: e.Key})
	}

	// Walkthrough clusters always appear in all four sources, with characteristic noise.
	walkthrough := map[string]bool{"jpm-bank": true, "jpm-sec": true, "swedbank": true, "nordtide": true, "near-nordtide": true}

	for _, e := range ents {
		// KYC: cleanest (legal name, LEI when present, registered address).
		add(e, model.SrcKYC, func(r *model.Row) {
			// Keep official values.
		})
		// Core banking: slightly messy name, tax/registry style id, sometimes no LEI.
		add(e, model.SrcCoreBanking, func(r *model.Row) {
			r.LegalName = messName(rng, e.LegalName, e.TradingName, 1)
			if rng.Float64() < 0.35 {
				r.LEI = ""
			}
			if rng.Float64() < 0.15 {
				r.Postcode = tweakPostcode(rng, r.Postcode)
			}
		})
		// Payments: BIC-heavy, shouty names, sometimes missing registry, slightly wrong street.
		if e.BIC != "" || walkthrough[e.Key] || rng.Float64() < 0.75 {
			add(e, model.SrcPayments, func(r *model.Row) {
				r.LegalName = messName(rng, e.LegalName, e.TradingName, 2)
				if rng.Float64() < 0.6 {
					r.LEI = ""
				}
				if rng.Float64() < 0.25 {
					r.RegistryNumber = ""
				}
				if rng.Float64() < 0.3 {
					r.AddressLine = tweakAddress(rng, r.AddressLine)
				}
			})
		}
		// Markets: child entities always; parents often as short trading names.
		if e.ParentKey != "" || walkthrough[e.Key] || rng.Float64() < 0.55 {
			add(e, model.SrcMarkets, func(r *model.Row) {
				r.LegalName = messName(rng, e.LegalName, e.TradingName, 3)
				if rng.Float64() < 0.4 {
					r.BIC = ""
				}
			})
		}
	}

	// A few extra noisy duplicates for large counterparties so the queue is not empty.
	for _, key := range []string{"jpm-bank", "swedbank", "db", "socgen", "helix", "metsa"} {
		var e entity
		for _, it := range ents {
			if it.Key == key {
				e = it
				break
			}
		}
		add(e, model.SrcPayments, func(r *model.Row) {
			r.LegalName = messName(rng, e.LegalName, e.TradingName, 2)
			r.LEI = ""
			r.AddressLine = tweakAddress(rng, r.AddressLine)
		})
	}

	return World{Seed: seed, Sources: sources, Rows: rows, Truth: truth}
}

func messName(rng *rand.Rand, legal, trading string, style int) string {
	switch style {
	case 1: // core: drop commas, maybe trading + form
		if rng.Float64() < 0.4 {
			return strings.ReplaceAll(legal, ",", "")
		}
		return legal
	case 2: // payments: shouty, stripped punctuation
		s := strings.ToUpper(legal)
		s = strings.NewReplacer(",", "", ".", "", "'", "").Replace(s)
		if rng.Float64() < 0.3 {
			s = strings.ToUpper(trading) + " " + trailingForm(legal)
		}
		return compactSpaces(s)
	default: // markets: trading name, or abbreviated first words
		if rng.Float64() < 0.5 {
			return trading
		}
		return abbreviate(legal)
	}
}

func trailingForm(legal string) string {
	form := normalize.LegalForm(legal)
	if form == "" {
		return ""
	}
	return form
}

func abbreviate(legal string) string {
	// "J.P. Morgan Securities plc" style already; also "JP Morgan Chase Bank N.A."
	s := strings.ReplaceAll(legal, "National Association", "N.A.")
	s = strings.ReplaceAll(s, "Public Limited Company", "PLC")
	return s
}

func tweakAddress(rng *rand.Rand, line string) string {
	if line == "" {
		return line
	}
	// Off-by-one street number or a missing suffix.
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return line
	}
	if d := []rune(parts[0]); len(d) > 0 && d[0] >= '1' && d[0] <= '9' && rng.Float64() < 0.6 {
		n := int(d[0] - '0')
		if n < 9 {
			parts[0] = fmt.Sprintf("%d%s", n+1, string(d[1:]))
		}
		return strings.Join(parts, " ")
	}
	return line
}

func tweakPostcode(rng *rand.Rand, pc string) string {
	if pc == "" {
		return pc
	}
	r := []rune(pc)
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] >= '0' && r[i] <= '8' {
			r[i] = r[i] + 1
			break
		}
	}
	return string(r)
}

func compactSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// HashSeed turns an arbitrary string into a stable int64 seed.
func HashSeed(s string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return int64(h.Sum64())
}
