export default {
  async fetch(request, env) {
    if (!env?.ACA_ORIGIN || !env?.ORIGIN_VERIFY_SECRET) {
      return new Response("Worker misconfigured", { status: 500 });
    }

    const incoming = new URL(request.url);
    const origin = new URL(env.ACA_ORIGIN);

    const target = new URL(origin.href);
    target.pathname = incoming.pathname;
    target.search = incoming.search;

    const headers = new Headers(request.headers);
    headers.set("Host", origin.host);
    headers.set("X-Forwarded-Host", incoming.host);
    headers.set("X-Forwarded-Proto", incoming.protocol.replace(":", ""));
    headers.set("X-Origin-Verify", env.ORIGIN_VERIFY_SECRET);

    const hasBody = request.method !== "GET" && request.method !== "HEAD";
    return fetch(target.toString(), {
      method: request.method,
      headers,
      body: hasBody ? request.body : undefined,
      redirect: "manual",
    });
  },
};
