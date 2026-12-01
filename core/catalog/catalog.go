// Package catalog is FastMDM's data catalogue, business glossary, semantic layer and
// quality rules. The concepts are ported from Predictive Labs' FastDataGov (Python):
// governed assets with owners, stewards, sensitivity and certification; field-level
// classification; lineage edges with evidence; glossary terms; and quality rules.
// Here they describe the bank counterparty master-data flow, and metrics are
// computed live from the signed-in user's workspace.
package catalog

import (
	"strings"
)

// Field is one column of an asset with its classification.
type Field struct {
	Name           string
	Type           string
	Description    string
	Classification string // identifier, confidential, internal, public, pii
	Term           string // glossary term key, when the field implements one
}

// Asset is a governed table or view.
type Asset struct {
	Key           string
	Name          string
	QualifiedName string
	Platform      string // Snowflake, Databricks, Redshift, Azure SQL, BigQuery, FastMDM
	Integration   string // integration key, or "" for FastMDM itself
	Kind          string // table, view, golden
	Layer         string // source, mdm, consumption
	Domain        string
	Description   string
	Owner         string
	Steward       string
	Sensitivity   string
	Certification string // certified, verified, draft
	Freshness     string
	SourceSlug    string // demo source this asset feeds, for live row counts
	Tags          []string
	Terms         []string
	Fields        []Field
}

// Edge is a lineage hop between two assets.
type Edge struct {
	From, To   string
	Operation  string
	Evidence   string // declared, sql_parse, runtime
	Confidence float64
	Detail     string
}

// Term is a business glossary entry.
type Term struct {
	Key        string
	Name       string
	Definition string
	Domain     string
	Owner      string
	Status     string // approved, draft
	Synonyms   []string
	Related    []string
}

// Metric is a semantic-layer measure. Expr is the reference SQL against the
// fastmdm schema; Value is computed by Compute for one workspace.
type Metric struct {
	Key         string
	Name        string
	Description string
	Unit        string // count, ratio
	Expr        string
	Entity      string
	Term        string
}

// Dimension is a semantic-layer attribute to slice metrics by.
type Dimension struct {
	Key, Name, Entity, Column, Description string
}

// Entity is a semantic-layer business object mapped to a table.
type Entity struct {
	Key, Name, Table, PrimaryKey, Description string
}

// Rule is a data quality rule over source rows.
type Rule struct {
	Key, Name, Field, Severity, Description string
}

