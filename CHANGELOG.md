# Changelog

The version and the date live in [`core/VERSION`](core/VERSION).

## 0.2.0 — 2026-12-01

- Chat-first three-pane UI: left menu, a streaming (SSE) steward assistant with suggestion cards and tool calls, and a collapsible/expandable canvas with CSV/Excel download of every table.
- Upload CSV/Excel straight into the chat (auto column mapping, ingest, rematch).
- Data Catalogue / Semantic layer / Business glossary / Data quality, ported from FastDataGov.
- Integration stubs with setup instructions: Databricks, Snowflake, Redshift, Azure SQL, BigQuery.
- Password sign-in (bcrypt, signed HttpOnly session cookie, rate limit, CSRF origin check), CSP and HSTS.
- `XAI_API_KEY` is the single model key, probed at start-up; the built-in assistant is the fallback.
- Matching: LEI-conflict rule, implied links, spacing-insensitive names (default queue 54 → 39, P = R = 1.0); stable golden ids; lineage only on change.
- Fix: a second demo workspace failed on Postgres (global synthetic ids).
- Workspace TTL janitor, bounded pending uploads, generic error pages.
- Full audit in [docs/audit.md](docs/audit.md); details in [docs/change_log.md](docs/change_log.md).

## 0.1.0 — 2026-11-30

- First public release (M1). FastMDM is an open-source bank-counterparty master data demo in Go and templ.
- Seeded synthetic legal-entity generator (core banking, payments, KYC, markets) with hidden ground truth.
- Matching pipeline: name normalisation, blocking, Jaro-Winkler and official-identifier rules, optional LLM adjudication for borderline pairs (disabled cleanly when no API key is set).
- Survivorship, golden records, parent/child links, steward review queue (approve / reject / split).
- Lineage per golden attribute and an append-only audit trail.
- Excel and CSV upload with column mapping, plus a downloadable template (excelize).
- Load-demo flow with no account (workspace cookie). Google SSO is deferred.
- Precision / recall evals page, `/health` and `/healthz`.
- In-memory store for local demos; Postgres 17 with goose migrations for production.
- Coolify Docker Compose deploy at fastmdm.predictivelabs.ai (DNS may be added separately).
