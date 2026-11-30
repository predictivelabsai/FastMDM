// Package pipeline runs matching, survivorship, steward decisions and demo loading.
package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/predictivelabsai/FastMDM/core/llm"
	"github.com/predictivelabsai/FastMDM/core/match"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/normalize"
	"github.com/predictivelabsai/FastMDM/core/store"
	"github.com/predictivelabsai/FastMDM/core/synth"
)

// Stats is a short summary of a match run, shown on the home and evals pages.
type Stats struct {
	Rows       int
	Candidates int
	AutoMerged int
	Queued     int
	LLMJudged  int
	Goldens    int
	Clusters   int
	LLMEnabled bool
	LLMError   string
	Seed       int64
}

type Service struct {
	Store store.Store
	LLM   *llm.Client
}

func New(st store.Store, client *llm.Client) *Service {
	return &Service{Store: st, LLM: client}
}

// LoadDemo creates a workspace, generates the bank scenario, and runs matching.
func (s *Service) LoadDemo(ctx context.Context, seed int64) (model.Workspace, Stats, error) {
	if seed == 0 {
		seed = synth.DefaultSeed
	}
	ws := model.Workspace{
		ID:        store.NewID(),
		CreatedAt: time.Now().UTC(),
		Seed:      seed,
		Label:     "Bank counterparty demo",
	}
	if err := s.Store.CreateWorkspace(ctx, ws); err != nil {
		return ws, Stats{}, err
	}
	world := synth.Generate(ws.ID, seed)
	if err := s.Store.InsertSources(ctx, world.Sources); err != nil {
		return ws, Stats{}, err
	}
	if err := s.Store.InsertRows(ctx, world.Rows); err != nil {
		return ws, Stats{}, err
	}
	if err := s.Store.InsertTruth(ctx, world.Truth); err != nil {
		return ws, Stats{}, err
	}
	_ = s.Store.InsertAudit(ctx, model.AuditEvent{
		ID: store.NewID(), WorkspaceID: ws.ID, At: time.Now().UTC(),
		Actor: "demo", Action: "demo.loaded",
		Detail: fmt.Sprintf("seed=%d rows=%d", seed, len(world.Rows)),
	})
	stats, err := s.MatchWorkspace(ctx, ws.ID)
	stats.Seed = seed
	return ws, stats, err
}

// IngestRows normalises and stores uploaded rows, then re-runs matching for the workspace.
func (s *Service) IngestRows(ctx context.Context, workspaceID string, rows []model.Row, file model.SourceFile, actor string) (Stats, error) {
	for i := range rows {
		rows[i].WorkspaceID = workspaceID
		if rows[i].ID == "" {
			rows[i].ID = store.NewID()
		}
		if rows[i].NormalizedName == "" {
			rows[i].NormalizedName = normalize.Name(rows[i].LegalName)
			if rows[i].NormalizedName == "" {
				rows[i].NormalizedName = normalize.Name(rows[i].TradingName)
			}
		}
		rows[i].LegalForm = normalize.LegalForm(rows[i].LegalName)
		rows[i].Country = normalize.Country(rows[i].Country)
		rows[i].NormalizedAddr = normalize.Address(strings.TrimSpace(rows[i].AddressLine + " " + rows[i].City + " " + rows[i].Postcode))
		rows[i].LEI = normalize.Identifier(rows[i].LEI)
		rows[i].BIC = normalize.Identifier(rows[i].BIC)
		rows[i].RegistryNumber = normalize.Identifier(rows[i].RegistryNumber)
		rows[i].RegistryCountry = normalize.Country(rows[i].RegistryCountry)
		if rows[i].FileID == "" {
			rows[i].FileID = file.ID
		}
	}
	if file.ID != "" {
		if err := s.Store.InsertFile(ctx, file); err != nil {
			return Stats{}, err
		}
	}
	if err := s.Store.InsertRows(ctx, rows); err != nil {
		return Stats{}, err
	}
	_ = s.Store.InsertAudit(ctx, model.AuditEvent{
		ID: store.NewID(), WorkspaceID: workspaceID, At: time.Now().UTC(),
		Actor: actor, Action: "source.uploaded", EntityID: file.ID,
		Detail: fmt.Sprintf("%s (%d rows)", file.Filename, len(rows)),
	})
	return s.MatchWorkspace(ctx, workspaceID)
}

