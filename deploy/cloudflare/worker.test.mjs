import { test } from "node:test";
import assert from "node:assert/strict";

import worker, { callbackRedirect } from "./trakt-oauth-worker.js";

const CALLBACK = "https://auth.meowflix.easytidy.net/oauth/trakt/callback";

function encodeState(obj) {
  return Buffer.from(JSON.stringify(obj), "utf8").toString("base64url");
}

async function call(url) {
  return worker.fetch(new Request(url));
}

test("valid state redirects to loopback", async () => {
  const state = encodeState({ n: "n1", h: "127.0.0.1", p: 18096 });
  const res = await call(`${CALLBACK}?code=CODE&state=${state}`);
  assert.equal(res.status, 302);
  assert.equal(
    res.headers.get("location"),
    `http://127.0.0.1:18096/oauth/trakt/callback?code=CODE&state=${state}`,
  );

  const direct = callbackRedirect(
    `${CALLBACK}?code=CODE&state=${state}`,
  );
  assert.equal(direct.status, 302);
  assert.equal(
    direct.location,
    `http://127.0.0.1:18096/oauth/trakt/callback?code=CODE&state=${state}`,
  );
});

test("valid state redirects over IPv6 loopback", async () => {
  const state = encodeState({ n: "n1", h: "::1", p: 18197 });
  const res = await call(`${CALLBACK}?code=CODE&state=${state}`);
  assert.equal(res.status, 302);
  assert.equal(
    res.headers.get("location"),
    `http://[::1]:18197/oauth/trakt/callback?code=CODE&state=${state}`,
  );
});

test("rejects non-loopback host", async () => {
  for (const host of ["evil.example", "192.168.1.10", "0.0.0.0", "127.0.0.2"]) {
    const state = encodeState({ n: "n1", h: host, p: 18096 });
    const res = await call(`${CALLBACK}?code=CODE&state=${state}`);
    assert.ok(res.status === 400 || res.status === 403, `${host}: ${res.status}`);
    assert.equal(res.headers.get("location"), null, host);
  }
});

test("rejects bad state/port/code", async () => {
  const state = encodeState({ n: "n1", h: "127.0.0.1", p: 18096 });
  const badStates = [
    "!!!not-base64!!!",
    "%%%%",
    encodeState({ n: "n1", h: "127.0.0.1", p: 70000 }),
    encodeState({ n: "n1", h: "127.0.0.1", p: 0 }),
    encodeState({ n: "n1", h: "127.0.0.1", p: "18096" }),
    encodeState({ n: "", h: "127.0.0.1", p: 18096 }),
    "W10", // []
    Buffer.from("not json", "utf8").toString("base64url"),
  ];
  for (const bad of badStates) {
    const res = await call(`${CALLBACK}?code=CODE&state=${bad}`);
    assert.equal(res.status, 400, `state=${bad}`);
    assert.equal(res.headers.get("location"), null, `state=${bad}`);
  }

  // Missing code.
  let res = await call(`${CALLBACK}?state=${state}`);
  assert.equal(res.status, 400);
  assert.equal(res.headers.get("location"), null);

  // Missing state.
  res = await call(`${CALLBACK}?code=CODE`);
  assert.equal(res.status, 400);
  assert.equal(res.headers.get("location"), null);

  // Empty code.
  res = await call(`${CALLBACK}?code=&state=${state}`);
  assert.equal(res.status, 400);
  assert.equal(res.headers.get("location"), null);

  // Reflected input in the error page must be HTML-escaped.
  res = await call(
    `${CALLBACK}?code=${encodeURIComponent("<script>alert(1)</script>")}&state=${encodeURIComponent("<script>alert(2)</script>")}`,
  );
  assert.equal(res.status, 400);
  const html = await res.text();
  assert.ok(!html.includes("<script>"), html);
  assert.ok(html.includes("&lt;script&gt;"), html);
  assert.match(res.headers.get("content-type") || "", /text\/html/);
});

test("failure page is human-friendly and omits empty query values", async () => {
  const res = await call("https://auth.meowflix.easytidy.net/");
  assert.equal(res.status, 400);
  const html = await res.text();
  assert.ok(html.includes("回调地址不正确"), html);
  assert.ok(html.includes("Trakt authorization failed"), html);
  assert.ok(html.includes("<summary>技术详情</summary>"), html);
  assert.ok(html.includes("<code>unknown callback path</code>"), html);
  assert.ok(!html.includes("code="), "empty code is hidden");
  assert.ok(!html.includes("state="), "empty state is hidden");
  assert.match(res.headers.get("content-security-policy") || "", /default-src 'none'/);
  assert.match(res.headers.get("content-type") || "", /text\/html/);
});

test("rejects missing port (no implicit default)", async () => {
  const state = encodeState({ n: "n1", h: "127.0.0.1" });
  const res = await call(`${CALLBACK}?code=CODE&state=${state}`);
  assert.equal(res.status, 400);
  assert.equal(res.headers.get("location"), null);

  const stateOnly = encodeState({ n: "n1" });
  const res2 = await call(`${CALLBACK}?code=CODE&state=${stateOnly}`);
  assert.equal(res2.status, 400);
  assert.equal(res2.headers.get("location"), null);
});
