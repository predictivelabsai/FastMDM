-- +goose Up
CREATE SCHEMA IF NOT EXISTS fastmdm;

CREATE TABLE fastmdm.workspaces (
    id          text PRIMARY KEY,
    created_at  timestamptz NOT NULL,
    seed        bigint NOT NULL DEFAULT 0,
    label       text NOT NULL DEFAULT ''
);

CREATE TABLE fastmdm.sources (
    id            text PRIMARY KEY,
    workspace_id  text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    slug          text NOT NULL,
    name          text NOT NULL,
    description   text NOT NULL DEFAULT '',
    UNIQUE (workspace_id, slug)
);

CREATE TABLE fastmdm.source_files (
    id            text PRIMARY KEY,
    workspace_id  text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    source_id     text NOT NULL,
    filename      text NOT NULL,
    checksum      text NOT NULL DEFAULT '',
    column_map    jsonb NOT NULL DEFAULT '{}',
    row_count     integer NOT NULL DEFAULT 0,
    uploaded_at   timestamptz NOT NULL
);

CREATE TABLE fastmdm.source_rows (
    id                text PRIMARY KEY,
    workspace_id      text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    source_id         text NOT NULL,
    file_id           text NOT NULL DEFAULT '',
    source_slug       text NOT NULL,
    legal_name        text NOT NULL,
    trading_name      text NOT NULL DEFAULT '',
    normalized_name   text NOT NULL DEFAULT '',
    legal_form        text NOT NULL DEFAULT '',
    country           text NOT NULL DEFAULT '',
    address_line      text NOT NULL DEFAULT '',
    city              text NOT NULL DEFAULT '',
    postcode          text NOT NULL DEFAULT '',
    normalized_addr   text NOT NULL DEFAULT '',
    lei               text NOT NULL DEFAULT '',
    bic               text NOT NULL DEFAULT '',
    registry_number   text NOT NULL DEFAULT '',
    registry_country  text NOT NULL DEFAULT '',
    parent_name       text NOT NULL DEFAULT '',
    raw               jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX source_rows_ws ON fastmdm.source_rows (workspace_id);

CREATE TABLE fastmdm.eval_truth (
    workspace_id  text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    row_id        text NOT NULL,
    cluster_key   text NOT NULL,
    PRIMARY KEY (workspace_id, row_id)
);

CREATE TABLE fastmdm.candidates (
    id             text PRIMARY KEY,
    workspace_id   text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    left_id        text NOT NULL,
    right_id       text NOT NULL,
    score          double precision NOT NULL,
    features_json  text NOT NULL DEFAULT '',
    rule           text NOT NULL DEFAULT '',
    proposed       text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT '',
    decided_by     text NOT NULL DEFAULT '',
    explanation    text NOT NULL DEFAULT ''
);
CREATE INDEX candidates_ws ON fastmdm.candidates (workspace_id);

CREATE TABLE fastmdm.steward_tasks (
    id             text PRIMARY KEY,
    workspace_id   text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    candidate_id   text NOT NULL,
    status         text NOT NULL,
    left_id        text NOT NULL,
    right_id       text NOT NULL,
    note           text NOT NULL DEFAULT '',
    decided_at     timestamptz
);
CREATE INDEX steward_tasks_ws ON fastmdm.steward_tasks (workspace_id, status);

CREATE TABLE fastmdm.clusters (
    id            text PRIMARY KEY,
    workspace_id  text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    member_ids    jsonb NOT NULL DEFAULT '[]'
);
CREATE INDEX clusters_ws ON fastmdm.clusters (workspace_id);

CREATE TABLE fastmdm.golden_records (
    id               text PRIMARY KEY,
    workspace_id     text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    cluster_id       text NOT NULL,
    version          integer NOT NULL DEFAULT 1,
    legal_name       text NOT NULL DEFAULT '',
    trading_name     text NOT NULL DEFAULT '',
    country          text NOT NULL DEFAULT '',
    address_line     text NOT NULL DEFAULT '',
    city             text NOT NULL DEFAULT '',
    postcode         text NOT NULL DEFAULT '',
    lei              text NOT NULL DEFAULT '',
    bic              text NOT NULL DEFAULT '',
    registry_number  text NOT NULL DEFAULT '',
    parent_name      text NOT NULL DEFAULT '',
    parent_golden_id text NOT NULL DEFAULT ''
);
CREATE INDEX golden_records_ws ON fastmdm.golden_records (workspace_id);

CREATE TABLE fastmdm.golden_attributes (
    golden_id      text NOT NULL REFERENCES fastmdm.golden_records(id) ON DELETE CASCADE,
    name           text NOT NULL,
    value          text NOT NULL DEFAULT '',
    rule           text NOT NULL DEFAULT '',
    source_row_id  text NOT NULL DEFAULT '',
    source_slug    text NOT NULL DEFAULT '',
    file_id        text NOT NULL DEFAULT '',
    decision_id    text NOT NULL DEFAULT ''
);
CREATE INDEX golden_attributes_gid ON fastmdm.golden_attributes (golden_id);

CREATE TABLE fastmdm.lineage_events (
    id            text PRIMARY KEY,
    workspace_id  text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    at            timestamptz NOT NULL,
    golden_id     text NOT NULL,
    attr          text NOT NULL,
    value         text NOT NULL DEFAULT '',
    rule          text NOT NULL DEFAULT '',
    source_row_id text NOT NULL DEFAULT '',
    source_slug   text NOT NULL DEFAULT '',
    file_id       text NOT NULL DEFAULT '',
    decision_id   text NOT NULL DEFAULT '',
    version       integer NOT NULL DEFAULT 1
);
CREATE INDEX lineage_events_ws ON fastmdm.lineage_events (workspace_id, golden_id);

CREATE TABLE fastmdm.audit_events (
    id            text PRIMARY KEY,
    workspace_id  text NOT NULL REFERENCES fastmdm.workspaces(id) ON DELETE CASCADE,
    at            timestamptz NOT NULL,
    actor         text NOT NULL,
    action        text NOT NULL,
    detail        text NOT NULL DEFAULT '',
    entity_id     text NOT NULL DEFAULT ''
);
CREATE INDEX audit_events_ws ON fastmdm.audit_events (workspace_id, at DESC);

-- +goose Down
DROP SCHEMA IF EXISTS fastmdm CASCADE;
