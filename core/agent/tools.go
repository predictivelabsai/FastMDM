package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/catalog"
	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/integrations"
	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/match"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
)

// Output is what one tool call produced: text for the model and an optional canvas item.
type Output struct {
	Text     string
	Artifact *artifact.Artifact
	// Changed is set when the call changed workspace data (load, match, decide, upload).
	Changed bool
}

type toolSpec struct {
	name, desc, schema string
}

var specs = []toolSpec{
	{"workspace_status", "Counts for the current workspace: source rows, golden records, auto-merged pairs, open review items, precision/recall when ground truth exists, and whether LLM adjudication is on.", `{"type":"object","properties":{}}`},
	{"load_demo", "Load (or reload) the synthetic bank counterparty world into this workspace and run matching. Replaces any data already in the workspace.", `{"type":"object","properties":{"seed":{"type":"integer","description":"Optional random seed; omit for the standard demo."}}}`},
	{"run_matching", "Re-run blocking, scoring, survivorship and golden-record build for the workspace. Steward decisions are kept.", `{"type":"object","properties":{}}`},
	{"list_queue", "List open steward review items (borderline pairs). Shows a table on the canvas. Items are numbered from 1 in queue order; use the number or task_id with explain_match and decide.", `{"type":"object","properties":{"limit":{"type":"integer","description":"Max rows, default 15"}}}`},
	{"explain_match", "Explain one review item: side-by-side attributes, score breakdown and rule. Optionally ask the LLM for an opinion.", `{"type":"object","properties":{"task":{"type":"string","description":"Queue number (1 = first) or task_id"},"ask_llm":{"type":"boolean"}},"required":["task"]}`},
	{"decide", "Record a steward decision on a review item: approve (merge), reject (keep apart) or split. Only call when the user clearly asks for that decision.", `{"type":"object","properties":{"task":{"type":"string","description":"Queue number or task_id"},"action":{"type":"string","enum":["approve","reject","split"]}},"required":["task","action"]}`},
	{"search_records", "Search source records by name, LEI, BIC, registry number, country or city.", `{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"required":["query"]}`},
	{"list_golden", "List golden records, optionally filtered by a name, LEI or country.", `{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}}}`},
	{"golden_lineage", "Show a golden record with lineage for every attribute: which source row and survivorship rule produced it, plus the member source records.", `{"type":"object","properties":{"golden":{"type":"string","description":"Golden id or (part of) the entity name"}},"required":["golden"]}`},
	{"eval_report", "Precision, recall and F1 of matching against hidden ground truth (demo data only).", `{"type":"object","properties":{}}`},
	{"source_breakdown", "Source records and golden coverage per source system (KYC, core banking, markets, payments, uploads).", `{"type":"object","properties":{}}`},
	{"catalogue_search", "Search the data catalogue, business glossary and semantic layer (assets, fields, terms, metrics).", `{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`},
	{"semantic_metrics", "Compute every semantic-layer metric (duplicate rate, automation rate, LEI coverage, backlog, precision...) for this workspace.", `{"type":"object","properties":{}}`},
	{"data_quality", "Run data-quality rules (name present, ISO country, LEI format and check digits, BIC format) over source records.", `{"type":"object","properties":{}}`},
	{"list_integrations", "List warehouse connectors (Databricks, Snowflake, Redshift, Azure SQL, BigQuery) and their status.", `{"type":"object","properties":{}}`},
	{"audit_log", "Recent audit trail entries for the workspace.", `{"type":"object","properties":{"limit":{"type":"integer"}}}`},
}

// Tools returns the OpenAI-compatible tool definitions.
func Tools() []llm.Tool {
	out := make([]llm.Tool, 0, len(specs))
	for _, s := range specs {
		out = append(out, llm.Tool{Type: "function", Function: llm.FunctionDef{Name: s.name, Description: s.desc, Parameters: json.RawMessage(s.schema)}})
	}
	return out
}

type args map[string]any

func (a args) str(k string) string {
	switch v := a[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	}
	return ""
}

