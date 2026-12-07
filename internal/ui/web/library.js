"use strict";
// Library views (home, movies, TV, detail, search) and the router. Shares
// $, el and api with app.js.

const lib = $("#view-library");
let lastStatus = null;
let playLock = false;

// Media source: "local" reads the scraped SQLite library, "emby" the server.
let source = localStorage.getItem("meowflix-source") || "";
let sourceChosen = !!source;

// Live update while a scan publishes items (see window.meowLibraryRefresh).
// Only the movies/TV grid is merged in place; re-rendering the whole page
// every few seconds made the UI flash, so other pages update on navigation.
let currentGridRefresh = null;
let libRefreshAt = 0;

// Library pages follow the home page's appearance (light/dark), even when the
// header toggle had stored an override: the library setting is the base look,
// and the toggle still works afterwards for the rest of the session.
const LOCAL_THEME_ROUTES = new Set(["recent", "movies", "tv", "genre", "collections", "collection", "search", "item"]);
let localAppearance = "";
let localNoTopFade = false; // library.top_fade == false: floating glass header
let localSettingsLoaded = false;
let appliedLocalAppearance = "";
function applyLocalAppearance(mode) {
  if (mode !== "light" && mode !== "dark") return;
  if (appliedLocalAppearance === mode) return;
  appliedLocalAppearance = mode;
  if (window.meowTheme?.current?.() !== mode) window.meowTheme.set(mode);
}
async function syncLocalAppearance() {
  if (source !== "local") return;
  if (!localSettingsLoaded) {
    try {
      const doc = await api("GET", "api/local/home");
      localAppearance = doc.ambient || "follow";
      localNoTopFade = doc.top_fade === false;
      localSettingsLoaded = true;
    } catch { return; }
  }
  applyLocalAppearance(localAppearance);
}

function renderSourceButtons() {
  document.querySelectorAll(".source-switch button").forEach((b) => {
    const on = b.dataset.source === source;
    b.classList.toggle("active", on);
    b.setAttribute("aria-selected", on ? "true" : "false");
  });
  // Collections are built from TMDB data in the local index; Emby has its own
  // box sets and no matching endpoint here.
  const collections = document.getElementById("nav-collections");
  if (collections) collections.hidden = source !== "local";
}

function setSource(next) {
  if (next === source) return;
  if (next === "emby" && lastStatus?.emby?.enabled === false) return;
  source = next;
  sourceChosen = true;
  localStorage.setItem("meowflix-source", next);
  // Genres belong to the local library; the local home repopulates the rail.
  const genres = document.getElementById("side-genres");
  if (genres) genres.replaceChildren();
  renderSourceButtons();
  route();
  window.meowRefreshServers?.();
}

// ---- helpers ----------------------------------------------------------------

function img(ref, w, h) {
  if (!ref) return "";
  const q = new URLSearchParams();
  if (ref.tag) q.set("tag", ref.tag);
  if (w) q.set("w", w);
  if (h) q.set("h", h);
  return `api/library/image/${encodeURIComponent(ref.item_id)}/${ref.kind}?${q}`;
}

function bg(node, url) {
  if (url) node.style.backgroundImage = `url("${url}")`;
  return node;
}

