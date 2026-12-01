package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The offline router answers without a language model. It maps common steward
// requests to tools and writes a short templated answer, streamed word by word.

var numRe = regexp.MustCompile(`#?\b(\d{1,3})\b`)

type intent struct {
	tool string
	args map[string]any
}

func has(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func after(msg string, seps ...string) string {
	low := strings.ToLower(msg)
	for _, sep := range seps {
		if i := strings.LastIndex(low, sep); i >= 0 {
			return strings.Trim(strings.TrimSpace(msg[i+len(sep):]), "?.!\"'")
		}
	}
	return ""
}

func taskRef(low, last string) string {
	if m := numRe.FindStringSubmatch(low); m != nil {
		return m[1]
	}
	if has(low, " it", "this", "that") && last != "" {
		return last
	}
	return "1"
}

// route picks tools for a message. It is exported for tests through Route.
func route(msg, lastTask string, empty bool) []intent {
	low := " " + strings.ToLower(strings.TrimSpace(msg)) + " "
	switch {
	case has(low, "uploaded", "i just added a file"):
		return []intent{{"source_breakdown", nil}, {"workspace_status", nil}}
	case has(low, "load", "reload", "start over", "reset") && has(low, "demo", "data", "sample", "bank", "over", "reset"):
		return []intent{{"load_demo", nil}}
	case empty && !has(low, "integration", "databricks", "snowflake", "redshift", "azure", "bigquery", "catalog", "glossary", "semantic", "what can", "help"):
		return nil
	case has(low, "approve", "merge them", "accept "):
		return []intent{{"decide", map[string]any{"task": taskRef(low, lastTask), "action": "approve"}}}
	case has(low, "reject", "keep apart", "not the same", "distinct"):
		return []intent{{"decide", map[string]any{"task": taskRef(low, lastTask), "action": "reject"}}}
	case has(low, " split"):
		return []intent{{"decide", map[string]any{"task": taskRef(low, lastTask), "action": "split"}}}
	case has(low, "explain", "why ", "compare"):
		return []intent{{"explain_match", map[string]any{"task": taskRef(low, lastTask), "ask_llm": true}}}
	case has(low, "re-run", "rerun", "run matching", "match again", "run the match"):
		return []intent{{"run_matching", nil}}
	case has(low, "lineage", "where did", "trace", "provenance"):
		return []intent{{"golden_lineage", map[string]any{"golden": cleanName(after(msg, " for ", " of ", " on "))}}}
	case has(low, "precision", "recall", "accura", " f1", "eval", "how good", "ground truth"):
		return []intent{{"eval_report", nil}}
	case has(low, "data quality", "quality rule", "check digit", "valid lei", "quality check", "data-quality"):
		return []intent{{"data_quality", nil}}
	case has(low, "metric", "semantic", "kpi", "duplicate rate", "automation rate", "coverage"):
		return []intent{{"semantic_metrics", nil}}
	case has(low, "integrat", "databricks", "snowflake", "redshift", "azure", "bigquery", "connector", "warehouse"):
		return []intent{{"list_integrations", nil}}
	case has(low, "catalog", "glossary", "definition", "define ", "what is ", "what's ", "asset", "feed the golden", "which assets", "survivorship", "which source wins"):
		q := cleanName(after(msg, "for ", "is ", "define ", "about "))
		if has(low, "feed the golden", "which assets") {
			q = "mdm"
		}
		if has(low, "survivorship", "which source wins") {
			q = "survivorship"
		}
		return []intent{{"catalogue_search", map[string]any{"query": q}}}
	case has(low, "queue", "review", "borderline", "pending", "to do", "todo"):
		return []intent{{"list_queue", map[string]any{"limit": 15}}}
	case has(low, "audit", "history", "who did", "trail"):
		return []intent{{"audit_log", nil}}
	case has(low, "by source", "per source", "sources", "systems"):
		return []intent{{"source_breakdown", nil}}
	case has(low, "golden"):
		return []intent{{"list_golden", map[string]any{"query": cleanName(after(msg, " for ", " in ", " from "))}}}
	case has(low, "search", "find", "look up", "lookup"):
		return []intent{{"search_records", map[string]any{"query": cleanName(after(msg, "search for ", "find ", "look up ", "lookup ", "search "))}}}
	case has(low, "status", "summary", "overview", "how many"):
		return []intent{{"workspace_status", nil}}
	}
	return nil
}

func cleanName(s string) string {
	s = strings.Trim(strings.TrimSpace(s), "?.!\"'")
	low := strings.ToLower(s)
	for _, w := range []string{"the golden record ", "golden record ", "the ", "golden ", "records ", "record "} {
		if strings.HasPrefix(low, w) {
			s, low = s[len(w):], low[len(w):]
		}
	}
	return strings.TrimSpace(s)
}

// Route is the offline intent router (for tests).
func Route(msg string) []string {
	var out []string
	for _, in := range route(msg, "", false) {
		out = append(out, in.tool)
	}
	return out
}

func (ag *Agent) runOffline(ctx context.Context, c *Conversation, msg string, emit func(Event)) []string {
	rows, _ := ag.Store.ListRows(ctx, c.WorkspaceID)
	c.mu.Lock()
	last := c.lastTask
	c.mu.Unlock()
	intents := route(msg, last, len(rows) == 0)
	say := func(text string) {
		words := strings.SplitAfter(text, " ")
		for _, w := range words {
			if ctx.Err() != nil {
				return
			}
			emit(Event{Type: "delta", Text: w})
			if ag.Typing > 0 {
				time.Sleep(ag.Typing)
			}
		}
	}
	if len(intents) == 0 {
		low := strings.ToLower(msg)
		if len(rows) == 0 && !has(low, "what can", "help") {
			say("This workspace is empty. Say **load the bank demo** and I will generate a synthetic bank world (KYC, core banking, markets and payments), match it and build golden records. Or press **+** to upload your own Excel or CSV of counterparties.")
			return nil
		}
		say("I can load the bank demo, show the **review queue**, explain a pair (\"explain #1\"), record a decision (\"approve #1\", \"reject #2\"), trace **lineage** for a golden record (\"lineage for Swedbank\"), score matching against ground truth, search the **data catalogue and semantic layer**, run data-quality rules, and describe the warehouse **integrations**. Tables and charts open on the canvas on the right, where you can download them as CSV or Excel.")
		return nil
	}
	var notes []string
	for _, in := range intents {
		raw, _ := json.Marshal(in.args)
		out := ag.callTool(ctx, c, in.tool, string(raw), emit)
		notes = append(notes, in.tool+": "+clip(out, 600))
		if in.tool == "explain_match" || in.tool == "decide" {
			if t, ok := in.args["task"].(string); ok && in.tool == "explain_match" {
				if it, err := ag.resolveTask(ctx, c.WorkspaceID, t); err == nil {
					c.mu.Lock()
					c.lastTask = it.T.ID
					c.mu.Unlock()
				}
			}
		}
		say(ag.offlineText(ctx, c, in, out) + "\n\n")
	}
	return notes
}

func (ag *Agent) offlineText(ctx context.Context, c *Conversation, in intent, out string) string {
	if strings.HasPrefix(out, "ERROR: ") {
		return "I could not do that: " + strings.TrimPrefix(out, "ERROR: ") + "."
	}
	first := func(n int) string {
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) > n+1 {
			lines = lines[:n+1]
		}
		return strings.Join(lines[1:], "\n")
	}
	switch in.tool {
	case "load_demo":
		return "Loaded the synthetic bank world and ran matching. " + boldNumbers(out) + " The canvas shows records per source. Next, open the review queue to see the borderline pairs a steward still needs to decide."
	case "run_matching":
		return "Matching re-ran with your steward decisions kept. " + boldNumbers(out)
	case "list_queue":
		lines := strings.Split(strings.TrimSpace(out), "\n")
		head := lines[0]
		var top []string
		for i, l := range lines[1:] {
			if i >= 3 {
				break
			}
			parts := strings.Split(l, " | ")
			if len(parts) >= 3 {
				num := strings.Fields(parts[0])[0]
				top = append(top, fmt.Sprintf("- **%s** %s — %s", num, parts[1], parts[2]))
			}
		}
		return "**" + head + "** Pairs without an identifier conflict come first:\n" + strings.Join(top, "\n") + "\n\nThe full queue is on the canvas. Say \"explain #1\" or \"approve #1\"."
	case "explain_match":
		lines := strings.Split(out, "\n")
		rec := ""
		for _, l := range lines {
			if strings.HasPrefix(l, "Recommendation: ") {
				rec = strings.TrimPrefix(l, "Recommendation: ")
			}
		}
		head := lines[0]
		if i := strings.Index(head, ". Rule:"); i > 0 {
			head = head[:i+1]
		}
		txt := head + " The side-by-side comparison and score breakdown are on the canvas."
		if rec != "" {
			txt += "\n\n**My read:** " + rec
		}
		for _, l := range lines {
			if strings.HasPrefix(l, "LLM opinion:") {
				txt += "\n\n" + l
			}
		}
		return txt + "\n\nSay \"approve it\", \"reject it\" or \"split it\"."
	case "decide":
		return out
	case "golden_lineage":
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return lines[0] + " Each attribute on the canvas shows the source system and survivorship rule it came from: identifiers come from any source, names and addresses follow KYC > core banking > markets > payments."
	case "eval_report":
		return "Against the hidden ground truth: " + boldPercents(out)
	case "semantic_metrics":
		return "Here are the semantic-layer metrics for this workspace (definitions and reference SQL on the canvas):\n" + bulletLines(out, 6)
	case "data_quality":
		return "Data-quality rules over the source records:\n" + bulletLines(out, 5) + "\nInvented demo LEIs fail the ISO 17442 check digits on purpose, so you can see a rule catch bad identifiers."
	case "list_integrations":
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) > 5 {
			lines = lines[:5]
		}
		return "FastMDM is designed to read sources from, and publish golden records back to, your warehouse:\n" + strings.Join(lines, "\n") + "\n\nAll five are **preview stubs** in 0.2: each page under Integrations in the left menu has the setup steps, grants and config, but no live connection is made yet."
	case "catalogue_search":
		return "From the data catalogue, glossary and semantic layer:\n" + first(5)
	case "audit_log":
		return "Most recent audit entries:\n" + first(6)
	case "source_breakdown":
		return "Source records per system:\n" + bulletLines(out, 6)
	case "list_golden":
		return strings.Split(out, "\n")[0] + " The biggest merges come first:\n" + first(4)
	case "search_records":
		return strings.Split(out, "\n")[0] + "\n" + first(5)
	case "workspace_status":
		return out
	}
	return out
}

var numWord = regexp.MustCompile(`\b(\d+)\b`)
var pctWord = regexp.MustCompile(`(\d+\.\d%)`)

func boldNumbers(s string) string  { return numWord.ReplaceAllString(s, "**$1**") }
func boldPercents(s string) string { return pctWord.ReplaceAllString(s, "**$1**") }

func bulletLines(s string, n int) string {
	var out []string
	for i, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if i >= n || strings.TrimSpace(l) == "" {
			break
		}
		out = append(out, "- "+l)
	}
	return strings.Join(out, "\n")
}