func (a args) num(k string, def int) int {
	switch v := a[k].(type) {
	case float64:
		return int(v)
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func (a args) flag(k string) bool {
	b, _ := a[k].(bool)
	return b
}

// Call runs one tool for the conversation's workspace.
func (ag *Agent) Call(ctx context.Context, c *Conversation, name string, raw string) (Output, error) {
	var a args
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			return Output{}, fmt.Errorf("bad arguments: %v", err)
		}
	}
	if a == nil {
		a = args{}
	}
	ws := c.WorkspaceID
	needData := func() error {
		rows, err := ag.Store.ListRows(ctx, ws)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("this workspace has no data yet; load the demo or upload a file first")
		}
		return nil
	}
	put := func(art *artifact.Artifact) *artifact.Artifact {
		art.Owner = ws
		return ag.Artifacts.Put(art, ag.NewID)
	}
	switch name {
	case "workspace_status":
		return ag.status(ctx, ws)
	case "load_demo":
		seed := int64(a.num("seed", 0))
		_, st, err := ag.Svc.ResetDemo(ctx, ws, c.Owner, seed)
		if err != nil {
			return Output{}, err
		}
		rows, _ := ag.Store.ListRows(ctx, ws)
		counts := catalog.LiveCounts(rows)
		art := &artifact.Artifact{Kind: "chart", Title: "Demo loaded", Subtitle: fmt.Sprintf("%d source records from four bank systems", st.Rows)}
		for _, slug := range []string{model.SrcKYC, model.SrcCoreBanking, model.SrcMarkets, model.SrcPayments} {
			art.Bars = append(art.Bars, artifact.Bar{Label: sourceLabel(slug), Value: float64(counts[slug]), Text: strconv.Itoa(counts[slug])})
		}
		art.Columns = []string{"metric", "value"}
		art.Rows = [][]string{{"source records", itoa(st.Rows)}, {"golden records", itoa(st.Goldens)}, {"auto-merged pairs", itoa(st.AutoMerged)}, {"implied pairs", itoa(st.Implied)}, {"kept apart (different LEI)", itoa(st.RuleRejected)}, {"LLM-judged pairs", itoa(st.LLMJudged)}, {"open review items", itoa(st.Queued)}}
		put(art)
		return Output{Text: statsText(st), Artifact: art, Changed: true}, nil
	case "run_matching":
		if err := needData(); err != nil {
			return Output{}, err
		}
		st, err := ag.Svc.MatchWorkspace(ctx, ws)
		if err != nil {
			return Output{}, err
		}
		return Output{Text: statsText(st), Changed: true}, nil
	case "list_queue":
		if err := needData(); err != nil {
			return Output{}, err
		}
		items, err := ag.queue(ctx, ws)
		if err != nil {
			return Output{}, err
		}
		limit := clamp(a.num("limit", 15), 1, 100)
		art := &artifact.Artifact{Kind: "table", Title: "Review queue", Subtitle: fmt.Sprintf("%d open items, likely matches first", len(items)),
			Columns: []string{"#", "left", "left source", "right", "right source", "score", "signal", "task_id"}}
		var b strings.Builder
		fmt.Fprintf(&b, "%d open review items.\n", len(items))
		for i, it := range items {
			if i >= limit {
				break
			}
			sig := signal(it.F)
			art.Rows = append(art.Rows, []string{itoa(i + 1), it.L.LegalName, sourceLabel(it.L.SourceSlug), it.R.LegalName, sourceLabel(it.R.SourceSlug), fmt.Sprintf("%.3f", it.C.Score), sig, it.T.ID})
			art.Links = append(art.Links, "/queue/"+it.T.ID)
			fmt.Fprintf(&b, "#%d task_id=%s | %s (%s) vs %s (%s) | score %.3f | %s\n", i+1, it.T.ID, it.L.LegalName, it.L.SourceSlug, it.R.LegalName, it.R.SourceSlug, it.C.Score, sig)
		}
		if len(items) == 0 {
			art.Note = "The queue is empty."
		}
		put(art)
		return Output{Text: b.String(), Artifact: art}, nil
	case "explain_match":
		if err := needData(); err != nil {
			return Output{}, err
		}
		it, err := ag.resolveTask(ctx, ws, a.str("task"))
		if err != nil {
			return Output{}, err
		}
		art := compareArtifact(it)
		text := fmt.Sprintf("Pair: %s [%s] vs %s [%s]. Score %.3f (name JW %.2f, tokens %.2f, address %.2f, country %.0f, legal form same %.0f, identifier %.2f, conflict %v). Rule: %s. Explanation: %s",
			it.L.LegalName, it.L.SourceSlug, it.R.LegalName, it.R.SourceSlug, it.C.Score, it.F.NameJW, it.F.TokenJaccard, it.F.AddressJW, it.F.CountryAgree, it.F.LegalFormSame, it.F.Identifier, it.F.Conflict, it.C.Rule, it.C.Explanation)
		text += "\nRecommendation: " + Recommend(it)
		art.Rows = append(art.Rows, []string{"recommendation", strings.ReplaceAll(Recommend(it), "**", ""), ""})
		if a.flag("ask_llm") {
			if ag.LLM != nil && ag.LLM.Enabled() {
				v, err := ag.LLM.Adjudicate(ctx, pairOf(it.L), pairOf(it.R))
				if err == nil {
					text += fmt.Sprintf("\nLLM opinion: %s — %s", v.Decision, v.Reason)
					art.Rows = append(art.Rows, []string{"LLM opinion", v.Decision, v.Reason})
				} else {
					text += "\nLLM opinion unavailable."
				}
			} else {
				text += "\nLLM adjudication is not configured."
			}
		}
		put(art)
		return Output{Text: text, Artifact: art}, nil
	case "decide":
		if err := needData(); err != nil {
			return Output{}, err
		}
		action := strings.ToLower(a.str("action"))
		if action != "approve" && action != "reject" && action != "split" {
			return Output{}, fmt.Errorf("action must be approve, reject or split")
		}
		it, err := ag.resolveTask(ctx, ws, a.str("task"))
		if err != nil {
			return Output{}, err
		}
		if err := ag.Svc.Decide(ctx, ws, it.T.ID, action, "steward:"+c.Owner); err != nil {
			return Output{}, err
		}
		open, _ := ag.Store.ListTasks(ctx, ws, "open")
		goldens, _ := ag.Store.ListGoldens(ctx, ws)
		rep, _ := eval.Run(ctx, ag.Store, ws)
		txt := fmt.Sprintf("Recorded %s on %s vs %s. Open review items: %d. Golden records: %d.", action, it.L.LegalName, it.R.LegalName, len(open), len(goldens))
		if rep.Available {
			txt += fmt.Sprintf(" Precision %.1f%%, recall %.1f%%.", rep.PairPrecision*100, rep.PairRecall*100)
		}
		return Output{Text: txt, Changed: true}, nil
	case "search_records":
		if err := needData(); err != nil {
			return Output{}, err
		}
		q := strings.ToLower(a.str("query"))
		rows, _ := ag.Store.ListRows(ctx, ws)
		limit := clamp(a.num("limit", 25), 1, 200)
		art := &artifact.Artifact{Kind: "table", Title: "Source records", Subtitle: "Search: " + a.str("query"), Columns: []string{"legal name", "source", "country", "city", "LEI", "BIC", "registry"}}
		var b strings.Builder
		n := 0
		for _, r := range rows {
			blob := strings.ToLower(strings.Join([]string{r.LegalName, r.TradingName, r.LEI, r.BIC, r.RegistryNumber, r.Country, r.City, r.NormalizedName}, " "))
			if q != "" && !allWords(blob, q) {
				continue
			}
			n++
			if n <= limit {
				art.Rows = append(art.Rows, []string{r.LegalName, sourceLabel(r.SourceSlug), r.Country, r.City, r.LEI, r.BIC, r.RegistryNumber})
				art.Links = append(art.Links, "/records/"+r.ID)
				if n <= 12 {
					fmt.Fprintf(&b, "- %s [%s] %s LEI=%s\n", r.LegalName, r.SourceSlug, r.Country, r.LEI)
				}
			}
		}
		art.Subtitle = fmt.Sprintf("%d matches for “%s”", n, a.str("query"))
		put(art)
		return Output{Text: fmt.Sprintf("%d matching source records.\n%s", n, b.String()), Artifact: art}, nil
	case "list_golden":
		if err := needData(); err != nil {
			return Output{}, err
		}
		goldens, _ := ag.Store.ListGoldens(ctx, ws)
		clusters, _ := ag.Store.ListClusters(ctx, ws)
		size := map[string]int{}
		for _, cl := range clusters {
			size[cl.ID] = len(cl.MemberIDs)
		}
		sort.SliceStable(goldens, func(i, j int) bool { return size[goldens[i].ClusterID] > size[goldens[j].ClusterID] })
		q := strings.ToLower(a.str("query"))
		limit := clamp(a.num("limit", 25), 1, 500)
		art := &artifact.Artifact{Kind: "table", Title: "Golden records", Columns: []string{"legal name", "country", "LEI", "BIC", "records merged", "version", "parent", "golden_id"}}
		var b strings.Builder
		n := 0
		for _, g := range goldens {
			blob := strings.ToLower(g.LegalName + " " + g.TradingName + " " + g.LEI + " " + g.Country + " " + g.BIC)
			if q != "" && !allWords(blob, q) {
				continue
			}
			n++
			if n <= limit {
				art.Rows = append(art.Rows, []string{g.LegalName, g.Country, g.LEI, g.BIC, itoa(size[g.ClusterID]), itoa(g.Version), g.ParentName, g.ID})
				art.Links = append(art.Links, "/golden/"+g.ID)
				if n <= 12 {
					fmt.Fprintf(&b, "- %s (%s) merged=%d id=%s\n", g.LegalName, g.Country, size[g.ClusterID], g.ID)
				}
			}
		}
		art.Subtitle = fmt.Sprintf("%d golden records", n)
		put(art)
		return Output{Text: fmt.Sprintf("%d golden records.\n%s", n, b.String()), Artifact: art}, nil
	case "golden_lineage":
		if err := needData(); err != nil {
			return Output{}, err
		}
		return ag.lineage(ctx, ws, a.str("golden"), put)
	case "eval_report":
		if err := needData(); err != nil {
			return Output{}, err
		}
		rep, err := eval.Run(ctx, ag.Store, ws)
		if err != nil {
			return Output{}, err
		}
		if !rep.Available {
			return Output{Text: rep.Note}, nil
		}
		art := &artifact.Artifact{Kind: "chart", Title: "Matching quality", Subtitle: "Pairwise, against hidden ground truth",
			Bars: []artifact.Bar{
				{Label: "Precision", Value: rep.PairPrecision, Text: pct(rep.PairPrecision)},
				{Label: "Recall", Value: rep.PairRecall, Text: pct(rep.PairRecall)},
				{Label: "F1", Value: rep.PairF1, Text: pct(rep.PairF1)},
			},
			Columns: []string{"measure", "value"},
			Rows: [][]string{{"source rows", itoa(rep.Rows)}, {"true entities", itoa(rep.TruthClusters)}, {"predicted golden records", itoa(rep.PredClusters)},
				{"true pairs", itoa(rep.TruePairs)}, {"predicted pairs", itoa(rep.PredictedPairs)}, {"true positives", itoa(rep.TruePositives)},
				{"false positives", itoa(rep.FalsePositives)}, {"false negatives", itoa(rep.FalseNegatives)}}}
		put(art)
		return Output{Text: fmt.Sprintf("Precision %s, recall %s, F1 %s. TP=%d FP=%d FN=%d; %d true entities vs %d golden records.", pct(rep.PairPrecision), pct(rep.PairRecall), pct(rep.PairF1), rep.TruePositives, rep.FalsePositives, rep.FalseNegatives, rep.TruthClusters, rep.PredClusters), Artifact: art}, nil
	case "source_breakdown":
		if err := needData(); err != nil {
			return Output{}, err
		}
		rows, _ := ag.Store.ListRows(ctx, ws)
		counts := catalog.LiveCounts(rows)
		art := &artifact.Artifact{Kind: "chart", Title: "Records by source", Columns: []string{"source", "records"}}
		var b strings.Builder
		for _, slug := range []string{model.SrcKYC, model.SrcCoreBanking, model.SrcMarkets, model.SrcPayments, model.SrcUpload} {
			if counts[slug] == 0 {
				continue
			}
			art.Bars = append(art.Bars, artifact.Bar{Label: sourceLabel(slug), Value: float64(counts[slug]), Text: itoa(counts[slug])})
			art.Rows = append(art.Rows, []string{sourceLabel(slug), itoa(counts[slug])})
			fmt.Fprintf(&b, "%s: %d\n", sourceLabel(slug), counts[slug])
		}
		put(art)
		return Output{Text: b.String(), Artifact: art}, nil
	case "catalogue_search":
		hits := catalog.Search(a.str("query"))
		art := &artifact.Artifact{Kind: "table", Title: "Catalogue search", Subtitle: "“" + a.str("query") + "”", Columns: []string{"type", "name", "where", "description"}}
		var b strings.Builder
		for i, h := range hits {
			if i >= 30 {
				break
			}
			art.Rows = append(art.Rows, []string{h.Kind, h.Name, h.Where, h.Text})
			link := ""
			switch h.Kind {
			case "asset":
				link = "/catalogue/" + h.Key
			case "term":
				link = "/catalogue?tab=glossary#" + h.Key
			case "metric":
				link = "/catalogue?tab=semantic#" + h.Key
			}
			art.Links = append(art.Links, link)
			if i < 10 {
				fmt.Fprintf(&b, "- [%s] %s — %s: %s\n", h.Kind, h.Name, h.Where, h.Text)
			}
		}
		put(art)
		return Output{Text: fmt.Sprintf("%d catalogue hits.\n%s", len(hits), b.String()), Artifact: art}, nil
	case "semantic_metrics":
		vals, err := catalog.Compute(ctx, ag.Store, ws)
		if err != nil {
			return Output{}, err
		}
		art := &artifact.Artifact{Kind: "table", Title: "Semantic layer metrics", Subtitle: "Computed live for this workspace", Columns: []string{"metric", "value", "definition", "expression"}}
		var b strings.Builder
		for _, v := range vals {
			txt := FormatMetric(v)
			art.Rows = append(art.Rows, []string{v.Metric.Name, txt, v.Metric.Description, v.Metric.Expr})
			art.Links = append(art.Links, "/catalogue?tab=semantic#"+v.Metric.Key)
			fmt.Fprintf(&b, "%s (%s) = %s\n", v.Metric.Name, v.Metric.Key, txt)
		}
		put(art)
		return Output{Text: b.String(), Artifact: art}, nil
	case "data_quality":
		rows, err := ag.Store.ListRows(ctx, ws)
		if err != nil {
			return Output{}, err
		}
		res := catalog.RunQuality(rows)
		art := &artifact.Artifact{Kind: "chart", Title: "Data quality", Subtitle: fmt.Sprintf("%d source records checked", len(rows)), Columns: []string{"rule", "field", "severity", "checked", "passed", "pass rate", "examples of failures"}}
		var b strings.Builder
		for _, r := range res {
			art.Bars = append(art.Bars, artifact.Bar{Label: r.Rule.Name, Value: r.Rate(), Text: pct(r.Rate())})
			art.Rows = append(art.Rows, []string{r.Rule.Name, r.Rule.Field, r.Rule.Severity, itoa(r.Checked), itoa(r.Passed), pct(r.Rate()), strings.Join(r.Failures, "; ")})
			fmt.Fprintf(&b, "%s: %s of %d pass. %s\n", r.Rule.Name, pct(r.Rate()), r.Checked, r.Rule.Description)
		}
		put(art)
		return Output{Text: b.String(), Artifact: art}, nil
	case "list_integrations":
		art := &artifact.Artifact{Kind: "table", Title: "Integrations", Subtitle: "Preview connectors (stubs in 0.2)", Columns: []string{"connector", "status", "reads", "writes back", "auth"}}
		var b strings.Builder
		for _, it := range integrations.All() {
			art.Rows = append(art.Rows, []string{it.Name, it.Status, it.Reads, it.Writes, it.Auth})
			art.Links = append(art.Links, "/integrations/"+it.Key)
			fmt.Fprintf(&b, "- %s (%s): %s\n", it.Name, it.Status, it.Summary)
		}
		put(art)
		return Output{Text: b.String() + "All connectors are stubs in this version: setup steps and config are documented on each page, no live connection is made.", Artifact: art}, nil
	case "audit_log":
		evs, err := ag.Store.ListAudit(ctx, ws, clamp(a.num("limit", 30), 1, 200))
		if err != nil {
			return Output{}, err
		}
		art := &artifact.Artifact{Kind: "table", Title: "Audit trail", Columns: []string{"time (UTC)", "actor", "action", "detail"}}
		var b strings.Builder
		for i, e := range evs {
			art.Rows = append(art.Rows, []string{e.At.UTC().Format("2006-01-02 15:04:05"), e.Actor, e.Action, e.Detail})
			if i < 10 {
				fmt.Fprintf(&b, "- %s %s %s\n", e.Actor, e.Action, e.Detail)
			}
		}
		put(art)
		return Output{Text: b.String(), Artifact: art}, nil
	}
	return Output{}, fmt.Errorf("unknown tool %q", name)
}