// sideIcon builds the line icon used by the side navigation.
function sideIcon(paths) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "nav-ico");
  svg.setAttribute("aria-hidden", "true");
  for (const d of paths) {
    const p = document.createElementNS("http://www.w3.org/2000/svg", "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

// renderSideGenres fills the side rail with the real genres of the local
// library (the reference layout uses category links for the same purpose).
function renderSideGenres(genres) {
  const box = document.getElementById("side-genres");
  if (!box) return;
  const list = (genres || []).slice(0, 10);
  box.replaceChildren(...list.map((g) =>
    el("a", { href: `#/genre/${encodeURIComponent(g)}` },
      sideIcon(["M20.6 13.4 12 22l-9-9V4h9z", "M7.5 7.5h.01"]),
      el("span", {}, g))));
}

function ticksToMin(t) { return Math.round(t / 600000000); }

function fmtRuntime(ticks) {
  const m = ticksToMin(ticks);
  if (!m) return "";
  return m >= 60 ? t("{0} 小时 {1} 分钟", Math.floor(m / 60), m % 60) : t("{0} 分钟", m);
}

function fmtClock(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  const h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60;
  const p = (n) => String(n).padStart(2, "0");
  return h ? `${h}:${p(m)}:${p(s)}` : `${m}:${p(s)}`;
}

function epLabel(it) {
  if (it.type !== "Episode") return "";
  const season = it.season_number ?? it.season;
  const episode = it.episode_number ?? it.episode;
  const s = season ? `S${season}` : "";
  const e = episode ? `E${episode}` : "";
  return s + e;
}

function seasonEpLabel(it) {
  const season = (it.season_number ?? it.season) || 0;
  const episode = (it.episode_number ?? it.episode) || 0;
  return t("第 {0} 季 第 {1} 集", season > 0 ? season : 1, episode > 0 ? episode : 1);
}

function yearText(it) {
  const y = Number(it.year) || 0;
  const e = Number(it.year_end) || 0;
  if (!y) return "";
  const ongoing = ["Returning Series", "In Production", "Planned", "Pilot"].includes(it.status);
  if (ongoing) return `${y}-${t("至今")}`;
  return e > y ? `${y}-${e}` : String(y);
}

function toast(text, isErr) {
  const t = el("div", { class: "toast" + (isErr ? " err" : "") }, text);
  document.body.append(t);
  setTimeout(() => t.remove(), 3500);
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch { /* fall back to a hidden textarea */ }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.append(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    return ok;
  } catch {
    return false;
  }
}

function message(html) {
  const box = el("div", { class: "lib-msg" });
  box.append(...html);
  lib.replaceChildren(box);
}

function notConnected(err) {
  message([el("p", {}, err.message || t("无法读取媒体库。")),
    el("p", {}, el("a", { href: "#/settings" }, t("前往设置检查服务器连接")))]);
}

// playChoice is the file version / audio track picked on the detail page;
// it applies to the detail hero's play buttons only.
let playChoice = { path: "", audio: 0 };

async function play(itemId, fromStart, useChoice) {
  if (source === "local") {
    try {
      const body = { id: Number(itemId), from_start: !!fromStart };
      if (useChoice && playChoice.path) {
        body.path = playChoice.path;
        body.audio = playChoice.audio;
      }
      await api("POST", "api/local/play", body);
      toast(t("已在本机播放器中开始播放"));
    } catch (e) {
      toast(t("播放失败：") + e.message, true);
    }
    return;
  }
  if (playLock) return;
  playLock = true;
  try {
    const s = await api("POST", "api/play", { item_id: itemId, from_start: !!fromStart });
    toast(t("已在本机播放器中开始播放"));
    renderNow(s.now_playing);
  } catch (e) {
    toast(t("播放失败：") + e.message, true);
  } finally {
    setTimeout(() => { playLock = false; }, 1500);
  }
}

// ---- cards ------------------------------------------------------------------

// card renders a poster (portrait) or wide (landscape) card.
function card(it, wide) {
  const isCollection = it.type === "Collection";
  const art = el("div", { class: "art" });
  let url;
  if (wide) {
    url = it.thumb_url || it.backdrop_url || it.primary_url ||
      img(it.type === "Episode" ? it.primary : (it.thumb || it.backdrop || it.primary), 560);
  } else {
    url = it.primary_url || img(it.primary, 300);
  }
  if (url) {
    bg(art, url);
    // A TMDB path may exist while the image itself is missing; show the name
    // instead of leaving an empty card.
    const probe = new Image();
    probe.onerror = () => {
      if (art.isConnected && !art.querySelector(".fallback")) {
        art.append(el("div", { class: "fallback" }, it.name));
      }
    };
    probe.src = url;
  } else {
    art.append(el("div", { class: "fallback" }, it.name));
  }
  if (it.played_percentage > 0 && !it.played) art.append(progressBar(it.played_percentage));
  if (it.type === "Series" && it.unplayed_count > 0) art.append(el("span", { class: "badge-corner" }, String(it.unplayed_count)));
  else if (it.played) art.append(el("span", { class: "badge-corner done" }, "✓"));
  if (!isCollection) art.append(playBadge());

  let title = it.name, sub = yearText(it);
  if (isCollection) {
    sub = [yearText(it), t("共 {0} 部", it.item_count || 0)].filter(Boolean).join(" · ");
  } else if (it.type === "Episode") {
    title = it.series_name || it.name;
    sub = seasonEpLabel(it);
  }
  const target = it.type === "Episode" ? (it.series_id || it.id) : it.id;
  const href = isCollection
    ? `#/collection/${encodeURIComponent(it.id)}`
    : `#/item/${encodeURIComponent(target)}`;
  const a = el("a", { class: "card-item" + (wide ? " wide" : ""), href, title: it.name, "data-id": String(it.id) },
    art, el("div", { class: "title" }, title), el("div", { class: "sub" }, sub || " "));
  // The overlay plays directly; the rest of the card opens the detail page.
  art.querySelector(".play-overlay")?.addEventListener("click", (ev) => {
    ev.preventDefault();
    play(it.id);
  });
  // Right-click menu: identify one movie/show, open details or play.
  if (source === "local" && (it.type === "Movie" || it.type === "Series")) {
    a.addEventListener("contextmenu", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      openCardMenu(ev.clientX, ev.clientY, it);
    });
  }
  return a;
}

// updateCard refreshes one rendered card in place (scan live update).
function updateCard(node, it) {
  const art = node.querySelector(".art");
  const url = it.primary_url || "";
  if (url && !art.style.backgroundImage.includes(url)) {
    bg(art, url);
    art.querySelector(".fallback")?.remove();
  }
  const title = node.querySelector(".title");
  if (title && title.textContent !== it.name) title.textContent = it.name;
  const sub = node.querySelector(".sub");
  const subText = yearText(it) || " ";
  if (sub && sub.textContent !== subText) sub.textContent = subText;
  if (node.title !== it.name) node.title = it.name;
}

let cardMenu = null;
function closeCardMenu() {
  if (cardMenu) {
    cardMenu.remove();
    cardMenu = null;
  }
}
function openCardMenu(x, y, it) {
  closeCardMenu();
  const action = (label, fn) => el("button", {
    type: "button", role: "menuitem",
    onclick: () => { closeCardMenu(); fn(); },
  }, label);
  const menu = el("div", { class: "context-menu", role: "menu" },
    action(t("识别影片"), () => openMatch(it)),
    action(t("详情"), () => { location.hash = `#/item/${encodeURIComponent(it.id)}`; }),
    action(t("播放"), () => play(it.id)));
  document.body.append(menu);
  const r = menu.getBoundingClientRect();
  menu.style.left = Math.max(8, Math.min(x, window.innerWidth - r.width - 8)) + "px";
  menu.style.top = Math.max(8, Math.min(y, window.innerHeight - r.height - 8)) + "px";
  cardMenu = menu;
}
document.addEventListener("click", closeCardMenu);
document.addEventListener("contextmenu", (ev) => { if (!ev.target.closest?.(".card-item")) closeCardMenu(); });
document.addEventListener("scroll", closeCardMenu, { capture: true, passive: true });
document.addEventListener("keydown", (ev) => { if (ev.key === "Escape") closeCardMenu(); });

// Circular play badge shown over artwork: gray by default, accent when the
// pointer is on the badge itself. Only this badge plays; the rest of a card
// opens the detail page.
function playBadge() {
  const b = el("div", { class: "play-overlay", title: t("播放"), "aria-label": t("播放") });
  b.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 4.5v15l13-7.5z"/></svg>';
  return b;
}

function progressBar(pct) {
  const fill = el("div");
  fill.style.width = Math.min(100, pct) + "%";
  return el("div", { class: "progress" }, fill);
}

// strip builds a horizontally scrolling row with arrow buttons and no
// visible scrollbar. Horizontal movement is button-only: the wheel never
// changes the row's scroll position, so vertical page scrolling stays smooth.
function strip(...children) {
  const sc = el("div", { class: "scroller" }, ...children);
  const prev = el("button", { type: "button", class: "strip-btn prev", "aria-label": t("向左翻页"), title: t("向左翻页") }, "‹");
  const next = el("button", { type: "button", class: "strip-btn next", "aria-label": t("向右翻页"), title: t("向右翻页") }, "›");
  const wrap = el("div", { class: "strip" }, prev, sc, next);
  const step = () => Math.max(240, Math.round(sc.clientWidth * 0.8));
  const update = () => {
    const max = sc.scrollWidth - sc.clientWidth;
    wrap.classList.toggle("static", max <= 1);
    prev.hidden = sc.scrollLeft <= 1;
    next.hidden = sc.scrollLeft >= max - 1;
  };
  prev.addEventListener("click", () => sc.scrollBy({ left: -step(), behavior: "smooth" }));
  next.addEventListener("click", () => sc.scrollBy({ left: step(), behavior: "smooth" }));
  sc.addEventListener("scroll", update, { passive: true });
  if (window.ResizeObserver) new ResizeObserver(update).observe(sc);
  requestAnimationFrame(update);
  return wrap;
}

function row(title, items, wide, moreHref) {
  const h = el("h2", {}, title);
  if (moreHref) h.append(el("a", { href: moreHref }, t("查看全部 ›")));
  return el("section", { class: "row" }, h, strip(...items.map((it) => card(it, wide))));
}

function hero(it, { detail = false } = {}) {
  const bgNode = el("div", { class: "hero-bg" });
  bg(bgNode, it.backdrop_url || img(it.backdrop || it.thumb, 1920));
  const body = el("div", { class: "hero-copy" });
  const logo = it.logo_url || (it.logo ? img(it.logo, 800) : "");
  const heroTitle = it.type === "Episode" ? (it.series_name || it.name) : it.name;
  if (logo) {
    const logoImg = el("img", { class: "hero-logo", src: logo, alt: heroTitle });
    // A stored logo path can be broken; fall back to the text title.
    logoImg.onerror = () => logoImg.replaceWith(el("h1", {}, heroTitle));
    body.append(logoImg);
  } else {
    body.append(el("h1", {}, heroTitle));
  }

  const meta = el("div", { class: "meta" });
  if (it.type === "Episode") meta.append(el("span", {}, [epLabel(it), it.name].filter(Boolean).join(" · ")));
  if (it.year) meta.append(el("span", {}, String(it.year)));
  if (it.rating) meta.append(el("span", { class: "star" }, "★ " + it.rating.toFixed(1)));
  if (it.official_rating) meta.append(el("span", {}, it.official_rating));
  if (it.runtime_ticks && it.type !== "Series") meta.append(el("span", {}, fmtRuntime(it.runtime_ticks)));
  if (it.type === "Series" && it.status) meta.append(el("span", {}, it.status === "Ended" ? t("已完结") : t("连载中")));
  body.append(meta);
  if (detail && it.genres?.length) body.append(el("div", { class: "genres" }, ...it.genres.map((g) => el("span", {}, g))));
  if (detail && it.collection_id && it.collection_name) {
    body.append(el("p", { class: "collection-link" }, t("合集："),
      el("a", { href: `#/collection/${encodeURIComponent(it.collection_id)}` }, it.collection_name)));
  }
  if (it.overview) body.append(el("p", { class: "overview" }, it.overview));

  const actions = el("div", { class: "actions" });
  // Emby reports position in ticks; local items report seconds plus duration.
  const localResume = (it.position || 0) > 0 &&
    (!it.duration || it.position < it.duration * 0.95);
  const resumable = (it.position_ticks > 0 && !it.played) || localResume;
  const resumeSec = it.position_ticks > 0 ? it.position_ticks / 1e7 : (it.position || 0);
  actions.append(el("button", { type: "button", class: "btn-play", onclick: () => play(it.id, false, detail) },
    resumable ? t("▶ 继续播放（{0}）", fmtClock(resumeSec)) : t("▶ 播放")));
  if (resumable) actions.append(el("button", { type: "button", class: "btn-ghost", onclick: () => play(it.id, true, detail) }, t("从头播放")));
  const target = it.type === "Episode" ? (it.series_id || it.id) : it.id;
  if (!detail) {
    actions.append(el("a", { class: "btn-ghost", href: `#/item/${encodeURIComponent(target)}` }, t("详情")));
  }
  body.append(actions);
  let content = el("div", { class: "hero-body" }, body);
  if (detail && (it.primary_url || it.primary) && it.type !== "Episode") {
    content = el("div", { class: "hero-body detail-top" },
      el("img", { class: "detail-poster", src: it.primary_url || img(it.primary, 400), alt: "" }), body);
  }
  return el("section", { class: "hero" }, bgNode, content);
}

// ---- views ------------------------------------------------------------------

let homeCache = null;
let homeBgResize = null; // removes the page-background resize listener
let homeBgSync = null;   // re-aligns the page artwork after a nav layout change

// trackHeaderOffset keeps the page artwork aligned with the top of the page
// when the header wraps to a different height (narrow windows), and puts it
// back under the top of the content when the header is a side rail.
function trackHeaderOffset(node) {
  const topBar = document.querySelector(".top");
  const sync = () => {
    const side = document.body.classList.contains("nav-side");
    node.style.setProperty("--top-offset", side ? "0px" : `${topBar ? topBar.offsetHeight : 0}px`);
  };
  if (homeBgResize) homeBgResize();
  homeBgSync = sync;
  sync();
  window.addEventListener("resize", sync);
  homeBgResize = () => {
    window.removeEventListener("resize", sync);
    if (homeBgSync === sync) homeBgSync = null;
  };
}

async function viewHome() {
  if (source === "local") return viewLocalHome();
  message([el("p", {}, t("正在加载媒体库…"))]);
  let doc;
  try { doc = await api("GET", "api/library/home"); } catch (e) { return notConnected(e); }
  homeCache = doc;
  const rows = doc.rows || [];
  const nodes = [];
  const featured = rows.find((r) => r.kind === "resume")?.items?.[0]
    || rows.find((r) => r.kind === "latest")?.items?.find((i) => i.backdrop);
  if (featured) nodes.push(hero(featured));
  for (const r of rows) {
    const wide = r.kind === "resume" || r.kind === "nextup";
    let more;
    if (r.view) more = r.view.collection_type === "tvshows" ? `#/tv?parent=${r.view.id}` : `#/movies?parent=${r.view.id}`;
    nodes.push(row(r.title, r.items, wide, more));
  }
  if (!nodes.length) return message([el("p", {}, t("媒体库里还没有电影或剧集。"))]);
  lib.replaceChildren(...nodes);
}

async function viewRecent() {
  message([el("p", {}, t("正在加载最近观看…"))]);
  let row;
  if (source === "local") {
    let doc;
    try { doc = await api("GET", "api/local/home"); } catch (e) { return localError(e); }
    row = (doc.rows || []).find((r) => r.kind === "continue");
  } else {
    let doc = homeCache;
    if (!doc) {
      try { doc = await api("GET", "api/library/home"); } catch (e) { return notConnected(e); }
      homeCache = doc;
    }
    row = (doc.rows || []).find((r) => r.kind === "resume");
  }
  const items = row?.items || [];
  if (!items.length) return message([el("p", {}, t("还没有最近观看记录。"))]);
  lib.replaceChildren(
    el("div", { class: "grid-head" },
      el("h1", {}, t("最近观看")),
      el("span", { class: "muted small" }, t("共 {0} 项", items.length))),
    el("div", { class: "grid" }, ...items.map((it) => card(it, false))));
  window.scrollTo(0, 0);
}

const SORTS = [
  ["DateCreated:Descending", t("最新添加")],
  ["PremiereDate:Descending", t("最新上映")],
  ["SortName:Ascending", t("名称")],
  ["CommunityRating:Descending", t("评分最高")],
  ["ProductionYear:Descending", t("年份")],
];

const LOCAL_SORTS = [
  ["updated", t("最新添加")],
  ["title", t("名称")],
  ["year", t("年份")],
  ["rating", t("评分最高")],
];

function localError(e) {
  message([el("p", {}, e.message || t("无法读取媒体库。")),
    el("p", {}, el("a", { href: "#/settings" }, t("前往设置检查服务器连接")))]);
}

// ---- ambient colour (Infuse-like) ---------------------------------------------

// createPageBg manages two stacked artwork layers so changes cross-fade.
function createPageBg() {
  const a = el("div", { class: "page-bg" });
  const b = el("div", { class: "page-bg" });
  const fade = el("div", { class: "page-bg-fade" });
  const wrap = el("div", { class: "page-bg-wrap" }, a, b, fade);
  let front = a, back = b;
  return {
    node: wrap,
    set(url) {
      if (!url) return;
      back.style.backgroundImage = `url("${url}")`;
      back.classList.add("on");
      front.classList.remove("on");
      [front, back] = [back, front];
    },
  };
}


function hslToHex(h, s, l) {
  const k = (n) => (n + h / 30) % 12;
  const a = s * Math.min(l, 1 - l);
  const f = (n) => l - a * Math.max(-1, Math.min(k(n) - 3, Math.min(9 - k(n), 1)));
  const to = (x) => Math.round(255 * x).toString(16).padStart(2, "0");
  return "#" + to(f(0)) + to(f(8)) + to(f(4));
}

// computePalette samples an artwork image and returns two colours:
//   ambient — a dark, muted tint for the page background;
//   chrome  — the top edge of the image darkened by the header scrim, used
//             for the native title bar so it matches the header above the art.
function computePalette(url) {
  const fallback = { ambient: "#15161b", chrome: "#15161b" };
  return new Promise((resolve) => {
    if (!url) return resolve(fallback);
    const img = new Image();
    img.onload = () => {
      try {
        const n = 24, cv = document.createElement("canvas");
        cv.width = n; cv.height = n;
        const ctx = cv.getContext("2d", { willReadFrequently: true });
        ctx.drawImage(img, 0, 0, n, n);
        const d = ctx.getImageData(0, 0, n, n).data;

        // Average the top ~8% across the centre half: that is what sits under
        // the header's top scrim. Multiply by 1 - 0.55 to mirror the scrim.
        let tr = 0, tg = 0, tb = 0, tw = 0;
        for (let y = 0; y < 2; y++) {
          for (let x = Math.floor(n / 4); x < Math.ceil(n * 3 / 4); x++) {
            const i = (y * n + x) * 4;
            tr += d[i]; tg += d[i + 1]; tb += d[i + 2]; tw++;
          }
        }
        const chrome = tw
          ? "#" + [tr, tg, tb].map((v) =>
              Math.round(v / tw * 0.45).toString(16).padStart(2, "0")).join("")
          : fallback.chrome;

        let r = 0, g = 0, b = 0, w = 0;
        for (let i = 0; i < d.length; i += 4) {
          const R = d[i], G = d[i + 1], B = d[i + 2], A = d[i + 3];
          if (A < 200) continue;
          const lum = (R * 0.299 + G * 0.587 + B * 0.114) / 255;
          if (lum < 0.05 || lum > 0.97) continue;
          const wt = 1 - Math.abs(lum - 0.45);
          r += R * wt; g += G * wt; b += B * wt; w += wt;
        }
        if (!w) return resolve({ ambient: fallback.ambient, chrome });
        r /= w; g /= w; b /= w;
        const max = Math.max(r, g, b), min = Math.min(r, g, b);
        let h = 0, sat = 0;
        if (max !== min) {
          const dd = max - min;
          sat = dd / (1 - Math.abs((max + min) / 255 - 1));
          switch (max) {
            case r: h = ((g - b) / dd) % 6; break;
            case g: h = (b - r) / dd + 2; break;
            default: h = (r - g) / dd + 4;
          }
          h *= 60;
          if (h < 0) h += 360;
        }
        resolve({
          ambient: hslToHex(h, Math.min(0.32, Math.max(0.1, sat * 0.6)), 0.185),
          chrome,
        });
      } catch {
        resolve(fallback);
      }
    };
    img.onerror = () => resolve(fallback);
    img.src = url;
  });
}

// shadeHex darkens a #rrggbb colour by factor (0..1).
function shadeHex(color, factor) {
  const m = /^#([0-9a-f]{6})$/i.exec(color);
  if (!m) return color;
  const n = parseInt(m[1], 16);
  const c = [(n >> 16) & 255, (n >> 8) & 255, n & 255]
    .map((v) => Math.round(v * factor).toString(16).padStart(2, "0"));
  return "#" + c.join("");
}

// Fixed alternatives use the active app theme colours (the same values the
// rest of the UI uses) instead of hand-picked tints.
function fixedAmbient(mode) {
  if (mode !== "light" && mode !== "dark") return null;
  const cs = getComputedStyle(document.documentElement);
  const ambient = cs.getPropertyValue("--bg").trim() || (mode === "dark" ? "#101014" : "#f6f5f3");
  const chrome = cs.getPropertyValue("--header-bg").trim() || (mode === "dark" ? "#18181d" : "#ffffff");
  return { ambient, chrome, light: mode === "light" };
}

function setAmbientColor(color, chrome, light = false) {
  const artHome = document.body.classList.contains("local-home");
  const detail = document.body.classList.contains("detail-art");
  if (!artHome && !detail) return;
  document.documentElement.style.setProperty("--ambient", color);
  // Detail pages follow the library's light/dark appearance for the header
  // (the artwork still drives the page background), so their navigation
  // matches the home instead of turning dark on its own.
  let cap = chrome || shadeHex(color, 0.5);
  let darkTitle = !light;
  if (detail && (localAppearance === "light" || localAppearance === "dark")) {
    const fixed = fixedAmbient(localAppearance);
    if (fixed) {
      cap = fixed.chrome;
      darkTitle = !fixed.light;
    }
  }
  document.documentElement.style.setProperty("--chrome", cap);
  window.meowTheme?.setTitleBar?.(cap, darkTitle);
}

function clearAmbient() {
  document.documentElement.style.removeProperty("--ambient");
  document.documentElement.style.removeProperty("--chrome");
  document.body.classList.remove("local-home-light", "detail-light");
  window.meowTheme?.setTitleBar?.(null);
}

async function localHero(items, pageBg, mode) {
  // Pre-compute every featured backdrop's colours so switching slides does
  // not wait for a canvas read (which caused a visible colour hop). In the
  // fixed dark/light modes no sampling is needed at all.
  const fixed = fixedAmbient(mode);
  const palettes = fixed
    ? items.map(() => fixed)
    : await Promise.all(items.map((it) => computePalette(it.backdrop_url)));
  const wrap = el("section", { class: "hero-slide" });
  const dots = el("div", { class: "dots" });
  let current = -1;
  let swapping = false;
  // Warm the title logos and backdrops so switching slides does not pop in
  // the clearlogo a frame late.
  for (const it of items) {
    for (const u of [it.logo_url, it.backdrop_url]) {
      if (u) { const im = new Image(); im.src = u; }
    }
  }

  const apply = (n, initial) => {
    if (n === current) return;
    const old = wrap.querySelector(".hero.local-hero");
    const fresh = hero(items[n]);
    fresh.classList.add("local-hero");
    if (initial) {
      wrap.append(fresh, dots);
    } else {
      // The new slide fades in over the old one; the old text is hidden at
      // once so two titles never overlap, then the old node is removed.
      fresh.classList.add("hero-enter");
      wrap.insertBefore(fresh, dots);
      old?.classList.add("hero-leave");
      requestAnimationFrame(() => fresh.classList.add("hero-in"));
      swapping = true;
      setTimeout(() => {
        old?.remove();
        fresh.classList.remove("hero-enter", "hero-in");
        swapping = false;
      }, 320);
    }
    current = n;
    pageBg?.set(items[n].backdrop_url);
    setAmbientColor(palettes[n].ambient, palettes[n].chrome, palettes[n].light);
    dots.querySelectorAll("i").forEach((d, j) => d.classList.toggle("on", j === n));
  };

  // Auto-advance through the billboard; hovering pauses it, and a detached
  // hero (after leaving the home) stops it.
  let autoTimer = 0;
  const stopAuto = () => { if (autoTimer) { clearInterval(autoTimer); autoTimer = 0; } };
  const startAuto = () => {
    stopAuto();
    if (items.length < 2) return;
    autoTimer = setInterval(() => {
      if (!wrap.isConnected) { stopAuto(); return; }
      if (document.hidden || swapping) return;
      apply((current + 1) % items.length, false);
    }, 7000);
  };
  items.forEach((_, i) => dots.append(el("i", {
    class: i === 0 ? "on" : "",
    onclick: () => { if (!swapping) { apply(i, false); startAuto(); } },
  })));
  wrap.addEventListener("mouseenter", stopAuto);
  wrap.addEventListener("mouseleave", startAuto);
  apply(0, true);
  startAuto();
  return wrap;
}

async function viewLocalHome() {
  message([el("p", {}, t("正在加载媒体库…"))]);
  let doc;
  try { doc = await api("GET", "api/local/home"); } catch (e) { return localError(e); }
  let mode = doc.ambient === "dark" || doc.ambient === "light" ? doc.ambient : "follow";
  // The theme button previews the home in the chosen light/dark scheme for
  // this window; the library appearance setting remains the default.
  try {
    const homeScheme = sessionStorage.getItem("meowflix-home-scheme");
    if (homeScheme === "light" || homeScheme === "dark") mode = homeScheme;
  } catch { /* ignore */ }
  if (window.meowTheme?.isOverridden?.()) {
    const chosen = window.meowTheme.current();
    if (chosen === "light" || chosen === "dark") mode = chosen;
  }
  document.body.classList.toggle("local-home-light", mode === "light");
  document.body.classList.toggle("no-top-fade", doc.top_fade === false);
  // The home's current light/dark look and top-fade setting are the base for
  // every local-library page, so the navigation matches the home.
  localAppearance = mode;
  localNoTopFade = doc.top_fade === false;
  localSettingsLoaded = true;
  applyLocalAppearance(mode);
  renderSideGenres(doc.nav_genres || []);
  const rows = doc.rows || [];
  if (!rows.length) {
    return message([el("p", {}, t("本地刮削库为空，请先在命令行运行 meowflix scrape。")),
      el("p", {}, el("a", { href: "#/settings" }, t("前往设置检查服务器连接")))]);
  }
  const nodes = [];
  const pageBg = createPageBg();
  trackHeaderOffset(pageBg.node);
  if (doc.featured?.length) {
    nodes.push(await localHero(doc.featured, pageBg, mode));
  } else {
    const f = fixedAmbient(mode);
    if (f) setAmbientColor(f.ambient, f.chrome, f.light);
  }

  const hasGenreRows = rows.some((r) => r.kind === "genre");
  if (hasGenreRows && doc.genres?.length) {
    const chips = el("div", { class: "genres-bar" });
    chips.append(el("button", { type: "button", class: "on" }, t("全部")));
    for (const g of doc.genres.slice(0, 8)) {
      chips.append(el("button", {
        type: "button",
        onclick: () => { location.hash = `#/genre/${encodeURIComponent(g)}`; },
      }, g));
    }
    nodes.push(chips);
  }

  for (const r of rows) {
    const wide = r.kind === "continue";
    let more = null;
    if (r.kind === "genre") more = `#/genre/${encodeURIComponent(r.genre || r.title)}`;
    else if (r.kind === "collections") more = "#/collections";
    nodes.push(row(r.title, r.items, wide, more));
  }
  lib.replaceChildren(pageBg.node, ...nodes);
  window.scrollTo(0, 0);
}

async function viewGenre(name) {
  message([el("p", {}, t("正在加载…"))]);
  const items = [];
  for (const kind of ["movie", "series"]) {
    try {
      const page = await api("GET", "api/local/items?" + new URLSearchParams({ kind, genre: name, limit: 200, sort: "rating" }));
      items.push(...page.items);
    } catch (e) { return localError(e); }
  }
  if (!items.length) return message([el("p", {}, t("没有找到「{0}」相关的内容。", name))]);
  lib.replaceChildren(
    el("div", { class: "grid-head" },
      el("h1", {}, t("类型：{0}", name)),
      el("span", { class: "muted small" }, t("共 {0} 部", items.length))),
    el("div", { class: "grid" }, ...items.map((it) => card(it, false))));
  window.scrollTo(0, 0);
}

async function viewLocalCollections() {
  message([el("p", {}, t("正在加载…"))]);
  let page;
  try { page = await api("GET", "api/local/collections"); } catch (e) { return localError(e); }
  if (!page.items.length) return message([el("p", {}, t("还没有合集。"))]);
  lib.replaceChildren(
    el("div", { class: "grid-head" },
      el("h1", {}, t("合集")),
      el("span", { class: "muted small" }, t("共 {0} 个合集", page.total))),
    el("div", { class: "grid" }, ...page.items.map((it) => card(it, false))));
  window.scrollTo(0, 0);
}

async function viewLocalCollection(id) {
  message([el("p", {}, t("正在加载…"))]);
  let doc;
  try { doc = await api("GET", "api/local/collection/" + encodeURIComponent(id)); } catch (e) { return localError(e); }
  const c = doc.collection;
  setTitle(c.name);
  const back = el("button", { type: "button", class: "collection-back", title: t("返回"), "aria-label": t("返回") });
  back.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15 18l-6-6 6-6"/></svg>';
  back.addEventListener("click", () => {
    if (history.length > 1) history.back();
    else location.hash = "#/collections";
  });
  const head = el("div", { class: "grid-head collection-head" });
  head.append(back);
  if (c.primary_url) {
    const poster = el("img", { class: "collection-poster", src: c.primary_url, alt: "" });
    poster.onerror = () => poster.remove();
    head.append(poster);
  }
  head.append(
    el("h1", {}, c.name),
    el("span", { class: "muted small" },
      [yearText(c), t("共 {0} 部", c.item_count || doc.items.length)].filter(Boolean).join(" · ")));
  const body = doc.items.length
    ? el("div", { class: "grid" }, ...doc.items.map((it) => card(it, false)))
    : el("p", { class: "muted small", style: "padding: 0 28px" }, t("这个合集里还没有已入库的影片。"));
  lib.replaceChildren(head, body);
  window.scrollTo(0, 0);
}

// infiniteList appends pages to grid as its sentinel approaches the viewport,
// so long movie/TV lists scroll seamlessly instead of needing a button.
// fetchPage(start, limit) resolves to {items, total}.
let listObserver = null;
function infiniteList(grid, fetchPage, countEl) {
  const state = { start: 0, total: 0, done: false, loading: false };
  const sentinel = el("div", { class: "load-sentinel" });
  const loader = el("div", { class: "load-more", hidden: true },
    el("span", { class: "load-dot", "aria-hidden": "true" }), el("span", {}, t("正在加载…")));
  const end = el("div", { class: "load-more-end muted small", hidden: true }, t("已全部加载"));
  const wrapper = el("div", {}, sentinel, loader, end);

  const load = async () => {
    if (state.loading || state.done) return;
    state.loading = true;
    loader.hidden = false;
    try {
      const page = await fetchPage(state.start, 60);
      const items = page.items || [];
      state.total = page.total || 0;
      state.start += items.length;
      const existing = new Set([...grid.children].map((n) => n.dataset.id).filter(Boolean));
      grid.append(...items.filter((it) => !existing.has(String(it.id))).map((it) => card(it, false)));
      if (countEl) countEl.textContent = t("共 {0} 部", state.total);
      state.done = items.length === 0 || state.start >= state.total;
    } catch (e) {
      toast(t("加载失败：") + e.message, true);
      state.done = true; // do not retry in a loop
    } finally {
      state.loading = false;
    }
    loader.hidden = true;
    end.hidden = !(state.done && state.total > 0);
    // A short page may leave the sentinel inside the viewport; keep filling.
    if (!state.done) {
      requestAnimationFrame(() => {
        if (sentinel.isConnected && sentinel.getBoundingClientRect().top < window.innerHeight + 500) load();
      });
    }
  };

  // refresh merges the first page into the existing grid without rebuilding
  // it: rendered cards are updated in place and new ones are prepended, so a
  // running scan never causes the page to flash.
  const refresh = async () => {
    if (state.loading) return;
    state.loading = true;
    try {
      const page = await fetchPage(0, 60);
      const items = page.items || [];
      if (countEl) countEl.textContent = t("共 {0} 部", page.total || 0);
      const fresh = [];
      for (const it of items) {
        const node = grid.querySelector(`.card-item[data-id="${it.id}"]`);
        if (node) updateCard(node, it);
        else fresh.push(it);
      }
      for (let i = fresh.length - 1; i >= 0; i--) {
        const node = card(fresh[i], false);
        node.classList.add("card-fresh");
        grid.prepend(node);
      }
      if (fresh.length) setTimeout(() => {
        grid.querySelectorAll(".card-fresh").forEach((n) => n.classList.remove("card-fresh"));
      }, 600);
      state.total = page.total || state.total;
    } catch { /* keep the current grid */ }
    finally { state.loading = false; }
  };

  if (listObserver) listObserver.disconnect();
  listObserver = null;
  if (typeof IntersectionObserver === "function") {
    listObserver = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) load();
    }, { rootMargin: "500px 0px" });
    listObserver.observe(sentinel);
  } else {
    // Older webviews: keep a manual button as a fallback.
    sentinel.className = "";
    sentinel.append(el("button", { type: "button", class: "btn-ghost more", onclick: load }, t("加载更多")));
  }
  return { load, refresh, wrapper };
}

