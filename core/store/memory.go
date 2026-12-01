package store

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/predictivelabsai/FastMDM/core/model"
)

// Memory is an in-process store. Safe for concurrent use.
type Memory struct {
	mu       sync.RWMutex
	ws       map[string]model.Workspace
	sources  map[string][]model.Source
	files    map[string][]model.SourceFile
	rows     map[string][]model.Row
	rowIndex map[string]model.Row // workspaceID+"/"+id
	truth    map[string][]model.EvalTruth
	cands    map[string][]model.Candidate
	tasks    map[string][]model.StewardTask
	clusters map[string][]model.Cluster
	goldens  map[string][]model.Golden
	attrs    map[string][]model.GoldenAttr // goldenID
	lineage  map[string][]model.LineageEvent
	audit    map[string][]model.AuditEvent
	users    map[string]model.User
}

func NewMemory() *Memory {
	return &Memory{
		ws:       map[string]model.Workspace{},
		sources:  map[string][]model.Source{},
		files:    map[string][]model.SourceFile{},
		rows:     map[string][]model.Row{},
		rowIndex: map[string]model.Row{},
		truth:    map[string][]model.EvalTruth{},
		cands:    map[string][]model.Candidate{},
		tasks:    map[string][]model.StewardTask{},
		clusters: map[string][]model.Cluster{},
		goldens:  map[string][]model.Golden{},
		attrs:    map[string][]model.GoldenAttr{},
		lineage:  map[string][]model.LineageEvent{},
		audit:    map[string][]model.AuditEvent{},
		users:    map[string]model.User{},
	}
}

func (m *Memory) Kind() string { return "memory" }
func (m *Memory) Close()       {}

func key(ws, id string) string { return ws + "/" + id }

func (m *Memory) CreateWorkspace(_ context.Context, ws model.Workspace) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ws[ws.ID] = ws
	return nil
}

func (m *Memory) GetWorkspace(_ context.Context, id string) (model.Workspace, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ws, ok := m.ws[id]
	if !ok {
		return model.Workspace{}, ErrNotFound
	}
	return ws, nil
}

func (m *Memory) InsertSources(_ context.Context, srcs []model.Source) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range srcs {
		m.sources[s.WorkspaceID] = append(m.sources[s.WorkspaceID], s)
	}
	return nil
}

func (m *Memory) ListSources(_ context.Context, workspaceID string) ([]model.Source, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]model.Source{}, m.sources[workspaceID]...)
	return out, nil
}

func (m *Memory) GetSourceBySlug(_ context.Context, workspaceID, slug string) (model.Source, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.sources[workspaceID] {
		if s.Slug == slug {
			return s, nil
		}
	}
	return model.Source{}, ErrNotFound
}

func (m *Memory) InsertFile(_ context.Context, f model.SourceFile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[f.WorkspaceID] = append(m.files[f.WorkspaceID], f)
	return nil
}

func (m *Memory) ListFiles(_ context.Context, workspaceID string) ([]model.SourceFile, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.SourceFile{}, m.files[workspaceID]...), nil
}

func (m *Memory) InsertRows(_ context.Context, rows []model.Row) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		m.rows[r.WorkspaceID] = append(m.rows[r.WorkspaceID], r)
		m.rowIndex[key(r.WorkspaceID, r.ID)] = r
	}
	return nil
}

func (m *Memory) ListRows(_ context.Context, workspaceID string) ([]model.Row, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.Row{}, m.rows[workspaceID]...), nil
}

func (m *Memory) GetRow(_ context.Context, workspaceID, id string) (model.Row, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.rowIndex[key(workspaceID, id)]
	if !ok {
		return model.Row{}, ErrNotFound
	}
	return r, nil
}

func (m *Memory) InsertTruth(_ context.Context, truth []model.EvalTruth) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range truth {
		m.truth[t.WorkspaceID] = append(m.truth[t.WorkspaceID], t)
	}
	return nil
}

func (m *Memory) ListTruth(_ context.Context, workspaceID string) ([]model.EvalTruth, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.EvalTruth{}, m.truth[workspaceID]...), nil
}

func (m *Memory) ReplaceCandidates(_ context.Context, workspaceID string, cands []model.Candidate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cands[workspaceID] = append([]model.Candidate{}, cands...)
	return nil
}

func (m *Memory) ListCandidates(_ context.Context, workspaceID string) ([]model.Candidate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.Candidate{}, m.cands[workspaceID]...), nil
}

func (m *Memory) GetCandidate(_ context.Context, workspaceID, id string) (model.Candidate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, c := range m.cands[workspaceID] {
		if c.ID == id {
			return c, nil
		}
	}
	return model.Candidate{}, ErrNotFound
}

func (m *Memory) UpdateCandidate(_ context.Context, c model.Candidate) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, it := range m.cands[c.WorkspaceID] {
		if it.ID == c.ID {
			m.cands[c.WorkspaceID][i] = c
			return nil
		}
	}
	return ErrNotFound
}

func (m *Memory) ReplaceTasks(_ context.Context, workspaceID string, tasks []model.StewardTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[workspaceID] = append([]model.StewardTask{}, tasks...)
	return nil
}