func (ag *Agent) status(ctx context.Context, ws string) (Output, error) {
	rows, err := ag.Store.ListRows(ctx, ws)
	if err != nil {
		return Output{}, err
	}
	if len(rows) == 0 {
		return Output{Text: "The workspace is empty. Nothing has been loaded yet. LLM adjudication: " + onOff(ag.LLM != nil && ag.LLM.Enabled()) + "."}, nil
	}
	goldens, _ := ag.Store.ListGoldens(ctx, ws)
	cands, _ := ag.Store.ListCandidates(ctx, ws)
	open, _ := ag.Store.ListTasks(ctx, ws, "open")
	by := map[string]int{}
	for _, c := range cands {
		k := strings.ReplaceAll(c.Status, "_", "-")
		if c.DecidedBy != "" {
			k += " by " + c.DecidedBy
		}
		by[k]++
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s %d", k, by[k])
	}
	rep, _ := eval.Run(ctx, ag.Store, ws)
	txt := fmt.Sprintf("Source records %d, golden records %d, candidate pairs %d, open review items %d. Pair decisions: %s. LLM adjudication: %s.", len(rows), len(goldens), len(cands), len(open), strings.Join(parts, ", "), onOff(ag.LLM != nil && ag.LLM.Enabled()))
	if rep.Available {
		txt += fmt.Sprintf(" Precision %s, recall %s.", pct(rep.PairPrecision), pct(rep.PairRecall))
	}
	return Output{Text: txt}, nil
}