var assets = []Asset{
	{Key: "snow_kyc_client", Name: "KYC client entity", QualifiedName: "PROD.KYC.CLIENT_ENTITY", Platform: "Snowflake", Integration: "snowflake",
		Kind: "table", Layer: "source", Domain: "Client onboarding", Description: "Onboarded legal entities with verified registered names and addresses from the KYC workflow.",
		Owner: "head.of.kyc@bank.example", Steward: "kyc.steward@bank.example", Sensitivity: "confidential", Certification: "certified", Freshness: "15 min", SourceSlug: "kyc",
		Tags: []string{"kyc", "golden-source:name", "pii"}, Terms: []string{"legal_entity", "lei", "registry_number"},
		Fields: []Field{
			{"CLIENT_ID", "NUMBER", "KYC case identifier", "identifier", ""},
			{"REGISTERED_NAME", "VARCHAR", "Name as on the company register", "confidential", "legal_entity"},
			{"LEI", "VARCHAR(20)", "ISO 17442 Legal Entity Identifier", "identifier", "lei"},
			{"REG_NO", "VARCHAR", "Company registry number", "identifier", "registry_number"},
			{"REGISTERED_ADDRESS", "VARCHAR", "Registered office address", "confidential", ""},
			{"COUNTRY", "CHAR(2)", "ISO 3166-1 alpha-2", "internal", ""},
		}},
	{Key: "dbx_core_cpty", Name: "Core banking counterparty", QualifiedName: "main.core_banking.counterparties", Platform: "Databricks", Integration: "databricks",
		Kind: "table", Layer: "source", Domain: "Lending", Description: "Customer and counterparty master from the core banking system, landed in Unity Catalog.",
		Owner: "core.platform@bank.example", Steward: "lending.steward@bank.example", Sensitivity: "confidential", Certification: "verified", Freshness: "1 h", SourceSlug: "core_banking",
		Tags: []string{"core-banking", "delta"}, Terms: []string{"counterparty", "bic"},
		Fields: []Field{
			{"cpty_id", "BIGINT", "Core banking counterparty id", "identifier", ""},
			{"cpty_name", "STRING", "Name as keyed by operations", "confidential", "counterparty"},
			{"bic", "STRING", "SWIFT BIC (8 or 11)", "identifier", "bic"},
			{"addr_line1", "STRING", "Address line", "confidential", ""},
			{"country_cd", "STRING", "Country", "internal", ""},
		}},
	{Key: "rs_payments_bene", Name: "Payment beneficiaries", QualifiedName: "payments.public.beneficiaries", Platform: "Redshift", Integration: "redshift",
		Kind: "table", Layer: "source", Domain: "Payments", Description: "Beneficiary names and BICs captured on SWIFT and SEPA payments. Free text, the messiest feed.",
		Owner: "payments.ops@bank.example", Steward: "payments.steward@bank.example", Sensitivity: "internal", Certification: "draft", Freshness: "5 min", SourceSlug: "payments",
		Tags: []string{"payments", "free-text"}, Terms: []string{"counterparty", "bic"},
		Fields: []Field{
			{"beneficiary_name", "VARCHAR(140)", "Name on the payment message", "confidential", "counterparty"},
			{"beneficiary_bic", "VARCHAR(11)", "Beneficiary bank BIC", "identifier", "bic"},
			{"country", "CHAR(2)", "Beneficiary country", "internal", ""},
		}},
	{Key: "az_markets_cpty", Name: "Markets counterparty", QualifiedName: "markets.dbo.Counterparty", Platform: "Azure SQL", Integration: "azuresql",
		Kind: "table", Layer: "source", Domain: "Markets", Description: "Trading counterparties from the treasury and markets book, including ISDA parents.",
		Owner: "markets.tech@bank.example", Steward: "markets.steward@bank.example", Sensitivity: "confidential", Certification: "verified", Freshness: "30 min", SourceSlug: "markets",
		Tags: []string{"markets", "isda"}, Terms: []string{"counterparty", "lei", "ultimate_parent"},
		Fields: []Field{
			{"CounterpartyId", "INT", "Markets id", "identifier", ""},
			{"ShortName", "NVARCHAR(80)", "Desk short name", "internal", "counterparty"},
			{"LEI", "CHAR(20)", "LEI", "identifier", "lei"},
			{"ParentName", "NVARCHAR(200)", "Ultimate parent as recorded by the desk", "internal", "ultimate_parent"},
		}},
	{Key: "bq_gleif", Name: "GLEIF LEI reference", QualifiedName: "ref-data.gleif.lei_records", Platform: "BigQuery", Integration: "bigquery",
		Kind: "table", Layer: "source", Domain: "Reference data", Description: "Golden copy of the GLEIF Level 1 and Level 2 files, used to validate LEIs and parent relationships.",
		Owner: "ref.data@bank.example", Steward: "ref.steward@bank.example", Sensitivity: "public", Certification: "certified", Freshness: "1 day",
		Tags: []string{"reference", "gleif", "public"}, Terms: []string{"lei", "ultimate_parent"},
		Fields: []Field{
			{"lei", "STRING", "LEI", "identifier", "lei"},
			{"legal_name", "STRING", "GLEIF legal name", "public", "legal_entity"},
			{"ultimate_parent_lei", "STRING", "Level 2 ultimate parent", "public", "ultimate_parent"},
		}},
	{Key: "mdm_source_rows", Name: "Source records", QualifiedName: "fastmdm.source_rows", Platform: "FastMDM",
		Kind: "table", Layer: "mdm", Domain: "Master data", Description: "Every ingested mention of a legal entity, normalised (name, legal form, address, identifiers).",
		Owner: "mdm.lead@bank.example", Steward: "mdm.steward@bank.example", Sensitivity: "confidential", Certification: "certified", Freshness: "live",
		Tags: []string{"mdm", "staging"}, Terms: []string{"source_record"},
		Fields: []Field{
			{"legal_name", "text", "Name as received", "confidential", "legal_entity"},
			{"normalized_name", "text", "Upper-cased, legal form stripped, transliterated", "internal", ""},
			{"lei", "text", "LEI", "identifier", "lei"},
			{"source_slug", "text", "Feeding system", "internal", ""},
		}},
	{Key: "mdm_candidates", Name: "Match candidates", QualifiedName: "fastmdm.candidates", Platform: "FastMDM",
		Kind: "table", Layer: "mdm", Domain: "Master data", Description: "Scored record pairs from blocking and fuzzy matching, with the rule, LLM or steward decision.",
		Owner: "mdm.lead@bank.example", Steward: "mdm.steward@bank.example", Sensitivity: "internal", Certification: "certified", Freshness: "live",
		Tags: []string{"mdm", "matching"}, Terms: []string{"match_candidate", "hard_negative"},
		Fields: []Field{
			{"score", "float", "Combined match score 0-1", "internal", ""},
			{"status", "text", "auto_merged, implied, queued, approved, rejected", "internal", ""},
			{"decided_by", "text", "rule, llm or steward", "internal", ""},
		}},
	{Key: "mdm_golden", Name: "Golden counterparty", QualifiedName: "fastmdm.golden_records", Platform: "FastMDM",
		Kind: "golden", Layer: "mdm", Domain: "Master data", Description: "One record per real-world legal entity, built by survivorship with lineage on every attribute.",
		Owner: "mdm.lead@bank.example", Steward: "mdm.steward@bank.example", Sensitivity: "confidential", Certification: "certified", Freshness: "live",
		Tags: []string{"mdm", "golden", "customer-360"}, Terms: []string{"golden_record", "survivorship", "legal_entity"},
		Fields: []Field{
			{"id", "uuid", "Stable golden id", "identifier", "golden_record"},
			{"legal_name", "text", "Surviving legal name (KYC first)", "confidential", "legal_entity"},
			{"lei", "text", "LEI from any source", "identifier", "lei"},
			{"bic", "text", "BIC", "identifier", "bic"},
			{"parent_golden_id", "uuid", "Link to the parent golden record", "internal", "ultimate_parent"},
			{"version", "int", "Bumped when an attribute changes", "internal", ""},
		}},
	{Key: "snow_risk_exposure", Name: "Exposure by ultimate parent", QualifiedName: "ANALYTICS.RISK.EXPOSURE_BY_PARENT", Platform: "Snowflake", Integration: "snowflake",
		Kind: "view", Layer: "consumption", Domain: "Credit risk", Description: "Large-exposure view that rolls limits and utilisation up to the golden ultimate parent.",
		Owner: "cro.office@bank.example", Steward: "risk.steward@bank.example", Sensitivity: "confidential", Certification: "certified", Freshness: "1 h",
		Tags: []string{"risk", "large-exposures", "corep"}, Terms: []string{"ultimate_parent", "golden_record"},
		Fields: []Field{
			{"golden_parent_id", "VARCHAR", "Golden ultimate parent", "identifier", "ultimate_parent"},
			{"exposure_eur", "NUMBER(18,2)", "Total exposure", "confidential", ""},
		}},
	{Key: "dbx_reg_reporting", Name: "Regulatory counterparty file", QualifiedName: "main.reporting.anacredit_counterparty", Platform: "Databricks", Integration: "databricks",
		Kind: "table", Layer: "consumption", Domain: "Regulatory reporting", Description: "AnaCredit-style counterparty reference file generated from golden records.",
		Owner: "reg.reporting@bank.example", Steward: "reg.steward@bank.example", Sensitivity: "confidential", Certification: "verified", Freshness: "1 day",
		Tags: []string{"regulatory", "anacredit"}, Terms: []string{"lei", "legal_entity"},
		Fields: []Field{
			{"counterparty_id", "STRING", "Golden id", "identifier", "golden_record"},
			{"lei", "STRING", "LEI", "identifier", "lei"},
		}},
}

