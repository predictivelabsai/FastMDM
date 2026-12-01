package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdjudicateDisabled(t *testing.T) {
	c := &Client{}
	if c.Enabled() {
		t.Fatal("expected disabled")
	}
	if _, err := c.Adjudicate(context.Background(), Pair{}, Pair{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestAdjudicateOK(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("auth")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": `{"decision":"merge","reason":"Same LEI and name."}`}},
			},
		})
	}))
	defer ts.Close()
	c := &Client{BaseURL: ts.URL, APIKey: "test-key", Model: "grok-4.3", HTTP: ts.Client(), configured: true}
	v, err := c.Adjudicate(context.Background(), Pair{LegalName: "A", Source: "kyc"}, Pair{LegalName: "B", Source: "payments"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Decision != "merge" || v.Reason == "" {
		t.Fatalf("%+v", v)
	}
}

func TestStreamTextAndTools(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for _, line := range []string{
			`{"choices":[{"delta":{"content":"Hel"}}]}`,
			`{"choices":[{"delta":{"content":"lo"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"list_queue","arguments":"{\"li"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"mit\":3}"}}]},"finish_reason":"tool_calls"}]}`,
		} {
			_, _ = w.Write([]byte("data: " + line + "\n\n"))
			fl.Flush()
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer ts.Close()
	c := &Client{BaseURL: ts.URL, APIKey: "test-key-123", Model: "grok-4.3", HTTP: ts.Client(), configured: true}
	var got string
	res, err := c.Stream(context.Background(), []Message{{Role: "user", Content: "hi"}}, nil, func(s string) { got += s })
	if err != nil {
		t.Fatal(err)
	}
	if got != "Hello" || res.Message.Content != "Hello" {
		t.Fatalf("text %q", got)
	}
	if len(res.Message.ToolCalls) != 1 || res.Message.ToolCalls[0].Function.Name != "list_queue" || res.Message.ToolCalls[0].Function.Arguments != `{"limit":3}` {
		t.Fatalf("tools %+v", res.Message.ToolCalls)
	}
}

func TestStreamErrorScrubsKey(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`bad key test-key-123456`))
	}))
	defer ts.Close()
	c := &Client{BaseURL: ts.URL, APIKey: "test-key-123456", Model: "m", HTTP: ts.Client(), configured: true}
	_, err := c.Stream(context.Background(), nil, nil, nil)
	if err == nil || strings.Contains(err.Error(), "test-key-123456") {
		t.Fatalf("err %v", err)
	}
}

func TestProbeDisablesRejectedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer good" {
			w.Write([]byte(`{"data":[]}`))
			return
		}
		w.WriteHeader(400)
	}))
	defer srv.Close()
	for key, want := range map[string]bool{"good": true, "bad": false} {
		c := &Client{BaseURL: srv.URL, APIKey: key, HTTP: srv.Client()}
		c.SetConfigured(true)
		err := c.Probe(context.Background())
		if c.Enabled() != want {
			t.Fatalf("%s: enabled=%v err=%v", key, c.Enabled(), err)
		}
		if err != nil && strings.Contains(err.Error(), key) && key == "bad" && strings.Contains(err.Error(), "Bearer") {
			t.Fatal("key leaked")
		}
	}
}
