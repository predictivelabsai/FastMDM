// Package eval scores predicted clusters against hidden ground truth.
package eval

import (
	"context"
	"fmt"
	"math"

	"github.com/predictivelabsai/FastMDM/core/store"
)

// Report is the precision / recall summary shown on the evals page.
type Report struct {
	Rows           int     `json:"rows"`
	TruthClusters  int     `json:"truth_clusters"`
	PredClusters   int     `json:"pred_clusters"`
	PairPrecision  float64 `json:"pair_precision"`
	PairRecall     float64 `json:"pair_recall"`
	PairF1         float64 `json:"pair_f1"`
	TruePairs      int     `json:"true_pairs"`
	PredictedPairs int     `json:"predicted_pairs"`
	TruePositives  int     `json:"true_positives"`
	FalsePositives int     `json:"false_positives"`
	FalseNegatives int     `json:"false_negatives"`
	Available      bool    `json:"available"`
	Note           string  `json:"note"`
}

// Run compares predicted clusters to eval_truth. If no truth is stored (an
// uploaded-only workspace), Available is false.
func Run(ctx context.Context, st store.Store, workspaceID string) (Report, error) {
	truth, err := st.ListTruth(ctx, workspaceID)
	if err != nil {
		return Report{}, err
	}
	clusters, err := st.ListClusters(ctx, workspaceID)
	if err != nil {
		return Report{}, err
	}
	rows, err := st.ListRows(ctx, workspaceID)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Rows: len(rows), PredClusters: len(clusters)}
	if len(truth) == 0 {
		rep.Note = "No hidden ground truth is stored for this workspace (typical for a raw Excel upload). Load the bank demo to score precision and recall."
		return rep, nil
	}
	rep.Available = true
	truthOf := map[string]string{}
	truthGroups := map[string][]string{}
	for _, t := range truth {
		truthOf[t.RowID] = t.ClusterKey
		truthGroups[t.ClusterKey] = append(truthGroups[t.ClusterKey], t.RowID)
	}
	rep.TruthClusters = len(truthGroups)

	predOf := map[string]string{}
	for _, c := range clusters {
		for _, id := range c.MemberIDs {
			predOf[id] = c.ID
		}
	}

	ids := make([]string, 0, len(truth))
	for _, t := range truth {
		ids = append(ids, t.RowID)
	}
	tp, fp, predN, trueN := 0, 0, 0, 0
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			a, b := ids[i], ids[j]
			sameTruth := truthOf[a] != "" && truthOf[a] == truthOf[b]
			samePred := predOf[a] != "" && predOf[a] == predOf[b]
			if sameTruth {
				trueN++
			}
			if samePred {
				predN++
			}
			if sameTruth && samePred {
				tp++
			} else if samePred && !sameTruth {
				fp++
			}
		}
	}
	fn := trueN - tp
	rep.TruePairs, rep.PredictedPairs = trueN, predN
	rep.TruePositives, rep.FalsePositives, rep.FalseNegatives = tp, fp, fn
	if predN > 0 {
		rep.PairPrecision = float64(tp) / float64(predN)
	}
	if trueN > 0 {
		rep.PairRecall = float64(tp) / float64(trueN)
	}
	if rep.PairPrecision+rep.PairRecall > 0 {
		rep.PairF1 = 2 * rep.PairPrecision * rep.PairRecall / (rep.PairPrecision + rep.PairRecall)
	}
	return rep, nil
}

// Pct formats a 0..1 rate as a percentage with one decimal.
func Pct(v float64) string {
	if math.IsNaN(v) {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", v*100)
}
