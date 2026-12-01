package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

const (
	testEmail = "steward@example.test"
	testPass  = "correct horse battery"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	t.Setenv("SESSION_SECRET", "test-secret-test-secret-test-secret")
	var st store.Store = store.NewMemory()
	if url := os.Getenv("FASTMDM_TEST_DATABASE_URL"); url != "" {
		pg, err := store.Open(context.Background(), url, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pg.Close)
		st = pg
	}
	svc := pipeline.New(st, &llm.Client{})
	s := NewServer(st, svc, &llm.Client{}, nil)
	if ok, err := SeedAdmin(context.Background(), st, testEmail, testPass, ""); err != nil || !ok {
		t.Fatalf("seed: %v %v", ok, err)
	}
	return httptest.NewServer(s.Routes())
}

// client returns a cookie-jar client that does not follow redirects automatically.
func client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func post(t *testing.T, c *http.Client, ts *httptest.Server, path string, form url.Values) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", ts.URL)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func login(t *testing.T, ts *httptest.Server) *http.Client {
	t.Helper()
	c := client()
	resp := post(t, c, ts, "/login", url.Values{"email": {"  STEWARD@example.test "}, "password": {testPass}, "next": {"/"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		t.Fatalf("login: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	return c
}

func get(t *testing.T, c *http.Client, url string) (int, string, http.Header) {
	t.Helper()
	r, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b), r.Header
}

func TestHealthIsPublic(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	code, body, _ := get(t, http.DefaultClient, ts.URL+"/health")
	if code != 200 || !strings.Contains(body, `"status":"ok"`) || !strings.Contains(body, `"llm":false`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, _, _ := get(t, client(), ts.URL+"/static/theme.css"); code != 200 {
		t.Fatalf("theme.css %d", code)
	}
}

func TestAuthRequired(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := client()
	for _, p := range []string{"/", "/queue", "/catalogue", "/integrations/snowflake"} {
		code, _, h := get(t, c, ts.URL+p)
		if code != http.StatusSeeOther || !strings.HasPrefix(h.Get("Location"), "/login") {
			t.Fatalf("%s: %d %s", p, code, h.Get("Location"))
		}
	}
	resp := post(t, c, ts, "/chat/stream", url.Values{"message": {"hi"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("stream without session: %d", resp.StatusCode)
	}
	code, body, h := get(t, c, ts.URL+"/login")
	if code != 200 || !strings.Contains(body, `name="password"`) {
		t.Fatalf("login page %d", code)
	}
	if !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("missing CSP")
	}
}

func TestLoginFlow(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := client()
	resp := post(t, c, ts, "/login", url.Values{"email": {testEmail}, "password": {"wrong"}})
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(b), "do not match") {
		t.Fatalf("bad password: %d", resp.StatusCode)
	}
	if strings.Contains(string(b), "wrong") {
		t.Fatal("password echoed back")
	}
	resp = post(t, c, ts, "/login", url.Values{"email": {testEmail}, "password": {testPass}, "next": {"//evil.example/"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		t.Fatalf("open redirect: %s", resp.Header.Get("Location"))
	}
	var sc *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == sessionCookie {
			sc = ck
		}
	}
	if sc == nil || !sc.HttpOnly || sc.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie flags: %+v", sc)
	}
	code, body, _ := get(t, c, ts.URL+"/")
	if code != 200 || !strings.Contains(body, `id="chat-input"`) || !strings.Contains(body, "Load the bank demo") {
		t.Fatalf("chat page %d", code)
	}
	resp = post(t, c, ts, "/logout", nil)
	resp.Body.Close()
	if code, _, _ := get(t, c, ts.URL+"/"); code != http.StatusSeeOther {
		t.Fatalf("still signed in after logout: %d", code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := client()
	last := 0
	for i := 0; i < 10; i++ {
		resp := post(t, c, ts, "/login", url.Values{"email": {testEmail}, "password": {"nope"}})
		resp.Body.Close()
		last = resp.StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated failures, got %d", last)
	}
}

func TestCrossOriginPostBlocked(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := login(t, ts)
	req, _ := http.NewRequest("POST", ts.URL+"/demo/load", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST: %d", resp.StatusCode)
	}
}

type sseEvent struct {
	Type       string `json:"type"`
	Text       string `json:"text"`
	ArtifactID string `json:"artifact_id"`
	Title      string `json:"title"`
}

func stream(t *testing.T, c *http.Client, ts *httptest.Server, msg string) ([]sseEvent, string) {
	t.Helper()
	resp := post(t, c, ts, "/chat/stream", url.Values{"message": {msg}})
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("stream: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	b, _ := io.ReadAll(resp.Body)
	var evs []sseEvent
	var text strings.Builder
	re := regexp.MustCompile(`(?m)^data: (.*)$`)
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		var ev sseEvent
		if json.Unmarshal([]byte(m[1]), &ev) == nil {
			evs = append(evs, ev)
			if ev.Type == "delta" {
				text.WriteString(ev.Text)
			}
		}
	}
	if len(evs) == 0 || evs[len(evs)-1].Type != "done" {
		t.Fatalf("stream did not end with done: %s", b)
	}
	return evs, text.String()
}

func TestChatStreamAndDownloads(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := login(t, ts)
	evs, text := stream(t, c, ts, "Load the bank demo")
	if !strings.Contains(strings.ToLower(text), "golden") {
		t.Fatalf("load answer: %q", text)
	}
	_, _ = evs, text
	evs, _ = stream(t, c, ts, "Show the review queue")
	var art string
	for _, e := range evs {
		if e.Type == "canvas" {
			art = e.ArtifactID
		}
	}
	if art == "" {
		t.Fatal("no canvas artifact for the queue")
	}
	code, body, _ := get(t, c, ts.URL+"/canvas/"+art)
	if code != 200 || !strings.Contains(body, "<table") {
		t.Fatalf("canvas %d", code)
	}
	code, body, h := get(t, c, ts.URL+"/artifacts/"+art+".csv")
	if code != 200 || !strings.Contains(h.Get("Content-Disposition"), ".csv") || !strings.Contains(body, ",") {
		t.Fatalf("csv %d %s", code, h.Get("Content-Disposition"))
	}
	code, body, _ = get(t, c, ts.URL+"/artifacts/"+art+".xlsx")
	if code != 200 || !strings.HasPrefix(body, "PK") {
		t.Fatalf("xlsx %d", code)
	}
	// Another user's browser (no workspace cookie) cannot read the artifact.
	other := login(t, ts)
	if code, _, _ := get(t, other, ts.URL+"/artifacts/"+art+".csv"); code != 404 {
		t.Fatalf("artifact leaked across workspaces: %d", code)
	}
	for _, p := range []string{"/export/golden.csv", "/export/queue.xlsx", "/export/records.csv"} {
		if code, _, _ := get(t, c, ts.URL+p); code != 200 {
			t.Fatalf("%s %d", p, code)
		}
	}
	// Existing pages still work.
	for _, p := range []string{"/overview", "/sources", "/records", "/queue", "/golden", "/audit", "/evals"} {
		if code, body, _ := get(t, c, ts.URL+p); code != 200 || strings.Contains(body, "Something went wrong") {
			t.Fatalf("%s %d", p, code)
		}
	}
	code, body, _ = get(t, c, ts.URL+"/")
	if code != 200 || !strings.Contains(body, "Show the review queue") || !strings.Contains(body, "msg user") {
		t.Fatalf("chat history not rendered: %d", code)
	}
}

func TestChatUpload(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := login(t, ts)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "custodians.csv")
	io.WriteString(fw, "Company Name,LEI,Country\nNordTide Pank AS,,EE\nNordtide Pank,,EE\nAcme Custody Ltd,,GB\n")
	mw.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/chat/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", ts.URL)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out["ok"] != true || out["rows"].(float64) != 3 {
		t.Fatalf("upload: %d %v", resp.StatusCode, out)
	}
	code, body, _ := get(t, c, ts.URL+"/canvas/"+out["artifact_id"].(string))
	if code != 200 || !strings.Contains(body, "legal_name") {
		t.Fatalf("upload artifact %d", code)
	}
}

func TestCatalogueAndIntegrations(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	c := login(t, ts)
	checks := map[string]string{
		"/catalogue":               "Lineage: sources",
		"/catalogue?tab=semantic":  "Metrics",
		"/catalogue?tab=glossary":  "Legal Entity Identifier",
		"/catalogue?tab=quality":   "Load the demo",
		"/catalogue?q=lei":         "results for",
		"/catalogue/mdm_golden":    "Upstream",
		"/integrations":            "preview stubs",
		"/integrations/databricks": "Unity Catalog",
		"/integrations/snowflake":  "This connector is a stub",
		"/integrations/redshift":   "stub",
		"/integrations/azuresql":   "stub",
		"/integrations/bigquery":   "stub",
	}
	for p, want := range checks {
		code, body, _ := get(t, c, ts.URL+p)
		if code != 200 || !strings.Contains(body, want) {
			t.Fatalf("%s: %d, want %q", p, code, want)
		}
	}
	resp := post(t, c, ts, "/integrations/snowflake/test", nil)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), "preview connector") {
		t.Fatalf("test connection: %d %s", resp.StatusCode, b)
	}
	if code, _, _ := get(t, c, ts.URL+"/integrations/oracle"); code != 404 {
		t.Fatalf("unknown integration %d", code)
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{"": "/", "/queue": "/queue", "//x.com": "/", "https://x.com": "/", "/\\x.com": "/", "/login": "/"} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q)=%q want %q", in, got, want)
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
