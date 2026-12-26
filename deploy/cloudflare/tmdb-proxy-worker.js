// Cloudflare Worker: authenticated, allow-listed TMDB API proxy for MeowFlix.
//
// The client never holds a TMDB key or a permanent proxy secret. It first
// fetches a short-lived signed challenge, solves a small SHA-256 proof of work,
// exchanges it for a short-lived HMAC token, and sends that token as Bearer on
// every API request. The Worker validates the token on every request, accepts
// only the exact read endpoints the scraper uses (no pagination/discovery/
// arbitrary TMDB paths), caches upstream responses, and applies rate limits.
//
// Required Worker secrets:
//   TMDB_V4_TOKEN           TMDB API Read Access Token (v4 Bearer token)
//   PROXY_SIGNING_SECRET    long random string, at least 16 chars
// Optional vars:
//   POW_DIFFICULTY          leading zero bits, default 16 (8..24)
//   TOKEN_TTL_SECONDS       default 900 (60..3600)
//   CHALLENGE_TTL_SECONDS   default 120
//
// Optional Cloudflare Rate Limiting bindings (recommended):
//   TMDB_AUTH_LIMIT  (e.g. 20/min)
//   TMDB_API_LIMIT   (e.g. 600/min)

const UPSTREAM = "https://api.themoviedb.org";
const API_PREFIX = "/3/";

const textEncoder = new TextEncoder();
const textDecoder = new TextDecoder();

function b64urlEncode(bytes) {
  let binary = "";
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i]);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

function b64urlDecode(str) {
  if (!/^[A-Za-z0-9_-]+$/.test(str) || str.length % 4 === 1) return null;
  const padded = str.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (str.length % 4)) % 4);
  try {
    const binary = atob(padded);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return bytes;
  } catch (_) {
    return null;
  }
}

function b64urlJson(value) {
  return b64urlEncode(textEncoder.encode(JSON.stringify(value)));
}

function parseB64urlJson(str) {
  const bytes = b64urlDecode(str);
  if (!bytes) return null;
  try {
    const value = JSON.parse(textDecoder.decode(bytes));
    return value && typeof value === "object" && !Array.isArray(value) ? value : null;
  } catch (_) {
    return null;
  }
}

function randomHex(bytes = 16) {
  const buf = new Uint8Array(bytes);
  crypto.getRandomValues(buf);
  return Array.from(buf, (b) => b.toString(16).padStart(2, "0")).join("");
}