async function viewLocalGrid(kind, params) {
  const isTV = kind === "tv";
  const state = { sort: params.get("sort") || "updated" };
  message([el("p", {}, t("正在加载…"))]);
  const sortSel = el("select", { "aria-label": t("排序") },
    ...LOCAL_SORTS.map(([v, label]) => el("option", { value: v, selected: v === state.sort }, label)));
  const count = el("span", { class: "muted small" });
  const grid = el("div", { class: "grid" });
  const list = infiniteList(grid, (start, limit) => {
    const q = new URLSearchParams({ kind: isTV ? "series" : "movie", sort: state.sort, start, limit });
    return api("GET", "api/local/items?" + q);
  }, count);
  sortSel.onchange = () => {
    const q = new URLSearchParams();
    if (sortSel.value !== "updated") q.set("sort", sortSel.value);
    location.hash = `#/${kind}` + (q.toString() ? "?" + q : "");
  };
  lib.replaceChildren(
    el("div", { class: "grid-head" }, el("h1", {}, isTV ? t("剧集") : t("电影")), sortSel, count),
    grid, list.wrapper);
  // Newest-first is the only order where merging new items at the top is
  // correct; other sorts refresh when the page is next opened.
  if (state.sort === "updated") currentGridRefresh = list.refresh;
  await list.load();
}

