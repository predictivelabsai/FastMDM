# FastMDM

**An open-source, AI-assisted master data management demo** for reconciling legal entities and other reference data, written in Go.

FastMDM shows how a bank can merge messy counterparty names — legal-form suffixes, transliteration, missing LEIs, slightly different addresses — into a golden record, with a data-steward review queue and lineage for every attribute.

It is developed by [Predictive Labs Ltd](https://www.predictivelabs.ai) (UK, company 14857334) and licensed under Apache-2.0.

Live demo (when deployed): https://fastmdm.predictivelabs.ai

## What it does

1. **Load demo** creates a private workspace (a cookie, no account) and a seeded synthetic bank world: core banking, payments, KYC and a markets book.
2. The matcher normalises names, blocks candidates, scores them with Jaro-Winkler and identifier rules, auto-merges high-confidence pairs, and sends the rest to a steward.
3. If an xAI (or other OpenAI-compatible) key is configured, borderline pairs are adjudicated by an LLM that must return a decision and a short explanation. Without a key, those pairs simply wait in the queue.
4. Survivorship rules build a **golden record**. Every attribute traces back to a source row, file, and rule.
5. You can upload Excel or CSV, map columns, and download a template workbook.
6. An **Evals** page reports pairwise precision and recall against hidden ground truth.

Later phases will add instruments (ISIN/CUSIP), other reference-data domains, an MCP server, and optional Google sign-in. Google SSO is intentionally not required for the M1 demo.

## Quick start

```sh
git clone https://github.com/predictivelabsai/FastMDM
cd FastMDM
make tools
make run-web          # http://localhost:8080
```

Leave `DATABASE_URL` unset to use the in-memory store (the demo is lost on restart). Point it at Postgres 17 and set `AUTO_MIGRATE=true` to persist workspaces.

Optional LLM:

```sh
export XAI_API_KEY=...          # never commit this
export AGENT_LLM=grok-4.3       # default
```

Or an OpenAI-compatible proxy with `LLM_BASE_URL` and `LLM_API_KEY`.

```sh
make test
make smoke-web SHOTS=shots      # headless Chrome walkthrough, optional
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
core/            matching, store, lineage, synth, llm, excel, VERSION
web/             templ views, HTTP routes, static assets
deploy/          Dockerfile and docker-compose.yml
docs/            design and deploy notes
```

## Licence

Copyright 2026 Predictive Labs Ltd. Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