// MatchWorkspace scores all rows in a workspace, auto-merges high-confidence pairs,
// queues the rest, and rebuilds golden records.
func (s *Service) MatchWorkspace(ctx context.Context, workspaceID string) (Stats, error) {
	rows, err := s.Store.ListRows(ctx, workspaceID)
	if err != nil {
		return Stats{}, err
	}
	stats := Stats{Rows: len(rows), LLMEnabled: s.LLM != nil && s.LLM.Enabled()}
	recs := make([]match.Record, len(rows))
	byID := map[string]model.Row{}
	for i, r := range rows {
		byID[r.ID] = r
		recs[i] = toRecord(r)
	}

	existing, err := s.Store.ListCandidates(ctx, workspaceID)
	if err != nil {
		return stats, err
	}
	prev := map[string]model.Candidate{}
	pairKey := func(a, b string) string {
		if a > b {
			a, b = b, a
		}
		return a + "|" + b
	}
	for _, c := range existing {
		prev[pairKey(c.LeftID, c.RightID)] = c
	}
	closedTasks, err := s.Store.ListTasks(ctx, workspaceID, "")
	if err != nil {
		return stats, err
	}

	pairs := blockedPairs(recs)
	var cands []model.Candidate
	var tasks []model.StewardTask
	uf := match.NewUnionFind(rowIDs(rows))

	for _, p := range pairs {
		a, b := recs[p[0]], recs[p[1]]
		f := match.Score(a, b)
		band := match.Decision(f)
		if band == "reject" {
			continue
		}
		feat, _ := json.Marshal(f)
		c := model.Candidate{
			ID:           store.NewID(),
			WorkspaceID:  workspaceID,
			LeftID:       a.ID,
			RightID:      b.ID,
			Score:        f.Combined,
			FeaturesJSON: string(feat),
			Rule:         f.Rule,
			Proposed:     band,
			Status:       "queued",
			DecidedBy:    "rule",
		}
		if old, ok := prev[pairKey(a.ID, b.ID)]; ok && (old.Status == "approved" || old.Status == "rejected" || old.DecidedBy == "steward") {
			c.ID, c.Status, c.DecidedBy, c.Explanation, c.Proposed = old.ID, old.Status, old.DecidedBy, old.Explanation, old.Proposed
			if c.Status == "approved" || c.Status == "auto_merged" {
				uf.Union(a.ID, b.ID)
				stats.AutoMerged++
			}
			cands = append(cands, c)
			continue
		}
		if band == "merge" {
			c.Status = "auto_merged"
			c.Explanation = ruleExplain(f)
			uf.Union(a.ID, b.ID)
			stats.AutoMerged++
		} else {
			// Mid-band: ask the LLM when configured.
			if stats.LLMEnabled && !f.Conflict {
				v, err := s.LLM.Adjudicate(ctx, toPair(byID[a.ID]), toPair(byID[b.ID]))
				if err != nil {
					if stats.LLMError == "" {
						stats.LLMError = err.Error()
					}
					c.Explanation = "LLM unavailable; sent to the steward queue."
				} else {
					stats.LLMJudged++
					c.DecidedBy = "llm"
					c.Explanation = v.Reason
					switch v.Decision {
					case "merge":
						c.Status = "auto_merged"
						c.Proposed = "merge"
						uf.Union(a.ID, b.ID)
						stats.AutoMerged++
					case "distinct":
						c.Status = "rejected"
						c.Proposed = "reject"
					default:
						c.Status = "queued"
						c.Explanation = v.Reason
					}
				}
			} else if c.Explanation == "" {
				c.Explanation = ruleExplain(f)
			}
			if c.Status == "queued" {
				stats.Queued++
				tasks = append(tasks, model.StewardTask{
					ID: store.NewID(), WorkspaceID: workspaceID, CandidateID: c.ID,
					Status: "open", LeftID: a.ID, RightID: b.ID,
				})
			}
		}
		cands = append(cands, c)
	}

	// Also honour previously approved steward decisions if we re-run after an upload.
	// (Fresh demo has none yet.)

	// Keep historical steward tasks so the audit of decisions is not wiped on a re-run.
	seenTaskCand := map[string]bool{}
	for _, t := range tasks {
		seenTaskCand[t.CandidateID] = true
	}
	for _, t := range closedTasks {
		if t.Status != "open" {
			tasks = append(tasks, t)
			seenTaskCand[t.CandidateID] = true
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if err := s.Store.ReplaceCandidates(ctx, workspaceID, cands); err != nil {
		return stats, err
	}
	if err := s.Store.ReplaceTasks(ctx, workspaceID, tasks); err != nil {
		return stats, err
	}
	stats.Candidates = len(cands)
	if err := s.rebuildFromUnion(ctx, workspaceID, rows, uf, "rule"); err != nil {
		return stats, err
	}
	goldens, _ := s.Store.ListGoldens(ctx, workspaceID)
	clusters, _ := s.Store.ListClusters(ctx, workspaceID)
	stats.Goldens = len(goldens)
	stats.Clusters = len(clusters)
	_ = s.Store.InsertAudit(ctx, model.AuditEvent{
		ID: store.NewID(), WorkspaceID: workspaceID, At: time.Now().UTC(),
		Actor: "system", Action: "match.ran",
		Detail: fmt.Sprintf("candidates=%d auto=%d queued=%d llm=%d", stats.Candidates, stats.AutoMerged, stats.Queued, stats.LLMJudged),
	})
	return stats, nil
}

func (s *Service) rebuildFromUnion(ctx context.Context, workspaceID string, rows []model.Row, uf *match.UnionFind, reason string) error {
	groups := uf.Clusters()
	var clusters []model.Cluster
	// Stable cluster IDs: sort member IDs and hash-like join is messy; new IDs each rebuild is OK
	// as long as we also rebuild goldens and lineage in the same step.
	for _, members := range groups {
		sort.Strings(members)
		clusters = append(clusters, model.Cluster{ID: store.NewID(), WorkspaceID: workspaceID, MemberIDs: members})
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].MemberIDs[0] < clusters[j].MemberIDs[0] })
	if err := s.Store.ReplaceClusters(ctx, workspaceID, clusters); err != nil {
		return err
	}
	goldens, attrs, lineage := survivorship(workspaceID, rows, clusters)
	linkParents(goldens, rows, clusters)
	if err := s.Store.ReplaceGoldens(ctx, workspaceID, goldens, attrs); err != nil {
		return err
	}
	return s.Store.InsertLineage(ctx, lineage)
}