async function viewGrid(kind, params) {
  if (source === "local") return viewLocalGrid(kind, params);
  const isTV = kind === "tv";
  const type = isTV ? "Series" : "Movie";
  const collection = isTV ? "tvshows" : "movies";
  const state = {
    parent: params.get("parent") || "",
    sort: params.get("sort") || SORTS[0][0],
  };
  message([el("p", {}, t("正在加载…"))]);

  let views = homeCache?.views;
  if (!views) {
    try { views = (await api("GET", "api/library/home")).views; } catch (e) { return notConnected(e); }
  }
  const libs = views.filter((v) => v.collection_type === collection);
  const libSel = el("select", { "aria-label": t("媒体库") },
    el("option", { value: "" }, t("全部媒体库")),
    ...libs.map((v) => el("option", { value: v.id, selected: v.id === state.parent }, v.name)));
  const sortSel = el("select", { "aria-label": t("排序") },
    ...SORTS.map(([v, t]) => el("option", { value: v, selected: v === state.sort }, t)));
  const count = el("span", { class: "muted small" });
  const grid = el("div", { class: "grid" });
  const list = infiniteList(grid, (start, limit) => {
    const [sort, order] = state.sort.split(":");
    const q = new URLSearchParams({ type, sort, order, start, limit });
    if (state.parent) q.set("parent", state.parent);
    return api("GET", "api/library/items?" + q);
  }, count);

  const update = () => {
    const q = new URLSearchParams();
    if (libSel.value) q.set("parent", libSel.value);
    if (sortSel.value !== SORTS[0][0]) q.set("sort", sortSel.value);
    location.hash = `#/${kind}` + (q.toString() ? "?" + q : "");
  };
  libSel.onchange = update;
  sortSel.onchange = update;

  lib.replaceChildren(
    el("div", { class: "grid-head" }, el("h1", {}, isTV ? t("剧集") : t("电影")), libSel, sortSel, count),
    grid, list.wrapper);
  await list.load();
}