// QueueItem is an open review item with its rows and features.
type QueueItem struct {
	T model.StewardTask
	C model.Candidate
	L model.Row
	R model.Row
	F match.Features
}

func (ag *Agent) queue(ctx context.Context, ws string) ([]QueueItem, error) {
	tasks, err := ag.Store.ListTasks(ctx, ws, "open")
	if err != nil {
		return nil, err
	}
	var out []QueueItem
	for _, t := range tasks {
		c, err := ag.Store.GetCandidate(ctx, ws, t.CandidateID)
		if err != nil {
			continue
		}
		l, e1 := ag.Store.GetRow(ctx, ws, t.LeftID)
		r, e2 := ag.Store.GetRow(ctx, ws, t.RightID)
		if e1 != nil || e2 != nil {
			continue
		}
		var f match.Features
		_ = json.Unmarshal([]byte(c.FeaturesJSON), &f)
		out = append(out, QueueItem{T: t, C: c, L: l, R: r, F: f})
	}
	return out, nil
}

func (ag *Agent) resolveTask(ctx context.Context, ws, ref string) (QueueItem, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "#")
	items, err := ag.queue(ctx, ws)
	if err != nil {
		return QueueItem{}, err
	}
	if n, err := strconv.Atoi(ref); err == nil {
		if n >= 1 && n <= len(items) {
			return items[n-1], nil
		}
		return QueueItem{}, fmt.Errorf("there is no queue item #%d (the queue has %d open items)", n, len(items))
	}
	for _, it := range items {
		if it.T.ID == ref || strings.HasPrefix(it.T.ID, ref) && len(ref) >= 6 {
			return it, nil
		}
	}
	if len(items) == 0 {
		return QueueItem{}, fmt.Errorf("the review queue is empty")
	}
	return QueueItem{}, fmt.Errorf("no open review item %q; use a queue number like 1", ref)
}

