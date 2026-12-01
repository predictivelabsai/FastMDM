package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/predictivelabsai/FastMDM/core/model"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Postgres is the production store.
type Postgres struct {
	pool *pgxpool.Pool
}

func (p *Postgres) Kind() string { return "postgres" }
func (p *Postgres) Close() {
	if p != nil && p.pool != nil {
		p.pool.Close()
	}
}

// OpenPostgres connects and optionally migrates the fastmdm schema.
func OpenPostgres(ctx context.Context, url string, migrate bool) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	cfg.MaxConns = 8
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.RuntimeParams["application_name"] = "fastmdm"
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(cctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(cctx); err != nil {
		pool.Close()
		return nil, err
	}
	if migrate {
		if err := migrateDB(pool); err != nil {
			pool.Close()
			return nil, err
		}
	}
	return &Postgres{pool: pool}, nil
}

func migrateDB(pool *pgxpool.Pool) error {
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	goose.SetBaseFS(migrationsFS)
	goose.SetTableName("fastmdm_goose_version")
	db, err := sql.Open("pgx", pool.Config().ConnString())
	if err != nil {
		return err
	}
	defer db.Close()
	return goose.Up(db, "migrations")
}

func (p *Postgres) CreateWorkspace(ctx context.Context, ws model.Workspace) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO fastmdm.workspaces (id, created_at, seed, label, owner_email) VALUES ($1,$2,$3,$4,$5)`,
		ws.ID, ws.CreatedAt, ws.Seed, ws.Label, ws.Owner)
	return err
}

func (p *Postgres) GetWorkspace(ctx context.Context, id string) (model.Workspace, error) {
	var ws model.Workspace
	err := p.pool.QueryRow(ctx, `SELECT id, created_at, seed, label, owner_email FROM fastmdm.workspaces WHERE id=$1`, id).
		Scan(&ws.ID, &ws.CreatedAt, &ws.Seed, &ws.Label, &ws.Owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return ws, ErrNotFound
	}
	return ws, err
}

func (p *Postgres) InsertSources(ctx context.Context, srcs []model.Source) error {
	if len(srcs) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, s := range srcs {
		batch.Queue(`INSERT INTO fastmdm.sources (id, workspace_id, slug, name, description) VALUES ($1,$2,$3,$4,$5)`,
			s.ID, s.WorkspaceID, s.Slug, s.Name, s.Description)
	}
	return p.pool.SendBatch(ctx, batch).Close()
}

func (p *Postgres) ListSources(ctx context.Context, workspaceID string) ([]model.Source, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, workspace_id, slug, name, description FROM fastmdm.sources WHERE workspace_id=$1 ORDER BY name`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Source
	for rows.Next() {
		var s model.Source
		if err := rows.Scan(&s.ID, &s.WorkspaceID, &s.Slug, &s.Name, &s.Description); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (p *Postgres) GetSourceBySlug(ctx context.Context, workspaceID, slug string) (model.Source, error) {
	var s model.Source
	err := p.pool.QueryRow(ctx, `SELECT id, workspace_id, slug, name, description FROM fastmdm.sources WHERE workspace_id=$1 AND slug=$2`,
		workspaceID, slug).Scan(&s.ID, &s.WorkspaceID, &s.Slug, &s.Name, &s.Description)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNotFound
	}
	return s, err
}

