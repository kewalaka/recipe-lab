# Agents Guide

Recipe Lab exposes a JSON HTTP API under `/api/*` for household apps and AI agents.

## API Reference

- Read [`docs/API.md`](docs/API.md) for all endpoints, request/response JSON shapes, authentication rules, and error formats (`{ "error": "..." }`).

## Environment Variables for Agent Access

When interacting with a running Recipe Lab instance from an agent or script, use:

- `RECIPE_LAB_URL` — Base URL of the Recipe Lab instance (e.g. `https://recipelab.eat` or `http://localhost:8080`).
- `RECIPE_LAB_TOKEN` — Static bearer token matching the server's `AGENT_API_TOKEN`.

Send the token on every `/api/*` request using the `Authorization` header:

```bash
curl -sS \
  -H "Authorization: Bearer ${RECIPE_LAB_TOKEN}" \
  "${RECIPE_LAB_URL}/api/me"
```

Bearer-authenticated requests do not require CSRF headers (`Origin`, `Referer`, or `X-Requested-With`). Any invalid `Authorization` header fails closed with `401`.

## Local Setup

To configure Google OAuth (Testing mode) and local/prod auth secrets interactively, run:

```bash
./scripts/setup-auth.sh
```
