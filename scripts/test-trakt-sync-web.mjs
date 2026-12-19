// Minimal Node smoke for the Trakt two-way sync settings form in the embedded
// web settings page: a failed GET must leave the form disabled and must never
// save HTML/default fallbacks; a successful GET renders and saves loaded values.
// Run: node scripts/test-trakt-sync-web.mjs
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";

class FakeEl {
  constructor(sel) {
    this.sel = sel;
    this.hidden = false;
    this.disabled = false;
    this.checked = false;
    this.value = "";
    this.textContent = "";
    this.className = "";
    this.title = "";
    this.href = "";
    this.src = "";
    this.style = {};
    this.dataset = {};
    this.options = [];
    this.children = [];
    this.attrs = {};
    this.listeners = {};
    this.classList = { add() {}, remove() {}, toggle() {}, contains() { return false; } };
  }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  removeEventListener() {}
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  remove() {}
  querySelector() { return new FakeEl("sub"); }
  querySelectorAll() { return []; }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "src") this.src = String(v); if (k === "href") this.href = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  closest() { return null; }
  focus() {}
  click() { for (const fn of this.listeners.click || []) fn({ target: this, preventDefault() {}, stopPropagation() {} }); }
}

const elements = new Map();
const getEl = (sel) => {
  if (!elements.has(sel)) elements.set(sel, new FakeEl(sel));
  return elements.get(sel);
};
const document = {
  querySelector: (sel) => sel === "#trakt-sync-error" || sel.startsWith("#") || sel.startsWith(".") ? getEl(sel) : new FakeEl(sel),
  getElementById: (id) => getEl("#" + id),
  querySelectorAll: () => [],
  createElement: (tag) => new FakeEl(tag),
  addEventListener: () => {},
  documentElement: new FakeEl("html"),
  body: new FakeEl("body"),
  head: new FakeEl("head"),
  title: "",
  execCommand: () => false,
};
const window = {
  meowLang: { current: "zh", setConfigured() {}, clearOverride() {}, toggle() {} },
  meowTheme: { current: () => "dark", set() {}, setConfigured() {}, setIcon() {}, clearOverride() {}, relogin: () => true },
  addEventListener: () => {},
  matchMedia: () => ({ matches: false, addEventListener() {}, addListener() {} }),
  open: () => null,
};
const location = { hash: "", href: "", reload() {} };
const navigator = { language: "zh-CN", clipboard: { writeText: async () => {} } };
const localStorage = { getItem: () => null, setItem() {}, removeItem() {} };

let fetchLog = [];
let fetchHandler = async () => ({ ok: false, status: 503, statusText: "Unavailable", text: async () => '{"error":"unavailable"}' });

const context = vm.createContext({
  console,
  window,
  document,
  location,
  navigator,
  localStorage,
  fetch: (url, opts) => { fetchLog.push({ url, method: opts?.method || "GET", body: opts?.body }); return fetchHandler(url, opts); },
  URLSearchParams,
  structuredClone,
  setTimeout,
  clearTimeout,
  setInterval,
  clearInterval,
  confirm: () => false,
  alert: () => {},
  t: (s, ...args) => args.reduce((acc, a, i) => acc.split("{" + i + "}").join(String(a)), s),
});
context.globalThis = context;
context.self = context;

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const source = fs.readFileSync(path.join(root, "internal/ui/web/app.js"), "utf8") + "\n;globalThis.__smoke = { loadTrakt, saveTraktSyncSettings, readTraktSyncForm, renderTraktSync, getSettings: () => traktSyncSettings, getLoadError: () => traktSyncLoadError };";
vm.runInContext(source, context, { filename: "app.js" });
const smoke = context.__smoke;

getEl("#trakt-sync-interval").options = ["5","15","30","60","0"].map((v) => ({ value: v }));
getEl("#trakt-sync-progress").options = ["farthest","latest","local","remote","ask"].map((v) => ({ value: v }));
getEl("#trakt-sync-watched").options = ["watched_wins","latest","local","remote","ask"].map((v) => ({ value: v }));
getEl("#trakt-sync-rating").options = ["latest","local","remote","ask"].map((v) => ({ value: v }));