func (p *Postgres) InsertFile(ctx context.Context, f model.SourceFile) error {
	raw, _ := json.Marshal(f.ColumnMap)
	_, err := p.pool.Exec(ctx, `INSERT INTO fastmdm.source_files (id, workspace_id, source_id, filename, checksum, column_map, row_count, uploaded_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, f.ID, f.WorkspaceID, f.SourceID, f.Filename, f.Checksum, raw, f.RowCount, f.UploadedAt)
	return err
}

func (p *Postgres) ListFiles(ctx context.Context, workspaceID string) ([]model.SourceFile, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, workspace_id, source_id, filename, checksum, column_map, row_count, uploaded_at
		FROM fastmdm.source_files WHERE workspace_id=$1 ORDER BY uploaded_at DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SourceFile
	for rows.Next() {
		var f model.SourceFile
		var raw []byte
		if err := rows.Scan(&f.ID, &f.WorkspaceID, &f.SourceID, &f.Filename, &f.Checksum, &raw, &f.RowCount, &f.UploadedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &f.ColumnMap)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (p *Postgres) InsertRows(ctx context.Context, recs []model.Row) error {
	if len(recs) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, r := range recs {
		raw, _ := json.Marshal(r.Raw)
		batch.Queue(`INSERT INTO fastmdm.source_rows (id, workspace_id, source_id, file_id, source_slug, legal_name, trading_name,
			normalized_name, legal_form, country, address_line, city, postcode, normalized_addr, lei, bic, registry_number,
			registry_country, parent_name, raw) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
			r.ID, r.WorkspaceID, r.SourceID, r.FileID, r.SourceSlug, r.LegalName, r.TradingName, r.NormalizedName, r.LegalForm,
			r.Country, r.AddressLine, r.City, r.Postcode, r.NormalizedAddr, r.LEI, r.BIC, r.RegistryNumber, r.RegistryCountry,
			r.ParentName, raw)
	}
	return p.pool.SendBatch(ctx, batch).Close()
}

func scanRow(sc interface{ Scan(...any) error }) (model.Row, error) {
	var r model.Row
	var raw []byte
	err := sc.Scan(&r.ID, &r.WorkspaceID, &r.SourceID, &r.FileID, &r.SourceSlug, &r.LegalName, &r.TradingName,
		&r.NormalizedName, &r.LegalForm, &r.Country, &r.AddressLine, &r.City, &r.Postcode, &r.NormalizedAddr,
		&r.LEI, &r.BIC, &r.RegistryNumber, &r.RegistryCountry, &r.ParentName, &raw)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(raw, &r.Raw)
	return r, nil
}

const rowCols = `id, workspace_id, source_id, file_id, source_slug, legal_name, trading_name, normalized_name, legal_form, country,
	address_line, city, postcode, normalized_addr, lei, bic, registry_number, registry_country, parent_name, raw`

