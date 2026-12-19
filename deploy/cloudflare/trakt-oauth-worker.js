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

const ERROR_COPY = {
  "unknown callback path": {
    title: "回调地址不正确",
    zh: "这个地址仅用于接收 Trakt 授权回调。请从 MeowFlix 设置页重新点击「连接 Trakt」。",
  },
  "missing code": {
    title: "缺少授权码",
    zh: "Trakt 没有返回授权码，可能是授权被取消，或链接已经失效。",
  },
  "missing state": {
    title: "缺少授权状态",
    zh: "授权请求不完整，请返回 MeowFlix 重新发起连接。",
  },
  "invalid state encoding": {
    title: "授权状态无法识别",
    zh: "授权请求已损坏或不完整，请返回 MeowFlix 重新连接。",
  },
  "invalid state payload": {
    title: "授权状态无效",
    zh: "授权请求已过期或已损坏，请返回 MeowFlix 重新连接。",
  },
  "invalid state nonce": {
    title: "授权状态无效",
    zh: "授权请求已过期或已损坏，请返回 MeowFlix 重新连接。",
  },
  "state host is not a loopback address": {
    title: "回调目标地址不受信任",
    zh: "为保护你的账号，MeowFlix 只会把授权结果转回本机地址。",
  },
  "state port is invalid": {
    title: "回调端口无效",
    zh: "请确认 MeowFlix 正在运行，然后重新连接 Trakt。",
  },
  "invalid callback URL": {
    title: "回调地址无效",
    zh: "无法解析本次授权回调，请返回 MeowFlix 重新连接。",
  },
};

function copyFor(reason) {
  return (
    ERROR_COPY[reason] || {
      title: "Trakt 授权未完成",
      zh: "授权回调校验失败，请返回 MeowFlix 设置页重新连接 Trakt。",
    }
  );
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
  const copy = copyFor(reason);
  const rows = [];
  if (code) rows.push(["code", String(code).slice(0, 200)]);
  if (state) rows.push(["state", String(state).slice(0, 200)]);
  rows.push(["reason", String(reason || "unknown error")]);
  const details = rows
    .map(
      ([k, v]) =>
        `<div class="row"><span class="key">${escapeHTML(k)}</span><code>${escapeHTML(v)}</code></div>`,
    )
    .join("");
  return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>MeowFlix · Trakt 授权失败</title>
<style>
  :root {
    color-scheme: light dark;
    --bg: #f4efe7;
    --bg-glow: rgba(214, 138, 74, 0.16);
    --card: rgba(255, 255, 255, 0.9);
    --border: rgba(60, 42, 24, 0.1);
    --text: #2b2118;
    --muted: #74665a;
    --faint: #9a8c7e;
    --accent: #c2652a;
    --soft: #fbf3e8;
    --code-bg: rgba(60, 42, 24, 0.06);
    --shadow: 0 24px 70px rgba(75, 48, 22, 0.14);
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #171310;
      --bg-glow: rgba(214, 138, 74, 0.12);
      --card: rgba(35, 29, 24, 0.92);
      --border: rgba(255, 232, 205, 0.1);
      --text: #f3e9dd;
      --muted: #b8a898;
      --faint: #8f8173;
      --accent: #e39a5c;
      --soft: rgba(227, 154, 92, 0.12);
      --code-bg: rgba(255, 232, 205, 0.07);
      --shadow: 0 24px 70px rgba(0, 0, 0, 0.45);
    }
  }
  * { box-sizing: border-box; }
  html, body { min-height: 100%; }
  body {
    margin: 0;
    min-height: 100vh;
    display: grid;
    place-items: center;
    padding: 28px;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
      "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
    color: var(--text);
    background:
      radial-gradient(720px 420px at 50% 0%, var(--bg-glow), transparent 70%),
      var(--bg);
    -webkit-font-smoothing: antialiased;
  }
  .card {
    width: min(520px, 100%);
    padding: 34px 34px 28px;
    border-radius: 24px;
    border: 1px solid var(--border);
    background: var(--card);
    box-shadow: var(--shadow);
    backdrop-filter: blur(16px);
    text-align: center;
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    font-weight: 600;
    letter-spacing: 0.08em;
    color: var(--muted);
    text-transform: uppercase;
  }
  .brand svg { width: 20px; height: 20px; color: var(--accent); }
  .badge {
    width: 62px;
    height: 62px;
    margin: 26px auto 18px;
    display: grid;
    place-items: center;
    border-radius: 20px;
    background: var(--soft);
    color: var(--accent);
  }
  .badge svg { width: 30px; height: 30px; }
  h1 {
    margin: 0;
    font-size: 23px;
    line-height: 1.35;
    letter-spacing: -0.01em;
  }
  .sub {
    margin: 7px 0 0;
    font-size: 12px;
    color: var(--faint);
    letter-spacing: 0.04em;
  }
  .lead {
    margin: 18px auto 0;
    max-width: 390px;
    font-size: 15px;
    line-height: 1.7;
    color: var(--muted);
  }
  .hint {
    margin: 22px 0 0;
    padding: 12px 16px;
    border-radius: 13px;
    background: var(--soft);
    font-size: 13px;
    line-height: 1.65;
    color: var(--muted);
  }
  .hint span {
    display: inline-block;
    margin-top: 2px;
    font-size: 12px;
    color: var(--faint);
  }
  details {
    margin-top: 20px;
    text-align: left;
    border-top: 1px solid var(--border);
    padding-top: 14px;
    font-size: 12px;
    color: var(--faint);
  }
  summary {
    cursor: pointer;
    user-select: none;
    list-style: none;
    text-align: center;
    outline: none;
  }
  summary::-webkit-details-marker { display: none; }
  summary::before { content: "▸ "; }
  details[open] summary::before { content: "▾ "; }
  .rows {
    margin-top: 12px;
    padding: 10px 12px;
    border-radius: 11px;
    background: var(--code-bg);
    display: grid;
    gap: 7px;
  }
  .row {
    display: grid;
    grid-template-columns: 54px 1fr;
    gap: 8px;
    align-items: start;
  }
  .key {
    color: var(--faint);
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  }
  code {
    color: var(--muted);
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    word-break: break-all;
  }
  @media (max-width: 480px) {
    body { padding: 16px; }
    .card { padding: 28px 20px 22px; border-radius: 20px; }
  }
