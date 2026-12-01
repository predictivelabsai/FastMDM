package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

func stores(t *testing.T) map[string]store.Store {
	t.Helper()
	out := map[string]store.Store{"memory": store.NewMemory()}
	if url := os.Getenv("FASTMDM_TEST_DATABASE_URL"); url != "" {
		st, err := store.Open(context.Background(), url, true)
		if err != nil {
			t.Fatalf("postgres: %v", err)
		}
		t.Cleanup(st.Close)
		out["postgres"] = st
	}
	return out
}

// TestStoreContract runs the same flow on every store: users, owned workspaces,
// demo load, stable queue order, steward decisions and workspace cleanup.
// Set FASTMDM_TEST_DATABASE_URL to include Postgres (use a throwaway database).
func TestStoreContract(t *testing.T) {
	for name, st := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if err := st.UpsertUser(ctx, model.User{Email: "a@example.test", PasswordHash: "h1", Role: "admin"}); err != nil {
				t.Fatal(err)
			}
			if err := st.UpsertUser(ctx, model.User{Email: "a@example.test", PasswordHash: "h2", Role: "admin"}); err != nil {
				t.Fatal(err)
			}
			u, err := st.GetUser(ctx, "a@example.test")
			if err != nil || u.PasswordHash != "h2" {
				t.Fatalf("user: %+v %v", u, err)
			}
			if _, err := st.GetUser(ctx, "nobody@example.test"); err == nil {
				t.Fatal("missing user found")
			}
			svc := pipeline.New(st, &llm.Client{})
			ws, stats, err := svc.LoadDemoFor(ctx, 0, "a@example.test")
			if err != nil {
				t.Fatal(err)
			}
			got, err := st.GetWorkspace(ctx, ws.ID)
			if err != nil || got.Owner != "a@example.test" {
				t.Fatalf("owner: %+v %v", got, err)
			}
			t1, _ := st.ListTasks(ctx, ws.ID, "open")
			t2, _ := st.ListTasks(ctx, ws.ID, "open")
			if len(t1) != stats.Queued || len(t1) == 0 {
				t.Fatalf("queue %d vs %d", len(t1), stats.Queued)
			}
			for i := range t1 {
				if t1[i].ID != t2[i].ID {
					t.Fatal("queue order not stable")
				}
			}
			g1, _ := st.ListGoldens(ctx, ws.ID)
			if err := svc.Decide(ctx, ws.ID, t1[len(t1)-1].ID, "reject", "test"); err != nil {
				t.Fatal(err)
			}
			if err := svc.Decide(ctx, ws.ID, t1[len(t1)-1].ID, "approve", "test"); err == nil {
				t.Fatal("re-decide allowed")
			}
			g2, _ := st.ListGoldens(ctx, ws.ID)
			ids := map[string]bool{}
			for _, g := range g1 {
				ids[g.ID] = true
			}
			same := 0
			for _, g := range g2 {
				if ids[g.ID] {
					same++
				}
			}
			if same < len(g1)-2 {
				t.Fatalf("golden ids not stable: %d of %d", same, len(g1))
			}
			rep, err := eval.Run(ctx, st, ws.ID)
			if err != nil || !rep.Available || rep.PairPrecision < 0.95 {
				t.Fatalf("eval %+v %v", rep, err)
			}
			if _, _, err := svc.ResetDemo(ctx, ws.ID, "a@example.test", 0); err != nil {
				t.Fatal(err)
			}
			if _, err := st.GetWorkspace(ctx, ws.ID); err != nil {
				t.Fatal("reset lost the workspace id")
			}
			// A second user's demo must coexist (ids are global keys in Postgres).
			if _, _, err := svc.LoadDemoFor(ctx, 0, "b@example.test"); err != nil {
				t.Fatalf("second demo: %v", err)
			}
			n, err := st.DeleteWorkspacesBefore(ctx, time.Now().Add(time.Minute))
			if err != nil || n < 2 {
				t.Fatalf("cleanup %d %v", n, err)
			}
			if _, err := st.GetWorkspace(ctx, ws.ID); err == nil {
				t.Fatal("workspace survived cleanup")
			}
		})
	}
}
