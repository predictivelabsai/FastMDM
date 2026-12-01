// Package pipeline runs matching, survivorship, steward decisions and demo loading.
package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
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
	Implied    int
	// RuleRejected counts mid-band pairs kept apart by a hard rule (different LEIs).
	RuleRejected int
	Goldens      int
	Clusters     int
	LLMEnabled   bool
	LLMError     string
	Seed         int64
}

type Service struct {
	Store store.Store
	LLM   *llm.Client
	// NoLLMOnMatch skips LLM adjudication during matching (the chat agent can still
	// ask the model about one pair). Useful when a fast demo load matters more.
	NoLLMOnMatch bool
}

func New(st store.Store, client *llm.Client) *Service {
	return &Service{Store: st, LLM: client}
}

// LoadDemo creates a workspace, generates the bank scenario, and runs matching.
func (s *Service) LoadDemo(ctx context.Context, seed int64) (model.Workspace, Stats, error) {
	return s.LoadDemoFor(ctx, seed, "")
}

// ResetDemo replaces everything in workspace id with a fresh demo world, keeping
// the same id (so the browser cookie stays valid) and owner.
func (s *Service) ResetDemo(ctx context.Context, id, owner string, seed int64) (model.Workspace, Stats, error) {
	if err := s.Store.DeleteWorkspace(ctx, id); err != nil {
		return model.Workspace{}, Stats{}, err
	}
	return s.loadDemo(ctx, id, seed, owner)
}

// LoadDemoFor is LoadDemo with the workspace owned by owner (the signed-in email).
func (s *Service) LoadDemoFor(ctx context.Context, seed int64, owner string) (model.Workspace, Stats, error) {
	return s.loadDemo(ctx, store.NewID(), seed, owner)
}

// CreateEmpty makes an empty workspace owned by owner (for a chat that has not loaded data yet).
func (s *Service) CreateEmpty(ctx context.Context, owner string) (model.Workspace, error) {
	ws := model.Workspace{ID: store.NewID(), CreatedAt: time.Now().UTC(), Label: "Empty workspace", Owner: owner}
	return ws, s.Store.CreateWorkspace(ctx, ws)
}

