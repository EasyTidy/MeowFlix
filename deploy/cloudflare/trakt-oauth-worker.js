// Cloudflare Worker for the Trakt OAuth callback of MeowFlix.
//
// Route / custom domain: https://auth.meowflix.easytidy.net/oauth/trakt/callback
//
// The local daemon encodes its loopback host/port and a nonce into `state`
// (base64url JSON: {"n":nonce,"h":host,"p":port}). The Worker only validates
// that state and redirects the Trakt authorization code back to that loopback
// address. It keeps no state, needs no KV/secrets, never logs the code and
// never forwards it to any other origin.

const CALLBACK_PATH = "/oauth/trakt/callback";
const LOOPBACK_HOSTS = new Set(["127.0.0.1", "localhost", "::1"]);

/**
 * Validates a callback URL and returns either
 * `{ status: 302, location }` or `{ status: 400, error }`.
 * Pure: no I/O, no storage.
 */
export function callbackRedirect(input) {
  let url;
  try {
    url = new URL(String(input));
  } catch {
    return { status: 400, error: "invalid callback URL" };
  }
  if (url.pathname !== CALLBACK_PATH) {
    return { status: 400, error: "unknown callback path" };
  }
  const code = url.searchParams.get("code");
  const rawState = url.searchParams.get("state");
  if (!code) {
    return { status: 400, error: "missing code" };
  }
  if (!rawState) {
    return { status: 400, error: "missing state" };
  }

  let state;
  try {
    state = decodeState(rawState);
  } catch (err) {
    return { status: 400, error: err.message };
  }

  const { n, h, p } = state;
  if (typeof n !== "string" || n.trim() === "" || n.length > 256) {
    return { status: 400, error: "invalid state nonce" };
  }
  if (typeof h !== "string" || !LOOPBACK_HOSTS.has(h)) {
    return { status: 400, error: "state host is not a loopback address" };
  }
  if (typeof p !== "number" || !Number.isInteger(p) || p < 1 || p > 65535) {
    return { status: 400, error: "state port is invalid" };
  }

  const hostPort = h === "::1" ? `[${h}]:${p}` : `${h}:${p}`;
  const query = new URLSearchParams();
  query.set("code", code);
  query.set("state", rawState);
  return {
    status: 302,
    location: `http://${hostPort}${CALLBACK_PATH}?${query.toString()}`,
  };
}

function decodeState(raw) {
  // URL-safe base64 without padding only.
  if (!/^[A-Za-z0-9_-]+$/.test(raw) || raw.length % 4 === 1) {
    throw new Error("invalid state encoding");
  }
  const padded =
    raw.replace(/-/g, "+").replace(/_/g, "/") +
    "=".repeat((4 - (raw.length % 4)) % 4);
  let binary;
  try {
    binary = atob(padded);
  } catch {
    throw new Error("invalid state encoding");
  }
  let text;
  try {
    const bytes = Uint8Array.from(binary, (c) => c.charCodeAt(0));
    text = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    throw new Error("invalid state encoding");
  }
  let obj;
  try {
    obj = JSON.parse(text);
  } catch {
    throw new Error("invalid state payload");
  }
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) {
    throw new Error("invalid state payload");
  }
  return obj;
}

function escapeHTML(value) {
  return String(value).replace(/[&<>"']/g, (c) => {
    switch (c) {
      case "&":
        return "&amp;";
      case "<":
        return "&lt;";
      case ">":
        return "&gt;";
      case '"':
        return "&quot;";
      default:
        return "&#39;";
    }
  });
}

function errorPage(reason, code, state) {
  const detail = `code=${escapeHTML(String(code || "").slice(0, 200))} state=${escapeHTML(String(state || "").slice(0, 200))}`;
  return `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>MeowFlix · Trakt</title></head>
<body><main>
<h2>Trakt 授权失败 / Trakt authorization failed</h2>
<p>${escapeHTML(reason)}</p>
<p class="muted small">${detail}</p>
<p>请返回 MeowFlix 设置页重新连接 Trakt。 / Return to MeowFlix settings and connect Trakt again.</p>
</main></body></html>`;
}

function errorResponse(reason, code, state) {
  return new Response(errorPage(reason, code, state), {
    status: 400,
    headers: {
      "content-type": "text/html; charset=utf-8",
      "cache-control": "no-store",
      "x-content-type-options": "nosniff",
      "referrer-policy": "no-referrer",
    },
  });
}

export default {
  async fetch(request) {
    if (request.method !== "GET" && request.method !== "HEAD") {
      return new Response("Method not allowed", {
        status: 405,
        headers: { "content-type": "text/plain; charset=utf-8" },
      });
    }
    const result = callbackRedirect(request.url);
    if (result.status === 302) {
      return Response.redirect(result.location, 302);
    }
    let code = "";
    let state = "";
    try {
      const url = new URL(request.url);
      code = url.searchParams.get("code") || "";
      state = url.searchParams.get("state") || "";
    } catch {
      // Keep the generic error page.
    }
    return errorResponse(result.error, code, state);
  },
};
