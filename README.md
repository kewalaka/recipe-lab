# Recipe Lab

A private household recipe book for saving recipes, tracking kitchen experiments, and planning meals.

![Recipe Lab landing page](docs/assets/landing-preview.png)

## What it does

- **Recipe library**: Browse by tag, search with weighted SQLite FTS5, filter by favourites or untried, and toggle favourites directly from recipe cards.
- **Quick import**: Paste a recipe URL or rough notes. Azure AI Foundry extracts structured ingredients and steps, converts imperial units to NZ/UK metric, normalises US culinary terms, and falls back to the Wayback Machine when a link is dead.
- **Kitchen experiments**: Create versioned recipe tweaks, compare ingredient and step diffs side by side, and promote a winning experiment to the base recipe.
- **Meals and ideas**: Plan upcoming meals, log cooks, and step through recipes in Cook Mode.
- **Agent and API access**: Expose a bearer-authenticated JSON API under `/api/*` for household scripts and AI agents.

## Architecture

- **Backend**: Go (`net/http`), SQLite with FTS5, embedded React SPA, and OpenTelemetry export.
- **Frontend**: React, TypeScript, Vite, and Tailwind CSS.
- **Hosting**: Single container on Azure Container Apps Express (`minReplicas: 0`, `maxReplicas: 1`) with Litestream replicating SQLite to Azure Blob Storage.
- **Edge and security**: Cloudflare Worker proxy with `X-Origin-Verify` shared secret, ACA Express IP ingress restrictions limited to Cloudflare IPv4 ranges, and Google OAuth with an email allowlist.
- **AI and observability**: Azure AI Gateway routing to Microsoft Foundry (`gpt-5.4-nano` and `gpt-5.4-mini` in `swedencentral`) with Application Insights OTLP telemetry and Foundry evaluations.

## Local development

Run the Go backend and frontend build inside Docker:

```bash
# Run Go tests
docker run --rm -e GOTOOLCHAIN=auto -v "$(pwd):/src" -w /src golang:1.26-alpine go test ./...

# Build the frontend
docker run --rm -v "$(pwd)/frontend:/app" -w /app node:22-alpine sh -c "npm ci && npm run build"

# Build and run the full container locally
docker build -t recipelab-local .
docker run --rm -p 8080:8080 -e DEV_MODE=true recipelab-local
```

With `DEV_MODE=true`, Recipe Lab runs at `http://localhost:8080` with a local dev user and mock AI extractor.

## Documentation

- [API reference](docs/API.md)
- [AI evaluations and red-teaming](docs/EVALS.md)
- [Architecture decision record](docs/adr/0001-tech-stack-and-azure-architecture.md)
- [Product specification](docs/specs/v1.md)

## License

MIT. See [LICENSE](LICENSE).