// Dedicated search page: the header search field replaces the nav, a back
// button and type tabs sit above the results.
let currentSearchType = "movie";

function searchBack() {
  const back = el("button", { type: "button", class: "search-back", title: t("返回"), "aria-label": t("返回") });
  back.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15 18l-6-6 6-6"/></svg>';
  back.addEventListener("click", () => {
    if (history.length > 1) history.back();
    else location.hash = "#/home";
  });
  return back;
}

function searchTabs(term, type) {
  const selected = new Set((type || "movie,series").split(",").filter(Boolean));
  const wrap = el("div", { class: "search-tabs" });
  const add = (value, label) => {
    const b = el("button", { type: "button", class: "search-tab" + (selected.has(value) ? " active" : "") }, label);
    b.addEventListener("click", () => {
      const next = new Set(selected);
      if (next.has(value)) next.delete(value); else next.add(value);
      if (!next.size) next.add(value);
      const p = new URLSearchParams({ q: term });
      p.set("type", [...next].join(","));
      location.hash = "#/search?" + p;
    });
    wrap.append(b);
  };
  add("movie", t("电影"));
  add("series", t("剧"));
  add("episode", t("集"));
  add("people", t("演职人员"));
  return wrap;
}

function renderSearch(term, type, content) {
  currentSearchType = type;
  lib.replaceChildren(
    el("div", { class: "search-page" },
      el("div", { class: "search-head" }, searchBack(), searchTabs(term, type)),
      ...content));
  window.scrollTo(0, 0);
  requestAnimationFrame(() => document.querySelector("#search-input")?.focus());
}

async function viewLocalSearch(params) {
  const term = (params.get("q") || "").trim();
  const type = params.get("type") || "movie,series";
  const types = new Set(type.split(",").filter(Boolean));
  $("#search-input").value = term;
  if (!term) {
    return renderSearch("", type, [el("div", { class: "lib-msg" }, el("p", {}, t("输入关键字搜索电影和剧集。")))]);
  }
  renderSearch(term, type, [el("div", { class: "lib-msg" }, el("p", {}, t("搜索中…")))]);
  let page;
  try {
    page = await api("GET", "api/local/search?" + new URLSearchParams({ q: term }));
  } catch (e) { return localError(e); }
  let items = page.items || [];
  items = items.filter((it) =>
    (it.type === "Movie" && types.has("movie")) ||
    (it.type === "Series" && types.has("series")) ||
    (it.type === "Episode" && types.has("episode")));
  // The local index does not store cast/crew, so people contributes nothing.
  if (!items.length) {
    return renderSearch(term, type, [el("div", { class: "lib-msg" }, el("p", {}, t("没有找到「{0}」相关的内容。", term)))]);
  }
  renderSearch(term, type, [
    el("div", { class: "grid-head" }, el("h1", {}, t("搜索：{0}", term)), el("span", { class: "muted small" }, t("共 {0} 项", items.length))),
    el("div", { class: "grid" }, ...items.map((it) => card(it, false))),
  ]);
}

async function viewSearch(params) {
  if (source === "local") return viewLocalSearch(params);
  const term = (params.get("q") || "").trim();
  const type = params.get("type") || "movie,series";
  const map = { movie: "Movie", series: "Series", episode: "Episode", people: "Person" };
  const apiType = type.split(",").map((x) => map[x]).filter(Boolean).join(",") || "Movie";
  $("#search-input").value = term;
  if (!term) {
    return renderSearch("", type, [el("div", { class: "lib-msg" }, el("p", {}, t("输入关键字搜索电影和剧集。")))]);
  }
  renderSearch(term, type, [el("div", { class: "lib-msg" }, el("p", {}, t("搜索中…")))]);
  let page;
  try {
    page = await api("GET", "api/library/items?" + new URLSearchParams({ type: apiType, search: term, limit: 60, sort: "SortName" }));
  } catch (e) { return notConnected(e); }
  if (!page.items.length) {
    return renderSearch(term, type, [el("div", { class: "lib-msg" }, el("p", {}, t("没有找到「{0}」相关的内容。", term)))]);
  }
  renderSearch(term, type, [
    el("div", { class: "grid-head" }, el("h1", {}, t("搜索：{0}", term)), el("span", { class: "muted small" }, t("共 {0} 项", page.total))),
    el("div", { class: "grid" }, ...page.items.map((it) => card(it, false))),
  ]);
}

// preloadImage resolves when the image is decoded (or after a short timeout),
// so artwork does not pop in a frame after the page is revealed.
function preloadImage(url, timeout = 700) {
  return new Promise((resolve) => {
    if (!url) return resolve();
    const im = new Image();
    const done = () => resolve();
    const t = setTimeout(done, timeout);
    im.onload = () => { clearTimeout(t); done(); };
    im.onerror = () => { clearTimeout(t); done(); };
    im.src = url;
  });
}

// roleLabel localizes the crew jobs stored from TMDB credits.
function roleLabel(role) {
  switch (role) {
    case "Director": return t("导演");
    case "Writer": case "Screenplay": return t("编剧");
    case "Creator": return t("创作者");
    case "Story": return t("故事");
    default: return role || "";
  }
}

// lastListRoute is the last non-detail page; the detail back button returns
// there instead of history.back(), which may point at another detail.
let lastListRoute = "#/home";

// Floating back button over the detail artwork, styled like the settings
// page's circular back button.
function detailBack(parent) {
  const b = el("button", { type: "button", class: "detail-back", title: t("返回"), "aria-label": t("返回") });
  b.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15 18l-6-6 6-6"/></svg>';
  b.addEventListener("click", () => {
    const target = parent || lastListRoute || "#/home";
    if (location.hash === target) location.hash = "#/home";
    else location.replace(target); // replace, so browser Back never re-enters the detail
  });
  return b;
}

