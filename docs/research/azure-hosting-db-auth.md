# Lean Azure Hosting, Database, Google Auth, and Custom Domain Options for Recipe Lab

> **Ticket**: [kewalaka/recipe-lab#5](https://github.com/kewalaka/recipe-lab/issues/5)  
> **Target environment**: Azure MVP subscription, `australiaeast`, 2-user private household app, custom domain `recipelab.eat`, target budget **≤ ~$15 USD/month**  
> **Current repo stack context**: Go 1.25 (`chi/v5`, `pgx/v5`) + frontend (`docker-compose.yml` uses `postgres:16-alpine`).  
> **Pricing basis**: Official Microsoft Azure documentation and live `australiaeast` USD retail rates queried from the [Azure Retail Prices API](https://learn.microsoft.com/en-us/rest/api/cost-management/retail-prices/azure-retail-prices-overview) (`https://prices.azure.com/api/retail/prices`) on 2026-11-28.

---

## Executive Summary

1. **Compute winner**: **Azure Container Apps (Consumption plan)** with `minReplicas: 0` (scale-to-zero) costs **$0.00/month** for a 2-user household app (comfortably inside the monthly subscription free grant of 180,000 vCPU-s, 360,000 GiB-s, and 2M requests). Even keeping 1 warm replica (`0.25 vCPU / 0.5 GiB`, mostly idle) costs only **~$5.70–$6.70/month** in `australiaeast`. App Service Free (`F1`) is disqualified because it lacks custom-domain TLS and `.eat` is HSTS-preloaded; App Service `B1` alone costs **$13.87/month** in `australiaeast`.
2. **Persistence winner (cost vs. ergonomics)**:
   - **Cheapest relational (~$0.05/mo)**: **SQLite on local ephemeral disk + Litestream continuous replication to Azure Blob Storage** (`abs://`, Hot LRS `$0.020/GB/mo`), pinned to `maxReplicas: 1`. **Do not** run SQLite in WAL mode directly on an Azure Files SMB mount (unsupported by SQLite due to shared-memory/locking semantics).
   - **Zero-ops NoSQL ($0.00/mo)**: **Azure Cosmos DB Lifetime Free Tier** (1,000 RU/s + 25 GB free forever; 1 account per subscription; provisioned throughput only, not Serverless).
   - **Zero-migration Postgres (~$17–$20+/mo)**: **Azure Database for PostgreSQL Flexible Server (`B1ms`)** keeps `pgx/v5` unchanged, but compute + 32 GiB minimum storage (`$4.42/mo` in `australiaeast`) exceeds the $15/mo target on its own.
3. **Google Auth**: **ACA Easy Auth (Google provider)** eliminates OAuth boilerplate, **but authenticates any Google account**—it has no built-in email allowlist for Google. You **must** add a tiny Go middleware checking `X-MS-CLIENT-PRINCIPAL` / `X-MS-CLIENT-PRINCIPAL-NAME` against the 2 allowlisted emails (returning `403`), optionally paired with Google Cloud OAuth "Testing" mode (Test Users) as defense-in-depth. App-level Go OIDC (`coreos/go-oidc` + signed `HttpOnly` cookie) is a strong, portable alternative if you want identical local dev and cloud auth.
4. **Custom domain (`recipelab.eat`)**: `.eat` is on Google Registry's **HSTS preload list**, so HTTPS is mandatory in browsers. ACA supports **apex domains (`recipelab.eat`) with free auto-renewing Managed TLS Certificates** via an `A` record (`@` → ACA environment `staticIp`), a `TXT` record (`asuid` → verification ID), and `HTTP` validation.

---

## 1. Compute Options (`australiaeast`)

### Comparison

| Option | Plan / SKU | `australiaeast` Retail Rate (USD) | Est. 2-User Cost / mo | Scale-to-Zero | Custom Domain + Free TLS | Runs Go Binary + Frontend? |
| :--- | :--- | :--- | :---: | :---: | :---: | :---: |
| **Azure Container Apps** | Consumption (`minReplicas: 0`, `0.25 vCPU / 0.5 GiB`) | Free grant: 180k vCPU-s, 360k GiB-s, 2M req/mo. Overage: `$0.000034`/vCPU-s active, `$0.000004`/vCPU-s idle, `$0.000004`/GiB-s, `$0.40`/1M req | **$0.00** | Yes (300s cooldown) | Yes (apex + subdomain, DigiCert) | Yes (single container) |
| **Azure Container Apps** | Consumption (`minReplicas: 1`, `0.25 vCPU / 0.5 GiB`, ~95% idle) | Same rates as above; idle discount applies when `minReplicas >= 1` and at min count | **~$5.70–$6.70** | No (always warm) | Yes (apex + subdomain, DigiCert) | Yes (single container) |
| **Azure Static Web Apps** | Free | `$0/mo` (100 GB bandwidth, 2 custom domains, 250 MB/env) | **$0.00** | N/A (static) | Yes | **No** (static + managed JS/.NET/Python Functions only; no Go container; no custom Google OAuth) |
| **Azure Static Web Apps** | Standard | `$9.00/app/mo` + BYO backend cost | **$9.00+** | N/A | Yes | Only via linked ACA/Functions backend (adds cost & complexity) |
| **Azure App Service (Linux)** | Free (`F1`) | `$0/mo` (60 CPU min/day, 1 GB RAM) | **$0.00** | N/A | **No** (no SSL/TLS on F1) | **Disqualified** for `.eat` (HSTS preload requires HTTPS) |
| **Azure App Service (Linux)** | Basic (`B1`) | `$0.019/hr` × 730 hrs (1 vCPU, 1.75 GB RAM) | **$13.87** | No | Yes (App Service Managed Cert) | Yes (single container), but eats ~92% of budget |

### Primary-Source Details & Math

- **ACA Consumption free grant & idle billing** ([Billing in Azure Container Apps](https://learn.microsoft.com/en-us/azure/container-apps/billing), [ACA Pricing](https://azure.microsoft.com/en-au/pricing/details/container-apps/)):
  - Every subscription gets **180,000 vCPU-seconds**, **360,000 GiB-seconds**, and **2,000,000 HTTP requests** free each calendar month.
  - At `0.25 vCPU / 0.5 GiB` with `minReplicas: 0`, the free grant covers **720,000 seconds (~200 hours/month, or ~6.6 hours/day)** of active container runtime before incurring a cent.
  - If you prefer zero cold starts (`minReplicas: 1`), a replica is billed at reduced **idle** rates (`$0.000004`/vCPU-s and `$0.000004`/GiB-s in `australiaeast`) when all containers are running, processing no HTTP requests, using `< 0.01 vCPU`, and receiving `< 1,000 B/s` network traffic. Over 730 hours (`2,628,000 s`), `0.25 vCPU` = `657,000 vCPU-s` (`477,000` billable after free grant ≈ `$1.91`–`$2.90` depending on active %) and `0.5 GiB` = `1,314,000 GiB-s` (`954,000` billable × `$0.000004` = `$3.82`) → **~$5.70–$6.70/month**.
  - Avoid Dedicated workload profiles, private endpoints, or planned maintenance windows—those trigger the **Dedicated Plan Management** charge ([Billing in Azure Container Apps](https://learn.microsoft.com/en-us/azure/container-apps/billing)).
- **Scale-to-zero, cooldown, and cold-start latency** ([Set scaling rules in ACA](https://learn.microsoft.com/en-us/azure/container-apps/scale-app), [Reducing cold-start time on ACA](https://learn.microsoft.com/en-us/azure/container-apps/cold-start)):
  - KEDA waits **300 seconds (5 minutes)** of zero traffic (cooldown period) before scaling a revision down to `0`.
  - Cold-start time is dominated by **container image pull** + **process startup**. Because Recipe Lab's backend is a compiled **Go binary** (with static frontend assets embedded via `embed.FS` or served from a tiny `distroless`/`scratch`/`alpine` image ~15–25 MB), keeping the image small and hosting it in an `australiaeast` registry (or GitHub Container Registry `ghcr.io` with tiny layers) typically yields **~1–3 second** cold starts—barely noticeable when opening the app to check a dinner recipe.
- **Static Web Apps limitations** ([SWA Hosting Plans](https://learn.microsoft.com/en-us/azure/static-web-apps/plans), [SWA Custom Authentication](https://learn.microsoft.com/en-us/azure/static-web-apps/authentication-custom)):
  - Free tier only supports preconfigured auth (Entra ID / GitHub) and does **not** allow custom Google OAuth registrations, custom role-assignment functions, or linking an external Container App backend. All three require the **Standard** plan (`$9/app/mo`), making SWA strictly more expensive and more complex than serving the SPA directly from the Go Container App.
- **App Service Free (`F1`) disqualification** ([App Service Linux Pricing](https://azure.microsoft.com/en-au/pricing/details/app-service/linux/)):
  - *"Free and shared service plans do not support SSL."* Combined with `.eat` HSTS preloading (see Section 4), `F1` cannot serve `recipelab.eat` in any modern browser.

---

## 2. Persistence Options (`australiaeast`)

### Comparison

| Option | `australiaeast` Retail Rate (USD) | Est. 2-User Cost / mo | Relational SQL? | Scale-to-Zero Friendly? | Migration Effort from `pgx/v5` | Key Gotcha |
| :--- | :--- | :---: | :---: | :---: | :---: | :--- |
| **SQLite + Litestream → Azure Blob Storage** | Blob Hot LRS: `$0.020/GB/mo` + tiny ops | **~$0.05–$0.20** | Yes (SQLite) | Yes (with `maxReplicas: 1`) | Medium (swap `pgx/v5` for SQLite driver/DDL) | Must pin `maxReplicas: 1`; handle `SIGTERM` flush within ACA's 30s grace period; cold-start restore adds ~0.2–1s |
| **SQLite on Azure Files (SMB)** | Files v2 Hot LRS: `$0.0276/GB/mo` (Std: `$0.066/GB/mo`) | **~$0.05–$0.15** | Yes (SQLite) | Risky | Medium | **Do not use with WAL mode**—SQLite WAL does not work over network filesystems; SMB locking/caching risks corruption & `disk I/O error (10)` |
| **Azure Cosmos DB (Free Tier)** | First **1,000 RU/s** + **25 GB** free forever | **$0.00** | No (NoSQL JSON) | Yes (always on, free) | High (rewrite SQL to document model) | 1 free-tier account per subscription; **not** available on Serverless; must opt in at creation |
| **Azure Cosmos DB (Serverless)** | `$0.285 / 1M RUs` + `$0.2875 / GB/mo` | **~$0.30–$1.00** | No (NoSQL JSON) | Yes (pay-per-RU) | High (rewrite SQL to document model) | Slightly pricier than Free Tier; `australiaeast` is ~14% above US East `$0.25` rate |
| **Azure DB for PostgreSQL Flexible Server (`B1ms`)** | Compute: `$12.41/mo` US ref (~`$15–$16/mo` `australiaeast`) + Min 32 GiB storage @ `$0.138/GB` = `$4.42/mo` | **~$17.00–$21.00** | Yes (PostgreSQL) | **No** (manual stop auto-restarts after 7d) | **None** (matches `go.mod` `pgx/v5`) | Exceeds ~$15/mo budget on its own; 32 GiB minimum disk |
| **Azure Table Storage + Blob Storage** | Tables LRS: `$0.0495/GB/mo` + `$0.00036/10k ops`; Blob Hot LRS: `$0.020/GB/mo` | **~$0.05–$0.15** | No (Key-Value) | Yes | High (manual indexing/search) | Poor fit for recipe search/tag filtering; Blob Storage *is* ideal for recipe photos alongside any DB |

### Deep-Dive on Key Persistence Caveats

#### A. Why SQLite Directly on Azure Files (SMB) Is a Trap
- Per [SQLite's official WAL documentation](https://sqlite.org/wal.html):
  > *"All processes using a database must be on the same host computer; **WAL does not work over a network filesystem.** This is because WAL requires all processes to share a small amount of memory and processes on separate host machines obviously cannot share memory with each other."*
- Using `PRAGMA journal_mode=WAL` over an SMB mount (Azure Files) fails with `disk I/O error (10)` or risks database corruption under SMB client caching/oplocks. While SQLite 3.7.4+ can bypass `-shm` if `PRAGMA locking_mode=EXCLUSIVE` is set before the first access, or fall back to rollback journal (`DELETE` mode) with SMB cache disabled (`cache=none,nobrl`), performance degrades sharply and Azure Files SMB still carries split-brain risks during ACA revision rollouts (when an old and new revision briefly overlap).
- ACA also supports **NFS** Azure Files mounts ([Storage mounts in ACA](https://learn.microsoft.com/en-us/azure/container-apps/storage-mounts)), but NFS requires a custom VNet, disables encryption-in-transit, and still suffers from network-filesystem locking caveats.

#### B. SQLite on Ephemeral Local Disk + Litestream to Azure Blob Storage
- [Litestream natively supports Azure Blob Storage](https://litestream.io/guides/azure/) (`abs://STORAGEACCOUNT@CONTAINERNAME/PATH`) and authenticates via storage account key or SAS/environment credentials.
- **How it works on ACA Consumption**:
  1. Pin `maxReplicas: 1` and use **single-revision mode** (or ensure rolling updates stop old replicas / avoid dual writers) so only one container ever writes to the Blob replica.
  2. On container startup, run:
     ```sh
     litestream restore -if-db-not-exists -if-replica-exists /data/recipelab.db abs://$STORAGE_ACCOUNT@$CONTAINER/recipelab.db
     exec litestream replicate -exec "/app/recipelab" /data/recipelab.db abs://$STORAGE_ACCOUNT@$CONTAINER/recipelab.db
     ```
     (`-if-replica-exists` exits `0` cleanly on first-ever boot before any backup exists — [Litestream `restore` reference](https://litestream.io/reference/restore/).)
  3. **Restore latency**: For a 2-user recipe database (a few MB to tens of MB), restoring from an `australiaeast` Blob Storage account into an `australiaeast` Container App typically takes **~100–500 ms** over the Azure backbone.
  4. **Graceful shutdown on scale-to-zero**: When ACA scales in to zero or deactivates a revision, it sends **`SIGTERM`** and waits **30 seconds** before sending **`SIGKILL`** ([Application lifecycle management in ACA](https://learn.microsoft.com/en-us/azure/container-apps/application-lifecycle-management#shutdown)). Running the app under `litestream replicate -exec` ensures Litestream intercepts `SIGTERM`, stops the Go server cleanly, and flushes the final WAL frames to Azure Blob Storage well within the 30-second window.
- **Bonus**: The same Azure Storage account hosts recipe photos in a separate Blob container for `$0.020/GB/mo`.

#### C. Azure Cosmos DB Free Tier vs. Serverless
- **Free Tier** ([Azure Cosmos DB lifetime free tier](https://learn.microsoft.com/en-us/azure/cosmos-db/free-tier)):
  - Grants **1,000 RU/s** provisioned throughput + **25 GB** storage free for the lifetime of the account (limit: **1 free-tier account per Azure subscription**, must opt in at creation via `--enable-free-tier true`).
  - **Important**: *"Free tier is currently not available for serverless accounts."* You must use Provisioned Throughput (e.g., 1 shared-throughput database capped at 1,000 RU/s, up to 25 containers) to stay at `$0.00/mo`.
  - If your MVP subscription already uses its single Free Tier Cosmos DB account, **Cosmos DB Serverless** in `australiaeast` costs `$0.285 / 1M RUs` + `$0.2875 / GB/mo` (typically **< $1/month** for 2 users).
- **Trade-off**: Recipe Lab's existing Go code uses `pgx/v5` (relational SQL). Moving to Cosmos DB NoSQL means rewriting the repository layer to document queries (though recipes—title, ingredients array, steps array, tags—actually map very naturally to JSON documents!).

#### D. Azure Database for PostgreSQL Flexible Server (`B1ms`)
- **Pros**: Zero database migration—`recipe-lab` already uses `pgx/v5` and `postgres:16-alpine`. Full SQL, full-text search (`tsvector`), ACID, automated backups (free up to provisioned disk size).
- **Cons**: Minimum disk is **32 GiB** (`$0.138/GB/mo` in `australiaeast` = **$4.42/mo**), plus `B1ms` compute (`$12.41/mo` US East reference; slightly higher in `australiaeast`), totaling **~$17–$21/month**. There is no automatic scale-to-zero—manually stopping a Flexible Server auto-restarts after 7 days. Still worth considering *if* the user prefers paying ~$5/mo over the $15 soft target to keep Postgres and avoid rewriting `pgx/v5` queries.

---

## 3. Google IDP Authentication Options

### Option A: Azure Container Apps Built-in Authentication (Easy Auth) + Go Allowlist Middleware

- **How it works** ([ACA Authentication](https://learn.microsoft.com/en-us/azure/container-apps/authentication), [ACA Google Provider](https://learn.microsoft.com/en-us/azure/container-apps/authentication-google)):
  - Runs as an isolated platform sidecar on every replica.
  - With **Require authentication** enabled (`unauthenticatedClientAction: RedirectToLoginPage` → Google), unauthenticated browser requests are automatically redirected to `/.auth/login/google`, Google redirects back to `/.auth/login/google/callback`, and the sidecar sets an authenticated session cookie.
  - On every authenticated request, ACA strips any client-supplied auth headers and injects trusted headers ([Work with user identities](https://learn.microsoft.com/en-us/azure/app-service/configure-authentication-user-identities)):
    - `X-MS-CLIENT-PRINCIPAL` (Base64-encoded JSON with `auth_typ` and `claims` array)
    - `X-MS-CLIENT-PRINCIPAL-NAME` (email / user principal name)
    - `X-MS-CLIENT-PRINCIPAL-ID` (Google subject ID)
    - `X-MS-CLIENT-PRINCIPAL-IDP` (`google`)
  - Sign-out is built in at `/.auth/logout`.

- **CRITICAL GOTCHA — The 2-Email Allowlist Gap**:
  - **ACA Easy Auth with Google does NOT have a built-in email allowlist.** Unlike Microsoft Entra ID (where you can restrict app assignment to specific tenant users), configuring Google in Easy Auth allows **any Google account in the world** to sign in and reach your app container!
  - **Required mitigation (in-app Go middleware)**:
    - Enforce an allowlist middleware in `chi` (e.g., `ALLOWED_EMAILS=alice@gmail.com,bob@gmail.com` from an ACA env var/secret):
      1. Decode `X-MS-CLIENT-PRINCIPAL` (Base64 → JSON) and extract the verified email claim (`http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress` or `email`, falling back to `X-MS-CLIENT-PRINCIPAL-NAME`), normalized with `strings.ToLower(strings.TrimSpace(...))`.
      2. If the header is missing or the email is not in the 2-email set, immediately return `403 Forbidden` (with a link to `/.auth/logout` so a wrong Google account can switch).
    - **Defense-in-depth at Google Cloud Console**: Keep the Google OAuth consent screen in **Testing** publishing status and add only the 2 household Gmail addresses under **Test users**. Google will block any other Google account before it even reaches ACA! (Note: in Testing mode, Google OAuth *refresh tokens* expire after 7 days, which is harmless here because Recipe Lab doesn't need offline Google API access and Easy Auth manages its own session cookie.)
  - **Custom domain redirect URI**: In Google Cloud Console, register **both** (or just your custom domain once live):
    - Authorized JavaScript origin: `https://recipelab.eat`
    - Authorized Redirect URI: `https://recipelab.eat/.auth/login/google/callback`
  - **SPA routing gotcha**: Ensure your frontend router does not swallow `/.auth/*` routes—requests to `/.auth/login/google` and `/.auth/logout` must hit the server/sidecar directly.
  - **Local dev caveat**: The Easy Auth sidecar doesn't run locally, so your Go middleware needs a local-dev bypass flag (e.g., `DEV_AUTH_EMAIL`, strictly disabled when `CONTAINER_APP_NAME` is set).

### Option B: App-Level OAuth 2.0 / OIDC in Go

- **How it works**: Use `golang.org/x/oauth2` + `github.com/coreos/go-oidc/v3` in the Go backend to handle `/auth/login`, `/auth/callback`, and `/auth/logout`, verifying Google's ID token (`iss`, `aud`, `exp`, `email_verified == true`, and `email` ∈ 2-email allowlist) and issuing an encrypted/signed `HttpOnly; Secure; SameSite=Lax` session cookie (e.g., HMAC-signed JWT or `gorilla/securecookie` with a 30-day expiry).
- **Pros vs. Easy Auth**:
  - **100% portable** (works identically locally with `go run`, on ACA, Fly.io, or a VPS).
  - **Strict allowlist enforced at login callback**—unauthorized Google accounts never even receive a session cookie.
  - Full control over cookie duration (e.g., stay logged in for 30 days on kitchen iPads/phones without re-authing) and clean `401` JSON responses for API calls.
  - No Easy Auth sidecar quirks or local-dev header mocking.
- **Cons vs. Easy Auth**: ~150 lines of Go auth code to write and maintain (PKCE/state cookie, callback handler, session cookie signing).

### Auth Recommendation
- **If you want fastest Azure setup**: **ACA Easy Auth (Google)** + **20-line Go `chi` allowlist middleware** + Google OAuth "Testing" mode.
- **If you value clean local dev & long-lived kitchen-tablet sessions**: **App-level Go OIDC** (`coreos/go-oidc` + signed `HttpOnly` cookie) + Google OAuth "Testing" mode. Both cost **$0.00/month**.

---

## 4. Custom Domain & Free Managed TLS (`recipelab.eat`)

### Critical `.eat` TLD Fact: Mandatory HTTPS (HSTS Preloaded)
- Per [Google Registry's `.eat` domain policy](https://www.registry.google/policies/registration/eat/) and [`.eat` product page](https://www.registry.google/domains/eat/):
  > *"Every `.eat` domain is included on the HSTS preload list, making HTTPS required on all connections without extra setup."*
- Browsers refuse plain HTTP connections to `recipelab.eat`. You **must** have a valid TLS certificate bound before the site will load in any browser.

### Binding `recipelab.eat` on Azure Container Apps with Free Managed Certificate
Per [Custom domain names and free managed certificates in Azure Container Apps](https://learn.microsoft.com/en-us/azure/container-apps/custom-domains-managed-certificates):

| Domain | DNS Records to Create | ACA Validation Method | Free Auto-Renewing TLS? |
| :--- | :--- | :--- | :---: |
| **Apex (`recipelab.eat`)** | `A` record: `@` → ACA environment static IP (`az containerapp env show --query properties.staticIp`)<br>`TXT` record: `asuid` → verification ID (`az containerapp show --query properties.customDomainVerificationId`) | `HTTP` (`--validation-method HTTP`) | **Yes** (DigiCert) |
| **Subdomain (`www.recipelab.eat`)** | `CNAME` record: `www` → `<app>.<env>.australiaeast.azurecontainerapps.io`<br>`TXT` record: `asuid.www` → verification ID | `CNAME` (`--validation-method CNAME`) | **Yes** (DigiCert) |

### CLI Sequence for Apex `recipelab.eat`
```bash
# 1. Fetch ACA environment IP and domain verification ID
az containerapp env show -n $ENV -g $RG -o tsv --query "properties.staticIp"
az containerapp show -n $APP -g $RG -o tsv --query "properties.customDomainVerificationId"

# 2. Add DNS records at your DNS provider:
#    A    @      -> <staticIp>
#    TXT  asuid  -> <customDomainVerificationId>

# 3. Add hostname and bind free Managed Certificate
az containerapp hostname add --hostname recipelab.eat -g $RG -n $APP
az containerapp hostname bind --hostname recipelab.eat -g $RG -n $APP \
  --environment $ENV --validation-method HTTP
```

### Gotchas & Requirements for ACA Managed Certificates
1. **Direct public reachability from DigiCert IPs**: Do **not** put Cloudflare proxy (orange cloud) or an intermediate CNAME in front of `recipelab.eat`—it blocks certificate issuance and automatic renewal.
2. **CAA records**: If your DNS zone has any `CAA` record on `recipelab.eat`, you **must** add `0 issue "digicert.com"`, otherwise issuance/renewal fails.
3. **App must not be stopped**: Keep the container app running (not manually stopped) so ingress serves DigiCert's HTTP validation challenge during issuance and renewals. (Scale-to-zero with external HTTP ingress enabled is fine because ingress remains active; manually stopping the app causes validation timeouts.)
4. **HTTPS-only ingress**: Ensure `allowInsecure: false` on ingress (required by Easy Auth and good practice alongside `.eat` HSTS).
5. **Apex vs. `www`**: You can bind `recipelab.eat` directly as the primary domain—no need for `www.recipelab.eat` unless you also want a `www` → apex redirect. Note that ACA Consumption environments have a static environment IP (`properties.staticIp`), so standard `A` records work at every DNS registrar without needing `ALIAS`/`ANAME`/CNAME flattening.

---

## 5. Top 3 Concrete Stack Topologies

### Topology 1 (Recommended — Ultra-Lean Relational): ACA Scale-to-Zero + SQLite/Litestream + Blob Storage
- **Compute**: Azure Container Apps Consumption (`minReplicas: 0`, `maxReplicas: 1`, `0.25 vCPU / 0.5 GiB`, single Go binary + embedded SPA) — **$0.00/mo**
- **Database + Images**: SQLite (WAL on local ephemeral disk) + Litestream continuously replicating to Azure Blob Storage (`australiaeast`, Hot LRS) + separate Blob container for recipe photos — **~$0.05–$0.20/mo**
- **Auth**: ACA Easy Auth (Google) + 20-line Go 2-email allowlist middleware (or Go OIDC) + Google OAuth Testing mode — **$0.00/mo**
- **Domain/TLS**: `recipelab.eat` apex `A` + `asuid` `TXT` + ACA Free Managed Certificate — **$0.00/mo**
- **Estimated Total**: **~$0.05–$0.20 USD/month** (or **~$6–$7/mo** if you later bump `minReplicas: 1` to eliminate 1–3s cold starts).
- **Trade-off**: Requires migrating the existing `pgx/v5` queries to SQLite (e.g., `modernc.org/sqlite` or `mattn/go-sqlite3`) and wiring Litestream into the container entrypoint with graceful `SIGTERM` handling.

### Topology 2 (Zero-Ops Free Managed DB): ACA Scale-to-Zero + Cosmos DB Free Tier + Blob Storage
- **Compute**: Azure Container Apps Consumption (`minReplicas: 0`, `0.25 vCPU / 0.5 GiB`) — **$0.00/mo**
- **Database**: Azure Cosmos DB for NoSQL **Lifetime Free Tier** (1,000 RU/s shared DB, 25 GB, `australiaeast`) — **$0.00/mo** (or Cosmos DB Serverless at **~$0.30–$1.00/mo** if the subscription's 1 Free Tier slot is already taken)
- **Images**: Azure Blob Storage (Hot LRS) — **~$0.05/mo**
- **Auth + Domain/TLS**: Same as Topology 1 — **$0.00/mo**
- **Estimated Total**: **$0.00–$1.00 USD/month**
- **Trade-off**: No `maxReplicas: 1` constraint and zero backup/restore plumbing, at the cost of rewriting the relational `pgx/v5` schema into a JSON document model (though recipes fit JSON documents naturally).

### Topology 3 (Zero Code Migration for DB): ACA Scale-to-Zero + PostgreSQL Flexible Server (`B1ms`)
- **Compute**: Azure Container Apps Consumption (`minReplicas: 0`, `0.25 vCPU / 0.5 GiB`) — **$0.00/mo**
- **Database**: Azure Database for PostgreSQL Flexible Server (`B1ms`, 1 vCore, 2 GiB RAM, 32 GiB storage, `australiaeast`) — **~$17–$21/mo**
- **Images**: Azure Blob Storage (Hot LRS) — **~$0.05/mo**
- **Auth + Domain/TLS**: Same as Topology 1 — **$0.00/mo**
- **Estimated Total**: **~$17–$21 USD/month**
- **Trade-off**: Slightly above the ~$15/mo soft target, but keeps the existing Go `pgx/v5` + PostgreSQL 16 codebase 100% intact with zero database rewrite and full managed backups.

---

## Primary Sources

- [Billing in Azure Container Apps — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/billing)
- [Azure Container Apps Pricing — Microsoft Azure](https://azure.microsoft.com/en-au/pricing/details/container-apps/)
- [Set scaling rules in Azure Container Apps — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/scale-app)
- [Reducing cold-start time on Azure Container Apps — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/cold-start)
- [Application lifecycle management (Shutdown / SIGTERM) in ACA — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/application-lifecycle-management#shutdown)
- [Use storage mounts in Azure Container Apps — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/storage-mounts)
- [Authentication and authorization in Azure Container Apps — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/authentication)
- [Enable authentication in Azure Container Apps with Google — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/authentication-google)
- [Work with user identities in Azure App Service authentication — Microsoft Learn](https://learn.microsoft.com/en-us/azure/app-service/configure-authentication-user-identities)
- [Custom domain names and free managed certificates in ACA — Microsoft Learn](https://learn.microsoft.com/en-us/azure/container-apps/custom-domains-managed-certificates)
- [Azure Static Web Apps hosting plans — Microsoft Learn](https://learn.microsoft.com/en-us/azure/static-web-apps/plans)
- [Custom authentication in Azure Static Web Apps — Microsoft Learn](https://learn.microsoft.com/en-us/azure/static-web-apps/authentication-custom)
- [App Service for Linux Pricing — Microsoft Azure](https://azure.microsoft.com/en-au/pricing/details/app-service/linux/)
- [Azure Cosmos DB lifetime free tier — Microsoft Learn](https://learn.microsoft.com/en-us/azure/cosmos-db/free-tier)
- [Azure Cosmos DB Serverless Pricing — Microsoft Azure](https://azure.microsoft.com/en-us/pricing/details/cosmos-db/serverless/)
- [Azure Database for PostgreSQL Flexible Server Pricing — Microsoft Azure](https://azure.microsoft.com/en-au/pricing/details/postgresql/flexible-server/)
- [Azure Storage Blobs Pricing — Microsoft Azure](https://azure.microsoft.com/en-in/pricing/details/storage/blobs/)
- [Azure Tables Storage Pricing — Microsoft Azure](https://azure.microsoft.com/en-us/pricing/details/storage/tables/)
- [Azure Retail Prices REST API (`australiaeast` live USD meters)](https://learn.microsoft.com/en-us/rest/api/cost-management/retail-prices/azure-retail-prices-overview)
- [Write-Ahead Logging (WAL) — SQLite Official Documentation](https://sqlite.org/wal.html)
- [Replicating to Azure Blob Storage — Litestream Official Docs](https://litestream.io/guides/azure/)
- [Command: restore — Litestream Official Docs](https://litestream.io/reference/restore/)
- [.eat Domain Registration Policy & HSTS Preload — Google Registry](https://www.registry.google/policies/registration/eat/)
- [.eat Domain Overview — Google Registry](https://www.registry.google/domains/eat/)
