"use strict";
// Local-library home, shelves, ambient palette and collection views.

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

function heroSlider(items) {
  const wrap = el("section", { class: "hero-slide" });
  const dots = el("div", { class: "dots" });
  let current = -1;
  let timer = 0;
  const show = (n) => {
    if (n === current) return;
    current = n;
    const slide = hero(items[n]);
    slide.classList.add("local-hero");
    wrap.querySelectorAll(".hero").forEach((x) => x.remove());
    wrap.prepend(slide);
    if (!dots.isConnected) wrap.append(dots);
    dots.querySelectorAll("i").forEach((d, j) => d.classList.toggle("on", j === n));
  };
  const start = () => {
    clearInterval(timer);
    if (items.length < 2) return;
    timer = setInterval(() => {
      if (!wrap.isConnected) { clearInterval(timer); return; }
      if (!document.hidden) show((current + 1) % items.length);
    }, 7000);
  };
  items.forEach((_, i) => dots.append(el("i", {
    class: i === 0 ? "on" : "",
    onclick: () => { show(i); start(); },
  })));
  show(0);
  start();
  return wrap;
}

async function viewHome() {
  if (source === "local") return viewLocalHome();
  message([el("p", {}, t("正在加载媒体库…"))]);
  let doc;
  try { doc = await api("GET", "api/library/home"); } catch (e) { return notConnected(e); }
  homeCache = doc;
  const rows = doc.rows || [];
  const nodes = [];
  if (doc.featured?.length) {
    nodes.push(heroSlider(doc.featured));
  } else {
    const featured = rows.find((r) => r.kind === "continue" || r.kind === "resume")?.items?.[0]
      || rows.find((r) => r.kind === "latest")?.items?.find((i) => i.backdrop);
    if (featured) nodes.push(hero(featured));
  }
  renderSideGenres(doc.nav_genres || []);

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
    const wide = r.kind === "continue" || r.kind === "resume" || r.kind === "nextup";
    let more;
    if (r.view) more = r.view.collection_type === "tvshows" ? `#/tv?parent=${r.view.id}` : `#/movies?parent=${r.view.id}`;
    else if (r.kind === "genre") more = `#/genre/${encodeURIComponent(r.genre || r.title)}`;
    else if (r.kind === "collections") more = "#/collections";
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
    row = (doc.rows || []).find((r) => r.kind === "continue" || r.kind === "resume");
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
  // Render immediately with the active theme colours; sampling the artwork is
  // only a nicety and must never block the first paint (a slow image host
  // used to keep the whole home on "loading" until all ten backdrops arrived).
  const fallback = fixed || {
    ambient: getComputedStyle(document.documentElement).getPropertyValue("--bg").trim() ||
      (mode === "light" ? "#f6f5f3" : "#101014"),
    chrome: getComputedStyle(document.documentElement).getPropertyValue("--header-bg").trim() ||
      (mode === "light" ? "#ffffff" : "#18181d"),
    light: mode === "light",
  };
  let palettes = items.map(() => fallback);
  if (!fixed) {
    Promise.all(items.map((it) => computePalette(it.backdrop_url))).then((ps) => {
      palettes = ps;
      const p = palettes[current];
      if (p) setAmbientColor(p.ambient, p.chrome, p.light);
    }).catch(() => { /* keep theme colours */ });
  }
  const wrap = el("section", { class: "hero-slide" });
  const dots = el("div", { class: "dots" });
  let current = -1;
  let swapping = false;
  // Warm only the current and next slide; preloading all ten billboards at
  // once crowded out the detail page's artwork on the browser's connections.
  const warm = (n) => {
    const it = items[n];
    if (!it) return;
    for (const u of [it.logo_url, it.backdrop_url]) {
      if (u) { const im = new Image(); im.src = u; }
    }
  };

  const apply = (n, initial) => {
    if (n === current) return;
    warm(n);
    if (items.length > 1) warm((n + 1) % items.length);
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
  if (source !== "local") {
    let page;
    try {
      page = await api("GET", "api/library/items?" + new URLSearchParams({
        type: "Movie,Series", genre: name, sort: "CommunityRating", order: "Descending", limit: 500,
      }));
    } catch (e) { return notConnected(e); }
    const items = page.items || [];
    if (!items.length) return message([el("p", {}, t("没有找到「{0}」相关的内容。", name))]);
    lib.replaceChildren(
      el("div", { class: "grid-head" },
        el("h1", {}, t("类型：{0}", name)),
        el("span", { class: "muted small" }, t("共 {0} 部", page.total || items.length))),
      el("div", { class: "grid" }, ...items.map((it) => card(it, false))));
    window.scrollTo(0, 0);
    return;
  }
  const items = [];
  let total = 0;
  for (const kind of ["movie", "series"]) {
    try {
      const page = await api("GET", "api/local/items?" + new URLSearchParams({ kind, genre: name, limit: 5000, sort: "rating" }));
      items.push(...page.items);
      total += page.total || page.items.length;
    } catch (e) { return localError(e); }
  }
  if (!items.length) return message([el("p", {}, t("没有找到「{0}」相关的内容。", name))]);
  lib.replaceChildren(
    el("div", { class: "grid-head" },
      el("h1", {}, t("类型：{0}", name)),
      el("span", { class: "muted small" }, t("共 {0} 部", total))),
    el("div", { class: "grid" }, ...items.map((it) => card(it, false))));
  window.scrollTo(0, 0);
}

async function viewLocalCollections() {
  message([el("p", {}, t("正在加载…"))]);
  if (source !== "local") {
    let page;
    try {
      page = await api("GET", "api/library/items?" + new URLSearchParams({
        type: "BoxSet", sort: "SortName", order: "Ascending", limit: 500,
      }));
    } catch (e) { return notConnected(e); }
    const items = page.items || [];
    if (!items.length) return message([el("p", {}, t("还没有合集。"))]);
    lib.replaceChildren(
      el("div", { class: "grid-head" },
        el("h1", {}, t("合集")),
        el("span", { class: "muted small" }, t("共 {0} 个合集", page.total || items.length))),
      el("div", { class: "grid" }, ...items.map((it) => card(it, false))));
    window.scrollTo(0, 0);
    return;
  }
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
  if (source !== "local") {
    let itemDoc, children;
    try {
      [itemDoc, children] = await Promise.all([
        api("GET", "api/library/item/" + encodeURIComponent(id)),
        api("GET", "api/library/items?" + new URLSearchParams({ parent: id, limit: 500, sort: "ProductionYear", order: "Ascending" })),
      ]);
    } catch (e) { return notConnected(e); }
    const c = itemDoc.item;
    const items = children.items || [];
    setTitle(c.name);
    const back = el("button", { type: "button", class: "collection-back", title: t("返回"), "aria-label": t("返回") });
    back.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15 18l-6-6 6-6"/></svg>';
    back.addEventListener("click", () => {
      if (history.length > 1) history.back();
      else location.hash = "#/collections";
    });
    const head = el("div", { class: "grid-head collection-head" });
    head.append(back);
    const posterURL = img(c.primary, 400);
    if (posterURL) {
      const poster = el("img", { class: "collection-poster", src: posterURL, alt: "" });
      poster.onerror = () => poster.remove();
      head.append(poster);
    }
    head.append(
      el("h1", {}, c.name),
      el("span", { class: "muted small" },
        [yearText(c), t("共 {0} 部", c.child_count || items.length)].filter(Boolean).join(" · ")));
    const body = items.length
      ? el("div", { class: "grid" }, ...items.map((it) => card(it, false)))
      : el("p", { class: "muted small", style: "padding: 0 28px" }, t("这个合集里还没有已入库的影片。"));
    lib.replaceChildren(head, body);
    window.scrollTo(0, 0);
    return;
  }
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