// audioLabel formats one probed audio stream ("English TRUEHD 7.1").
const AUDIO_LANG = {
  eng: "English", chi: "中文", zho: "中文", cmn: "中文", jpn: "日本語", kor: "한국어",
  fre: "Français", fra: "Français", ger: "Deutsch", deu: "Deutsch", spa: "Español",
  rus: "Русский", ita: "Italiano", por: "Português", hin: "हिन्दी", tha: "ไทย", ara: "العربية",
};
function audioLabel(a) {
  const bits = [];
  const name = a.title || AUDIO_LANG[a.language] || (a.language ? a.language.toUpperCase() : "");
  if (name) bits.push(name);
  if (a.codec) bits.push(a.codec.toUpperCase());
  const ch = { 1: "1.0", 2: "2.0", 6: "5.1", 8: "7.1" }[a.channels] ||
    (a.channel_layout === "stereo" ? "2.0" : a.channel_layout === "mono" ? "1.0" : "");
  if (ch) bits.push(ch);
  let s = bits.join(" ");
  if (a.default) s += " " + t("（默认）");
  return s || t("音轨 {0}", a.id);
}

// attachMediaOptions adds the 版本 / 音频 selectors to the detail hero. The
// list is probed with ffprobe; when it is unavailable the row simply stays
// hidden, and playing falls back to the player's own defaults.
async function attachMediaOptions(heroNode, itemId) {
  const body = heroNode.querySelector(".hero-copy");
  if (!body) return;
  let data;
  try { data = await api("GET", "api/local/media/" + encodeURIComponent(itemId)); } catch { return; }
  if (!data || (!(data.versions || []).length && !(data.audio || []).length)) return;
  const row = el("div", { class: "media-opts" });
  const audioField = el("label", { class: "media-field" }, t("音频"));
  const audioSel = el("select");
  audioField.append(audioSel);
  const fillAudio = (list) => {
    audioSel.replaceChildren(...(list || []).map((a) => el("option", { value: String(a.id) }, audioLabel(a))));
    const def = (list || []).find((a) => a.default) || (list || [])[0];
    if (def) audioSel.value = String(def.id);
    // A single track offers nothing to switch, so keep the row clean.
    audioField.hidden = (list || []).length < 2;
    playChoice.audio = 0;
  };
  const versions = data.versions || [];
  let versionSel = null;
  if (versions.length > 1) {
    const field = el("label", { class: "media-field" }, t("版本"));
    versionSel = el("select", {}, ...versions.map((v, i) => el("option", { value: String(i) }, v.name)));
    field.append(versionSel);
    row.append(field);
  }
  fillAudio(data.audio || []);
  playChoice.path = data.file || "";
  row.append(audioField);
  audioSel.onchange = () => { playChoice.audio = Number(audioSel.value) || 0; };
  if (versionSel) {
    versionSel.onchange = async () => {
      const v = versions[Number(versionSel.value)] || versions[0];
      if (!v) return;
      playChoice.path = v.path;
      try {
        const next = await api("GET", "api/local/media/" + encodeURIComponent(itemId) + "?path=" + encodeURIComponent(v.path));
        fillAudio(next.audio || []);
        if (next.file) playChoice.path = next.file;
      } catch { /* keep the previous probe */ }
    };
  }
  if (audioField.hidden && !versionSel) return;
  body.append(row);
}

async function viewLocalItem(id) {
  // Keep the previous page on screen until the detail is ready; a blank
  // loading page between two artwork pages reads as a dark flash.
  let doc;
  try { doc = await api("GET", "api/local/item/" + encodeURIComponent(id)); } catch (e) { return localError(e); }
  const it = doc.item;
  setTitle(it.name);
  playChoice = { path: "", audio: 0 };
  const backdrop = it.backdrop_url || img(it.backdrop || it.thumb, 1920);
  const poster = it.primary_url || img(it.primary, 400);
  const logo = it.logo_url || (it.logo ? img(it.logo, 800) : "");
  await Promise.all([preloadImage(backdrop), preloadImage(poster), preloadImage(logo)]);
  // Detail pages take the artwork's colour for the page background, but the
  // navigation keeps the normal themed look (no local-home overrides).
  clearAmbient();
  document.body.classList.remove("local-home", "local-home-light");
  document.body.classList.toggle("no-top-fade", source === "local" && localNoTopFade);
  document.body.classList.add("detail-art");
  document.body.classList.toggle("detail-light", source === "local" && localAppearance === "light");
  // Detail pages always paint white text; keep the fallback dark even when
  // the library theme is light (e.g. a missing backdrop would be unreadable).
  setAmbientColor("#15161b", "", false);
  const nodes = [];
  if (backdrop) {
    // Same full-bleed artwork + gradient fade as the home billboard.
    const pageBg = createPageBg();
    trackHeaderOffset(pageBg.node);
    pageBg.set(backdrop);
    computePalette(backdrop).then((p) => setAmbientColor(p.ambient, p.chrome, false));
    nodes.push(pageBg.node);
  }
  const heroNode = hero(it, { detail: true });
  heroNode.append(detailBack(it.type === "Episode" && it.series_id ? `#/item/${it.series_id}` : ""));
  nodes.push(heroNode);
  attachMediaOptions(heroNode, it.id);
  const episodes = (doc.episodes || []).map((e) => ({
    ...e,
    season_number: e.season,
    episode_number: e.episode,
  }));
  if (episodes.length) {
    const seasons = [...new Set(episodes.map((e) => e.season))].sort((a, b) => a - b);
    const bar = el("div", { class: "seasons" });
    const list = el("div", { class: "episodes" });
    const show = (s) => list.replaceChildren(...episodes.filter((e) => e.season === s).map(episodeRow));
    seasons.forEach((s, i) => {
      const b = el("button", { type: "button", class: i === 0 ? "active" : "" }, t("第 {0} 季", s));
      b.onclick = () => {
        bar.querySelectorAll("button").forEach((x) => x.classList.toggle("active", x === b));
        show(s);
      };
      bar.append(b);
    });
    show(seasons[0]);
    nodes.push(el("section", { class: "row" }, el("h2", {}, t("剧集")), bar, list));
  }
  const people = it.people || [];
  if (people.length) {
    const cards = people.map((p) => {
      const art = el("div", { class: "art" });
      if (p.profile_url) bg(art, p.profile_url);
      else art.append(el("div", { class: "fallback" }, p.name.slice(0, 1)));
      return el("div", { class: "card-item" }, art,
        el("div", { class: "title" }, p.name),
        el("div", { class: "sub" }, roleLabel(p.role) || " "));
    });
    nodes.push(el("section", { class: "row people" }, el("h2", {}, t("演职人员")), strip(...cards)));
  }
  // Disk location last. Movies can have several versions; episodes and series
  // show their file / folder.
  const paths = it.paths || [];
  if (paths.length) {
    const box = el("section", { class: "row file-paths" }, el("h2", {}, t("文件位置")));
    paths.forEach((p, i) => {
      const copy = el("button", { type: "button", class: "small" }, t("复制"));
      copy.addEventListener("click", async () => {
        const ok = await copyText(p);
        copy.textContent = ok ? t("已复制") : t("复制失败");
        setTimeout(() => { copy.textContent = t("复制"); }, 1500);
      });
      const line = el("div", { class: "file-path" });
      if (paths.length > 1) line.append(el("span", { class: "muted small" }, String(i + 1)));
      line.append(el("code", { title: p }, p), copy);
      box.append(line);
    });
    nodes.push(box);
  }
  lib.replaceChildren(...nodes);
  window.scrollTo(0, 0);
}

async function viewItem(id) {
  if (source === "local") return viewLocalItem(id);
  let doc;
  try { doc = await api("GET", "api/library/item/" + encodeURIComponent(id)); } catch (e) { return notConnected(e); }
  const it = doc.item;
  setTitle(it.name);
  const backdrop = it.backdrop_url || img(it.backdrop || it.thumb, 1920);
  const poster = it.primary_url || img(it.primary, 400);
  const logo = it.logo_url || (it.logo ? img(it.logo, 800) : "");
  await Promise.all([preloadImage(backdrop), preloadImage(poster), preloadImage(logo)]);
  clearAmbient();
  document.body.classList.remove("local-home", "local-home-light");
  document.body.classList.toggle("no-top-fade", source === "local" && localNoTopFade);
  document.body.classList.add("detail-art");
  document.body.classList.toggle("detail-light", source === "local" && localAppearance === "light");
  // Detail pages always paint white text; keep the fallback dark even when
  // the library theme is light (e.g. a missing backdrop would be unreadable).
  setAmbientColor("#15161b", "", false);
  const nodes = [];
  if (backdrop) {
    const pageBg = createPageBg();
    trackHeaderOffset(pageBg.node);
    pageBg.set(backdrop);
    computePalette(backdrop).then((p) => setAmbientColor(p.ambient, p.chrome, false));
    nodes.push(pageBg.node);
  }
  const heroNode = hero(it, { detail: true });
  heroNode.append(detailBack(it.type === "Episode" && it.series_id ? `#/item/${it.series_id}` : ""));
  nodes.push(heroNode);

  if (doc.seasons?.length || doc.episodes?.length) {
    const seasonBar = el("div", { class: "seasons" });
    const list = el("div", { class: "episodes" });
    const showEpisodes = (eps) => list.replaceChildren(...eps.map(episodeRow));
    for (const s of doc.seasons || []) {
      const b = el("button", { type: "button", class: s.id === doc.season_id ? "active" : "" },
        s.name + (s.unplayed_count ? t(" · {0} 集未看", s.unplayed_count) : ""));
      b.onclick = async () => {
        seasonBar.querySelectorAll("button").forEach((x) => x.classList.toggle("active", x === b));
        try {
          const r = await api("GET", `api/library/episodes/${encodeURIComponent(it.id)}?season=${encodeURIComponent(s.id)}`);
          showEpisodes(r.episodes);
        } catch (e) { toast(t("加载失败：") + e.message, true); }
      };
      seasonBar.append(b);
    }
    showEpisodes(doc.episodes || []);
    nodes.push(el("section", { class: "row" }, el("h2", {}, t("剧集")), seasonBar, list));
  }

  const cast = (it.people || []).filter((p) => p.type === "Actor").slice(0, 24);
  if (cast.length) {
    const cards = cast.map((p) => {
      const art = el("div", { class: "art" });
      if (p.has_image) bg(art, img({ item_id: p.id, kind: "Primary" }, 200, 200));
      else art.append(el("div", { class: "fallback" }, p.name.slice(0, 1)));
      return el("div", { class: "card-item" }, art, el("div", { class: "title" }, p.name), el("div", { class: "sub" }, p.role || " "));
    });
    nodes.push(el("section", { class: "row people" }, el("h2", {}, t("演职人员")), strip(...cards)));
  }
  if (it.studios?.length) nodes.push(el("p", { class: "lib-pad muted small" }, t("出品：") + it.studios.join(" / ")));
  lib.replaceChildren(...nodes);
  window.scrollTo(0, 0);
}

