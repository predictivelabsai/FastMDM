package pipeline

import (
	"context"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/store"
	"github.com/predictivelabsai/FastMDM/core/synth"
)

func TestLoadDemoPrecisionRecall(t *testing.T) {
	st := store.NewMemory()
	svc := New(st, nil) // no LLM: mid-band pairs go to the steward (not auto-merged)
	ws, stats, err := svc.LoadDemo(context.Background(), synth.DefaultSeed)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Rows < 100 {
		t.Fatalf("too few rows: %d", stats.Rows)
	}
	if stats.Goldens == 0 || stats.AutoMerged == 0 {
		t.Fatalf("stats %+v", stats)
	}
	rep, err := eval.Run(context.Background(), st, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Available {
		t.Fatal("expected truth")
	}
	// Without LLM or steward input, auto-merge should stay precise.
	// Recall will be lower because mid-band pairs wait in the queue.
	if rep.PairPrecision < 0.95 {
		t.Fatalf("precision %.3f (tp=%d fp=%d) too low: %+v", rep.PairPrecision, rep.TruePositives, rep.FalsePositives, rep)
	}
	if rep.PairRecall < 0.55 {
		t.Fatalf("recall %.3f too low: %+v", rep.PairRecall, rep)
	}
	t.Logf("rows=%d auto=%d queued=%d goldens=%d P=%.3f R=%.3f F1=%.3f",
		stats.Rows, stats.AutoMerged, stats.Queued, stats.Goldens, rep.PairPrecision, rep.PairRecall, rep.PairF1)
}

func TestStewardApproveMerges(t *testing.T) {
	st := store.NewMemory()
	svc := New(st, nil)
	ws, _, err := svc.LoadDemo(context.Background(), synth.DefaultSeed)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := st.ListTasks(context.Background(), ws.ID, "open")
	if err != nil || len(tasks) == 0 {
		t.Fatalf("tasks %d %v", len(tasks), err)
	}
	before, _ := eval.Run(context.Background(), st, ws.ID)
	if err := svc.Decide(context.Background(), ws.ID, tasks[0].ID, "approve", "steward"); err != nil {
		t.Fatal(err)
	}
	open, _ := st.ListTasks(context.Background(), ws.ID, "open")
	if len(open) != len(tasks)-1 {
		t.Fatalf("open %d want %d", len(open), len(tasks)-1)
	}
	after, _ := eval.Run(context.Background(), st, ws.ID)
	if after.TruePositives < before.TruePositives && after.PairPrecision < 0.9 {
		t.Fatalf("approve degraded the eval: before %+v after %+v", before, after)
	}
}
