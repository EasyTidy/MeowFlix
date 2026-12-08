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
function applyLocalAppearance(mode) {
  // Apply the library's light/dark as a page-scoped scheme. It used to be
  // written to the global theme override, so the settings page turned dark
  // and ui.theme stopped mattering; and a stale "already applied" cache made
  // the home stay dark after the override was cleared.
  if (mode === "light" || mode === "dark") window.meowTheme?.setTemporary?.(mode);
  else window.meowTheme?.clearTemporary?.();
}
// releaseLocalTheme restores the configured/app theme when leaving the local
// library (settings, the Emby source).
function releaseLocalTheme() {
  if (source !== "local") window.meowTheme?.clearTemporary?.();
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

// Lazy background artwork: cards below the fold must not flood the browser's
// few connections, otherwise the detail page's poster/backdrop queue behind
// dozens of home images and stay blank for a long time.
let artObserver = null;
function lazyBg(node, url, name) {
  const apply = () => {
    bg(node, url);
    // A TMDB path may exist while the image itself is missing; show the name
    // instead of leaving an empty card.
    const probe = new Image();
    probe.onerror = () => {
      if (node.isConnected && !node.querySelector(".fallback")) {
        node.append(el("div", { class: "fallback" }, name));
      }
    };
    probe.src = url;
  };
  if (typeof IntersectionObserver !== "function") {
    apply();
    return node;
  }
  if (!artObserver) {
    artObserver = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        artObserver.unobserve(entry.target);
        entry.target._lazyApply?.();
        delete entry.target._lazyApply;
      }
    }, { rootMargin: "600px 0px" });
  }
  node._lazyApply = apply;
  artObserver.observe(node);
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
  // A double click fires two requests; for local playback that used to start
  // two players (one of which was then untracked).
  if (playLock) return;
  playLock = true;
  try {
    if (source === "local") {
      const body = { id: Number(itemId), from_start: !!fromStart };
      if (useChoice && playChoice.path) {
        body.path = playChoice.path;
        body.audio = playChoice.audio;
      }
      await api("POST", "api/local/play", body);
      toast(t("已在本机播放器中开始播放"));
      return;
    }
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
    lazyBg(art, url, it.name);
  } else {
    art.append(el("div", { class: "fallback" }, it.name));
  }
  if (it.played_percentage > 0 && !it.played) art.append(progressBar(it.played_percentage));
  if (it.type === "Series" && it.unplayed_count > 0) art.append(el("span", { class: "badge-corner" }, String(it.unplayed_count)));
  else if (it.played) art.append(el("span", { class: "badge-corner done" }, "✓"));
  if (!isCollection) art.append(playBadge());
  if (it.favorite) art.append(el("span", { class: "fav-mark", title: t("已收藏") }, "♥"));
  // Hover quick actions for the local library: favorite and mark played.
  if (source === "local" && !isCollection) {
    const favLabel = t(it.favorite ? "取消收藏" : "收藏");
    const favBtn = el("button", {
      type: "button", class: "card-action fav" + (it.favorite ? " on" : ""),
      title: favLabel, "aria-label": favLabel,
    }, "♥");
    favBtn.addEventListener("click", (ev) => {
      ev.preventDefault(); ev.stopPropagation();
      toggleFavorite(it);
    });
    const watchLabel = t(it.played ? "标记为未播放" : "标记为已播放");
    const watchBtn = el("button", {
      type: "button", class: "card-action watched" + (it.played ? " on" : ""),
      title: watchLabel, "aria-label": watchLabel,
    }, "✓");
    watchBtn.addEventListener("click", (ev) => {
      ev.preventDefault(); ev.stopPropagation();
      toggleWatched(it);
    });
    art.append(el("div", { class: "card-actions" }, favBtn, watchBtn));
  }
  // Hover menu for local movies/shows: favorite, identify, refresh, play.
  if (source === "local" && (it.type === "Movie" || it.type === "Series")) {
    const more = el("button", { type: "button", class: "card-more", title: t("更多操作"), "aria-label": t("更多操作") });
    more.innerHTML = '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="5" cy="12" r="1.7"/><circle cx="12" cy="12" r="1.7"/><circle cx="19" cy="12" r="1.7"/></svg>';
    more.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      const r = more.getBoundingClientRect();
      openCardMenu(r.right - 4, r.bottom + 4, it);
    });
    art.append(more);
  }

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
  const a = el("a", { class: "card-item" + (wide ? " wide" : ""), href, title: it.name,
    "data-id": String(it.id), "data-type": it.type || "" },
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
    const probe = new Image();
    probe.onerror = () => {
      if (art.isConnected && !art.querySelector(".fallback")) {
        art.append(el("div", { class: "fallback" }, it.name));
      }
    };
    probe.src = url;
  }
  const watchBtn = art.querySelector(".card-action.watched");
  if (watchBtn) {
    const label = t(it.played ? "标记为未播放" : "标记为已播放");
    watchBtn.classList.toggle("on", !!it.played);
    watchBtn.title = label;
    watchBtn.setAttribute("aria-label", label);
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
  const action = (label, icon, fn) => el("button", {
    type: "button", role: "menuitem",
    onclick: () => { closeCardMenu(); fn(); },
  }, el("span", {}, label), el("span", { class: "ico", "aria-hidden": "true" }, icon));
  const items = [
    action(t("播放"), "▶", () => play(it.id)),
    action(it.favorite ? t("取消收藏") : t("收藏"), "♥", () => toggleFavorite(it)),
    action(it.played ? t("标记为未播放") : t("标记为已播放"), "✓", () => toggleWatched(it)),
    action(t("识别…"), "⌕", () => openMatch(it)),
  ];
  if (it.tmdb_id) items.push(action(t("刷新元数据"), "↻", () => refreshLocalItem(it)));
  items.push(action(t("详情"), "ⓘ", () => { location.hash = `#/item/${encodeURIComponent(it.id)}`; }));
  const menu = el("div", { class: "context-menu", role: "menu" }, ...items);
  document.body.append(menu);
  const r = menu.getBoundingClientRect();
  menu.style.left = Math.max(8, Math.min(x, window.innerWidth - r.width - 8)) + "px";
  menu.style.top = Math.max(8, Math.min(y, window.innerHeight - r.height - 8)) + "px";
  cardMenu = menu;
}

