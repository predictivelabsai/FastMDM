# FastMDM design (M1)

FastMDM is a demonstrable MDM system, not a wrap of a Python linkage library. The first milestone is a bank legal-entity walkthrough.

## Workspace

Each “Load demo” click creates a workspace and stores its id in an HttpOnly cookie (`fastmdm_ws`). Visitors do not share records. Uploads and steward decisions stay inside that workspace.

## Matching

1. Normalise names (case, punctuation, accents, legal-form tokens, initials such as J.P. / JPMorgan).
2. Block by Soundex and country, and by official identifiers (LEI, BIC, registry number).
3. Score with Jaro-Winkler, token Jaccard, address similarity, and exact-identifier rules. Conflicting LEIs or registry numbers are never auto-merged.
4. Combined score ≥ 0.92 auto-merges. 0.75–0.92 goes to an LLM when configured, otherwise to the steward queue. Below that, the pair is dropped.
5. Clusters are a union-find of auto-merged and steward-approved pairs.
6. Survivorship: official identifiers from any source; legal name and address prefer KYC, then core banking, then markets, then payments.

Ground truth is stored in `eval_truth` and is not shown on steward screens.

## Stack conventions

See the README. The project mirrors tender-bot’s web path (templ, HTMX, stdlib mux, pgx, goose, VERSION file) and deliberately omits desktop and mobile clients.
