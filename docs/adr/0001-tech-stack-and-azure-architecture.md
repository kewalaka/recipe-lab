---
status: accepted
---

# Tech stack, SQLite + Litestream persistence, and ACA Express behind Cloudflare

Recipe Lab v1 is a private two-user household web app targeting ~$0–$15/month on an Azure MVP subscription in `australiaeast`, with fast cold starts on a kitchen tablet and a clean path to expand later. We will replace the existing throwaway Go/Postgres scaffold with a fresh **Go** backend (`github.com/kewalaka/recipe-lab`) serving a compiled **React / Vite / Tailwind** SPA from a **single container** on **Azure Container Apps Express** (`minReplicas: 0`, `maxReplicas: 1`), using **SQLite** (`modernc.org/sqlite` + FTS5) replicated by **Litestream** to **Azure Blob Storage**, **app-level Google OIDC** with a 2-email allowlist, a **user-assigned Managed Identity** for Azure services, a **Cloudflare Free Worker** reverse proxy for `https://recipelab.eat`, and **GHCR + Bicep + GitHub Actions (OIDC)** for delivery.

## Considered Options

- **Compute — Standard ACA Consumption vs. ACA Express**: Standard ACA Consumption supports native apex custom domains with free Managed TLS, but ACA Express offers noticeably faster scale-from-zero startup. Because ACA Express does not currently support custom domains or sidecar containers, we front it with a ~15-line Cloudflare Free Worker for `recipelab.eat` (and can drop the Worker if Express adds custom domains later).
- **Persistence — SQLite + Litestream vs. Cosmos DB Free Tier vs. PostgreSQL Flexible Server (`B1ms`)**: PostgreSQL `B1ms` (~$17–$21/mo) exceeded the lean-cost target; Cosmos DB Free Tier ($0/mo) is awkward for relational queries across Recipe Versions and Meal Entries and lacks built-in full-text search. SQLite + Litestream to Hot LRS Blob Storage (~$0.05–$0.20/mo) gives full relational SQL, FTS5 search, and microsecond local reads.
- **Auth — App-level Google OIDC vs. ACA Easy Auth**: ACA Express lacks sidecar support (and therefore Easy Auth). App-level Google OIDC with standard Go libraries + a long-lived signed `HttpOnly` cookie also gives identical local/cloud auth behavior and better kitchen-tablet session ergonomics (multi-week rolling sessions), while leaving the door open to Easy Auth later if Express adds sidecars.
- **Stack — Fresh Go + React SPA vs. Full-stack TypeScript vs. Go + HTMX**: A single Go binary embedding/serving the React SPA minimizes container size and scale-from-zero cold start while keeping React ergonomics for tablet cook-mode interactions.

## Consequences

- **Strict single-replica invariant (`maxReplicas: 1`, `Single` revision mode)**: Litestream replicates a single-writer SQLite file; concurrent replicas would corrupt WAL snapshots. Persistence must sit behind a clean Go store interface using standard SQL so a future multi-replica phase can swap to PostgreSQL cleanly.
- **Single-container Litestream wrapper**: Because ACA Express has no sidecars, `litestream replicate -exec "./recipelab"` runs as PID 1, restores from Blob on startup if the local DB is absent, and flushes final WAL frames on `SIGTERM` within the shutdown grace period. Blob soft-delete/versioning (14-day retention) provides point-in-time recovery.
- **Cloudflare edge contract**: Because Cloudflare Free cannot rewrite the `Host` header via Origin Rules, a Cloudflare Worker proxies `https://recipelab.eat/*` to the ACA Express FQDN, forwards `X-Forwarded-Host`, and sends a shared `X-Origin-Verify` secret header that the Go server enforces to block direct `.azurecontainerapps.io` bypasses.
- **Identity & secrets**: ACA Express supports user-assigned (not system-assigned) Managed Identities and direct app secrets (no Key Vault references). Both Azure Blob Storage (Litestream) and Azure AI Foundry (`gpt-5.4-nano`) authenticate via the user-assigned Managed Identity. Local development supports real Google OIDC plus an opt-in `DEV_USER_EMAIL` bypass strictly gated to local dev mode.
