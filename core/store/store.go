// Package store persists FastMDM workspaces. The memory backend is used in tests
// and when DATABASE_URL is unset; Postgres is used in production.
package store

import (
	"context"
	"errors"

	"github.com/predictivelabsai/FastMDM/core/model"
)

var ErrNotFound = errors.New("not found")

type Store interface {
	Kind() string
	Close()

	CreateWorkspace(ctx context.Context, ws model.Workspace) error
	GetWorkspace(ctx context.Context, id string) (model.Workspace, error)

	InsertSources(ctx context.Context, srcs []model.Source) error
	ListSources(ctx context.Context, workspaceID string) ([]model.Source, error)
	GetSourceBySlug(ctx context.Context, workspaceID, slug string) (model.Source, error)

	InsertFile(ctx context.Context, f model.SourceFile) error
	ListFiles(ctx context.Context, workspaceID string) ([]model.SourceFile, error)

	InsertRows(ctx context.Context, rows []model.Row) error
	ListRows(ctx context.Context, workspaceID string) ([]model.Row, error)
	GetRow(ctx context.Context, workspaceID, id string) (model.Row, error)

	InsertTruth(ctx context.Context, truth []model.EvalTruth) error
	ListTruth(ctx context.Context, workspaceID string) ([]model.EvalTruth, error)

	ReplaceCandidates(ctx context.Context, workspaceID string, cands []model.Candidate) error
	ListCandidates(ctx context.Context, workspaceID string) ([]model.Candidate, error)
	GetCandidate(ctx context.Context, workspaceID, id string) (model.Candidate, error)
	UpdateCandidate(ctx context.Context, c model.Candidate) error

	ReplaceTasks(ctx context.Context, workspaceID string, tasks []model.StewardTask) error
	ListTasks(ctx context.Context, workspaceID, status string) ([]model.StewardTask, error)
	GetTask(ctx context.Context, workspaceID, id string) (model.StewardTask, error)
	UpdateTask(ctx context.Context, t model.StewardTask) error

	ReplaceClusters(ctx context.Context, workspaceID string, clusters []model.Cluster) error
	ListClusters(ctx context.Context, workspaceID string) ([]model.Cluster, error)
	ClusterForRow(ctx context.Context, workspaceID, rowID string) (model.Cluster, error)

	ReplaceGoldens(ctx context.Context, workspaceID string, goldens []model.Golden, attrs []model.GoldenAttr) error
	ListGoldens(ctx context.Context, workspaceID string) ([]model.Golden, error)
	GetGolden(ctx context.Context, workspaceID, id string) (model.Golden, error)
	ListGoldenAttrs(ctx context.Context, goldenID string) ([]model.GoldenAttr, error)

	InsertLineage(ctx context.Context, evs []model.LineageEvent) error
	ListLineage(ctx context.Context, workspaceID, goldenID string) ([]model.LineageEvent, error)

	InsertAudit(ctx context.Context, ev model.AuditEvent) error
	ListAudit(ctx context.Context, workspaceID string, limit int) ([]model.AuditEvent, error)
}
