package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/artifact"
	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

func TestRoute(t *testing.T) {
	cases := map[string]string{
		"Load the bank demo":                     "load_demo",
		"show me the review queue":               "list_queue",
		"explain #3":                             "explain_match",
		"approve #1":                             "decide",
		"reject 2":                               "decide",
		"show lineage for Swedbank":              "golden_lineage",
		"how accurate is the matching?":          "eval_report",
		"show semantic-layer metrics":            "semantic_metrics",
		"which integrations are supported?":      "list_integrations",
		"search the catalogue for LEI":           "catalogue_search",
		"run data-quality checks":                "data_quality",
		"show the audit trail":                   "audit_log",
		"list golden records":                    "list_golden",
		"I uploaded counterparties.csv (3 rows)": "source_breakdown",
	}
	for msg, want := range cases {
		got := Route(msg)
		if len(got) == 0 || got[0] != want {
			t.Errorf("%q -> %v, want %s", msg, got, want)
		}
	}
}

func newAgent(t *testing.T, client *llm.Client) (*Agent, *Conversation) {
	t.Helper()
	st := store.NewMemory()
	svc := pipeline.New(st, client)
	svc.NoLLMOnMatch = true
	ws, err := svc.CreateEmpty(context.Background(), "steward@example.com")
	if err != nil {
		t.Fatal(err)
	}
	ag := New(st, svc, client, artifact.NewStore(100))
	ag.Typing = 0
	return ag, ag.Conversation(ws.ID, "steward@example.com")
}

func collect(t *testing.T, ag *Agent, c *Conversation, msg string) (string, []Event) {
	t.Helper()
	var evs []Event
	var text strings.Builder
	if err := ag.Run(context.Background(), c, msg, func(e Event) {
		evs = append(evs, e)
		if e.Type == "delta" {
			text.WriteString(e.Text)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return text.String(), evs
}

func kinds(evs []Event, typ string) []Event {
	var out []Event
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func TestOfflineWalkthrough(t *testing.T) {
	ag, c := newAgent(t, nil)
	text, _ := collect(t, ag, c, "hello")
	if !strings.Contains(text, "load the bank demo") {
		t.Fatalf("empty workspace answer: %q", text)
	}
	text, evs := collect(t, ag, c, "Load the bank demo")
	if len(kinds(evs, "canvas")) != 1 || !strings.Contains(text, "Loaded") {
		t.Fatalf("load: %q %+v", text, evs)
	}
	if d := kinds(evs, "done"); len(d) != 1 || !d[0].Changed || d[0].Mode != "offline" {
		t.Fatalf("done %+v", d)
	}
	text, evs = collect(t, ag, c, "show the review queue")
	if !strings.Contains(text, "open review items") || len(kinds(evs, "canvas")) != 1 {
		t.Fatalf("queue: %q", text)
	}
	art, err := ag.Artifacts.Get(c.WorkspaceID, kinds(evs, "canvas")[0].ArtifactID)
	if err != nil || len(art.Rows) == 0 || !art.Tabular() {
		t.Fatalf("queue artifact %v %+v", err, art)
	}
	before := len(art.Rows)
	text, _ = collect(t, ag, c, "explain #1")
	if !strings.Contains(text, "Score") {
		t.Fatalf("explain: %q", text)
	}
	text, evs = collect(t, ag, c, "approve it")
	if !strings.Contains(text, "Recorded approve") {
		t.Fatalf("approve: %q", text)
	}
	open, _ := ag.Store.ListTasks(context.Background(), c.WorkspaceID, "open")
	if len(open) >= before && before < 15 {
		t.Fatalf("queue did not shrink: %d", len(open))
	}
	text, evs = collect(t, ag, c, "show lineage for Swedbank")
	if !strings.Contains(text, "Swedbank") || len(kinds(evs, "canvas")) != 1 {
		t.Fatalf("lineage: %q", text)
	}
	art, _ = ag.Artifacts.Get(c.WorkspaceID, kinds(evs, "canvas")[0].ArtifactID)
	if art.Flow == nil || len(art.Flow.Sources) < 2 {
		t.Fatalf("lineage flow %+v", art.Flow)
	}
	for _, q := range []string{"how accurate is the matching?", "show semantic-layer metrics", "which integrations are supported?", "run data-quality checks", "search the catalogue for LEI"} {
		text, evs = collect(t, ag, c, q)
		if text == "" || len(kinds(evs, "canvas")) != 1 || len(kinds(evs, "suggest")) != 1 {
			t.Fatalf("%s: %q %d canvas", q, text, len(kinds(evs, "canvas")))
		}
	}
	if len(c.Snapshot()) < 10 {
		t.Fatal("turns not kept")
	}
}

// fakeLLM answers the first request with a tool call and the second with text.
func fakeLLM(t *testing.T, calls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []llm.Message `json:"messages"`
			Tools    []llm.Tool    `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		n := atomic.AddInt32(calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = w.Write([]byte("data: " + string(b) + "\n\n"))
			w.(http.Flusher).Flush()
		}
		lastRole := body.Messages[len(body.Messages)-1].Role
		if lastRole == "user" && len(body.Tools) > 0 {
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_1", "function": map[string]any{"name": "load_demo", "arguments": "{}"}}}}, "finish_reason": "tool_calls"}}})
		} else {
			if lastRole != "tool" {
				t.Errorf("expected tool result, got %s", lastRole)
			}
			for _, tok := range []string{"Loaded ", "the ", "**demo**."} {
				send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": tok}}}})
			}
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}}})
		}
		_ = n
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
}

func TestLLMToolLoop(t *testing.T) {
	var calls int32
	ts := fakeLLM(t, &calls)
	defer ts.Close()
	client := llm.FromEnv()
	client.BaseURL, client.APIKey = ts.URL, "test-key-abcdef"
	client.SetConfigured(true)
	ag, c := newAgent(t, client)
	text, evs := collect(t, ag, c, "load the demo please")
	if text != "Loaded the **demo**." {
		t.Fatalf("text %q", text)
	}
	if len(kinds(evs, "tool")) != 1 || len(kinds(evs, "canvas")) != 1 || len(kinds(evs, "delta")) != 3 {
		t.Fatalf("events %+v", evs)
	}
	if d := kinds(evs, "done"); d[0].Mode != "llm" || !d[0].Changed {
		t.Fatalf("done %+v", d)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("calls %d", calls)
	}
}

func TestLLMFailureFallsBack(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"Incorrect API key"}`))
	}))
	defer ts.Close()
	client := llm.FromEnv()
	client.BaseURL, client.APIKey = ts.URL, "bad-key-123456"
	client.SetConfigured(true)
	ag, c := newAgent(t, client)
	text, evs := collect(t, ag, c, "load the bank demo")
	if len(kinds(evs, "notice")) != 1 || !strings.Contains(text, "Loaded") {
		t.Fatalf("fallback: %q %+v", text, evs)
	}
	if strings.Contains(text, "bad-key") {
		t.Fatal("key leaked")
	}
}