var edges = []Edge{
	{"snow_kyc_client", "mdm_source_rows", "ingest", "runtime", 1, "Nightly extract + CDC; column map saved per file"},
	{"dbx_core_cpty", "mdm_source_rows", "ingest", "runtime", 1, "Delta share / JDBC pull"},
	{"rs_payments_bene", "mdm_source_rows", "ingest", "runtime", 1, "UNLOAD to S3, then load"},
	{"az_markets_cpty", "mdm_source_rows", "ingest", "runtime", 1, "Change tracking feed"},
	{"bq_gleif", "mdm_candidates", "enrich", "declared", 0.9, "LEI validation and Level 2 parents"},
	{"mdm_source_rows", "mdm_candidates", "match", "runtime", 1, "Blocking (Soundex+country, identifiers) and fuzzy scores"},
	{"mdm_candidates", "mdm_golden", "survivorship", "runtime", 1, "Union-find clusters; KYC > core banking > markets > payments"},
	{"mdm_golden", "snow_risk_exposure", "publish", "sql_parse", 0.95, "Write-back of golden ids and parent links"},
	{"mdm_golden", "dbx_reg_reporting", "publish", "declared", 0.9, "Daily export"},
}

var terms = []Term{
	{"legal_entity", "Legal entity", "A company, fund, bank or other body that can enter contracts and is registered in a jurisdiction. One legal entity has at most one LEI.", "Master data", "mdm.lead@bank.example", "approved", []string{"entity", "company"}, []string{"counterparty", "lei"}},
	{"counterparty", "Counterparty", "A legal entity on the other side of a bank relationship: a borrower, a trading counterparty, or a payment beneficiary. The same counterparty often appears in several systems under different names.", "Master data", "mdm.lead@bank.example", "approved", []string{"client", "customer"}, []string{"legal_entity"}},
	{"lei", "LEI", "Legal Entity Identifier (ISO 17442): 20 characters with two check digits (mod 97). Issued via GLEIF. Two different LEIs always mean two different legal entities.", "Reference data", "ref.data@bank.example", "approved", []string{"legal entity identifier"}, []string{"legal_entity", "hard_negative"}},
	{"bic", "BIC", "Business Identifier Code (ISO 9362, SWIFT code), 8 or 11 characters. Identifies a bank or branch, so it is weaker evidence than an LEI for a legal entity.", "Reference data", "ref.data@bank.example", "approved", []string{"swift code"}, []string{"lei"}},
	{"registry_number", "Company registry number", "The number assigned by the national company register (for example Estonian Äriregister or UK Companies House). Only comparable within the same country.", "Reference data", "ref.data@bank.example", "approved", []string{"company number", "reg no"}, nil},
	{"golden_record", "Golden record", "The single trusted record for one real-world legal entity, assembled from all matching source records by survivorship rules. Every attribute keeps lineage to the source row it came from.", "Master data", "mdm.lead@bank.example", "approved", []string{"master record", "best record"}, []string{"survivorship"}},
	{"survivorship", "Survivorship rule", "The rule that decides which source wins for each golden attribute. FastMDM: identifiers from any source; names and addresses KYC > core banking > markets > payments.", "Master data", "mdm.lead@bank.example", "approved", nil, []string{"golden_record"}},
	{"source_record", "Source record", "One mention of an entity as received from a system or file, before matching.", "Master data", "mdm.lead@bank.example", "approved", []string{"mention"}, nil},
	{"match_candidate", "Match candidate", "A pair of source records that blocking put side by side, with a score and a decision (auto-merged, implied, queued, approved, rejected).", "Master data", "mdm.lead@bank.example", "approved", []string{"pair"}, []string{"hard_negative"}},
	{"hard_negative", "Hard negative", "A pair that looks alike but must stay apart, such as a parent and its subsidiary or two entities with different LEIs.", "Master data", "mdm.lead@bank.example", "approved", nil, []string{"lei"}},
	{"ultimate_parent", "Ultimate parent", "The top legal entity in a corporate group, used to aggregate exposure for large-exposure limits.", "Credit risk", "cro.office@bank.example", "approved", []string{"group parent"}, []string{"golden_record"}},
	{"steward_task", "Steward task", "A borderline pair waiting for a person to approve, reject or split. Every decision is written to the audit trail.", "Master data", "mdm.lead@bank.example", "approved", []string{"review item"}, nil},
}

