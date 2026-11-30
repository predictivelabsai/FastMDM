package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