func compareArtifact(it QueueItem) *artifact.Artifact {
	art := &artifact.Artifact{Kind: "compare", Title: "Match explanation", Subtitle: fmt.Sprintf("Score %.3f · %s", it.C.Score, signal(it.F)),
		Columns: []string{"attribute", sourceLabel(it.L.SourceSlug), sourceLabel(it.R.SourceSlug)}}
	add := func(k, l, r string) {
		if l == "" && r == "" {
			return
		}
		art.Rows = append(art.Rows, []string{k, l, r})
	}
	add("legal name", it.L.LegalName, it.R.LegalName)
	add("trading name", it.L.TradingName, it.R.TradingName)
	add("normalised name", it.L.NormalizedName, it.R.NormalizedName)
	add("legal form", it.L.LegalForm, it.R.LegalForm)
	add("country", it.L.Country, it.R.Country)
	add("address", strings.TrimSpace(it.L.AddressLine+", "+it.L.City+" "+it.L.Postcode), strings.TrimSpace(it.R.AddressLine+", "+it.R.City+" "+it.R.Postcode))
	add("LEI", it.L.LEI, it.R.LEI)
	add("BIC", it.L.BIC, it.R.BIC)
	add("registry", it.L.RegistryNumber, it.R.RegistryNumber)
	add("parent", it.L.ParentName, it.R.ParentName)
	art.Bars = []artifact.Bar{
		{Label: "Name (Jaro-Winkler)", Value: it.F.NameJW, Text: fmt.Sprintf("%.2f", it.F.NameJW)},
		{Label: "Name tokens", Value: it.F.TokenJaccard, Text: fmt.Sprintf("%.2f", it.F.TokenJaccard)},
		{Label: "Address", Value: it.F.AddressJW, Text: fmt.Sprintf("%.2f", it.F.AddressJW)},
		{Label: "Country", Value: it.F.CountryAgree, Text: fmt.Sprintf("%.0f", it.F.CountryAgree)},
		{Label: "Identifier", Value: it.F.Identifier, Text: fmt.Sprintf("%.2f", it.F.Identifier)},
		{Label: "Combined", Value: it.C.Score, Text: fmt.Sprintf("%.3f", it.C.Score)},
	}
	art.Note = it.C.Explanation
	return art
}

