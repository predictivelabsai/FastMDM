# FastMDM audit (v0.1.0 → v0.2.0)

Date: 2026-12-01. Scope: the code at commit `ca82187` (v0.1.0), its live deployment, matching quality on several seeds, security, UX and tests. Each finding notes whether 0.2.0 fixes it.

## Headlines

1. **No authentication and no CSRF protection.** Anyone could load demos, upload files and record steward decisions. *Fixed:* sign-in with bcrypt-hashed passwords, a signed HttpOnly/Secure/SameSite=Lax session cookie, a login rate limit, Origin/Sec-Fetch-Site checks on every POST, and safe `next` redirects. `/health` stays public.
2. **Only one demo workspace could exist in Postgres.** The synthetic generator used fixed ids (`src-core`, `row-0001`) as global primary keys, so a second "Load demo" failed with a duplicate key. *Fixed:* ids now include the workspace id. A Postgres contract test loads two demos side by side.
3. **The review queue was mostly noise.** On the default seed it held 54 items with 1 true match, and 52 of them had two different LEIs. *Fixed:* mid-band pairs with conflicting LEIs are kept apart by a hard rule (`lei_conflict`), pairs already linked through other merges are marked `implied`, and names are compared without spaces ("NORD TIDE" and "NORDTIDE"). The default seed now queues 39 items with precision and recall both 1.000.
4. **Ids and lineage changed on every rebuild.** Golden and cluster ids were random, so links broke after each decision, and lineage was appended in full each time. *Fixed:* stable ids (a hash of the workspace and the lowest member row), versioned goldens, and lineage only for attributes that changed.
5. **Error text leaked to users.** Handlers used `http.Error(w, err.Error())`, and the LLM error body could include provider detail. *Fixed:* generic 500 messages with server-side logging, and LLM errors scrubbed of the key.
6. **Unbounded memory and storage.** Pending uploads lived in a map with no expiry, and demo workspaces were never deleted. *Fixed:* a 30-minute TTL and a 64-entry cap on pending uploads, plus a janitor that deletes workspaces older than `WORKSPACE_TTL_DAYS` (default 14) at start-up and daily.
7. **LLM adjudication was sequential inside the request.** *Fixed:* it is concurrent and bounded (`LLMMaxPairs`, `LLMWorkers`, `LLMBudget`). A rejected `XAI_API_KEY` is now detected at start-up and the app falls back to the built-in assistant instead of failing each call.
8. **The Postgres queue order was random**, so the queue reshuffled on each refresh. *Fixed:* tasks keep an `ord` column, and pairs without an identifier conflict are listed first.
9. **A steward could re-decide a closed task.** *Fixed:* `Decide` rejects tasks that are not open.
10. **Evals ran on one seed only.** *Fixed:* `TestSeedsRobust` checks seeds 1, 7, 42, 99, 2026 and 31337. Precision is 1.000 on every seed and recall is between 0.978 and 1.000.
11. **No CSP or HSTS.** *Fixed:* a strict `Content-Security-Policy` (scripts from self only), plus HSTS behind HTTPS and a `Permissions-Policy`.
12. **Thin tests.** There were no store, auth or Postgres tests, and the browser smoke test only took screenshots. *Fixed:* unit tests for auth, the streaming LLM client, the agent, the catalogue, integrations and artifacts; a store contract test that runs on memory and on Postgres; HTTP tests for login, the SSE stream, uploads, downloads and the CSRF block; and a chromedp walkthrough of login, streaming, canvas, download, upload and collapse.

## Matching quality

| Seed | Precision | Recall |
|---|---|---|
| default | 1.000 | 1.000 |
| 1 | 1.000 | 1.000 |
| 7 | 1.000 | 0.978 |
| 42 | 1.000 | 1.000 |
| 99 | 1.000 | 0.978 |
| 2026 | 1.000 | 1.000 |
| 31337 | 1.000 | 0.993 |

The remaining queue is meant to be hard. Sibling entities such as *NordTide Pank* and *NordTide Markets* share a brand, an address and a country. Approving one of them drops pairwise precision to about 94.6%, so the assistant recommends **reject**. Its recommendations agree with ground truth on about 92–100% of queued items, depending on the seed.

## Data notes

- 16 of the 36 synthetic LEIs fail the ISO 17442 (mod 97-10) checksum. This is intentional: the *LEI checksum* quality rule on the Data quality tab has real failures to show.
- The demo LEIs are not real registrations. Do not look them up in GLEIF.

## UX

- v0.1 was a set of forms. The steward had to know where to go. 0.2 is chat-first: suggestion cards, streamed answers, tool chips, and a canvas for tables and charts with CSV/Excel download. The old pages are still in the left menu.
- Uploads can go straight into the chat with automatic column mapping. The upload page still handles manual mapping.

## Still open

- Conversations and canvas artifacts are kept in memory. They are lost on restart and not shared between replicas.
- The warehouse integrations (Databricks, Snowflake, Redshift, Azure SQL, BigQuery) are documented stubs. No connection is attempted.
- There is one seeded admin account; no user management UI and no SSO yet.
- No MFA. The rate limit is per process.
