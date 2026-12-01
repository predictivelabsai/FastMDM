# FastMDM

**An open-source, AI-assisted master data management demo** for reconciling legal entities and other reference data, written in Go.

FastMDM shows how a bank can merge messy counterparty names — legal-form suffixes, transliteration, missing LEIs, slightly different addresses — into a golden record, with a data-steward review queue and lineage for every attribute.

It is developed by [Predictive Labs Ltd](https://www.predictivelabs.ai) (UK, company 14857334) and licensed under Apache-2.0.

Live demo (when deployed): https://fastmdm.predictivelabs.ai

## What it does

FastMDM is chat-first. Sign in, and the screen has three panes: the menu on the left, the steward assistant in the middle (answers stream as they are written, with suggestion cards and follow-ups), and a canvas on the right for tables, match explanations, golden records, lineage and charts. You can collapse or widen the canvas and download any table as CSV or Excel. The **+** button uploads a spreadsheet straight into the chat.

1. **Load the bank demo** creates a private workspace and a seeded synthetic bank world: core banking, payments, KYC and a markets book.
2. The matcher normalises names, blocks candidates, scores them with Jaro-Winkler and identifier rules, auto-merges high-confidence pairs, and sends the rest to a steward.
3. If an xAI (or other OpenAI-compatible) key is configured, borderline pairs are adjudicated by an LLM that must return a decision and a short explanation. Without a key, those pairs simply wait in the queue.
4. Survivorship rules build a **golden record**. Every attribute traces back to a source row, file, and rule.
5. You can upload Excel or CSV, map columns, and download a template workbook.
6. An **Evals** page reports pairwise precision and recall against hidden ground truth.
7. A **Data Catalogue / Semantic layer** (ideas ported from FastDataGov) documents the governed assets, lineage, glossary, metrics and data-quality rules around the golden counterparty.
8. **Integrations** for Databricks, Snowflake, Redshift, Azure SQL and BigQuery are documented stubs in 0.2. They show the planned setup, but nothing connects yet.

Later phases will add live warehouse connectors, instruments (ISIN/CUSIP), other reference-data domains, an MCP server, and optional Google sign-in.

## Quick start

```sh
git clone https://github.com/predictivelabsai/FastMDM
cd FastMDM
make tools
make run-web          # http://localhost:8080
```

Set an admin account for local sign-in (the password is hashed at start-up; never commit it):

```sh
export ADMIN_EMAIL=you@example.com ADMIN_PASSWORD='choose-one' SESSION_SECRET=$(openssl rand -hex 32)
```

Leave `DATABASE_URL` unset to use the in-memory store (the demo is lost on restart). Point it at Postgres 17 and set `AUTO_MIGRATE=true` to persist workspaces.

Optional LLM. `XAI_API_KEY` is the only model key. Swap it by changing that one variable and restarting:

```sh
export XAI_API_KEY=...          # never commit this
export AGENT_LLM=grok-4.3       # default
```

`LLM_BASE_URL` points at another OpenAI-compatible endpoint. Without a key, or if the provider rejects it at start-up, the built-in assistant answers and borderline pairs wait in the queue.

| Variable | Purpose |
|---|---|
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` / `ADMIN_PASSWORD_HASH` | Seeded sign-in account (bcrypt hash stored) |
| `SESSION_SECRET` | HMAC key for session cookies |
| `COOKIE_SECURE` | `true` behind HTTPS |
| `XAI_API_KEY`, `AGENT_LLM`, `LLM_BASE_URL` | Language model |
| `DATABASE_URL`, `AUTO_MIGRATE` | Postgres store |
| `WORKSPACE_TTL_DAYS` | Delete demo workspaces after N days (14) |

```sh
make test
make smoke-web SHOTS=shots      # headless Chrome walkthrough, optional
FASTMDM_TEST_DATABASE_URL=postgres://... go test ./core/store/ ./web/   # also run on Postgres (throwaway DB)
```

## Stack

The web app follows the same conventions as [tender-bot](https://github.com/predictivelabsai/tender-bot):

| Piece | Choice |
|---|---|
| Language | Go 1.26+ (`go.work` with `core` and `web`) |
| UI | [templ](https://templ.guide) 0.3.1100, HTMX, plain JavaScript, custom CSS |
| Router | stdlib `ServeMux` |
| Store | Postgres 17 + [pgx](https://github.com/jackc/pgx) + [goose](https://github.com/pressly/goose), or in-memory |
| Excel | [excelize](https://github.com/qax-os/excelize) |
| LLM | OpenAI-compatible client, default xAI |
| Tests | `go test`, optional chromedp smoke |
| Release | `core/VERSION` (semver + date) and `CHANGELOG.md` |
| Deploy | Docker Compose on Coolify |

There is no Tailwind, Alpine, TypeScript, or Node build.

## Repository layout

```
core/            matching, store, lineage, synth, llm, excel, agent, catalog,
                 integrations, artifact, auth, VERSION
web/             templ views, HTTP routes, static assets
deploy/          Dockerfile and docker-compose.yml
docs/            design and deploy notes
```

## Licence

Copyright 2026 Predictive Labs Ltd. Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
