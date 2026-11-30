package main

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	st := store.NewMemory()
	svc := pipeline.New(st, &llm.Client{})
	s := NewServer(st, svc, &llm.Client{}, nil)
	return httptest.NewServer(s.Routes())
}

func TestHealth(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"status":"ok"`) {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if !strings.Contains(string(b), `"llm":false`) {
		t.Fatalf("expected llm disabled: %s", b)
	}
}

func TestLoadDemoAndPages(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.PostForm(ts.URL+"/demo/load", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)
	if resp.StatusCode != 200 {
		t.Fatalf("home after load: %d", resp.StatusCode)
	}
	if !strings.Contains(html, "This workspace") && !strings.Contains(html, "Source rows") {
		t.Fatalf("demo home missing stats: %s", html[:min(800, len(html))])
	}
	for _, path := range []string{"/sources", "/records", "/queue", "/golden", "/audit", "/evals"} {
		r, err := c.Get(ts.URL + path)
		if err != nil {
			t.Fatal(path, err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, r.StatusCode, b[:min(400, len(b))])
		}
		if strings.Contains(string(b), "internal error") {
			t.Fatalf("%s: error page", path)
		}
	}
	// Evals should show precision once the demo is loaded.
	r, _ := c.Get(ts.URL + "/evals")
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(b), "Precision") {
		t.Fatalf("evals: %s", b[:min(500, len(b))])
	}
	// Template download.
	r, _ = c.Get(ts.URL + "/sources/template.xlsx")
	b, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || len(b) < 1000 {
		t.Fatalf("template %d %d bytes", r.StatusCode, len(b))
	}
}

func TestStaticTheme(t *testing.T) {
	ts := testServer(t)
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/static/theme.css")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("theme.css %d", resp.StatusCode)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