func (ag *Agent) lineage(ctx context.Context, ws, ref string, put func(*artifact.Artifact) *artifact.Artifact) (Output, error) {
	goldens, err := ag.Store.ListGoldens(ctx, ws)
	if err != nil {
		return Output{}, err
	}
	var g *model.Golden
	ref = strings.TrimSpace(ref)
	low := strings.ToLower(ref)
	for i := range goldens {
		if goldens[i].ID == ref {
			g = &goldens[i]
			break
		}
	}
	if g == nil && low != "" {
		best := 0.0
		for i := range goldens {
			name := strings.ToLower(goldens[i].LegalName + " " + goldens[i].TradingName)
			s := 0.0
			if strings.Contains(name, low) {
				s = 2 - float64(len(name))/1000
			} else if allWords(name, low) {
				s = 1.5
			} else {
				s = match.JaroWinkler(strings.ToUpper(low), strings.ToUpper(goldens[i].LegalName))
			}
			if s > best {
				best, g = s, &goldens[i]
			}
		}
		if best < 0.8 {
			g = nil
		}
	}
	if g == nil {
		return Output{}, fmt.Errorf("no golden record matches %q", ref)
	}
	attrs, _ := ag.Store.ListGoldenAttrs(ctx, g.ID)
	clusters, _ := ag.Store.ListClusters(ctx, ws)
	var members []model.Row
	for _, cl := range clusters {
		if cl.ID == g.ClusterID {
			for _, id := range cl.MemberIDs {
				if r, err := ag.Store.GetRow(ctx, ws, id); err == nil {
					members = append(members, r)
				}
			}
		}
	}
	rowName := map[string]model.Row{}
	for _, m := range members {
		rowName[m.ID] = m
	}
	art := &artifact.Artifact{Kind: "lineage", Title: g.LegalName, Subtitle: fmt.Sprintf("Golden record v%d · %d source records · %s", g.Version, len(members), g.ID),
		Columns: []string{"attribute", "golden value", "from source", "survivorship rule", "source record as received"}}
	flow := &artifact.Flow{Target: artifact.FlowNode{Title: g.LegalName, Sub: "golden v" + itoa(g.Version), Kind: "golden"}}
	seen := map[string]bool{}
	for _, m := range members {
		key := m.SourceSlug + "|" + m.LegalName
		if seen[key] {
			continue
		}
		seen[key] = true
		flow.Sources = append(flow.Sources, artifact.FlowNode{Title: m.LegalName, Sub: sourceLabel(m.SourceSlug), Kind: m.SourceSlug})
	}
	art.Flow = flow
	var b strings.Builder
	fmt.Fprintf(&b, "Golden %s (id %s, version %d) merges %d source records.\n", g.LegalName, g.ID, g.Version, len(members))
	for _, at := range attrs {
		src := rowName[at.SourceRowID]
		art.Rows = append(art.Rows, []string{at.Name, at.Value, sourceLabel(at.SourceSlug), at.Rule, src.LegalName})
		art.Links = append(art.Links, "/records/"+at.SourceRowID)
		fmt.Fprintf(&b, "- %s = %s from %s via %s\n", at.Name, at.Value, at.SourceSlug, at.Rule)
	}
	b.WriteString("Members:\n")
	for _, m := range members {
		fmt.Fprintf(&b, "- %s [%s]\n", m.LegalName, m.SourceSlug)
	}
	put(art)
	return Output{Text: b.String(), Artifact: art}, nil
}