var entities = []Entity{
	{"golden_counterparty", "Golden counterparty", "fastmdm.golden_records", "id", "One row per real-world legal entity"},
	{"source_record", "Source record", "fastmdm.source_rows", "id", "One row per received mention"},
	{"match_candidate", "Match candidate", "fastmdm.candidates", "id", "One row per scored pair"},
	{"steward_task", "Steward task", "fastmdm.steward_tasks", "id", "One row per review item"},
}

var dimensions = []Dimension{
	{"country", "Country", "golden_counterparty", "country", "ISO 3166-1 alpha-2 of the surviving address"},
	{"source_system", "Source system", "source_record", "source_slug", "kyc, core_banking, markets, payments, upload"},
	{"legal_form", "Legal form", "source_record", "legal_form", "AS, OÜ, PLC, GmbH, S.A., N.A. ..."},
	{"decision", "Decision", "match_candidate", "status", "auto_merged, implied, queued, approved, rejected"},
	{"decided_by", "Decided by", "match_candidate", "decided_by", "rule, llm or steward"},
}

var metrics = []Metric{
	{"golden_records", "Golden records", "Distinct real-world legal entities after matching.", "count", "SELECT count(*) FROM fastmdm.golden_records WHERE workspace_id = :ws", "golden_counterparty", "golden_record"},
	{"source_rows", "Source records", "Mentions received from all sources and uploads.", "count", "SELECT count(*) FROM fastmdm.source_rows WHERE workspace_id = :ws", "source_record", "source_record"},
	{"duplicate_rate", "Duplicate rate", "Share of source records that were duplicates of another record: 1 - golden / source.", "ratio", "1 - golden_records / source_rows", "source_record", ""},
	{"avg_sources_per_golden", "Records per golden", "Average number of source records merged into each golden record.", "ratio", "source_rows / golden_records", "golden_counterparty", ""},
	{"auto_merge_rate", "Automation rate", "Share of decided candidate pairs that needed no person (rule, implied or LLM).", "ratio", "count(*) FILTER (WHERE decided_by IN ('rule','llm') AND status <> 'queued') / count(*) FROM fastmdm.candidates", "match_candidate", ""},
	{"steward_backlog", "Steward backlog", "Open review items.", "count", "SELECT count(*) FROM fastmdm.steward_tasks WHERE status = 'open'", "steward_task", "steward_task"},
	{"lei_coverage", "LEI coverage", "Share of golden records that carry an LEI.", "ratio", "count(*) FILTER (WHERE lei <> '') / count(*) FROM fastmdm.golden_records", "golden_counterparty", "lei"},
	{"parent_link_rate", "Parent links", "Golden records linked to a parent golden record.", "count", "count(*) FILTER (WHERE parent_golden_id <> '') FROM fastmdm.golden_records", "golden_counterparty", "ultimate_parent"},
	{"lei_valid_rate", "LEI validity", "Share of source LEIs that pass the ISO 17442 check digits.", "ratio", "quality rule lei_checksum", "source_record", "lei"},
	{"pair_precision", "Match precision", "Pairwise precision against hidden ground truth (demo only).", "ratio", "eval: TP / (TP + FP)", "match_candidate", ""},
	{"pair_recall", "Match recall", "Pairwise recall against hidden ground truth (demo only).", "ratio", "eval: TP / (TP + FN)", "match_candidate", ""},
}

