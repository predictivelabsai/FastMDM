# Changelog

The version and the date live in [`core/VERSION`](core/VERSION).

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