func (p *Postgres) ListRows(ctx context.Context, workspaceID string) ([]model.Row, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+rowCols+` FROM fastmdm.source_rows WHERE workspace_id=$1 ORDER BY legal_name, id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Row
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *Postgres) GetRow(ctx context.Context, workspaceID, id string) (model.Row, error) {
	row := p.pool.QueryRow(ctx, `SELECT `+rowCols+` FROM fastmdm.source_rows WHERE workspace_id=$1 AND id=$2`, workspaceID, id)
	r, err := scanRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (p *Postgres) InsertTruth(ctx context.Context, truth []model.EvalTruth) error {
	if len(truth) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, t := range truth {
		batch.Queue(`INSERT INTO fastmdm.eval_truth (workspace_id, row_id, cluster_key) VALUES ($1,$2,$3)`,
			t.WorkspaceID, t.RowID, t.ClusterKey)
	}
	return p.pool.SendBatch(ctx, batch).Close()
}

func (p *Postgres) ListTruth(ctx context.Context, workspaceID string) ([]model.EvalTruth, error) {
	rows, err := p.pool.Query(ctx, `SELECT workspace_id, row_id, cluster_key FROM fastmdm.eval_truth WHERE workspace_id=$1`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.EvalTruth
	for rows.Next() {
		var t model.EvalTruth
		if err := rows.Scan(&t.WorkspaceID, &t.RowID, &t.ClusterKey); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) ReplaceCandidates(ctx context.Context, workspaceID string, cands []model.Candidate) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM fastmdm.candidates WHERE workspace_id=$1`, workspaceID); err != nil {
			return err
		}
		for _, c := range cands {
			if _, err := tx.Exec(ctx, `INSERT INTO fastmdm.candidates (id, workspace_id, left_id, right_id, score, features_json, rule, proposed, status, decided_by, explanation)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				c.ID, c.WorkspaceID, c.LeftID, c.RightID, c.Score, c.FeaturesJSON, c.Rule, c.Proposed, c.Status, c.DecidedBy, c.Explanation); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *Postgres) ListCandidates(ctx context.Context, workspaceID string) ([]model.Candidate, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, workspace_id, left_id, right_id, score, features_json, rule, proposed, status, decided_by, explanation
		FROM fastmdm.candidates WHERE workspace_id=$1 ORDER BY score DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Candidate
	for rows.Next() {
		var c model.Candidate
		if err := rows.Scan(&c.ID, &c.WorkspaceID, &c.LeftID, &c.RightID, &c.Score, &c.FeaturesJSON, &c.Rule, &c.Proposed, &c.Status, &c.DecidedBy, &c.Explanation); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) GetCandidate(ctx context.Context, workspaceID, id string) (model.Candidate, error) {
	var c model.Candidate
	err := p.pool.QueryRow(ctx, `SELECT id, workspace_id, left_id, right_id, score, features_json, rule, proposed, status, decided_by, explanation
		FROM fastmdm.candidates WHERE workspace_id=$1 AND id=$2`, workspaceID, id).
		Scan(&c.ID, &c.WorkspaceID, &c.LeftID, &c.RightID, &c.Score, &c.FeaturesJSON, &c.Rule, &c.Proposed, &c.Status, &c.DecidedBy, &c.Explanation)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (p *Postgres) UpdateCandidate(ctx context.Context, c model.Candidate) error {
	tag, err := p.pool.Exec(ctx, `UPDATE fastmdm.candidates SET score=$3, features_json=$4, rule=$5, proposed=$6, status=$7, decided_by=$8, explanation=$9
		WHERE workspace_id=$1 AND id=$2`, c.WorkspaceID, c.ID, c.Score, c.FeaturesJSON, c.Rule, c.Proposed, c.Status, c.DecidedBy, c.Explanation)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) ReplaceTasks(ctx context.Context, workspaceID string, tasks []model.StewardTask) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM fastmdm.steward_tasks WHERE workspace_id=$1`, workspaceID); err != nil {
			return err
		}
		for i, t := range tasks {
			if _, err := tx.Exec(ctx, `INSERT INTO fastmdm.steward_tasks (id, workspace_id, candidate_id, status, left_id, right_id, note, decided_at, ord)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, t.ID, t.WorkspaceID, t.CandidateID, t.Status, t.LeftID, t.RightID, t.Note, t.DecidedAt, i); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *Postgres) ListTasks(ctx context.Context, workspaceID, status string) ([]model.StewardTask, error) {
	q := `SELECT id, workspace_id, candidate_id, status, left_id, right_id, note, decided_at FROM fastmdm.steward_tasks WHERE workspace_id=$1`
	args := []any{workspaceID}
	if status != "" {
		q += ` AND status=$2`
		args = append(args, status)
	}
	q += ` ORDER BY ord, id`
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.StewardTask
	for rows.Next() {
		var t model.StewardTask
		if err := rows.Scan(&t.ID, &t.WorkspaceID, &t.CandidateID, &t.Status, &t.LeftID, &t.RightID, &t.Note, &t.DecidedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) GetTask(ctx context.Context, workspaceID, id string) (model.StewardTask, error) {
	var t model.StewardTask
	err := p.pool.QueryRow(ctx, `SELECT id, workspace_id, candidate_id, status, left_id, right_id, note, decided_at
		FROM fastmdm.steward_tasks WHERE workspace_id=$1 AND id=$2`, workspaceID, id).
		Scan(&t.ID, &t.WorkspaceID, &t.CandidateID, &t.Status, &t.LeftID, &t.RightID, &t.Note, &t.DecidedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

func (p *Postgres) UpdateTask(ctx context.Context, t model.StewardTask) error {
	tag, err := p.pool.Exec(ctx, `UPDATE fastmdm.steward_tasks SET status=$3, note=$4, decided_at=$5 WHERE workspace_id=$1 AND id=$2`,
		t.WorkspaceID, t.ID, t.Status, t.Note, t.DecidedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *Postgres) ReplaceClusters(ctx context.Context, workspaceID string, clusters []model.Cluster) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM fastmdm.clusters WHERE workspace_id=$1`, workspaceID); err != nil {
			return err
		}
		for _, c := range clusters {
			raw, _ := json.Marshal(c.MemberIDs)
			if _, err := tx.Exec(ctx, `INSERT INTO fastmdm.clusters (id, workspace_id, member_ids) VALUES ($1,$2,$3)`,
				c.ID, c.WorkspaceID, raw); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *Postgres) ListClusters(ctx context.Context, workspaceID string) ([]model.Cluster, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, workspace_id, member_ids FROM fastmdm.clusters WHERE workspace_id=$1`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Cluster
	for rows.Next() {
		var c model.Cluster
		var raw []byte
		if err := rows.Scan(&c.ID, &c.WorkspaceID, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &c.MemberIDs)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) ClusterForRow(ctx context.Context, workspaceID, rowID string) (model.Cluster, error) {
	clusters, err := p.ListClusters(ctx, workspaceID)
	if err != nil {
		return model.Cluster{}, err
	}
	for _, c := range clusters {
		for _, id := range c.MemberIDs {
			if id == rowID {
				return c, nil
			}
		}
	}
	return model.Cluster{}, ErrNotFound
}

func (p *Postgres) ReplaceGoldens(ctx context.Context, workspaceID string, goldens []model.Golden, attrs []model.GoldenAttr) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM fastmdm.golden_attributes WHERE golden_id IN (SELECT id FROM fastmdm.golden_records WHERE workspace_id=$1)`, workspaceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fastmdm.golden_records WHERE workspace_id=$1`, workspaceID); err != nil {
			return err
		}
		for _, g := range goldens {
			if _, err := tx.Exec(ctx, `INSERT INTO fastmdm.golden_records (id, workspace_id, cluster_id, version, legal_name, trading_name, country,
				address_line, city, postcode, lei, bic, registry_number, parent_name, parent_golden_id)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
				g.ID, g.WorkspaceID, g.ClusterID, g.Version, g.LegalName, g.TradingName, g.Country, g.AddressLine, g.City, g.Postcode,
				g.LEI, g.BIC, g.RegistryNumber, g.ParentName, g.ParentGoldenID); err != nil {
				return err
			}
		}
		for _, a := range attrs {
			if _, err := tx.Exec(ctx, `INSERT INTO fastmdm.golden_attributes (golden_id, name, value, rule, source_row_id, source_slug, file_id, decision_id)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, a.GoldenID, a.Name, a.Value, a.Rule, a.SourceRowID, a.SourceSlug, a.FileID, a.DecisionID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (p *Postgres) ListGoldens(ctx context.Context, workspaceID string) ([]model.Golden, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, workspace_id, cluster_id, version, legal_name, trading_name, country, address_line, city, postcode,
		lei, bic, registry_number, parent_name, parent_golden_id FROM fastmdm.golden_records WHERE workspace_id=$1 ORDER BY legal_name`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Golden
	for rows.Next() {
		var g model.Golden
		if err := rows.Scan(&g.ID, &g.WorkspaceID, &g.ClusterID, &g.Version, &g.LegalName, &g.TradingName, &g.Country,
			&g.AddressLine, &g.City, &g.Postcode, &g.LEI, &g.BIC, &g.RegistryNumber, &g.ParentName, &g.ParentGoldenID); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (p *Postgres) GetGolden(ctx context.Context, workspaceID, id string) (model.Golden, error) {
	var g model.Golden
	err := p.pool.QueryRow(ctx, `SELECT id, workspace_id, cluster_id, version, legal_name, trading_name, country, address_line, city, postcode,
		lei, bic, registry_number, parent_name, parent_golden_id FROM fastmdm.golden_records WHERE workspace_id=$1 AND id=$2`, workspaceID, id).
		Scan(&g.ID, &g.WorkspaceID, &g.ClusterID, &g.Version, &g.LegalName, &g.TradingName, &g.Country,
			&g.AddressLine, &g.City, &g.Postcode, &g.LEI, &g.BIC, &g.RegistryNumber, &g.ParentName, &g.ParentGoldenID)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, ErrNotFound
	}
	return g, err
}

func (p *Postgres) ListGoldenAttrs(ctx context.Context, goldenID string) ([]model.GoldenAttr, error) {
	rows, err := p.pool.Query(ctx, `SELECT golden_id, name, value, rule, source_row_id, source_slug, file_id, decision_id
		FROM fastmdm.golden_attributes WHERE golden_id=$1`, goldenID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.GoldenAttr
	for rows.Next() {
		var a model.GoldenAttr
		if err := rows.Scan(&a.GoldenID, &a.Name, &a.Value, &a.Rule, &a.SourceRowID, &a.SourceSlug, &a.FileID, &a.DecisionID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (p *Postgres) InsertLineage(ctx context.Context, evs []model.LineageEvent) error {
	if len(evs) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, ev := range evs {
		batch.Queue(`INSERT INTO fastmdm.lineage_events (id, workspace_id, at, golden_id, attr, value, rule, source_row_id, source_slug, file_id, decision_id, version)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			ev.ID, ev.WorkspaceID, ev.At, ev.GoldenID, ev.Attr, ev.Value, ev.Rule, ev.SourceRowID, ev.SourceSlug, ev.FileID, ev.DecisionID, ev.Version)
	}
	return p.pool.SendBatch(ctx, batch).Close()
}

func (p *Postgres) ListLineage(ctx context.Context, workspaceID, goldenID string) ([]model.LineageEvent, error) {
	q := `SELECT id, workspace_id, at, golden_id, attr, value, rule, source_row_id, source_slug, file_id, decision_id, version
		FROM fastmdm.lineage_events WHERE workspace_id=$1`
	args := []any{workspaceID}
	if goldenID != "" {
		q += ` AND golden_id=$2`
		args = append(args, goldenID)
	}
	q += ` ORDER BY at, attr`
	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.LineageEvent
	for rows.Next() {
		var ev model.LineageEvent
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.At, &ev.GoldenID, &ev.Attr, &ev.Value, &ev.Rule, &ev.SourceRowID, &ev.SourceSlug, &ev.FileID, &ev.DecisionID, &ev.Version); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (p *Postgres) InsertAudit(ctx context.Context, ev model.AuditEvent) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO fastmdm.audit_events (id, workspace_id, at, actor, action, detail, entity_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, ev.ID, ev.WorkspaceID, ev.At, ev.Actor, ev.Action, ev.Detail, ev.EntityID)
	return err
}

func (p *Postgres) ListAudit(ctx context.Context, workspaceID string, limit int) ([]model.AuditEvent, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := p.pool.Query(ctx, `SELECT id, workspace_id, at, actor, action, detail, entity_id
		FROM fastmdm.audit_events WHERE workspace_id=$1 ORDER BY at DESC LIMIT $2`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.AuditEvent
	for rows.Next() {
		var ev model.AuditEvent
		if err := rows.Scan(&ev.ID, &ev.WorkspaceID, &ev.At, &ev.Actor, &ev.Action, &ev.Detail, &ev.EntityID); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (p *Postgres) DeleteWorkspacesBefore(ctx context.Context, t time.Time) (int, error) {
	// golden_attributes and lineage hang off golden ids; cascade covers attributes.
	tag, err := p.pool.Exec(ctx, `DELETE FROM fastmdm.workspaces WHERE created_at < $1`, t)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (p *Postgres) UpsertUser(ctx context.Context, u model.User) error {
	role := u.Role
	if role == "" {
		role = "steward"
	}
	_, err := p.pool.Exec(ctx, `INSERT INTO fastmdm.users (email, password_hash, role) VALUES ($1,$2,$3)
		ON CONFLICT (email) DO UPDATE SET password_hash=EXCLUDED.password_hash, role=EXCLUDED.role, updated_at=now()`,
		u.Email, u.PasswordHash, role)
	return err
}

func (p *Postgres) GetUser(ctx context.Context, email string) (model.User, error) {
	var u model.User
	err := p.pool.QueryRow(ctx, `SELECT email, password_hash, role, created_at FROM fastmdm.users WHERE email=$1`, email).
		Scan(&u.Email, &u.PasswordHash, &u.Role, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

func (p *Postgres) DeleteWorkspace(ctx context.Context, id string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM fastmdm.workspaces WHERE id=$1`, id)
	return err
}