function episodeRow(ep) {
  const art = el("div", { class: "art" });
  bg(art, ep.primary_url || img(ep.primary, 440));
  if (ep.played_percentage > 0 && !ep.played) art.append(progressBar(ep.played_percentage));
  art.append(playBadge());
  const side = el("div", { class: "side" });
  if (ep.runtime_ticks) side.append(el("div", {}, fmtRuntime(ep.runtime_ticks)));
  if (ep.played) side.append(el("div", { class: "check" }, t("✓ 已看")));
  else if (ep.position_ticks > 0) side.append(el("div", {}, t("看到 ") + fmtClock(ep.position_ticks / 1e7)));
  else if (ep.position > 0) side.append(el("div", {}, t("看到 ") + fmtClock(ep.position)));
  const row = el("a", { class: "episode", href: `#/item/${encodeURIComponent(ep.id)}`, title: ep.name },
    art,
    el("div", {}, el("h3", {}, `${ep.episode_number ? ep.episode_number + ". " : ""}${ep.name}`), el("p", {}, ep.overview || "")),
    side);
  // The circular badge plays this episode; the rest of the row opens its detail.
  art.querySelector(".play-overlay").addEventListener("click", (ev) => {
    ev.preventDefault();
    ev.stopPropagation();
    play(ep.id);
  });
  return row;
}

// ---- now playing --------------------------------------------------------------

function renderNow(np) {
  const bar = $("#nowbar");
  bar.hidden = !np;
  if (!np) return;
  $("#now-title").textContent = np.title || "";
  const queue = np.queue_len > 1 ? t("第 {0}/{1} 项 · ", np.queue_index + 1, np.queue_len) : "";
  $("#now-time").textContent = queue + (np.duration ? `${fmtClock(np.position)} / ${fmtClock(np.duration)}` : (np.player || ""));
  $("#now-fill").style.width = np.duration ? Math.min(100, np.position / np.duration * 100) + "%" : "0";
}

for (const b of document.querySelectorAll("#nowbar [data-cmd]")) {
  b.addEventListener("click", async () => {
    try { renderNow((await api("POST", "api/playstate", { command: b.dataset.cmd })).now_playing); }
    catch (e) { toast(e.message, true); }
  });
}

// ---- router -------------------------------------------------------------------

// setTitle names the window ("九门 · MeowFlix").
function setTitle(page) {
  document.title = page ? `${page} · MeowFlix` : "MeowFlix";
  window.meowTheme?.titleChanged();
}

let firstRoute = true;
let lastRouteName = "";

// Trakt-like transition: the incoming page fades and slides in from the
// direction of the navigation order.
function animateRoute(prev, name) {
  if (name === "item") return; // detail pages appear together with their artwork
  const target = name === "settings" ? $("#view-settings") : lib;
  const order = ["home", "recent", "movies", "tv", "settings"];
  const pi = order.indexOf(prev), ni = order.indexOf(name);
  let cls = "view-anim";
  if (prev && pi >= 0 && ni >= 0 && pi !== ni) {
    cls = ni > pi ? "view-anim-right" : "view-anim-left";
  }
  target.classList.remove("view-anim", "view-anim-left", "view-anim-right");
  void target.offsetWidth;
  target.classList.add(cls);
  setTimeout(() => target.classList.remove(cls), 520);
}

async function route() {
  // A previous grid's sentinel may still be observed after its DOM is gone.
  if (listObserver) { listObserver.disconnect(); listObserver = null; }
  currentGridRefresh = null;
  closeCardMenu();
  const hash = location.hash.slice(1) || "/home";
  const [path, query] = hash.split("?");
  const params = new URLSearchParams(query || "");
  const parts = path.split("/").filter(Boolean);
  const name = parts[0] || "home";
  // Non-home library pages inherit the home's light/dark appearance.
  if (LOCAL_THEME_ROUTES.has(name)) await syncLocalAppearance();
  if (name !== "item") lastListRoute = location.hash || "#/home";
  document.querySelectorAll(".mainnav a, .nav-bottom a, #top-settings").forEach((a) => a.classList.toggle("active", a.dataset.route === name));
  const libSettings = name === "settings" && parts[1] === "libraries";
  document.querySelector('.nav-bottom a[data-route="library-settings"]')?.classList.toggle("active", libSettings);
  if (libSettings) {
    document.querySelectorAll('a[data-route="settings"]').forEach((a) => a.classList.remove("active"));
    if (!document.body.classList.contains("nav-side")) {
      document.querySelector('#top-settings')?.classList.add("active");
    }
  }
  setTitle({ home: t("主页"), recent: t("最近观看"), movies: t("电影"), tv: t("剧集"), settings: t("设置"), search: t("搜索"), genre: t("按类型"), collections: t("合集"), collection: t("合集") }[name] || "");
  const settings = name === "settings";
  const homeOverlay = source === "local" && name === "home";
  const artPage = name === "item";
  if (!artPage) {
    document.body.classList.toggle("local-home", homeOverlay);
    document.body.classList.remove("detail-art");
  }
  document.body.classList.toggle("searching", name === "search");
  if (!homeOverlay && !artPage) {
    document.body.classList.remove("no-top-fade");
    clearAmbient();
    if (homeBgResize) { homeBgResize(); homeBgResize = null; }
  }
  $("#view-settings").hidden = !settings;
  lib.hidden = settings;
  if (settings) {
    // #/settings/libraries opens the media-library tab directly (side nav);
    // plain #/settings returns to the category hub.
    if (parts[1]) window.meowSelectSettingsTab?.(parts[1]);
    else window.meowSettingsHome?.();
    animateRoute(lastRouteName, name);
    lastRouteName = name;
    return;
  }
  let viewDone;
  switch (name) {
    case "recent": viewDone = viewRecent(); break;
    case "movies": viewDone = viewGrid("movies", params); break;
    case "tv": viewDone = viewGrid("tv", params); break;
    case "item": viewDone = viewItem(decodeURIComponent(parts[1] || "")); break;
    case "search": viewDone = viewSearch(params); break;
    case "genre": viewDone = viewGenre(decodeURIComponent(parts[1] || "")); break;
    case "collections": viewDone = viewLocalCollections(); break;
    case "collection": viewDone = viewLocalCollection(decodeURIComponent(parts[1] || "")); break;
    default: viewDone = viewHome();
  }
  await viewDone;
  animateRoute(lastRouteName, name);
  lastRouteName = name;
}

window.onStatus = (s) => {
  lastStatus = s;
  const side = s.nav === "side";
  if (document.body.classList.contains("nav-side") !== side) {
    document.body.classList.toggle("nav-side", side);
    window.meowSyncControls?.();
    syncBrandSlot();
    homeBgSync?.();
    // Refresh the native caption icon: side mode shows the hamburger there.
    window.meowTheme?.titleChanged();
  }
  // The Emby source only exists while the plugin is on. The local library is
  // the primary experience and must work when the plugin is disabled.
  const embyOn = !(s.emby && s.emby.enabled === false);
  const sw = document.querySelector(".source-switch");
  if (sw) sw.hidden = !embyOn;
  if (!embyOn) {
    source = "local";
    sourceChosen = true;
    renderSourceButtons();
  }
  renderNow(s.now_playing);
  if (!sourceChosen) {
    source = s.local && s.local_items > 0 ? "local" : "emby";
    sourceChosen = true;
    renderSourceButtons();
  }
  // Land on the settings page only when there is nothing local to browse.
  if (firstRoute) {
    firstRoute = false;
    const localReady = s.local && s.local_items > 0;
    if (!location.hash && (s.state === "config_error" || (!s.connected && !localReady))) location.hash = "#/settings";
    else route();
  }
};

document.querySelectorAll(".source-switch button").forEach((b) => {
  b.addEventListener("click", () => setSource(b.dataset.source));
});
renderSourceButtons();

const searchForm = $("#search-form");
const searchInput = $("#search-input");
$("#search-toggle")?.addEventListener("click", (ev) => {
  ev.preventDefault();
  location.hash = "#/search";
});
document.addEventListener("click", (ev) => {
  if (document.body.classList.contains("nav-side")) return;
  if (searchForm.classList.contains("open") && !searchForm.contains(ev.target)) {
    searchForm.classList.remove("open");
  }
});
document.addEventListener("keydown", (ev) => {
  if (ev.key === "Escape" && searchForm.classList.contains("open")) {
    searchForm.classList.remove("open");
    searchInput.blur();
  }
});
searchForm.addEventListener("submit", (ev) => {
  ev.preventDefault();
  const q = searchInput.value.trim();
  searchForm.classList.remove("open");
  const p = new URLSearchParams({ q });
  if (document.body.classList.contains("searching")) p.set("type", currentSearchType || "movie,series");
  location.hash = "#/search?" + p;
});

