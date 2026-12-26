import test from "node:test";
import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { handleRequest, validateTMDBRequest } from "./tmdb-proxy-worker.js";

const SECRET = "test-secret-at-least-16-chars";
const TMDB_TOKEN = "tmdb-v4-secret-token";

function env(extra = {}) {
  return {
    PROXY_SIGNING_SECRET: SECRET,
    TMDB_V4_TOKEN: TMDB_TOKEN,
    POW_DIFFICULTY: "8",
    TOKEN_TTL_SECONDS: "900",
    ...extra,
  };
}

const ctx = { waitUntil() {} };

function b64url(bytes) {
  return Buffer.from(bytes)
    .toString("base64")
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/g, "");
}

function hmac(prefix, payloadB64) {
  return b64url(createHmac("sha256", SECRET).update(`${prefix}.${payloadB64}`).digest());
}

function leadingZeroBits(buf) {
  let n = 0;
  for (const x of buf) {
    if (x === 0) {
      n += 8;
      continue;
    }
    for (let mask = 0x80; mask !== 0 && (x & mask) === 0; mask >>= 1) n++;
    break;
  }
  return n;
}

async function solve(challenge, difficulty) {
  const enc = new TextEncoder();
  for (let i = 0; ; i++) {
    const nonce = String(i);
    const digest = new Uint8Array(
      await crypto.subtle.digest("SHA-256", enc.encode(`${challenge}:${nonce}`)),
    );
    if (leadingZeroBits(digest) >= difficulty) return nonce;
  }
}

async function tokenFor(e = env()) {
  const chRes = await handleRequest(
    new Request("https://tmdb.test/v1/challenge", { headers: { "CF-Connecting-IP": "1.2.3.4" } }),
    e,
    ctx,
  );
  assert.equal(chRes.status, 200);
  const ch = await chRes.json();
  const nonce = await solve(ch.challenge, ch.difficulty);
  const tokRes = await handleRequest(
    new Request("https://tmdb.test/v1/token", {
      method: "POST",
      headers: { "Content-Type": "application/json", "CF-Connecting-IP": "1.2.3.4" },
      body: JSON.stringify({ challenge: ch.challenge, nonce }),
    }),
    e,
    ctx,
  );
  assert.equal(tokRes.status, 200);
  const tok = await tokRes.json();
  return tok.token;
}

test("challenge -> token -> allow-listed TMDB request", async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, init) => {
    calls.push({ url: String(url), init });
    return new Response(JSON.stringify({ results: [{ id: 1, title: "Dune" }] }), {
      status: 200,
      headers: { "Content-Type": "application/json" },
    });
  };
  try {
    const e = env();
    const token = await tokenFor(e);
    const res = await handleRequest(
      new Request(
        "https://tmdb.test/3/search/movie?query=Dune&include_adult=false&language=zh-CN&primary_release_year=2021",
        {
          headers: {
            Authorization: `Bearer ${token}`,
            "X-MeowFlix-Client": "1",
            "CF-Connecting-IP": "1.2.3.4",
          },
        },
      ),
      e,
      ctx,
    );
    assert.equal(res.status, 200);
    assert.equal(calls.length, 1);
    assert.match(calls[0].url, /^https:\/\/api\.themoviedb\.org\/3\/search\/movie\?/);
    assert.equal(calls[0].init.headers.Authorization, `Bearer ${TMDB_TOKEN}`);
    assert.ok(!calls[0].url.includes("api_key"));
    const body = await res.json();
    assert.equal(body.results[0].title, "Dune");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("missing, malformed and expired tokens are rejected", async () => {
  const e = env();
  let res = await handleRequest(
    new Request("https://tmdb.test/3/search/movie?query=x", {
      headers: { "X-MeowFlix-Client": "1" },
    }),
    e,
    ctx,
  );
  assert.equal(res.status, 401);

  const now = Math.floor(Date.now() / 1000);
  const payload = b64url(Buffer.from(JSON.stringify({ v: 1, sub: "x", iat: now - 1000, exp: now - 10 })));
  const expired = `${payload}.${hmac("token", payload)}`;
  res = await handleRequest(
    new Request("https://tmdb.test/3/search/movie?query=x", {
      headers: { Authorization: `Bearer ${expired}`, "X-MeowFlix-Client": "1" },
    }),
    e,
    ctx,
  );
  assert.equal(res.status, 401);

  res = await handleRequest(
    new Request("https://tmdb.test/3/search/movie?query=x", {
      headers: { Authorization: "Bearer tampered.token", "X-MeowFlix-Client": "1" },
    }),
    e,
    ctx,
  );
  assert.equal(res.status, 401);
});

test("endpoint and query allow-list rejects abuse paths", () => {
  const ok = validateTMDBRequest(
    "https://tmdb.test/3/movie/550?language=zh-CN&append_to_response=images,credits,release_dates&include_image_language=zh,en,null",
  );
  assert.equal(ok.ok, true);
  for (const bad of [
    "https://tmdb.test/3/trending/all/day",
    "https://tmdb.test/3/discover/movie?with_genres=28",
    "https://tmdb.test/3/person/1",
    "https://tmdb.test/3/search/movie?query=x&page=2",
    "https://tmdb.test/3/search/movie?query=x&api_key=stolen",
    "https://tmdb.test/3/search/movie",
    "https://tmdb.test/3/search/movie?query=x&query=y",
    "https://tmdb.test/3/movie/550?append_to_response=credits,images",
    "https://tmdb.test/3/search/movie?query=%00bad",
  ]) {
    assert.equal(validateTMDBRequest(bad).ok, false, bad);
  }
});

test("client header and rate limit are enforced", async () => {
  const e = env();
  const token = await tokenFor(e);
  let res = await handleRequest(
    new Request("https://tmdb.test/3/search/movie?query=x", {
      headers: { Authorization: `Bearer ${token}`, "CF-Connecting-IP": "1.2.3.4" },
    }),
    e,
    ctx,
  );
  assert.equal(res.status, 403);

  const limited = env({ TMDB_API_LIMIT: { async limit() { return { success: false }; } } });
  res = await handleRequest(
    new Request("https://tmdb.test/3/search/movie?query=x", {
      headers: {
        Authorization: `Bearer ${token}`,
        "X-MeowFlix-Client": "1",
        "CF-Connecting-IP": "1.2.3.4",
      },
    }),
    limited,
    ctx,
  );
  assert.equal(res.status, 429);
});

test("proof of work must be valid", async () => {
  const e = env();
  const chRes = await handleRequest(
    new Request("https://tmdb.test/v1/challenge", { headers: { "CF-Connecting-IP": "1.2.3.4" } }),
    e,
    ctx,
  );
  const ch = await chRes.json();
  const res = await handleRequest(
    new Request("https://tmdb.test/v1/token", {
      method: "POST",
      headers: { "Content-Type": "application/json", "CF-Connecting-IP": "1.2.3.4" },
      body: JSON.stringify({ challenge: ch.challenge, nonce: "not-solved" }),
    }),
    e,
    ctx,
  );
  assert.equal(res.status, 401);
});
