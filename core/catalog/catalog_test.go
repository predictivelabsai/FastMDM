package catalog

import (
	"context"
	"testing"

	"github.com/predictivelabsai/FastMDM/core/pipeline"
	"github.com/predictivelabsai/FastMDM/core/store"
)

func TestLEIChecksum(t *testing.T) {
	// Real LEIs (GLEIF): JPMorgan Chase Bank N.A., Barclays Bank PLC.
	for _, l := range []string{"7H6GLXDRUGQFU57RNE97", "G5GSEF7VJP5I7OUK5573"} {
		if !ValidLEIChecksum(l) {
			t.Errorf("%s should validate", l)
		}
	}
	if ValidLEIChecksum("549300NORDTIDEE00001") {
		t.Error("invented LEI validated")
	}
	if ValidLEIFormat("abc") || !ValidBIC("HABAEE2X") || !ValidBIC("UBSWCHZH80A") || ValidBIC("HAB1EE2X") {
		t.Error("format checks")
	}
}

func TestLineageGraphConsistent(t *testing.T) {
	for _, e := range Edges() {
		if _, ok := AssetByKey(e.From); !ok {
			t.Errorf("edge from unknown %s", e.From)
		}
		if _, ok := AssetByKey(e.To); !ok {
			t.Errorf("edge to unknown %s", e.To)
		}
	}
	for _, a := range Assets() {
		for _, k := range a.Terms {
			if _, ok := TermByKey(k); !ok {
				t.Errorf("%s uses unknown term %s", a.Key, k)
			}
		}
	}
	if len(Upstream("mdm_golden")) == 0 || len(Downstream("mdm_golden")) == 0 {
		t.Error("golden should have both directions")
	}
}

func TestSearch(t *testing.T) {
	hits := Search("lei")
	if len(hits) == 0 || hits[0].Score < 2 {
		t.Fatalf("hits %+v", hits)
	}
	found := false
	for _, h := range Search("ultimate parent exposure") {
		if h.Key == "snow_risk_exposure" {
			found = true
		}
	}
	if !found {
		t.Error("exposure view not found")
	}
}

func TestComputeMetrics(t *testing.T) {
	st := store.NewMemory()
	svc := pipeline.New(st, nil)
	ws, _, err := svc.LoadDemo(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	vals, err := Compute(context.Background(), st, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, v := range vals {
		got[v.Metric.Key] = v.Value
	}
	if got["golden_records"] < 40 || got["source_rows"] < 150 || got["duplicate_rate"] <= 0.5 || got["pair_precision"] < 0.95 {
		t.Fatalf("metrics %+v", got)
	}
	if got["lei_valid_rate"] <= 0 || got["lei_valid_rate"] >= 1 {
		t.Fatalf("lei validity should be partial on the demo: %v", got["lei_valid_rate"])
	}
}