func (s *Service) loadDemo(ctx context.Context, id string, seed int64, owner string) (model.Workspace, Stats, error) {
	if seed == 0 {
		seed = synth.DefaultSeed
	}
	ws := model.Workspace{
		ID:        id,
		CreatedAt: time.Now().UTC(),
		Seed:      seed,
		Label:     "Bank counterparty demo",
		Owner:     owner,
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
	stats := Stats{Rows: len(rows), LLMEnabled: s.LLM != nil && s.LLM.Enabled() && !s.NoLLMOnMatch}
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
	for _, c := range existing {
		prev[pairKey(c.LeftID, c.RightID)] = c
	}
	closedTasks, err := s.Store.ListTasks(ctx, workspaceID, "")
	if err != nil {
		return stats, err
	}

	type scored struct {
		a, b match.Record
		f    match.Features
		band string
	}
	var all []scored
	for _, p := range blockedPairs(recs) {
		a, b := recs[p[0]], recs[p[1]]
		f := match.Score(a, b)
		band := match.Decision(f)
		if band == "reject" {
			continue
		}
		all = append(all, scored{a, b, f, band})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].f.Combined > all[j].f.Combined })

	uf := match.NewUnionFind(rowIDs(rows))
	var cands []model.Candidate
	var tasks []model.StewardTask
	newCand := func(x scored) model.Candidate {
		feat, _ := json.Marshal(x.f)
		return model.Candidate{
			ID: store.NewID(), WorkspaceID: workspaceID, LeftID: x.a.ID, RightID: x.b.ID,
			Score: x.f.Combined, FeaturesJSON: string(feat), Rule: x.f.Rule, Proposed: x.band,
			Status: "queued", DecidedBy: "rule",
		}
	}

	// Pass 1: honour earlier steward decisions and apply high-confidence rule merges.
	var mid []scored
	for _, x := range all {
		c := newCand(x)
		if old, ok := prev[pairKey(x.a.ID, x.b.ID)]; ok && (old.DecidedBy == "steward" || old.DecidedBy == "llm") {
			c.ID, c.Status, c.DecidedBy, c.Explanation, c.Proposed = old.ID, old.Status, old.DecidedBy, old.Explanation, old.Proposed
			if c.Status == "approved" || c.Status == "auto_merged" {
				uf.Union(x.a.ID, x.b.ID)
				stats.AutoMerged++
			}
			cands = append(cands, c)
			continue
		}
		if x.band == "merge" {
			c.Status = "auto_merged"
			c.Explanation = ruleExplain(x.f)
			uf.Union(x.a.ID, x.b.ID)
			stats.AutoMerged++
			cands = append(cands, c)
			continue
		}
		mid = append(mid, x)
	}

	// Pass 2: mid-band pairs. Pairs already linked through other merges are "implied"
	// and do not reach the queue. The rest go to the LLM (bounded, concurrent) or the queue.
	var open []scored
	for _, x := range mid {
		if x.a.LEI != "" && x.b.LEI != "" && x.a.LEI != x.b.LEI {
			// Two different LEIs are two different legal entities (GLEIF assigns one LEI per entity).
			c := newCand(x)
			c.Status, c.Proposed = "rejected", "reject"
			c.Rule = "lei_conflict"
			c.Explanation = "Different LEIs, so these are separate legal entities (often a parent and its subsidiary or a sibling)."
			stats.RuleRejected++
			cands = append(cands, c)
			continue
		}
		if uf.Find(x.a.ID) == uf.Find(x.b.ID) {
			c := newCand(x)
			c.Status = "implied"
			c.Explanation = "Already linked to the same golden record through other matches."
			stats.Implied++
			cands = append(cands, c)
			continue
		}
		open = append(open, x)
	}
	// Likely matches first: pairs without an identifier conflict lead the queue.
	sort.SliceStable(open, func(i, j int) bool { return !open[i].f.Conflict && open[j].f.Conflict })
	verdicts := make([]*llm.Verdict, len(open))
	if stats.LLMEnabled {
		verdicts, stats.LLMError = s.adjudicate(ctx, len(open), func(i int) (llm.Pair, llm.Pair, bool) {
			return toPair(byID[open[i].a.ID]), toPair(byID[open[i].b.ID]), !open[i].f.Conflict
		})
	}
	for i, x := range open {
		c := newCand(x)
		if v := verdicts[i]; v != nil {
			stats.LLMJudged++
			c.DecidedBy = "llm"
			c.Explanation = v.Reason
			switch v.Decision {
			case "merge":
				c.Status, c.Proposed = "auto_merged", "merge"
				uf.Union(x.a.ID, x.b.ID)
				stats.AutoMerged++
			case "distinct":
				c.Status, c.Proposed = "rejected", "reject"
			default:
				c.DecidedBy = "rule"
			}
		} else if stats.LLMEnabled && !x.f.Conflict {
			c.Explanation = "LLM unavailable or over budget; sent to the steward queue. " + ruleExplain(x.f)
		} else {
			c.Explanation = ruleExplain(x.f)
		}
		if c.Status == "queued" {
			if uf.Find(x.a.ID) == uf.Find(x.b.ID) {
				c.Status = "implied"
				c.Explanation = "Already linked to the same golden record through other matches."
				stats.Implied++
			} else {
				stats.Queued++
				tasks = append(tasks, model.StewardTask{
					ID: store.NewID(), WorkspaceID: workspaceID, CandidateID: c.ID,
					Status: "open", LeftID: x.a.ID, RightID: x.b.ID,
				})
			}
		}
		cands = append(cands, c)
	}

	// Keep historical steward tasks so the record of decisions survives a re-run.
	for _, t := range closedTasks {
		if t.Status != "open" {
			tasks = append(tasks, t)
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })
	if err := s.Store.ReplaceCandidates(ctx, workspaceID, cands); err != nil {
		return stats, err
	}
	if err := s.Store.ReplaceTasks(ctx, workspaceID, tasks); err != nil {
		return stats, err
	}
	stats.Candidates = len(cands)
	if err := s.rebuildFromUnion(ctx, workspaceID, rows, uf, "match"); err != nil {
		return stats, err
	}
	goldens, _ := s.Store.ListGoldens(ctx, workspaceID)
	clusters, _ := s.Store.ListClusters(ctx, workspaceID)
	stats.Goldens = len(goldens)
	stats.Clusters = len(clusters)
	_ = s.Store.InsertAudit(ctx, model.AuditEvent{
		ID: store.NewID(), WorkspaceID: workspaceID, At: time.Now().UTC(),
		Actor: "system", Action: "match.ran",
		Detail: fmt.Sprintf("candidates=%d auto=%d implied=%d rule_rejected=%d queued=%d llm=%d", stats.Candidates, stats.AutoMerged, stats.Implied, stats.RuleRejected, stats.Queued, stats.LLMJudged),
	})
	return stats, nil
}

// LLM budget for one match run: at most LLMMaxPairs calls, LLMWorkers at a time,
// and LLMBudget of wall time. Pairs left over go to the steward queue.
var (
	LLMMaxPairs = 80
	LLMWorkers  = 6
	LLMBudget   = 40 * time.Second
)

func pairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// stableID derives a UUID-shaped id from parts so golden and cluster ids survive rebuilds.
func stableID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	b := h[:16]
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (s *Service) rebuildFromUnion(ctx context.Context, workspaceID string, rows []model.Row, uf *match.UnionFind, decisionID string) error {
	groups := uf.Clusters()
	var clusters []model.Cluster
	for _, members := range groups {
		sort.Strings(members)
		clusters = append(clusters, model.Cluster{ID: stableID("cluster", workspaceID, members[0]), WorkspaceID: workspaceID, MemberIDs: members})
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].MemberIDs[0] < clusters[j].MemberIDs[0] })

	// Previous goldens, so unchanged records keep their version and do not get duplicate lineage.
	prevGoldens, _ := s.Store.ListGoldens(ctx, workspaceID)
	prevVersion := map[string]int{}
	prevAttr := map[string]map[string]string{}
	for _, g := range prevGoldens {
		prevVersion[g.ID] = g.Version
		attrs, _ := s.Store.ListGoldenAttrs(ctx, g.ID)
		m := map[string]string{}
		for _, a := range attrs {
			m[a.Name] = a.Value + "\x00" + a.SourceRowID
		}
		prevAttr[g.ID] = m
	}

	if err := s.Store.ReplaceClusters(ctx, workspaceID, clusters); err != nil {
		return err
	}
	goldens, attrs, lineage := survivorship(workspaceID, rows, clusters)
	linkParents(goldens, rows, clusters)

	byGolden := map[string][]model.GoldenAttr{}
	for _, a := range attrs {
		byGolden[a.GoldenID] = append(byGolden[a.GoldenID], a)
	}
	changedAttr := map[string]map[string]bool{}
	for i := range goldens {
		g := &goldens[i]
		old, existed := prevAttr[g.ID]
		changed := map[string]bool{}
		for _, a := range byGolden[g.ID] {
			if !existed || old[a.Name] != a.Value+"\x00"+a.SourceRowID {
				changed[a.Name] = true
			}
		}
		if existed && len(old) != len(byGolden[g.ID]) {
			changed["_shape"] = true
		}
		switch {
		case !existed:
			g.Version = 1
		case len(changed) > 0:
			g.Version = prevVersion[g.ID] + 1
		default:
			g.Version = prevVersion[g.ID]
		}
		changedAttr[g.ID] = changed
	}
	version := map[string]int{}
	for _, g := range goldens {
		version[g.ID] = g.Version
	}
	var keep []model.LineageEvent
	for _, ev := range lineage {
		if changedAttr[ev.GoldenID][ev.Attr] {
			ev.Version = version[ev.GoldenID]
			ev.DecisionID = decisionID
			keep = append(keep, ev)
		}
	}
	if err := s.Store.ReplaceGoldens(ctx, workspaceID, goldens, attrs); err != nil {
		return err
	}
	return s.Store.InsertLineage(ctx, keep)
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
	if task.Status != "open" {
		return fmt.Errorf("task already decided (%s)", task.Status)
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
	if err := s.rebuildFromUnion(ctx, workspaceID, rows, uf, task.ID); err != nil {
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
		g := model.Golden{ID: stableID("golden", workspaceID, cl.MemberIDs[0]), WorkspaceID: workspaceID, ClusterID: cl.ID, Version: 1}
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

// adjudicate asks the model about up to LLMMaxPairs pairs, LLMWorkers at a time,
// within LLMBudget. It returns one verdict per pair (nil when skipped or failed)
// and the first error text seen.
func (s *Service) adjudicate(ctx context.Context, n int, pair func(i int) (llm.Pair, llm.Pair, bool)) ([]*llm.Verdict, string) {
	out := make([]*llm.Verdict, n)
	if n == 0 {
		return out, ""
	}
	bctx, cancel := context.WithTimeout(ctx, LLMBudget)
	defer cancel()
	var mu sync.Mutex
	firstErr := ""
	sem := make(chan struct{}, LLMWorkers)
	var wg sync.WaitGroup
	asked := 0
	for i := 0; i < n && asked < LLMMaxPairs; i++ {
		l, r, ok := pair(i)
		if !ok {
			continue
		}
		asked++
		wg.Add(1)
		go func(i int, l, r llm.Pair) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-bctx.Done():
				return
			}
			defer func() { <-sem }()
			v, err := s.LLM.Adjudicate(bctx, l, r)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == "" {
					firstErr = err.Error()
				}
				return
			}
			out[i] = &v
		}(i, l, r)
	}
	wg.Wait()
	return out, firstErr
}
