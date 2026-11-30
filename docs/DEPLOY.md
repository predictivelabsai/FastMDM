# Deploying FastMDM

Production is intended to run on the Predictive Labs Coolify server (`coolify.predictivelabs.ai`, 187.124.131.91).

| | |
|---|---|
| Suggested domain | `https://fastmdm.predictivelabs.ai` |
| Build pack | Docker Compose: base directory `/deploy`, compose file `/docker-compose.yml` (builds `deploy/web.Dockerfile` from the repo root) |
| Database | A Coolify Postgres 17 instance in the FastMDM project; inject `DATABASE_URL` and set `AUTO_MIGRATE=true` |
| Health | `/healthz` (JSON) and `/fastmdm -healthcheck` inside the container |
| LLM | Optional. Set `XAI_API_KEY` (and optionally `AGENT_LLM=grok-4.3`). If the key is missing, the site still serves and mid-band pairs go to the steward queue |

DNS is an A record only (`fastmdm` → `187.124.131.91`) on predictivelabs.ai. Do not change MX, SPF, DKIM or DMARC.

After the first deploy, Traefik requests a Let’s Encrypt certificate once the A record exists and the app is reachable with a `Host: fastmdm.predictivelabs.ai` header.
