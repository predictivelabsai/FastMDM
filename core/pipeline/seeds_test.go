package pipeline

import (
	"context"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/eval"
	"github.com/predictivelabsai/FastMDM/core/store"
)

// TestSeedsRobust checks matching quality on seeds other than the demo default,
// so the rules are not tuned to one generated world.
func TestSeedsRobust(t *testing.T) {
	for _, seed := range []int64{1, 7, 42, 99, 2026, 31337} {
		st := store.NewMemory()
		svc := New(st, nil)
		ws, stats, err := svc.LoadDemo(context.Background(), seed)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := eval.Run(context.Background(), st, ws.ID)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("seed=%d rows=%d auto=%d queued=%d goldens=%d truth=%d P=%.3f R=%.3f F1=%.3f fp=%d fn=%d",
			seed, stats.Rows, stats.AutoMerged, stats.Queued, stats.Goldens, rep.TruthClusters,
			rep.PairPrecision, rep.PairRecall, rep.PairF1, rep.FalsePositives, rep.FalseNegatives)
		if rep.PairPrecision < 0.9 {
			t.Errorf("seed %d precision %.3f", seed, rep.PairPrecision)
		}
		if rep.PairRecall < 0.5 {
			t.Errorf("seed %d recall %.3f", seed, rep.PairRecall)
		}
	}
}
