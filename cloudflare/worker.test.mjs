import assert from "node:assert/strict";
import { describe, it, mock } from "node:test";
import worker from "./src/index.js";

const ENV = {
  ACA_ORIGIN: "https://recipelab.calmbeach-12345.australiaeast.azurecontainerapps.io",
  ORIGIN_VERIFY_SECRET: "top-secret-origin-key",
};

describe("Cloudflare Worker reverse proxy", () => {
  it("proxies path, query string, method, body, and headers with X-Origin-Verify and X-Forwarded-Host", async () => {
    let capturedUrl;
    let capturedInit;
    const fetchMock = mock.method(globalThis, "fetch", async (url, init) => {
      capturedUrl = url;
      capturedInit = init;
      return new Response(JSON.stringify({ id: "r1" }), {
        status: 201,
        headers: { "Content-Type": "application/json" },
      });
    });

    try {
      const payload = JSON.stringify({ title: "Sourdough Focaccia" });
      const req = new Request("https://recipelab.eat/api/recipes?include=sources&tag=bread", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: "Bearer agent-token-123",
          "X-Origin-Verify": "spoofed-value",
        },
        body: payload,
      });

      const res = await worker.fetch(req, ENV);

      assert.equal(res.status, 201);
      assert.equal(
        capturedUrl.toString(),
        "https://recipelab.calmbeach-12345.australiaeast.azurecontainerapps.io/api/recipes?include=sources&tag=bread"
      );
      assert.equal(capturedInit.method, "POST");
      assert.equal(capturedInit.redirect, "manual");

      const sentBody = await new Response(capturedInit.body).text();
      assert.equal(sentBody, payload);

      const sentHeaders = new Headers(capturedInit.headers);
      assert.equal(sentHeaders.get("Host"), "recipelab.calmbeach-12345.australiaeast.azurecontainerapps.io");
      assert.equal(sentHeaders.get("X-Forwarded-Host"), "recipelab.eat");
      assert.equal(sentHeaders.get("X-Forwarded-Proto"), "https");
      assert.equal(sentHeaders.get("X-Origin-Verify"), "top-secret-origin-key");
      assert.equal(sentHeaders.get("Authorization"), "Bearer agent-token-123");
    } finally {
      fetchMock.mock.restore();
    }
  });

  it("preserves 302 redirects without following them (for Google OIDC)", async () => {
    const fetchMock = mock.method(globalThis, "fetch", async (_url, init) => {
      assert.equal(init.redirect, "manual");
      return new Response(null, {
        status: 302,
        headers: {
          Location: "https://accounts.google.com/o/oauth2/v2/auth?client_id=abc",
          "Set-Cookie": "oauth_state=xyz; HttpOnly; Secure; SameSite=Lax",
        },
      });
    });

    try {
      const req = new Request("https://recipelab.eat/api/auth/login", { method: "GET" });
      const res = await worker.fetch(req, ENV);

      assert.equal(res.status, 302);
      assert.equal(
        res.headers.get("Location"),
        "https://accounts.google.com/o/oauth2/v2/auth?client_id=abc"
      );
      assert.equal(
        res.headers.get("Set-Cookie"),
        "oauth_state=xyz; HttpOnly; Secure; SameSite=Lax"
      );
    } finally {
      fetchMock.mock.restore();
    }
  });

  it("fails closed with 500 when ACA_ORIGIN or ORIGIN_VERIFY_SECRET is missing", async () => {
    let called = false;
    const fetchMock = mock.method(globalThis, "fetch", async () => {
      called = true;
      return new Response("ok");
    });

    try {
      const req = new Request("https://recipelab.eat/healthz", { method: "GET" });

      const resNoSecret = await worker.fetch(req, { ACA_ORIGIN: ENV.ACA_ORIGIN });
      assert.equal(resNoSecret.status, 500);
      assert.equal(called, false);

      const resNoOrigin = await worker.fetch(req, { ORIGIN_VERIFY_SECRET: ENV.ORIGIN_VERIFY_SECRET });
      assert.equal(resNoOrigin.status, 500);
      assert.equal(called, false);
    } finally {
      fetchMock.mock.restore();
    }
  });

  it("does not allow protocol-relative paths to override the upstream origin", async () => {
    let capturedUrl;
    const fetchMock = mock.method(globalThis, "fetch", async (url) => {
      capturedUrl = url;
      return new Response("ok", { status: 200 });
    });

    try {
      const req = new Request("https://recipelab.eat//evil.example/collect?token=leak", {
        method: "GET",
      });

      const res = await worker.fetch(req, ENV);

      assert.equal(res.status, 200);
      const parsed = new URL(capturedUrl);
      assert.equal(parsed.origin, ENV.ACA_ORIGIN);
      assert.equal(parsed.pathname, "//evil.example/collect");
      assert.equal(parsed.search, "?token=leak");
    } finally {
      fetchMock.mock.restore();
    }
  });
});