// unionFromStore rebuilds a union-find from auto-merged and approved candidates,
// minus rejected/split pairs (those simply never union).
func (s *Service) unionFromStore(ctx context.Context, workspaceID string, rows []model.Row) (*match.UnionFind, error) {
	uf := match.NewUnionFind(rowIDs(rows))
	cands, err := s.Store.ListCandidates(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, c := range cands {
		if c.Status == "auto_merged" || c.Status == "approved" {
			uf.Union(c.LeftID, c.RightID)
		}
	}
	return uf, nil
}

// Decide applies a steward action to a task: approve, reject, or split.
func (s *Service) Decide(ctx context.Context, workspaceID, taskID, action, actor string) error {
	task, err := s.Store.GetTask(ctx, workspaceID, taskID)
	if err != nil {
		return err
	}
	cand, err := s.Store.GetCandidate(ctx, workspaceID, task.CandidateID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	task.DecidedAt = &now
	switch action {
	case "approve":
		task.Status = "approved"
		cand.Status = "approved"
		cand.DecidedBy = "steward"
		cand.Proposed = "merge"
	case "reject":
		task.Status = "rejected"
		cand.Status = "rejected"
		cand.DecidedBy = "steward"
		cand.Proposed = "reject"
	case "split":
		task.Status = "split"
		cand.Status = "rejected"
		cand.DecidedBy = "steward"
		cand.Proposed = "reject"
		cand.Explanation = "Steward split the pair; they stay in separate golden records."
	default:
		return fmt.Errorf("unknown action %q", action)
	}
	if err := s.Store.UpdateTask(ctx, task); err != nil {
		return err
	}
	if err := s.Store.UpdateCandidate(ctx, cand); err != nil {
		return err
	}
	rows, err := s.Store.ListRows(ctx, workspaceID)
	if err != nil {
		return err
	}
	uf, err := s.unionFromStore(ctx, workspaceID, rows)
	if err != nil {
		return err
	}
	if err := s.rebuildFromUnion(ctx, workspaceID, rows, uf, "steward"); err != nil {
		return err
	}
	return s.Store.InsertAudit(ctx, model.AuditEvent{
		ID: store.NewID(), WorkspaceID: workspaceID, At: now,
		Actor: actor, Action: "steward." + action, EntityID: task.ID,
		Detail: fmt.Sprintf("candidate %s (%s vs %s)", cand.ID, cand.LeftID, cand.RightID),
	})
}

func survivorship(workspaceID string, rows []model.Row, clusters []model.Cluster) ([]model.Golden, []model.GoldenAttr, []model.LineageEvent) {
	byID := map[string]model.Row{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	var goldens []model.Golden
	var attrs []model.GoldenAttr
	var lineage []model.LineageEvent
	now := time.Now().UTC()
	for _, cl := range clusters {
		members := make([]model.Row, 0, len(cl.MemberIDs))
		for _, id := range cl.MemberIDs {
			if r, ok := byID[id]; ok {
				members = append(members, r)
			}
		}
		if len(members) == 0 {
			continue
		}
		g := model.Golden{ID: store.NewID(), WorkspaceID: workspaceID, ClusterID: cl.ID, Version: 1}
		add := func(name, value, rule, rowID, slug, fileID string) {
			if value == "" {
				return
			}
			attrs = append(attrs, model.GoldenAttr{GoldenID: g.ID, Name: name, Value: value, Rule: rule, SourceRowID: rowID, SourceSlug: slug, FileID: fileID})
			lineage = append(lineage, model.LineageEvent{
				ID: store.NewID(), WorkspaceID: workspaceID, At: now, GoldenID: g.ID,
				Attr: name, Value: value, Rule: rule, SourceRowID: rowID, SourceSlug: slug, FileID: fileID, Version: 1,
			})
		}
		// Identifiers: first non-empty LEI, then registry, then BIC, any source.
		if r, ok := firstWith(members, func(r model.Row) string { return r.LEI }); ok {
			g.LEI = r.LEI
			add("lei", r.LEI, "official_identifier:lei", r.ID, r.SourceSlug, r.FileID)
		}
		if r, ok := firstWith(members, func(r model.Row) string { return r.RegistryNumber }); ok {
			g.RegistryNumber = r.RegistryNumber
			add("registry_number", r.RegistryNumber, "official_identifier:registry", r.ID, r.SourceSlug, r.FileID)
		}
		if r, ok := firstWith(members, func(r model.Row) string { return r.BIC }); ok {
			g.BIC = r.BIC
			add("bic", r.BIC, "official_identifier:bic", r.ID, r.SourceSlug, r.FileID)
		}
		// Name and address: KYC, then core banking, then markets, then payments.
		if r, ok := bestSource(members, func(r model.Row) string { return r.LegalName }); ok {
			g.LegalName = r.LegalName
			add("legal_name", r.LegalName, "survivorship:source_rank:"+r.SourceSlug, r.ID, r.SourceSlug, r.FileID)
		}
		if r, ok := bestSource(members, func(r model.Row) string { return r.TradingName }); ok {
			g.TradingName = r.TradingName
			add("trading_name", r.TradingName, "survivorship:source_rank:"+r.SourceSlug, r.ID, r.SourceSlug, r.FileID)
		}
		if r, ok := bestSource(members, func(r model.Row) string { return r.AddressLine }); ok {
			g.AddressLine, g.City, g.Postcode, g.Country = r.AddressLine, r.City, r.Postcode, r.Country
			add("address", strings.TrimSpace(r.AddressLine+", "+r.City+" "+r.Postcode), "survivorship:source_rank:"+r.SourceSlug, r.ID, r.SourceSlug, r.FileID)
			add("country", r.Country, "survivorship:source_rank:"+r.SourceSlug, r.ID, r.SourceSlug, r.FileID)
		} else if r, ok := bestSource(members, func(r model.Row) string { return r.Country }); ok {
			g.Country = r.Country
			add("country", r.Country, "survivorship:source_rank:"+r.SourceSlug, r.ID, r.SourceSlug, r.FileID)
		}
		if r, ok := firstWith(members, func(r model.Row) string { return r.ParentName }); ok {
			g.ParentName = r.ParentName
			add("parent_name", r.ParentName, "source_field:parent_name", r.ID, r.SourceSlug, r.FileID)
		}
		goldens = append(goldens, g)
	}
	return goldens, attrs, lineage
}

func linkParents(goldens []model.Golden, rows []model.Row, clusters []model.Cluster) {
	// Map a source row to its golden, then if a golden has ParentName, point at the golden
	// whose legal or trading name best matches that parent (Jaro-Winkler >= 0.92).
	rowToGolden := map[string]string{}
	for i, g := range goldens {
		_ = i
		for _, cl := range clusters {
			if cl.ID == g.ClusterID {
				for _, id := range cl.MemberIDs {
					rowToGolden[id] = g.ID
				}
			}
		}
	}
	for i := range goldens {
		if goldens[i].ParentName == "" {
			continue
		}
		want := normalize.Name(goldens[i].ParentName)
		bestID, best := "", 0.0
		for _, og := range goldens {
			if og.ID == goldens[i].ID {
				continue
			}
			s := match.JaroWinkler(want, normalize.Name(og.LegalName))
			if t := match.JaroWinkler(want, normalize.Name(og.TradingName)); t > s {
				s = t
			}
			if s > best {
				best, bestID = s, og.ID
			}
		}
		if best >= 0.92 {
			goldens[i].ParentGoldenID = bestID
		}
	}
}

func firstWith(rows []model.Row, val func(model.Row) string) (model.Row, bool) {
	for _, r := range rows {
		if val(r) != "" {
			return r, true
		}
	}
	return model.Row{}, false
}

func bestSource(rows []model.Row, val func(model.Row) string) (model.Row, bool) {
	best, found := model.Row{}, false
	bestRank := 99
	for _, r := range rows {
		if val(r) == "" {
			continue
		}
		rank, ok := model.SourceRank[r.SourceSlug]
		if !ok {
			rank = 50
		}
		if !found || rank < bestRank {
			best, bestRank, found = r, rank, true
		}
	}
	return best, found
}

func toRecord(r model.Row) match.Record {
	return match.Record{
		ID: r.ID, NormalizedName: r.NormalizedName, LegalForm: r.LegalForm, Country: r.Country,
		Address: r.NormalizedAddr, LEI: r.LEI, BIC: r.BIC, RegistryNumber: r.RegistryNumber,
		RegistryCountry: r.RegistryCountry,
	}
}

func toPair(r model.Row) llm.Pair {
	return llm.Pair{
		LegalName: r.LegalName, TradingName: r.TradingName, Country: r.Country,
		Address: r.AddressLine, City: r.City, Postcode: r.Postcode,
		LEI: r.LEI, BIC: r.BIC, Registry: r.RegistryNumber, ParentName: r.ParentName,
		Source: r.SourceSlug,
	}
}

func rowIDs(rows []model.Row) []string {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func blockedPairs(recs []match.Record) [][2]int {
	// Block by Soundex + country, and also by official identifiers, so a shared LEI still matches
	// across slightly different names.
	blocks := map[string][]int{}
	idIndex := map[string][]int{}
	for i, r := range recs {
		sx := match.Soundex(r.NormalizedName)
		country := normalize.Country(r.Country)
		prefix := r.NormalizedName
		if rs := []rune(prefix); len(rs) > 3 {
			prefix = string(rs[:3])
		}
		k := country + "|" + sx
		blocks[k] = append(blocks[k], i)
		// A looser name prefix block (same country) catches some Soundex misses.
		blocks["p|"+country+"|"+prefix] = append(blocks["p|"+country+"|"+prefix], i)
		if r.LEI != "" {
			idIndex["lei:"+normalize.Identifier(r.LEI)] = append(idIndex["lei:"+normalize.Identifier(r.LEI)], i)
		}
		if r.BIC != "" {
			idIndex["bic:"+normalize.Identifier(r.BIC)] = append(idIndex["bic:"+normalize.Identifier(r.BIC)], i)
		}
		if r.RegistryNumber != "" {
			idIndex["reg:"+normalize.Country(r.RegistryCountry)+":"+normalize.Identifier(r.RegistryNumber)] = append(idIndex["reg:"+normalize.Country(r.RegistryCountry)+":"+normalize.Identifier(r.RegistryNumber)], i)
		}
	}
	seen := map[[2]int]bool{}
	var out [][2]int
	addGroup := func(idx []int) {
		for i := 0; i < len(idx); i++ {
			for j := i + 1; j < len(idx); j++ {
				a, b := idx[i], idx[j]
				if a > b {
					a, b = b, a
				}
				pair := [2]int{a, b}
				if !seen[pair] {
					seen[pair] = true
					out = append(out, pair)
				}
			}
		}
	}
	for _, idx := range blocks {
		addGroup(idx)
	}
	for _, idx := range idIndex {
		addGroup(idx)
	}
	return out
}

func ruleExplain(f match.Features) string {
	switch {
	case f.Conflict:
		return "Official identifiers conflict, so this pair was sent to a steward rather than auto-merged."
	case f.Rule == "exact_lei":
		return "The two records share the same LEI."
	case f.Rule == "exact_bic":
		return "The two records share the same BIC."
	case f.Rule == "exact_registry":
		return "The two records share the same company registry number in the same country."
	default:
		return fmt.Sprintf("Fuzzy name similarity is %.2f (Jaro-Winkler %.2f, tokens %.2f, address %.2f).", f.Combined, f.NameJW, f.TokenJaccard, f.AddressJW)
	}
}