var rules = []Rule{
	{"name_present", "Legal name present", "legal_name", "high", "Every source record needs a legal or trading name."},
	{"country_iso2", "Country is ISO alpha-2", "country", "medium", "Country must be two letters after normalisation."},
	{"lei_format", "LEI format", "lei", "high", "20 upper-case alphanumerics when present."},
	{"lei_checksum", "LEI check digits", "lei", "medium", "ISO 7064 mod 97-10 check digits must validate. Invented demo LEIs fail this on purpose."},
	{"bic_format", "BIC format", "bic", "medium", "8 or 11 characters: 4 bank, 2 country letters, 2 location, optional 3 branch."},
}

func Assets() []Asset         { return assets }
func Edges() []Edge           { return edges }
func Terms() []Term           { return terms }
func Metrics() []Metric       { return metrics }
func Dimensions() []Dimension { return dimensions }
func Entities() []Entity      { return entities }
func Rules() []Rule           { return rules }

// AssetByKey returns the asset with key k.
func AssetByKey(k string) (Asset, bool) {
	for _, a := range assets {
		if a.Key == k {
			return a, true
		}
	}
	return Asset{}, false
}

// TermByKey returns the glossary term with key k.
func TermByKey(k string) (Term, bool) {
	for _, t := range terms {
		if t.Key == k {
			return t, true
		}
	}
	return Term{}, false
}