// meowLibraryRefresh updates the movie/TV grid in place while a scan publishes
// items: existing cards are updated, new ones are prepended. It never rebuilds
// the page, so nothing flashes. Other pages pick up the changes when the user
// navigates to them; force bypasses the throttle for the final state.
window.meowLibraryRefresh = (force = false) => {
  if (source !== "local" || !currentGridRefresh) return;
  const now = Date.now();
  if (!force && now - libRefreshAt < 3000) return;
  libRefreshAt = now;
  currentGridRefresh();
};

window.addEventListener("hashchange", route);
// Soft header transition: a blur is always on; the shadow fades in on scroll.
const topBar = document.querySelector(".top");
const syncHeader = () => {
  if (topBar) topBar.classList.toggle("scrolled", window.scrollY > 8);
};
window.addEventListener("scroll", syncHeader, { passive: true });
syncHeader();

// If the first status request fails, still show something.
setTimeout(() => { if (firstRoute) { firstRoute = false; route(); } }, 4000);
// Poll faster while something plays so the progress bar moves.
setInterval(async () => {
  if (!lastStatus?.now_playing) return;
  try { renderNow((await api("GET", "api/status")).now_playing); } catch { /* ignore */ }
}, 2000);


// ---- side-rail collapse -------------------------------------------------------
const NAV_COLLAPSE_KEY = "meowflix-nav-collapsed";
function syncBrandSlot() {
  const slot = document.querySelector(".side-head");
  const brand = slot?.querySelector(".brand");
  if (!slot || !brand) return;
  const topApp = document.body.classList.contains("app-window") && !document.body.classList.contains("nav-side");
  if (!topApp) {
    slot.style.removeProperty("--brand-slot-width");
    return;
  }
  slot.style.setProperty("--brand-slot-width", Math.ceil(brand.getBoundingClientRect().width) + "px");
}
window.addEventListener("resize", syncBrandSlot, { passive: true });

function setNavCollapsed(collapsed) {
  document.body.classList.toggle("nav-collapsed", collapsed);
  try { localStorage.setItem(NAV_COLLAPSE_KEY, collapsed ? "1" : "0"); } catch { /* ignore */ }
  homeBgSync?.();
  // Refresh the host's drag-region width after the rail changes size.
  window.meowTheme?.titleChanged();
}
document.getElementById("nav-toggle")?.addEventListener("click", () => {
  setNavCollapsed(!document.body.classList.contains("nav-collapsed"));
});
// Also exposed for the native caption icon fallback.
window.meowToggleNav = () => setNavCollapsed(!document.body.classList.contains("nav-collapsed"));

// meowHomeTheme applies the chosen light/dark scheme to the local home. The
// theme button uses it so the home and the rest of the UI stay in sync.
window.meowHomeTheme = (theme) => {
  if (theme !== "light" && theme !== "dark") return;
  try { sessionStorage.setItem("meowflix-home-scheme", theme); } catch { /* ignore */ }
  localAppearance = theme;
  applyLocalAppearance(theme);
  if (document.body.classList.contains("local-home") && source === "local") route();
};
try {
  if (localStorage.getItem(NAV_COLLAPSE_KEY) === "1") document.body.classList.add("nav-collapsed");
} catch { /* ignore */ }

// The WebView2 child owns all mouse input. Dragging the top strip (the
// sidebar logo row and the content top) moves the window through the host.
if (typeof window.meowWindow === "function") {
  const resizeCursors = {
    e: "ew-resize", w: "ew-resize", n: "ns-resize", s: "ns-resize",
    ne: "nesw-resize", sw: "nesw-resize", nw: "nwse-resize", se: "nwse-resize",
    en: "nesw-resize", ws: "nesw-resize", wn: "nwse-resize", es: "nwse-resize",
  };
  const edgeDir = (e) => {
    const edge = 6;
    let dir = "";
    if (e.clientX <= edge) dir += "w";
    else if (e.clientX >= innerWidth - edge) dir += "e";
    if (e.clientY <= edge) dir += "n";
    else if (e.clientY >= innerHeight - edge) dir += "s";
    return dir;
  };
  document.addEventListener("mousemove", (e) => {
    if (e.target.closest(".window-controls")) { document.body.style.cursor = ""; return; }
    document.body.style.cursor = resizeCursors[edgeDir(e)] || "";
  });
  document.addEventListener("mouseleave", () => { document.body.style.cursor = ""; });
  document.addEventListener("mousedown", (e) => {
    if (e.button !== 0) return;
    if (e.target.closest("button, input, select, textarea, .window-controls, .tabs")) return;
    const dir = edgeDir(e);
    if (dir) {
      e.preventDefault();
      try { window.meowWindow("resize:" + dir); } catch { /* ignore */ }
      return;
    }
    const dragLimit = document.body.classList.contains("nav-side")
      ? 40 : (document.querySelector(".top")?.offsetHeight || 64);
    if (e.clientY > dragLimit) return;
    if (e.target.closest("a:not(.brand)")) return;
    e.preventDefault();
    try { window.meowWindow("drag"); } catch { /* ignore */ }
  }, true);
}

// ---- custom window buttons ----------------------------------------------------
if (typeof window.meowWindow === "function") {
  document.body.classList.add("app-window");
  syncBrandSlot();
  const act = (a) => { try { window.meowWindow(a); } catch { /* ignore */ } };
  const MAX_ICON = '<svg viewBox="0 0 12 12" aria-hidden="true"><rect x="2.5" y="2.5" width="7" height="7" rx="1"/></svg>';
  const RESTORE_ICON = '<svg viewBox="0 0 12 12" aria-hidden="true"><rect x="2" y="3.5" width="6.5" height="6.5" rx="1"/><path d="M4.5 3.5V2H11v6.5H9"/></svg>';
  const maxBtn = document.getElementById("win-max");
  window.meowWindowState = (max) => {
    if (!maxBtn) return;
    maxBtn.innerHTML = max ? RESTORE_ICON : MAX_ICON;
    maxBtn.title = max ? t("还原") : t("最大化");
  };
  let hoverTimer, snapCloseTimer, snapOpen = false;
  const dismissSnapSoon = (ms) => {
    clearTimeout(snapCloseTimer);
    if (!snapOpen) return;
    snapCloseTimer = setTimeout(() => { act("snapClose"); snapOpen = false; }, ms);
  };
  maxBtn?.addEventListener("mouseenter", () => {
    clearTimeout(hoverTimer);
    clearTimeout(snapCloseTimer);
    hoverTimer = setTimeout(() => { snapOpen = true; act("snap"); }, 700);
  });
  maxBtn?.addEventListener("mouseleave", () => {
    clearTimeout(hoverTimer);
    // Keep it open briefly for choosing a zone, then dismiss the system flyout.
    dismissSnapSoon(2000);
  });
  maxBtn?.addEventListener("click", () => {
    clearTimeout(hoverTimer);
    clearTimeout(snapCloseTimer);
    act("maximize");
    if (snapOpen) { act("snapClose"); snapOpen = false; }
  });
  document.getElementById("win-min")?.addEventListener("click", () => act("minimize"));
  document.getElementById("win-close")?.addEventListener("click", () => act("close"));
}

// Window controls are hidden by default; they appear when the pointer moves
// near the top-right buttons and hide again a moment after leaving that area.
const winControls = document.querySelector(".window-controls");
if (winControls) {
  let hideControlsTimer, scrollHoldUntil = 0;
  // The side rail keeps its window buttons visible all the time.
  const sideMode = () => document.body.classList.contains("nav-side");
  const nearControls = (x, y) => {
    const r = winControls.getBoundingClientRect();
    return x >= r.left - 260 && x <= r.right + 24 && y >= 0 && y <= r.bottom + 36;
  };
  const revealControls = () => {
    document.body.classList.remove("controls-hidden");
    clearTimeout(hideControlsTimer);
  };
  const scheduleHideControls = () => {
    if (sideMode()) return;
    clearTimeout(hideControlsTimer);
    hideControlsTimer = setTimeout(() => document.body.classList.add("controls-hidden"), 1200);
  };
  if (!sideMode()) document.body.classList.add("controls-hidden");
  const hideForScroll = () => {
    if (sideMode()) return;
    scrollHoldUntil = Date.now() + 500;
    clearTimeout(hideControlsTimer);
    document.body.classList.add("controls-hidden");
  };
  window.addEventListener("wheel", hideForScroll, { passive: true });
  window.addEventListener("scroll", hideForScroll, { passive: true });
  window.addEventListener("mousemove", (e) => {
    if (sideMode()) { revealControls(); return; }
    if (Date.now() < scrollHoldUntil) return;
    if (nearControls(e.clientX, e.clientY)) revealControls(); else scheduleHideControls();
  }, { passive: true });
  document.addEventListener("mouseleave", scheduleHideControls);
  winControls.addEventListener("mouseenter", revealControls);
  winControls.addEventListener("mouseleave", scheduleHideControls);
  window.meowSyncControls = () => {
    if (sideMode()) revealControls(); else scheduleHideControls();
  };
}
syncBrandSlot();