const jsonResp = (status, body) => ({
  ok: status >= 200 && status < 300,
  status,
  statusText: status === 200 ? "OK" : "Error",
  text: async () => JSON.stringify(body),
});

// 1. GET /api/trakt/sync fails: form disabled, retry shown, save refuses to PUT.
fetchHandler = async (url) => {
  if (url.endsWith("api/trakt/status")) return jsonResp(503, { error: "status down" });
  if (url.endsWith("api/trakt/sync")) return jsonResp(503, { error: "boom" });
  return jsonResp(404, { error: "unexpected" });
};
await smoke.loadTrakt();
assert.equal(smoke.getSettings(), null);
assert.equal(smoke.getLoadError(), "boom");
assert.equal(getEl("#trakt-sync-save").disabled, true, "save disabled after load failure");
assert.equal(getEl("#trakt-sync-run").disabled, true, "run disabled after load failure");
assert.equal(getEl("#trakt-sync-confirm").disabled, true, "confirm disabled after load failure");
assert.equal(getEl("#trakt-sync-retry").hidden, false, "retry shown after load failure");
assert.match(getEl("#trakt-sync-error").textContent, /请重试/);
assert.match(getEl("#trakt-sync-error").textContent, /boom/);
const putsBefore = fetchLog.filter((c) => c.method === "PUT").length;
await assert.rejects(() => smoke.saveTraktSyncSettings(), /尚未加载/);
assert.equal(fetchLog.filter((c) => c.method === "PUT").length, putsBefore, "no PUT after failed load");

// 2. Successful GETs enable and render the form.
const settings = { enabled: true, realtime_status: false, interval_minutes: 30, progress_policy: "local", watched_policy: "ask", rating_policy: "remote", allow_reset: false, series_backfill: "off" };
fetchHandler = async (url) => {
  if (url.endsWith("api/trakt/status")) return jsonResp(200, { configured: true, connected: true, sync: { enabled: true, syncing: false, needs_initial_sync: true, last_sync_at: 0, pending: 0, pending_conflicts: 0, backfill_candidates: 0, first_sync_done: false } });
  if (url.endsWith("api/trakt/sync")) return jsonResp(200, settings);
  return jsonResp(404, { error: "unexpected" });
};
await smoke.loadTrakt();
assert.equal(JSON.stringify(smoke.getSettings()), JSON.stringify(settings));
assert.equal(getEl("#trakt-sync-save").disabled, false, "save enabled after load");
assert.equal(getEl("#trakt-sync-enabled").disabled, false, "checkbox enabled after load");
assert.equal(getEl("#trakt-sync-enabled").checked, true, "checkbox renders saved enabled");
assert.equal(getEl("#trakt-sync-realtime").checked, false, "checkbox renders saved realtime_status");
assert.equal(getEl("#trakt-sync-interval").value, "30", "interval select renders saved value");
assert.equal(getEl("#trakt-sync-run").disabled, false, "run enabled after load");
assert.equal(getEl("#trakt-sync-confirm").hidden, false, "confirm visible when initial sync pending");
assert.equal(getEl("#trakt-sync-confirm").disabled, false, "confirm enabled after load");
assert.equal(getEl("#trakt-sync-retry").hidden, true, "retry hidden after load");

// 3. Saving writes the loaded values (never HTML/default fallbacks).
fetchHandler = async (url, opts) => {
  if (url.endsWith("api/trakt/sync") && opts?.method === "PUT") return jsonResp(200, JSON.parse(opts.body));
  return jsonResp(404, { error: "unexpected" });
};
const saved = await smoke.saveTraktSyncSettings();
assert.equal(saved.enabled, true);
assert.equal(saved.interval_minutes, 30);
assert.equal(saved.progress_policy, "local");
const lastPut = fetchLog.filter((c) => c.method === "PUT").at(-1);
assert.ok(lastPut, "PUT issued");
const putBody = JSON.parse(lastPut.body);
assert.equal(putBody.enabled, true);
assert.equal(putBody.interval_minutes, 30);
assert.equal(putBody.progress_policy, "local");
assert.equal(putBody.realtime_status, false);
console.log("web trakt sync form smoke OK");
