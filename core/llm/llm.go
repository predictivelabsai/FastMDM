// Package llm is a small OpenAI-compatible chat client. The default endpoint is xAI.
// When no API key is configured, Adjudicate is not used and borderline pairs go to the steward.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.x.ai/v1"
const DefaultModel = "grok-4.3"

// Client talks to an OpenAI-compatible /chat/completions endpoint.
type Client struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTP       *http.Client
	StreamHTTP *http.Client
	configured bool
}

// KeyEnv is the single environment variable that holds the model API key.
// Swap the key by changing only this variable and restarting the app.
const KeyEnv = "XAI_API_KEY"

// FromEnv returns a client when XAI_API_KEY is set, otherwise a disabled
// client (Enabled() is false). It never panics on a missing key.
func FromEnv() *Client {
	key := strings.TrimSpace(os.Getenv(KeyEnv))
	base := strings.TrimSpace(os.Getenv("LLM_BASE_URL"))
	if base == "" {
		base = DefaultBaseURL
	}
	model := strings.TrimSpace(os.Getenv("AGENT_LLM"))
	if model == "" {
		model = DefaultModel
	}
	// When calling xAI directly, drop a provider prefix (xai:grok-4.3 or xai/grok-4.3).
	if !strings.Contains(base, "litellm") && (strings.HasPrefix(model, "xai:") || strings.HasPrefix(model, "xai/")) {
		model = model[4:]
	} else if strings.Contains(base, "litellm") && strings.HasPrefix(model, "xai:") {
		model = "xai/" + model[4:]
	}
	c := &Client{
		BaseURL:    strings.TrimRight(base, "/"),
		APIKey:     key,
		Model:      model,
		HTTP:       &http.Client{Timeout: 25 * time.Second},
		StreamHTTP: &http.Client{Timeout: 3 * time.Minute},
		configured: key != "",
	}
	return c
}

func (c *Client) Enabled() bool { return c != nil && c.configured && c.APIKey != "" }

// Verdict is the model decision for a borderline pair.
type Verdict struct {
	Decision string `json:"decision"` // merge, distinct, unsure
	Reason   string `json:"reason"`
}

// Pair is the text the model sees for one record.
type Pair struct {
	LegalName, TradingName, Country, Address, City, Postcode string
	LEI, BIC, Registry, ParentName                           string
	Source                                                   string
}

// Adjudicate asks the model whether two records are the same legal entity.
func (c *Client) Adjudicate(ctx context.Context, left, right Pair) (Verdict, error) {
	if !c.Enabled() {
		return Verdict{Decision: "unsure", Reason: "LLM is not configured"}, fmt.Errorf("llm disabled")
	}
	sys := "You are a bank data steward deciding whether two legal-entity records are the same real-world entity. Parent companies and subsidiaries are distinct. Trading names and legal-form suffixes (Ltd, AS, N.A., GmbH, OÜ, UAB, SIA) are not enough to split or merge on their own. Official identifiers (LEI, BIC, company registry number in the same country) are strong evidence. Reply with a single JSON object: {\"decision\":\"merge\"|\"distinct\"|\"unsure\",\"reason\":\"one short sentence\"}."
	user := "Record A (" + left.Source + "):\n" + formatPair(left) + "\n\nRecord B (" + right.Source + "):\n" + formatPair(right)
	body := map[string]any{
		"model":           c.Model,
		"temperature":     0,
		"response_format": map[string]string{"type": "json_object"},
		"messages": []map[string]string{
			{"role": "system", "content": sys},
			{"role": "user", "content": user},
		},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Verdict{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return Verdict{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Verdict{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Verdict{}, fmt.Errorf("llm http %d: %s", resp.StatusCode, scrub(snippet(b), c.APIKey))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(b, &parsed); err != nil {
		return Verdict{}, err
	}
	if len(parsed.Choices) == 0 {
		return Verdict{}, fmt.Errorf("llm: empty choices")
	}
	var v Verdict
	if err := json.Unmarshal([]byte(parsed.Choices[0].Message.Content), &v); err != nil {
		// Some models wrap JSON in fences.
		content := strings.TrimSpace(parsed.Choices[0].Message.Content)
		content = strings.TrimPrefix(content, "```json")
		content = strings.TrimPrefix(content, "```")
		content = strings.TrimSuffix(content, "```")
		if err2 := json.Unmarshal([]byte(strings.TrimSpace(content)), &v); err2 != nil {
			return Verdict{}, fmt.Errorf("llm json: %w", err)
		}
	}
	v.Decision = strings.ToLower(strings.TrimSpace(v.Decision))
	switch v.Decision {
	case "merge", "distinct", "unsure":
	default:
		v.Decision = "unsure"
	}
	if v.Reason == "" {
		v.Reason = "no reason given"
	}
	return v, nil
}

func formatPair(p Pair) string {
	var b strings.Builder
	fmt.Fprintf(&b, "legal_name: %s\n", p.LegalName)
	if p.TradingName != "" {
		fmt.Fprintf(&b, "trading_name: %s\n", p.TradingName)
	}
	fmt.Fprintf(&b, "country: %s\naddress: %s, %s %s\n", p.Country, p.Address, p.City, p.Postcode)
	if p.LEI != "" {
		fmt.Fprintf(&b, "lei: %s\n", p.LEI)
	}
	if p.BIC != "" {
		fmt.Fprintf(&b, "bic: %s\n", p.BIC)
	}
	if p.Registry != "" {
		fmt.Fprintf(&b, "registry: %s\n", p.Registry)
	}
	if p.ParentName != "" {
		fmt.Fprintf(&b, "parent_name: %s\n", p.ParentName)
	}
	return b.String()
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 180 {
		return s[:180]
	}
	return s
}

// SetConfigured marks a hand-built client as usable (tests and custom wiring).
func (c *Client) SetConfigured(v bool) { c.configured = v }

// Probe checks the key against GET /models. A rejected key (HTTP 400/401/403)
// disables the client so the app runs on the built-in assistant instead of
// failing every request; network errors leave it enabled.
func (c *Client) Probe(ctx context.Context) error {
	if !c.Enabled() {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("probe: %s", scrub(err.Error(), c.APIKey))
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		c.configured = false
		return fmt.Errorf("%s rejected by the provider (HTTP %d); language model disabled", KeyEnv, resp.StatusCode)
	}
	return nil
}
