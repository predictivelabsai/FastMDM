// Package agent is FastMDM's conversational steward assistant. It streams answers
// from an OpenAI-compatible model (xAI Grok by default) that calls tools into the
// MDM engine, and falls back to a deterministic intent router when no model key
// is configured or the model is unavailable, so the demo always works.
package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

// Event is one server-sent event for the chat UI.
type Event struct {
	Type        string   `json:"type"` // delta, tool, tool_done, canvas, suggest, notice, done, error
	Text        string   `json:"text,omitempty"`
	Tool        string   `json:"tool,omitempty"`
	Label       string   `json:"label,omitempty"`
	ArtifactID  string   `json:"artifact_id,omitempty"`
	Title       string   `json:"title,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Suggestions []string `json:"suggestions,omitempty"`
	Changed     bool     `json:"changed,omitempty"`
	Mode        string   `json:"mode,omitempty"` // llm or offline
}

// Turn is one remembered chat message.
type Turn struct {
	Role      string // user, assistant
	Text      string
	Artifacts []string // titles shown with this turn
	At        time.Time
}

// Conversation is the chat for one workspace.
type Conversation struct {
	WorkspaceID string
	Owner       string
	mu          sync.Mutex
	Turns       []Turn
	memo        []llm.Message // compact model history
	busy        bool
	lastTask    string // last explained review item, for "approve it"
}

// Snapshot returns a copy of the turns for rendering.
func (c *Conversation) Snapshot() []Turn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Turn(nil), c.Turns...)
}

// Agent runs conversations.
type Agent struct {
	Store     store.Store
	Svc       *pipeline.Service
	LLM       *llm.Client
	Artifacts *artifact.Store
	NewID     func() string
	// Typing is the delay between words when the offline router streams text.
	Typing   time.Duration
	MaxTools int

	mu    sync.Mutex
	convs map[string]*Conversation
}

func New(st store.Store, svc *pipeline.Service, client *llm.Client, arts *artifact.Store) *Agent {
	return &Agent{Store: st, Svc: svc, LLM: client, Artifacts: arts, NewID: store.NewID, Typing: 12 * time.Millisecond, MaxTools: 6, convs: map[string]*Conversation{}}
}

// Conversation returns (creating) the chat for a workspace.
func (ag *Agent) Conversation(workspaceID, owner string) *Conversation {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	c := ag.convs[workspaceID]
	if c == nil {
		c = &Conversation{WorkspaceID: workspaceID, Owner: owner}
		ag.convs[workspaceID] = c
		if len(ag.convs) > 2000 {
			for k := range ag.convs { // drop an arbitrary old one; demo memory only
				if k != workspaceID {
					delete(ag.convs, k)
					break
				}
			}
		}
	}
	return c
}

// Reset clears the chat history for a workspace (data is kept).
func (ag *Agent) Reset(workspaceID string) {
	ag.mu.Lock()
	defer ag.mu.Unlock()
	delete(ag.convs, workspaceID)
}

// ErrBusy means a reply is already streaming for this conversation.
var ErrBusy = errors.New("a reply is still streaming; wait for it or press stop")

const systemPrompt = `You are FastMDM, a master-data assistant for a bank's data stewards. You help reconcile legal entities and counterparties from KYC, core banking, markets and payments into golden records, with lineage and an audit trail.

How to work:
- Use the tools for every fact about the workspace. Never invent counts, names, scores or ids.
- Tables, charts and lineage appear on the canvas next to the chat. Do not paste whole tables; summarise the top few points and say the full table is on the canvas.
- Be conversational and brief: 2–6 short sentences or a few bullets. Use **bold** for key numbers. Plain language a bank operations lead understands.
- Explain matching in MDM terms: blocking, fuzzy name similarity, identifiers (LEI beats BIC), survivorship (KYC > core banking > markets > payments), hard negatives (parent vs subsidiary, different LEIs).
- Only call decide when the user clearly asks to approve, reject or split a specific item. Refer to queue items by their number.
- If the workspace is empty, offer to load the demo or to take an Excel/CSV upload via the + button.
- Integrations (Databricks, Snowflake, Redshift, Azure SQL, BigQuery) are preview stubs with setup instructions; say so honestly.
- End with one short suggestion of a next step when it helps.`

// Run answers one user message, streaming events through emit.
func (ag *Agent) Run(ctx context.Context, c *Conversation, userMsg string, emit func(Event)) error {
	userMsg = strings.TrimSpace(userMsg)
	if userMsg == "" {
		return errors.New("empty message")
	}
	if utf8.RuneCountInString(userMsg) > 4000 {
		userMsg = string([]rune(userMsg)[:4000])
	}
	c.mu.Lock()
	if c.busy {
		c.mu.Unlock()
		return ErrBusy
	}
	c.busy = true
	c.Turns = append(c.Turns, Turn{Role: "user", Text: userMsg, At: time.Now()})
	memo := append([]llm.Message(nil), c.memo...)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.busy = false
		c.mu.Unlock()
	}()

	var answer strings.Builder
	var tools []string
	var titles []string
	changed := false
	wrapped := func(ev Event) {
		switch ev.Type {
		case "delta":
			answer.WriteString(ev.Text)
		case "tool":
			tools = append(tools, ev.Tool)
		case "canvas":
			titles = append(titles, ev.Title)
		case "tool_done":
			if ev.Changed {
				changed = true
			}
		}
		emit(ev)
	}

	mode := "offline"
	var toolNotes []string
	if ag.LLM != nil && ag.LLM.Enabled() {
		mode = "llm"
		notes, err := ag.runLLM(ctx, c, memo, userMsg, wrapped)
		toolNotes = notes
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if answer.Len() == 0 {
				mode = "offline"
				wrapped(Event{Type: "notice", Text: "The language model is unavailable right now, so this answer comes from the built-in assistant."})
				toolNotes = ag.runOffline(ctx, c, userMsg, wrapped)
			} else {
				wrapped(Event{Type: "error", Text: "The answer was cut short: " + shortErr(err)})
			}
		}
	} else {
		toolNotes = ag.runOffline(ctx, c, userMsg, wrapped)
	}

	sugg := ag.suggest(ctx, c, tools)
	emit(Event{Type: "suggest", Suggestions: sugg})

	c.mu.Lock()
	c.Turns = append(c.Turns, Turn{Role: "assistant", Text: answer.String(), Artifacts: titles, At: time.Now()})
	note := answer.String()
	if len(toolNotes) > 0 {
		note += "\n\n[tool results this turn]\n" + clip(strings.Join(toolNotes, "\n"), 2500)
	}
	c.memo = append(c.memo, llm.Message{Role: "user", Content: userMsg}, llm.Message{Role: "assistant", Content: note})
	if len(c.memo) > 16 {
		c.memo = c.memo[len(c.memo)-16:]
	}
	if len(c.Turns) > 200 {
		c.Turns = c.Turns[len(c.Turns)-200:]
	}
	c.mu.Unlock()
	emit(Event{Type: "done", Mode: mode, Changed: changed})
	return nil
}

func (ag *Agent) runLLM(ctx context.Context, c *Conversation, memo []llm.Message, userMsg string, emit func(Event)) ([]string, error) {
	msgs := []llm.Message{{Role: "system", Content: systemPrompt + "\n\nToday is " + time.Now().UTC().Format("2 January 2006") + "."}}
	msgs = append(msgs, memo...)
	msgs = append(msgs, llm.Message{Role: "user", Content: userMsg})
	var notes []string
	for round := 0; round <= ag.MaxTools; round++ {
		toolset := Tools()
		if round == ag.MaxTools {
			toolset = nil // force a final answer
		}
		res, err := ag.LLM.Stream(ctx, msgs, toolset, func(t string) { emit(Event{Type: "delta", Text: t}) })
		if err != nil {
			return notes, err
		}
		msgs = append(msgs, res.Message)
		if len(res.Message.ToolCalls) == 0 {
			return notes, nil
		}
		for _, tc := range res.Message.ToolCalls {
			out := ag.callTool(ctx, c, tc.Function.Name, tc.Function.Arguments, emit)
			notes = append(notes, tc.Function.Name+": "+clip(out, 600))
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: clip(out, 6000)})
		}
	}
	return notes, nil
}

// callTool runs one tool and emits tool / canvas / tool_done events. It returns the text for the model.
func (ag *Agent) callTool(ctx context.Context, c *Conversation, name, rawArgs string, emit func(Event)) string {
	emit(Event{Type: "tool", Tool: name, Label: toolLabel(name)})
	out, err := ag.Call(ctx, c, name, rawArgs)
	if err != nil {
		emit(Event{Type: "tool_done", Tool: name, Text: "error: " + err.Error()})
		return "ERROR: " + err.Error()
	}
	if out.Artifact != nil {
		emit(Event{Type: "canvas", ArtifactID: out.Artifact.ID, Title: out.Artifact.Title, Kind: out.Artifact.Kind})
	}
	emit(Event{Type: "tool_done", Tool: name, Changed: out.Changed})
	return out.Text
}

func toolLabel(name string) string {
	switch name {
	case "workspace_status":
		return "Checking the workspace"
	case "load_demo":
		return "Loading the bank demo and matching"
	case "run_matching":
		return "Re-running matching"
	case "list_queue":
		return "Reading the review queue"
	case "explain_match":
		return "Explaining the pair"
	case "decide":
		return "Recording the steward decision"
	case "search_records":
		return "Searching source records"
	case "list_golden":
		return "Listing golden records"
	case "golden_lineage":
		return "Tracing lineage"
	case "eval_report":
		return "Scoring against ground truth"
	case "source_breakdown":
		return "Counting records by source"
	case "catalogue_search":
		return "Searching the catalogue"
	case "semantic_metrics":
		return "Computing semantic-layer metrics"
	case "data_quality":
		return "Running data-quality rules"
	case "list_integrations":
		return "Listing integrations"
	case "audit_log":
		return "Reading the audit trail"
	}
	return name
}

func (ag *Agent) suggest(ctx context.Context, c *Conversation, used []string) []string {
	rows, _ := ag.Store.ListRows(ctx, c.WorkspaceID)
	if len(rows) == 0 {
		return []string{"Load the bank demo", "What can FastMDM do?", "Which integrations are supported?"}
	}
	last := ""
	if len(used) > 0 {
		last = used[len(used)-1]
	}
	switch last {
	case "load_demo", "run_matching":
		return []string{"Show the review queue", "How accurate is the matching?", "Show lineage for Swedbank"}
	case "list_queue":
		return []string{"Explain #1", "Approve #1", "Reject #2"}
	case "explain_match":
		return []string{"Approve it", "Reject it", "Show the review queue"}
	case "decide":
		return []string{"Show the review queue", "How accurate is the matching now?", "Show the audit trail"}
	case "golden_lineage":
		return []string{"List golden records", "Which source wins for legal names?", "Run data-quality checks"}
	case "eval_report":
		return []string{"Show semantic-layer metrics", "Show the review queue", "Explain #1"}
	case "catalogue_search", "semantic_metrics", "data_quality":
		return []string{"Search the catalogue for LEI", "Which assets feed the golden record?", "Show data quality"}
	}
	return []string{"Show the review queue", "Show lineage for JPMorgan", "Show semantic-layer metrics"}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := s[:n]
	for !utf8.ValidString(cut) && len(cut) > 0 {
		cut = cut[:len(cut)-1]
	}
	return cut + "…"
}

func shortErr(err error) string {
	var ae *llm.APIError
	if errors.As(err, &ae) {
		return fmt.Sprintf("model HTTP %d", ae.Status)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "the model timed out"
	}
	return "the model connection dropped"
}
