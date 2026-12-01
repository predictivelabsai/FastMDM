# Change log (detailed)

The short version is in [CHANGELOG.md](../CHANGELOG.md). The version and date live in `core/VERSION`.

## 0.2.0 — 2026-12-01

### Chat-first, three-pane UI
- **Left:** navigation (workspace pages, Data Catalogue / Semantic layer, Integrations) and a "New chat" button.
- **Middle:** the steward assistant. Answers stream over SSE (`POST /chat/stream`; events `delta`, `tool`, `tool_done`, `canvas`, `suggest`, `notice`, `error`, `done`). Suggestion cards on an empty chat, follow-up chips after each answer, and a stop button.
- **Right:** a collapsible and expandable canvas with history. It shows queues, match explanations (score bars and side-by-side evidence), golden records, lineage flows, evals, catalogue lookups and quality results. Every table downloads as CSV (`/artifacts/{id}.csv`, formula-injection safe) or Excel (`.xlsx`).
- The **+** button uploads CSV/Excel into the chat (`POST /chat/upload`). Columns are mapped automatically, the rows are ingested and matched, and the assistant summarises what changed.
- The agent has 16 tools over the MDM engine: status, load demo, run matching, queue, explain, decide, search, golden list, lineage, evals, source breakdown, catalogue search, semantic metrics, data quality, integrations and audit. With `XAI_API_KEY` set, Grok (`AGENT_LLM`, default `grok-4.3`) drives the tools. Without a key, or when the key is rejected, a built-in router answers the same questions.
- The classic pages remain, with CSV/Excel export on records, queue and golden (`/export/{records,queue,golden}.{csv,xlsx}`). The old home page moved to `/overview`.

### Data Catalogue / Semantic layer (ported from FastDataGov)
- 10 governed assets across Snowflake, Databricks, Redshift, Azure SQL, BigQuery and FastMDM, with fields, classification, owners, certification and freshness.
- Lineage edges carry evidence and confidence. Each asset page shows its upstream and downstream assets.
- 12 glossary terms, 4 semantic entities, 5 dimensions and 11 metrics, computed live on the workspace.
- Data quality rules: LEI format and ISO 7064 checksum, BIC (ISO 9362), country and completeness.

### Integrations (stubs)
- Databricks, Snowflake, Amazon Redshift, Azure SQL and Google BigQuery pages. Each has setup steps, grants, connection fields, config and SQL snippets, and links to vendor docs. All are clearly marked as preview stubs, and "Test connection" never connects or stores anything.

### Security
- Sign-in page, bcrypt (cost 12) password hashes in `fastmdm.users`, and HMAC-signed session cookies (`SESSION_SECRET`, 12 h, HttpOnly, Secure via `COOKIE_SECURE`, SameSite=Lax).
- The admin is seeded from `ADMIN_EMAIL` and `ADMIN_PASSWORD` (or `ADMIN_PASSWORD_HASH`). Only the hash is stored.
- Login rate limit, Origin check on unsafe methods, open-redirect-safe `next`, and workspace ownership checks.
- CSP, HSTS, Permissions-Policy, and generic error pages.
- `XAI_API_KEY` is the only model key (`LLM_API_KEY` was removed). It is probed at start-up.

### Matching and data
- Hard LEI-conflict rule, implied links and space-insensitive name scores. The default seed queue went from 54 to 39 items, with P = R = 1.000.
- Stable golden and cluster ids, versioned goldens, and lineage only on change. Decisions can't be made twice.
- Synthetic ids are scoped to the workspace, which fixes "only one demo per Postgres database".
- Migration `00002_users`: the users table, `workspaces.owner_email`, a created-at index and `steward_tasks.ord`.
- A workspace janitor (`WORKSPACE_TTL_DAYS`, default 14).

### Tests
- Unit tests: auth, llm stream and probe, agent (router, offline walkthrough, LLM tool loop, fallback), catalogue, integrations, artifacts and multi-seed matching.
- A store contract test on memory and Postgres (`FASTMDM_TEST_DATABASE_URL`).
- HTTP tests: auth, SSE, upload, downloads, CSRF and catalogue/integration pages.
- chromedp: login, streaming, canvas, download, upload, collapse and screenshots. It can target a deployed URL with `FASTMDM_BASE_URL`.