func (m *Memory) ListTasks(_ context.Context, workspaceID, status string) ([]model.StewardTask, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []model.StewardTask
	for _, t := range m.tasks[workspaceID] {
		if status == "" || t.Status == status {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *Memory) GetTask(_ context.Context, workspaceID, id string) (model.StewardTask, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.tasks[workspaceID] {
		if t.ID == id {
			return t, nil
		}
	}
	return model.StewardTask{}, ErrNotFound
}

func (m *Memory) UpdateTask(_ context.Context, t model.StewardTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, it := range m.tasks[t.WorkspaceID] {
		if it.ID == t.ID {
			m.tasks[t.WorkspaceID][i] = t
			return nil
		}
	}
	return ErrNotFound
}

func (m *Memory) ReplaceClusters(_ context.Context, workspaceID string, clusters []model.Cluster) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clusters[workspaceID] = append([]model.Cluster{}, clusters...)
	return nil
}

func (m *Memory) ListClusters(_ context.Context, workspaceID string) ([]model.Cluster, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.Cluster{}, m.clusters[workspaceID]...), nil
}

func (m *Memory) ClusterForRow(_ context.Context, workspaceID, rowID string) (model.Cluster, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, c := range m.clusters[workspaceID] {
		for _, id := range c.MemberIDs {
			if id == rowID {
				return c, nil
			}
		}
	}
	return model.Cluster{}, ErrNotFound
}

func (m *Memory) ReplaceGoldens(_ context.Context, workspaceID string, goldens []model.Golden, attrs []model.GoldenAttr) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Drop previous attrs for goldens in this workspace.
	for _, g := range m.goldens[workspaceID] {
		delete(m.attrs, g.ID)
	}
	m.goldens[workspaceID] = append([]model.Golden{}, goldens...)
	for _, a := range attrs {
		m.attrs[a.GoldenID] = append(m.attrs[a.GoldenID], a)
	}
	return nil
}

func (m *Memory) ListGoldens(_ context.Context, workspaceID string) ([]model.Golden, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := append([]model.Golden{}, m.goldens[workspaceID]...)
	sort.Slice(out, func(i, j int) bool { return out[i].LegalName < out[j].LegalName })
	return out, nil
}

func (m *Memory) GetGolden(_ context.Context, workspaceID, id string) (model.Golden, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, g := range m.goldens[workspaceID] {
		if g.ID == id {
			return g, nil
		}
	}
	return model.Golden{}, ErrNotFound
}

func (m *Memory) ListGoldenAttrs(_ context.Context, goldenID string) ([]model.GoldenAttr, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]model.GoldenAttr{}, m.attrs[goldenID]...), nil
}

func (m *Memory) InsertLineage(_ context.Context, evs []model.LineageEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ev := range evs {
		m.lineage[ev.WorkspaceID] = append(m.lineage[ev.WorkspaceID], ev)
	}
	return nil
}

func (m *Memory) ListLineage(_ context.Context, workspaceID, goldenID string) ([]model.LineageEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []model.LineageEvent
	for _, ev := range m.lineage[workspaceID] {
		if goldenID == "" || ev.GoldenID == goldenID {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (m *Memory) InsertAudit(_ context.Context, ev model.AuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audit[ev.WorkspaceID] = append(m.audit[ev.WorkspaceID], ev)
	return nil
}

func (m *Memory) ListAudit(_ context.Context, workspaceID string, limit int) ([]model.AuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	all := append([]model.AuditEvent{}, m.audit[workspaceID]...)
	sort.Slice(all, func(i, j int) bool { return all[i].At.After(all[j].At) })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

func (m *Memory) DeleteWorkspace(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteLocked(id)
	return nil
}

func (m *Memory) DeleteWorkspacesBefore(_ context.Context, t time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, ws := range m.ws {
		if !ws.CreatedAt.Before(t) {
			continue
		}
		n++
		m.deleteLocked(id)
	}
	return n, nil
}

func (m *Memory) deleteLocked(id string) {
	{
		delete(m.ws, id)
		for _, g := range m.goldens[id] {
			delete(m.attrs, g.ID)
		}
		for k := range m.rowIndex {
			if strings.HasPrefix(k, id+"/") {
				delete(m.rowIndex, k)
			}
		}
		for _, mp := range []any{m.sources, m.files, m.rows, m.truth, m.cands, m.tasks, m.clusters, m.goldens, m.lineage, m.audit} {
			switch v := mp.(type) {
			case map[string][]model.Source:
				delete(v, id)
			case map[string][]model.SourceFile:
				delete(v, id)
			case map[string][]model.Row:
				delete(v, id)
			case map[string][]model.EvalTruth:
				delete(v, id)
			case map[string][]model.Candidate:
				delete(v, id)
			case map[string][]model.StewardTask:
				delete(v, id)
			case map[string][]model.Cluster:
				delete(v, id)
			case map[string][]model.Golden:
				delete(v, id)
			case map[string][]model.LineageEvent:
				delete(v, id)
			case map[string][]model.AuditEvent:
				delete(v, id)
			}
		}
	}
}

func (m *Memory) UpsertUser(_ context.Context, u model.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.users[u.Email]; ok && u.CreatedAt.IsZero() {
		u.CreatedAt = old.CreatedAt
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	m.users[u.Email] = u
	return nil
}

func (m *Memory) GetUser(_ context.Context, email string) (model.User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	u, ok := m.users[email]
	if !ok {
		return u, ErrNotFound
	}
	return u, nil
}
