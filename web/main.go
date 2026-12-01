package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/predictivelabsai/FastMDM/core"
	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

func main() {
	addr := flag.String("addr", envOr("ADDR", ":8080"), "listen address")
	healthcheck := flag.Bool("healthcheck", false, "GET /healthz on the local process and exit")
	migrateOnly := flag.Bool("migrate", false, "apply database migrations and exit")
	flag.Parse()

	if *healthcheck {
		url := "http://127.0.0.1" + localAddr(*addr) + "/healthz"
		resp, err := http.Get(url)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			os.Exit(1)
		}
		os.Exit(0)
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	migrate := os.Getenv("AUTO_MIGRATE") == "true" || os.Getenv("AUTO_MIGRATE") == "1" || *migrateOnly
	st, err := store.Open(ctx, dbURL, migrate)
	if err != nil {
		log.Error("store", "err", err)
		os.Exit(1)
	}
	defer st.Close()
	if *migrateOnly {
		log.Info("migrations applied")
		return
	}

	client := llm.FromEnv()
	pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
	if err := client.Probe(pctx); err != nil {
		log.Warn("llm", "err", err)
	}
	pcancel()
	svc := pipeline.New(st, client)
	srv := NewServer(st, svc, client, log)

	seeded, err := SeedAdmin(ctx, st, os.Getenv("ADMIN_EMAIL"), os.Getenv("ADMIN_PASSWORD"), os.Getenv("ADMIN_PASSWORD_HASH"))
	if err != nil {
		log.Error("seed admin", "err", err)
		os.Exit(1)
	}
	if !seeded {
		log.Warn("ADMIN_EMAIL / ADMIN_PASSWORD not set; nobody can sign in")
	}
	ttlDays := 14
	if v := os.Getenv("WORKSPACE_TTL_DAYS"); v != "" {
		if _, err := fmt.Sscan(v, &ttlDays); err != nil || ttlDays < 1 {
			ttlDays = 14
		}
	}
	go srv.Janitor(ctx, time.Duration(ttlDays)*24*time.Hour)

	httpSrv := &http.Server{Addr: *addr, Handler: srv.Routes(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		shctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shctx)
	}()
	log.Info("fastmdm listening", "addr", *addr, "version", core.Version, "store", st.Kind(), "llm", client.Enabled())
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func localAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return addr
	}
	// host:port already
	return addr
}