async function hmac(secret, message) {
  const key = await crypto.subtle.importKey(
    "raw",
    textEncoder.encode(secret),
    { name: "HMAC", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const sig = await crypto.subtle.sign("HMAC", key, textEncoder.encode(message));
  return b64urlEncode(new Uint8Array(sig));
}

function timingSafeEqual(a, b) {
  if (typeof a !== "string" || typeof b !== "string" || a.length !== b.length) return false;
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a.charCodeAt(i) ^ b.charCodeAt(i);
  return diff === 0;
}

async function signParts(secret, prefix, payloadB64) {
  return hmac(secret, `${prefix}.${payloadB64}`);
}

async function verifySignedParts(secret, prefix, value) {
  if (typeof value !== "string") return null;
  const parts = value.split(".");
  if (parts.length !== 2) return null;
  const [payloadB64, sig] = parts;
  const expected = await signParts(secret, prefix, payloadB64);
  if (!timingSafeEqual(sig, expected)) return null;
  return parseB64urlJson(payloadB64);
}

function intEnv(env, name, fallback, min, max) {
  const n = Number.parseInt(String(env?.[name] ?? ""), 10);
  if (!Number.isFinite(n)) return fallback;
  return Math.min(max, Math.max(min, n));
}

function signingSecret(env) {
  const s = String(env?.PROXY_SIGNING_SECRET ?? "");
  return s.length >= 16 ? s : "";
}

function jsonResponse(body, status = 200, extraHeaders = {}) {
  const headers = new Headers(extraHeaders);
  headers.set("Content-Type", "application/json; charset=utf-8");
  headers.set("Cache-Control", "no-store");
  headers.set("X-Content-Type-Options", "nosniff");
  return new Response(JSON.stringify(body), { status, headers });
}

function errorResponse(status, error, extraHeaders = {}) {
  return jsonResponse({ error }, status, extraHeaders);
}

// In-isolate fallback limiter. Cloudflare Rate Limiting bindings are strongly
// preferred in production because isolates are distributed.
const memoryBuckets = new Map();
function memoryLimit(key, limit, periodMs = 60000) {
  const now = Date.now();
  const bucket = memoryBuckets.get(key);
  if (!bucket || now >= bucket.resetAt) {
    memoryBuckets.set(key, { count: 1, resetAt: now + periodMs });
    if (memoryBuckets.size > 5000) {
      for (const [k, v] of memoryBuckets) {
        if (v.resetAt <= now) memoryBuckets.delete(k);
      }
    }
    return true;
  }
  if (bucket.count >= limit) return false;
  bucket.count++;
  return true;
}

async function allowRequest(env, bindingName, key, fallbackLimit) {
  const binding = env?.[bindingName];
  if (binding && typeof binding.limit === "function") {
    try {
      const res = await binding.limit({ key });
      return Boolean(res && res.success);
    } catch (_) {
      // Fall through to the local limiter if the binding misbehaves.
    }
  }
  return memoryLimit(`${bindingName}:${key}`, fallbackLimit, 60000);
}

function clientIP(request) {
  return request.headers.get("CF-Connecting-IP") || "unknown";
}

function leadingZeroBits(bytes) {
  let n = 0;
  for (const x of bytes) {
    if (x === 0) {
      n += 8;
      continue;
    }
    for (let mask = 0x80; mask !== 0 && (x & mask) === 0; mask >>= 1) n++;
    break;
  }
  return n;
}

async function verifyPoW(challenge, nonce, difficulty) {
  if (typeof nonce !== "string" || nonce.length === 0 || nonce.length > 64) return false;
  if (!/^[A-Za-z0-9._~-]+$/.test(nonce)) return false;
  const digest = await crypto.subtle.digest("SHA-256", textEncoder.encode(`${challenge}:${nonce}`));
  return leadingZeroBits(new Uint8Array(digest)) >= difficulty;
}

async function verifyToken(request, secret) {
  const auth = request.headers.get("Authorization") || "";
  const match = /^Bearer\s+([A-Za-z0-9._~-]+)$/i.exec(auth.trim());
  if (!match) return null;
  const payload = await verifySignedParts(secret, "token", match[1]);
  if (!payload) return null;
  if (payload.v !== 1 || typeof payload.sub !== "string" || typeof payload.exp !== "number") return null;
  const now = Math.floor(Date.now() / 1000);
  if (payload.exp <= now) return null;
  if (typeof payload.iat === "number" && payload.iat > now + 60) return null;
  return payload;
}

// Returns { ok: true, path, params, ttl } or { ok: false, error }.
export function validateTMDBRequest(input) {
  let url;
  try {
    url = input instanceof URL ? input : new URL(String(input));
  } catch (_) {
    return { ok: false, error: "invalid URL" };
  }
  const path = url.pathname;
  if (!path.startsWith(API_PREFIX) || path.includes("//") || path.includes("%") || path.includes("..")) {
    return { ok: false, error: "path not allowed" };
  }

  let allowed;
  let ttl;
  if (path === "/3/search/movie") {
    allowed = new Set(["query", "include_adult", "language", "primary_release_year"]);
    ttl = 600;
  } else if (path === "/3/search/tv") {
    allowed = new Set(["query", "include_adult", "language", "first_air_date_year"]);
    ttl = 600;
  } else if (/^\/3\/(movie|tv)\/[1-9]\d{0,9}$/.test(path)) {
    allowed = new Set(["language", "append_to_response", "include_image_language"]);
    ttl = 86400;
  } else if (/^\/3\/(movie|tv)\/[1-9]\d{0,9}\/external_ids$/.test(path)) {
    allowed = new Set(["language"]);
    ttl = 86400;
  } else if (/^\/3\/tv\/[1-9]\d{0,9}\/season\/\d{1,4}$/.test(path)) {
    allowed = new Set(["language"]);
    ttl = 21600;
  } else if (/^\/3\/tv\/[1-9]\d{0,9}\/season\/\d{1,4}\/episode\/\d{1,4}\/images$/.test(path)) {
    allowed = new Set([]);
    ttl = 86400;
  } else {
    return { ok: false, error: "endpoint not allowed" };
  }

  const seen = new Set();
  const params = [];
  for (const [key, value] of url.searchParams.entries()) {
    if (!allowed.has(key)) return { ok: false, error: `parameter not allowed: ${key}` };
    if (seen.has(key)) return { ok: false, error: `duplicate parameter: ${key}` };
    seen.add(key);
    if (value.length > 260 || /[\u0000-\u001f\u007f]/.test(value)) {
      return { ok: false, error: `invalid value for ${key}` };
    }
    if (key === "query") {
      if (value.trim().length === 0) return { ok: false, error: "empty query" };
    } else if (key === "language") {
      if (!/^[A-Za-z]{2}([-_][A-Za-z]{2})?$/.test(value)) return { ok: false, error: "invalid language" };
    } else if (key === "include_adult") {
      if (value !== "true" && value !== "false") return { ok: false, error: "invalid include_adult" };
    } else if (key === "primary_release_year" || key === "first_air_date_year") {
      if (!/^\d{4}$/.test(value)) return { ok: false, error: "invalid year" };
    } else if (key === "append_to_response") {
      if (path.includes("/movie/")) {
        if (value !== "images,credits,release_dates") return { ok: false, error: "invalid append_to_response" };
      } else if (path.includes("/tv/")) {
        if (value !== "images,credits,content_ratings") return { ok: false, error: "invalid append_to_response" };
      } else {
        return { ok: false, error: "invalid append_to_response" };
      }
    } else if (key === "include_image_language") {
      if (!/^[A-Za-z]{2}(,[A-Za-z]{2})*(,null)?$/.test(value) || value.length > 40) {
        return { ok: false, error: "invalid include_image_language" };
      }
    }
    params.push([key, value]);
  }
  if (path.startsWith("/3/search/") && !seen.has("query")) {
    return { ok: false, error: "query is required" };
  }
  params.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
  return { ok: true, path, params, ttl };
}

async function issueChallenge(env, ip) {
  const secret = signingSecret(env);
  if (!secret) return errorResponse(500, "proxy_not_configured");
  if (!(await allowRequest(env, "TMDB_AUTH_LIMIT", `auth:${ip}`, 20))) {
    return errorResponse(429, "rate_limited", { "Retry-After": "60" });
  }
  const difficulty = intEnv(env, "POW_DIFFICULTY", 16, 8, 24);
  const now = Math.floor(Date.now() / 1000);
  const payloadB64 = b64urlJson({ v: 1, n: randomHex(16), t: now, d: difficulty });
  const sig = await signParts(secret, "challenge", payloadB64);
  const headers = { "Cache-Control": "no-store" };
  return jsonResponse(
    { challenge: `${payloadB64}.${sig}`, difficulty, expires_in: intEnv(env, "CHALLENGE_TTL_SECONDS", 120, 30, 600) },
    200,
    headers,
  );
}

async function issueToken(request, env, ip) {
  const secret = signingSecret(env);
  if (!secret) return errorResponse(500, "proxy_not_configured");
  if (!(await allowRequest(env, "TMDB_AUTH_LIMIT", `auth:${ip}`, 20))) {
    return errorResponse(429, "rate_limited", { "Retry-After": "60" });
  }
  let body;
  try {
    body = await request.json();
  } catch (_) {
    return errorResponse(400, "invalid request");
  }
  if (!body || typeof body.challenge !== "string" || typeof body.nonce !== "string") {
    return errorResponse(400, "invalid request");
  }
  const challenge = await verifySignedParts(secret, "challenge", body.challenge);
  if (!challenge || challenge.v !== 1 || typeof challenge.t !== "number" || typeof challenge.d !== "number") {
    return errorResponse(401, "invalid_challenge");
  }
  const now = Math.floor(Date.now() / 1000);
  const challengeTTL = intEnv(env, "CHALLENGE_TTL_SECONDS", 120, 30, 600);
  if (now - challenge.t > challengeTTL || challenge.t > now + 10) {
    return errorResponse(401, "challenge_expired");
  }
  if (challenge.d < 8 || challenge.d > 24) return errorResponse(401, "invalid_challenge");
  if (!(await verifyPoW(body.challenge, body.nonce, challenge.d))) {
    return errorResponse(401, "invalid_proof");
  }
  const ttl = intEnv(env, "TOKEN_TTL_SECONDS", 900, 60, 3600);
  const exp = now + ttl;
  const payloadB64 = b64urlJson({ v: 1, sub: randomHex(12), iat: now, exp });
  const sig = await signParts(secret, "token", payloadB64);
  return jsonResponse({ token: `${payloadB64}.${sig}`, expires_at: exp, expires_in: ttl }, 200);
}

async function proxyAPI(request, env, ctx, url) {
  const secret = signingSecret(env);
  if (!secret) return errorResponse(500, "proxy_not_configured");
  if (request.method !== "GET") return errorResponse(405, "method_not_allowed");
  if (request.headers.get("X-MeowFlix-Client") !== "1") {
    return errorResponse(403, "client_header_required");
  }
  const token = await verifyToken(request, secret);
  if (!token) {
    return errorResponse(401, "invalid_token", { "WWW-Authenticate": 'Bearer realm="meowflix-tmdb"' });
  }
  const ip = clientIP(request);
  if (
    !(await allowRequest(env, "TMDB_API_LIMIT", `token:${token.sub}`, 600)) ||
    !(await allowRequest(env, "TMDB_API_LIMIT", `ip:${ip}`, 600))
  ) {
    return errorResponse(429, "rate_limited", { "Retry-After": "60" });
  }
  const checked = validateTMDBRequest(url);
  if (!checked.ok) return errorResponse(400, checked.error);
  const tmdbToken = String(env?.TMDB_V4_TOKEN ?? "");
  if (!tmdbToken) return errorResponse(500, "upstream_not_configured");

  const canonical = new URLSearchParams(checked.params).toString();
  const cache = globalThis.caches?.default;
  let cacheKey = null;
  if (cache && checked.ttl > 0) {
    cacheKey = new Request(`https://tmdb-proxy-cache.internal${checked.path}${canonical ? `?${canonical}` : ""}`, { method: "GET" });
    const hit = await cache.match(cacheKey);
    if (hit) {
      const headers = new Headers(hit.headers);
      headers.set("X-MeowFlix-Cache", "HIT");
      return new Response(hit.body, { status: hit.status, headers });
    }
  }

  const upstreamURL = new URL(checked.path, UPSTREAM);
  upstreamURL.search = canonical;
  let upstream;
  try {
    upstream = await fetch(upstreamURL.toString(), {
      method: "GET",
      headers: {
        Authorization: `Bearer ${tmdbToken}`,
        Accept: "application/json",
        "User-Agent": "MeowFlix-TMDB-Proxy",
      },
    });
  } catch (_) {
    return errorResponse(502, "upstream_unreachable");
  }
  if (!upstream.ok) {
    // Never forward upstream bodies that might mention credentials/config.
    if (upstream.status === 429) return errorResponse(429, "upstream_rate_limited", { "Retry-After": "5" });
    return errorResponse(502, `upstream_${upstream.status}`);
  }
  const body = await upstream.arrayBuffer();
  const headers = new Headers();
  headers.set("Content-Type", "application/json; charset=utf-8");
  headers.set("Cache-Control", `public, max-age=${checked.ttl}`);
  headers.set("X-Content-Type-Options", "nosniff");
  headers.set("X-MeowFlix-Cache", "MISS");
  const response = new Response(body, { status: 200, headers });
  if (cache && cacheKey) ctx.waitUntil(cache.put(cacheKey, response.clone()).catch(() => {}));
  return response;
}

export async function handleRequest(request, env = {}, ctx = { waitUntil() {} }) {
  const url = new URL(request.url);
  if (url.pathname === "/v1/health") {
    return jsonResponse({ ok: true });
  }
  if (url.pathname === "/v1/challenge") {
    if (request.method !== "GET") return errorResponse(405, "method_not_allowed");
    return issueChallenge(env, clientIP(request));
  }
  if (url.pathname === "/v1/token") {
    if (request.method !== "POST") return errorResponse(405, "method_not_allowed");
    return issueToken(request, env, clientIP(request));
  }
  if (url.pathname.startsWith(API_PREFIX)) {
    return proxyAPI(request, env, ctx, url);
  }
  return errorResponse(404, "not_found");
}

export default {
  fetch(request, env, ctx) {
    return handleRequest(request, env, ctx);
  },
};
