package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// TestBrowserSmoke drives the chat UI in headless Chrome: sign in, stream an answer,
// open the canvas, download a table, upload a CSV into the chat and collapse the canvas.
// Enable with FASTMDM_BROWSER_SMOKE=1 (make smoke-web). FASTMDM_SHOTS_DIR receives PNGs.
// FASTMDM_BASE_URL points it at a deployed instance; then FASTMDM_LOGIN_EMAIL and
// FASTMDM_LOGIN_PASSWORD supply the account and FASTMDM_HOST_RULES optional Chrome
// host-resolver rules.
func TestBrowserSmoke(t *testing.T) {
	if os.Getenv("FASTMDM_BROWSER_SMOKE") != "1" {
		t.Skip("set FASTMDM_BROWSER_SMOKE=1 (needs Chrome) to run the browser smoke test")
	}
	base, email, pass := os.Getenv("FASTMDM_BASE_URL"), testEmail, testPass
	if base == "" {
		ts := testServer(t)
		defer ts.Close()
		base = ts.URL
	} else {
		email, pass = os.Getenv("FASTMDM_LOGIN_EMAIL"), os.Getenv("FASTMDM_LOGIN_PASSWORD")
	}
	base = strings.TrimRight(base, "/")
	shots := os.Getenv("FASTMDM_SHOTS_DIR")
	if shots != "" {
		_ = os.MkdirAll(shots, 0o755)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.WindowSize(1440, 900))
	if os.Getenv("CI") != "" || os.Geteuid() == 0 {
		opts = append(opts, chromedp.NoSandbox)
	}
	if r := os.Getenv("FASTMDM_HOST_RULES"); r != "" {
		opts = append(opts, chromedp.Flag("host-resolver-rules", r))
	}
	actx, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	ctx, cancel := chromedp.NewContext(actx)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()

	shot := func(name string) chromedp.Action {
		return chromedp.ActionFunc(func(ctx context.Context) error {
			if shots == "" {
				return nil
			}
			var b []byte
			if err := chromedp.CaptureScreenshot(&b).Do(ctx); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(shots, name+".png"), b, 0o644)
		})
	}
	run := func(step string, acts ...chromedp.Action) {
		t.Helper()
		if err := chromedp.Run(ctx, acts...); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	waitAnswer := chromedp.ActionFunc(func(ctx context.Context) error {
		// The stream is finished when the send button is back.
		return chromedp.Poll(`document.querySelector('#chat-send') && !document.querySelector('#chat-send').hidden && !document.querySelector('.md.streaming')`, nil, chromedp.WithPollingTimeout(150*time.Second)).Do(ctx)
	})

	run("login page",
		chromedp.Navigate(base+"/"),
		chromedp.WaitVisible(`#login-form`, chromedp.ByQuery),
		shot("10-login"),
	)
	run("sign in",
		chromedp.SendKeys(`input[name=email]`, email, chromedp.ByQuery),
		chromedp.SendKeys(`input[name=password]`, pass, chromedp.ByQuery),
		chromedp.Submit(`#login-form`, chromedp.ByQuery),
		chromedp.WaitVisible(`#chat-input`, chromedp.ByQuery),
		chromedp.Evaluate(`localStorage.clear()`, nil),
		chromedp.Navigate(base+"/chat/new"),
		chromedp.WaitVisible(`#chat-input`, chromedp.ByQuery),
		shot("11-chat-empty"),
	)
	run("stream load demo",
		chromedp.Click(`.card-s.primary`, chromedp.ByQuery),
		chromedp.WaitVisible(`.msg.bot .toolchip`, chromedp.ByQuery),
		waitAnswer,
	)
	run("queue to canvas",
		chromedp.SetValue(`#chat-input`, "Show the review queue and explain the top item", chromedp.ByQuery),
		chromedp.Click(`#chat-send`, chromedp.ByQuery),
		chromedp.WaitVisible(`#canvas .art table`, chromedp.ByQuery),
		waitAnswer,
		chromedp.WaitVisible(`#dl-csv`, chromedp.ByQuery),
		shot("12-chat-stream-canvas"),
	)
	var csvOK bool
	run("download",
		chromedp.Evaluate(`fetch(document.querySelector('#dl-xlsx').href).then(r => r.ok && r.headers.get('content-disposition').includes('.xlsx'))`, &csvOK, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }),
	)
	if !csvOK {
		t.Fatal("canvas Excel download failed")
	}
	run("canvas wide",
		chromedp.Click(`[data-canvas-wide]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#canvas.wide`, chromedp.ByQuery),
		chromedp.Click(`[data-canvas-wide]`, chromedp.ByQuery),
	)
	run("canvas collapse",
		chromedp.Click(`[data-canvas-close]`, chromedp.ByQuery),
		chromedp.WaitVisible(`#canvas-tab`, chromedp.ByQuery),
		chromedp.WaitNotVisible(`#canvas`, chromedp.ByQuery),
		shot("13-canvas-collapsed"),
		chromedp.Click(`#canvas-tab`, chromedp.ByQuery),
		chromedp.WaitVisible(`#canvas`, chromedp.ByQuery),
	)
	if os.Getenv("FASTMDM_BASE_URL") == "" {
		dir := t.TempDir()
		f := filepath.Join(dir, "custodians.csv")
		_ = os.WriteFile(f, []byte("Company Name,LEI,Country\nAcme Custody Ltd,,GB\nACME Custody Limited,,GB\n"), 0o644)
		run("upload",
			chromedp.SetUploadFiles(`#chat-file`, []string{f}, chromedp.ByQuery),
			chromedp.WaitVisible(`.attach`, chromedp.ByQuery),
			chromedp.Poll(`document.querySelector('.attach') && document.querySelector('.attach').textContent.includes('rows ingested')`, nil, chromedp.WithPollingTimeout(30*time.Second)),
			waitAnswer,
			chromedp.WaitVisible(`#canvas .art table`, chromedp.ByQuery),
			shot("14-upload"),
		)
	}
	run("integrations",
		chromedp.Navigate(base+"/integrations/snowflake"),
		chromedp.WaitVisible(`.code pre`, chromedp.ByQuery),
		shot("15-integration-snowflake"),
		chromedp.Navigate(base+"/integrations"),
		chromedp.WaitVisible(`.int-grid`, chromedp.ByQuery),
		shot("16-integrations"),
	)
	run("catalogue",
		chromedp.Navigate(base+"/catalogue"),
		chromedp.WaitVisible(`.lineage-map`, chromedp.ByQuery),
		shot("17-catalogue"),
		chromedp.Navigate(base+"/catalogue?tab=semantic"),
		chromedp.WaitVisible(`table.data`, chromedp.ByQuery),
		shot("18-semantic"),
	)
	run("classic pages",
		chromedp.Navigate(base+"/golden"),
		chromedp.WaitVisible(`table.data`, chromedp.ByQuery),
		chromedp.Navigate(base+"/queue"),
		chromedp.WaitVisible(`h1`, chromedp.ByQuery),
	)
}