</style>
</head>
<body>
<main class="card">
  <div class="brand">
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 8.5c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2Zm14 0c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2ZM9 5.5c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2Zm6 0c1.1 0 2 .9 2 2s-.9 2-2 2-2-.9-2-2 .9-2 2-2Zm-3 6.5c2.6 0 5 1.7 5 3.8 0 1.6-1.3 2.7-3 2.7-.8 0-1.5-.3-2-.7-.5.4-1.2.7-2 .7-1.7 0-3-1.1-3-2.7 0-2.1 2.4-3.8 5-3.8Z" fill="currentColor"/></svg>
    <span>MeowFlix</span>
  </div>
  <div class="badge" aria-hidden="true">
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 3.5 18h17L12 3Z"/><path d="M12 9v4"/><circle cx="12" cy="15.6" r=".8" fill="currentColor" stroke="none"/></svg>
  </div>
  <h1>${escapeHTML(copy.title)}</h1>
  <p class="sub">Trakt authorization failed</p>
  <p class="lead">${escapeHTML(copy.zh)}</p>
  <p class="hint">请返回 MeowFlix 设置页重新连接 Trakt。<br><span>Return to MeowFlix settings and connect Trakt again.</span></p>
  <details>
    <summary>技术详情</summary>
    <div class="rows">${details}</div>
  </details>
</main>
</body>
</html>`;
}

function errorResponse(reason, code, state) {
  return new Response(errorPage(reason, code, state), {
    status: 400,
    headers: {
      "content-type": "text/html; charset=utf-8",
      "cache-control": "no-store",
      "x-content-type-options": "nosniff",
      "referrer-policy": "no-referrer",
      "x-frame-options": "DENY",
      "content-security-policy":
        "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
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