func statsText(st pipeline.Stats) string {
	s := fmt.Sprintf("Rows %d, candidate pairs %d, auto-merged %d, implied %d, kept apart by different LEIs %d, LLM-judged %d, open review items %d, golden records %d.",
		st.Rows, st.Candidates, st.AutoMerged, st.Implied, st.RuleRejected, st.LLMJudged, st.Queued, st.Goldens)
	if st.LLMError != "" {
		s += " LLM errors occurred; affected pairs went to the queue."
	}
	return s
}

func signal(f match.Features) string {
	switch {
	case f.Conflict:
		return "identifier conflict"
	case f.Identifier > 0:
		return "shared identifier"
	default:
		return "fuzzy name"
	}
}

func pairOf(r model.Row) llm.Pair {
	return llm.Pair{LegalName: r.LegalName, TradingName: r.TradingName, Country: r.Country, Address: r.AddressLine, City: r.City, Postcode: r.Postcode,
		LEI: r.LEI, BIC: r.BIC, Registry: r.RegistryNumber, ParentName: r.ParentName, Source: r.SourceSlug}
}

// FormatMetric renders a metric value for display.
func FormatMetric(v catalog.Value) string {
	if v.Note != "" {
		return "n/a (" + v.Note + ")"
	}
	if v.Metric.Unit == "ratio" {
		if v.Metric.Key == "avg_sources_per_golden" {
			return fmt.Sprintf("%.2f", v.Value)
		}
		return pct(v.Value)
	}
	return strconv.Itoa(int(v.Value + 0.5))
}

