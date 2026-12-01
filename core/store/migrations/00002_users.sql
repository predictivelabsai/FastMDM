-- +goose Up
CREATE TABLE IF NOT EXISTS fastmdm.users (
    email          text PRIMARY KEY,
    password_hash  text NOT NULL,
    role           text NOT NULL DEFAULT 'steward',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE fastmdm.workspaces ADD COLUMN IF NOT EXISTS owner_email text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS workspaces_created ON fastmdm.workspaces (created_at);
ALTER TABLE fastmdm.steward_tasks ADD COLUMN IF NOT EXISTS ord integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE fastmdm.steward_tasks DROP COLUMN IF EXISTS ord;
DROP INDEX IF EXISTS fastmdm.workspaces_created;
ALTER TABLE fastmdm.workspaces DROP COLUMN IF EXISTS owner_email;
DROP TABLE IF EXISTS fastmdm.users;
