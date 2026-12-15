"use strict";
// Router, source switching, navigation, window integration and startup.

// ---- now playing --------------------------------------------------------------

let lastSkipActive = "";

function renderNow(np) {
  const bar = $("#nowbar");
  bar.hidden = !np;
  if (!np) return;
  $("#now-title").textContent = np.title || "";
  const queue = np.queue_len > 1 ? t("第 {0}/{1} 项 · ", np.queue_index + 1, np.queue_len) : "";
  $("#now-time").textContent = queue + (np.duration ? `${fmtClock(np.position)} / ${fmtClock(np.duration)}` : (np.player || ""));
  $("#now-fill").style.width = np.duration ? Math.min(100, np.position / np.duration * 100) + "%" : "0";
  const skipBtn = $("#now-skip");
  const active = np.skip?.active || "";
  lastSkipActive = active;
  if (skipBtn) {
    skipBtn.hidden = !active;
    if (active) skipBtn.textContent = t(active === "intro" ? "跳过片头" : "跳过片尾");
  }
}

$("#now-skip")?.addEventListener("click", async () => {
  if (!lastSkipActive) return;
  try {
    await api("POST", "api/local/skip", { kind: lastSkipActive });
  } catch (e) {
    toast(e.message, true);
  }
});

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

let routeSeq = 0;

async function route() {
  // Each navigation gets a number. A slow view checks it after its awaits;
  // without this a late home page could overwrite the movies page the user
  // opened meanwhile (the URL stayed #/movies but the content was the home).
  const seq = ++routeSeq;
  // A previous grid's sentinel / lazy cards may still be observed after their
  // DOM is gone.
  if (listObserver) { listObserver.disconnect(); listObserver = null; }
  if (artObserver) { artObserver.disconnect(); artObserver = null; }
  currentGridRefresh = null;
  closeCardMenu();
  const hash = location.hash.slice(1) || "/home";
  const [path, query] = hash.split("?");
  const params = new URLSearchParams(query || "");
  const parts = path.split("/").filter(Boolean);
  const name = parts[0] || "home";
  // Non-home library pages inherit the home's light/dark appearance; every
  // other page (settings, the Emby source) follows ui.theme.
  const localPage = source === "local" && (name === "home" || LOCAL_THEME_ROUTES.has(name));
  if (!localPage) window.meowTheme?.clearTemporary?.();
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
  if (seq !== routeSeq) {
    // This view finished after a newer navigation started; its DOM writes are
    // stale. Re-render the current route so they do not win.
    route();
    return;
  }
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
    const before = source;
    source = s.local && s.local_items > 0 ? "local" : "emby";
    sourceChosen = true;
    renderSourceButtons();
    // The first status can arrive after the 4-second fallback already drew
    // the page for the wrong source; redraw instead of leaving it wrong.
    if (!firstRoute && source !== before) route();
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