func sourceLabel(slug string) string {
	switch slug {
	case model.SrcCoreBanking:
		return "Core banking"
	case model.SrcPayments:
		return "Payments"
	case model.SrcKYC:
		return "KYC"
	case model.SrcMarkets:
		return "Markets"
	case model.SrcUpload:
		return "Upload"
	}
	return slug
}

func allWords(blob, q string) bool {
	for _, w := range strings.Fields(q) {
		if !strings.Contains(blob, w) {
			return false
		}
	}
	return true
}

func clamp(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

func itoa(n int) string    { return strconv.Itoa(n) }
func pct(v float64) string { return fmt.Sprintf("%.1f%%", v*100) }
func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// Recommend gives a plain-language steward hint for a pair from its evidence.
func Recommend(it QueueItem) string {
	lt := tokenSet(it.L.NormalizedName)
	rt := tokenSet(it.R.NormalizedName)
	var onlyL, onlyR []string
	for t := range lt {
		if !rt[t] {
			onlyL = append(onlyL, t)
		}
	}
	for t := range rt {
		if !lt[t] {
			onlyR = append(onlyR, t)
		}
	}
	sort.Strings(onlyL)
	sort.Strings(onlyR)
	squash := func(x string) string { return strings.ReplaceAll(x, " ", "") }
	switch {
	case it.F.Conflict:
		return "likely **different entities**: their official identifiers disagree. Reject unless one identifier is a data-entry error."
	case squash(it.L.NormalizedName) == squash(it.R.NormalizedName):
		return "likely the **same entity**: the names are identical once spacing and case are ignored. Approve."
	case it.F.Identifier > 0:
		return "likely the **same entity**: they share an official identifier. Approve unless the identifier was copied in error."
	case len(onlyL) > 0 && len(onlyR) > 0:
		return fmt.Sprintf("likely **different entities**: the names differ in distinguishing words (%s vs %s), a typical sibling or parent/subsidiary pattern. Reject.", strings.Join(onlyL, " "), strings.Join(onlyR, " "))
	case len(onlyL)+len(onlyR) > 0:
		extra := append(onlyL, onlyR...)
		return fmt.Sprintf("**possibly related but separate**: one name adds %q, which often marks a branch or subsidiary. Check the registry number before approving.", strings.Join(extra, " "))
	default:
		return "likely the **same entity**: normalised names agree and nothing conflicts. Approve."
	}
}

func tokenSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields(s) {
		m[t] = true
	}
	return m
}
