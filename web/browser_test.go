package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestBrowserSmoke walks the demo in headless Chrome and optionally writes screenshots.
// Enable with FASTMDM_BROWSER_SMOKE=1 (make smoke-web). FASTMDM_SHOTS_DIR receives PNGs.
func TestBrowserSmoke(t *testing.T) {
	if os.Getenv("FASTMDM_BROWSER_SMOKE") != "1" {
		t.Skip("set FASTMDM_BROWSER_SMOKE=1 (needs Chrome) to run the browser smoke test")
	}
	ts := testServer(t)
	defer ts.Close()
	shots := os.Getenv("FASTMDM_SHOTS_DIR")
	if shots != "" {
		_ = os.MkdirAll(shots, 0o755)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.WindowSize(1360, 860))
	if os.Getenv("CI") != "" {
		opts = append(opts, chromedp.NoSandbox)
	}
	actx, cancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer cancel()
	ctx, cancel := chromedp.NewContext(actx)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	shot := func(name string) chromedp.Action {
		return chromedp.ActionFunc(func(ctx context.Context) error {
			if shots == "" {
				return nil
			}
			var b []byte
			if err := chromedp.FullScreenshot(&b, 90).Do(ctx); err != nil {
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

	run("home",
		chromedp.Navigate(ts.URL+"/"),
		chromedp.WaitVisible(`button.btn`),
		shot("01-home"),
	)
	run("load",
		chromedp.Click(`form[action="/demo/load"] button`, chromedp.ByQuery),
		chromedp.WaitVisible(`.metrics`, chromedp.ByQuery),
		shot("02-demo-loaded"),
	)
	run("queue",
		chromedp.Navigate(ts.URL+"/queue"),
		chromedp.WaitVisible(`table.data`, chromedp.ByQuery),
		shot("03-queue"),
	)
	run("golden",
		chromedp.Navigate(ts.URL+"/golden"),
		chromedp.WaitVisible(`table.data`, chromedp.ByQuery),
		shot("04-golden"),
	)
	run("evals",
		chromedp.Navigate(ts.URL+"/evals"),
		chromedp.WaitVisible(`.metrics`, chromedp.ByQuery),
		shot("05-evals"),
	)
	run("sources",
		chromedp.Navigate(ts.URL+"/sources"),
		chromedp.WaitVisible(`table.data`, chromedp.ByQuery),
		shot("06-sources"),
	)
}