// Hit is one search result across the catalogue.
type Hit struct {
	Kind  string // asset, term, metric, field
	Key   string
	Name  string
	Where string
	Text  string
	Score int
}

// Search finds assets, fields, glossary terms and metrics matching q (all words).
func Search(q string) []Hit {
	words := strings.Fields(strings.ToLower(q))
	match := func(blob string) int {
		blob = strings.ToLower(blob)
		if len(words) == 0 {
			return 1
		}
		n := 0
		for _, w := range words {
			if strings.Contains(blob, w) {
				n++
			}
		}
		if n < len(words) && n < 1 {
			return 0
		}
		return n
	}
	var out []Hit
	for _, a := range assets {
		blob := strings.Join(append(append([]string{a.Name, a.QualifiedName, a.Platform, a.Domain, a.Description, a.Layer}, a.Tags...), a.Terms...), " ")
		if s := match(blob); s > 0 {
			out = append(out, Hit{"asset", a.Key, a.Name, a.Platform + " · " + a.QualifiedName, a.Description, s + 1})
		}
		for _, f := range a.Fields {
			if s := match(f.Name + " " + f.Description + " " + f.Term + " " + f.Classification); s > 0 && len(words) > 0 {
				out = append(out, Hit{"field", a.Key + "." + f.Name, f.Name, a.QualifiedName, f.Description + " (" + f.Classification + ")", s})
			}
		}
	}
	for _, t := range terms {
		if s := match(t.Name + " " + t.Definition + " " + strings.Join(t.Synonyms, " ")); s > 0 {
			out = append(out, Hit{"term", t.Key, t.Name, "Glossary · " + t.Domain, t.Definition, s + 1})
		}
	}
	for _, m := range metrics {
		if s := match(m.Name + " " + m.Key + " " + m.Description); s > 0 {
			out = append(out, Hit{"metric", m.Key, m.Name, "Semantic layer · " + m.Entity, m.Description, s + 1})
		}
	}
	// Stable: higher score first, keep catalogue order otherwise.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Score > out[j-1].Score; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Upstream returns assets that feed key, and Downstream assets fed by key.
func Upstream(key string) []Edge {
	var out []Edge
	for _, e := range edges {
		if e.To == key {
			out = append(out, e)
		}
	}
	return out
}

func Downstream(key string) []Edge {
	var out []Edge
	for _, e := range edges {
		if e.From == key {
			out = append(out, e)
		}
	}
	return out
}