async function toggleFavorite(it) {
  const favorite = !it.favorite;
  try {
    await api("POST", "api/local/favorite", { id: Number(it.id), favorite });
    it.favorite = favorite;
    // Collection cards share the TMDB-collection id space with item row ids;
    // matching the type as well stops the same-numbered collection card from
    // also getting the ♥.
    document.querySelectorAll(`.card-item[data-id="${it.id}"][data-type="${it.type}"] .art`).forEach((art) => {
      const mark = art.querySelector(".fav-mark");
      if (favorite && !mark) art.append(el("span", { class: "fav-mark", title: t("已收藏") }, "♥"));
      else if (!favorite && mark) mark.remove();
      const btn = art.querySelector(".card-action.fav");
      if (btn) {
        const label = t(favorite ? "取消收藏" : "收藏");
        btn.classList.toggle("on", favorite);
        btn.title = label;
        btn.setAttribute("aria-label", label);
      }
    });
    toast(t(favorite ? "已加入收藏" : "已取消收藏"));
  } catch (e) {
    toast(t("操作失败：") + e.message, true);
  }
}

// toggleWatched marks a movie/episode played (a series: all its episodes) or
// clears the progress again.
async function toggleWatched(it) {
  const watched = !it.played;
  try {
    await api("POST", "api/local/watched", { id: Number(it.id), watched });
    it.played = watched;
    if (watched) {
      it.position = 0;
      it.duration = 0;
      it.played_percentage = 0;
    }
    document.querySelectorAll(`.card-item[data-id="${it.id}"][data-type="${it.type}"]`).forEach((node) => {
      const art = node.querySelector(".art");
      if (!art) return;
      const btn = art.querySelector(".card-action.watched");
      if (btn) {
        const label = t(watched ? "标记为未播放" : "标记为已播放");
        btn.classList.toggle("on", watched);
        btn.title = label;
        btn.setAttribute("aria-label", label);
      }
      if (watched) {
        art.querySelector(".progress")?.remove();
        art.querySelectorAll(".badge-corner").forEach((b) => b.remove());
        if (!art.querySelector(".badge-corner.done")) art.append(el("span", { class: "badge-corner done" }, "✓"));
        // A finished episode no longer belongs in the wide "continue" shelf.
        if (node.classList.contains("wide")) node.remove();
      } else {
        art.querySelector(".badge-corner.done")?.remove();
      }
    });
    toast(t(watched ? "已标记为已播放" : "已标记为未播放"));
  } catch (e) {
    toast(t("操作失败：") + e.message, true);
  }
}

async function refreshLocalItem(it) {
  if (!it.tmdb_id) return;
  try {
    // Queued in the daemon: the bubble shows progress and the page refreshes
    // when it finishes, even if this window is closed meanwhile.
    await api("POST", "api/scrape/refresh", { id: Number(it.id) });
    toast(t("已转入后台识别"));
    window.meowWatchIdentify?.();
  } catch (e) {
    toast(t("刷新失败：") + e.message, true);
  }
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

