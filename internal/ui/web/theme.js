"use strict";
// Applies the color theme before first paint (loaded synchronously in
// <head>), so a dark page never flashes white. ui.theme is one of four fixed
// schemes; the web page itself only distinguishes light/dark, so the scheme
// is mapped to that pair here. The header toggle saves an override in
// localStorage.
(function () {
  const KEY = "meowflix-theme";
  // Window title bar color of the Edge/Chrome app window; must equal
  // --header-bg in style.css so the title bar and header form one band.
  const TITLE_BAR = { light: "#ffffff", dark: "#18181d" };
  const media = window.matchMedia("(prefers-color-scheme: dark)");
  let configured = "auto";
  // temporary is a page-scoped scheme (the local library's ambient setting).
  // It is deliberately not persisted: the settings page must keep following
  // ui.theme, and saving the config arms the "returning home re-applies the
  // library look" path instead of a stale in-memory cache.
  let temporary = null;

  // Maps the four fixed ui.theme schemes (and the legacy values) to the web
  // page's two visual modes.
  function schemeColor(v) {
    if (v === "light" || v === "light_full" || v === "light_warm") return "light";
    if (v === "dark" || v === "dark_gold" || v === "dark_warm" || v === "oled") return "dark";
    return null;
  }
  function effective() {
    if (temporary === "light" || temporary === "dark") return temporary;
    const pref = localStorage.getItem(KEY) || configured;
    const picked = schemeColor(pref);
    if (picked) return picked;
    return media.matches ? "dark" : "light";
  }
  function apply() {
    const t = effective();
    document.documentElement.dataset.theme = t;
    let meta = document.querySelector('meta[name="theme-color"]');
    if (!meta) {
      meta = document.createElement("meta");
      meta.name = "theme-color";
      document.head.append(meta);
    }
    meta.content = TITLE_BAR[t];
    syncChrome();
  }
  // In MeowFlix's own window (WebView2), the native title bar is
  // recolored to match; window.meowChrome is injected by the host.
  let icon = "classic";
  let titleOverride = null; // {color, dark} while the page top is dark (e.g. hero)
  function syncChrome() {
    if (typeof window.meowChrome !== "function") return;
    const t = document.documentElement.dataset.theme || "light";
    const color = titleOverride ? titleOverride.color : TITLE_BAR[t];
    const dark = titleOverride ? titleOverride.dark : t === "dark";
    const bar = document.querySelector(".top");
    window.meowChrome({
      color, dark, title: document.title, icon,
      nav: document.body?.classList.contains("nav-side") ? "side" : "top",
      navWidth: Math.round(bar ? bar.getBoundingClientRect().width : 0),
    });
  }
  window.meowTheme = {
    // setConfigured is called with ui.theme from the status.
    setConfigured(t) {
      if (t && t !== configured) { configured = t; apply(); }
    },
    // set switches to an explicit light/dark and remembers it for this window.
    set(t) {
      if (t !== "light" && t !== "dark") return;
      temporary = null;
      localStorage.setItem(KEY, t);
      apply();
    },
    // setTemporary applies a page-scoped scheme without touching the stored
    // override (the library page's ambient look).
    setTemporary(t) {
      if (t !== "light" && t !== "dark") return;
      temporary = t;
      apply();
    },
    clearTemporary() {
      if (temporary === null) return;
      temporary = null;
      apply();
    },
    // toggle flips light/dark and remembers it in this browser.
    toggle() {
      temporary = null;
      const next = effective() === "dark" ? "light" : "dark";
      // Matching the configured/system choice needs no override.
      const base = schemeColor(configured) || (media.matches ? "dark" : "light");
      if (next === base) localStorage.removeItem(KEY); else localStorage.setItem(KEY, next);
      apply();
    },
    // clearOverride drops the toggle's choice (after saving ui.theme).
    clearOverride() { temporary = null; localStorage.removeItem(KEY); apply(); },
    // setIcon / titleChanged keep the native window icon and title in sync.
    setIcon(style) { if (style && style !== icon) { icon = style; syncChrome(); } },
    titleChanged: syncChrome,
    // setTitleBar overrides the native caption colour (null = follow theme).
    setTitleBar(color, dark) {
      titleOverride = color ? { color, dark: !!dark } : null;
      syncChrome();
    },
    // relogin asks the host window for a fresh login link (the daemon
    // restarted and the session is gone). Returns false outside the window.
    relogin() {
      if (typeof window.meowRelogin !== "function") return false;
      // Guard against a loop if the daemon keeps rejecting us.
      const n = Number(sessionStorage.getItem("meowflix-relogin") || 0);
      const last = Number(sessionStorage.getItem("meowflix-relogin-at") || 0);
      if (Date.now() - last < 30000 && n >= 2) return false;
      sessionStorage.setItem("meowflix-relogin", String(Date.now() - last < 30000 ? n + 1 : 1));
      sessionStorage.setItem("meowflix-relogin-at", String(Date.now()));
      window.meowRelogin(location.hash || "#/home");
      return true;
    },
    current: effective,
    // isAuto reports whether ui.theme has no fixed brightness (legacy "auto").
    isAuto() { return schemeColor(configured) === null; },
    // isOverridden reports an explicit choice from the header toggle.
    isOverridden() { return localStorage.getItem(KEY) !== null; },
  };
  // Auto-hiding scrollbars: show while scrolling the page (or a text box),
  // hide again shortly after the last scroll event.
  let hideTimer;
  function showScrollbars() {
    document.documentElement.classList.add("scrolling");
    clearTimeout(hideTimer);
    hideTimer = setTimeout(() => document.documentElement.classList.remove("scrolling"), 800);
  }
  document.addEventListener("scroll", (e) => {
    const el = e.target;
    if (el === document || el === document.documentElement || el === document.body ||
        (el && el.tagName === "TEXTAREA")) showScrollbars();
  }, { capture: true, passive: true });

  // Floating page scroll indicator: the native scrollbar is hidden so the
  // page fills the window edge to edge; this bar appears while scrolling and
  // can be dragged.
  function setupScrollIndicator() {
    const wrap = document.createElement("div");
    wrap.className = "scroll-indicator";
    const bar = document.createElement("i");
    wrap.append(bar);
    document.body.append(wrap);

    let hideTimer, dragging = false;
    const update = () => {
      const doc = document.documentElement;
      const max = doc.scrollHeight - window.innerHeight;
      if (max <= 1) { wrap.classList.remove("show"); return; }
      const h = Math.max(48, (window.innerHeight * window.innerHeight) / doc.scrollHeight);
      const top = (window.scrollY / max) * (window.innerHeight - h);
      bar.style.height = h + "px";
      bar.style.transform = `translateY(${top}px)`;
    };
    const show = () => {
      update();
      wrap.classList.add("show");
      if (!dragging) {
        clearTimeout(hideTimer);
        hideTimer = setTimeout(() => wrap.classList.remove("show"), 900);
      }
    };
    window.addEventListener("scroll", show, { passive: true });
    window.addEventListener("resize", show, { passive: true });

    wrap.addEventListener("pointerdown", (e) => {
      dragging = true;
      wrap.setPointerCapture(e.pointerId);
      e.preventDefault();
      const max = document.documentElement.scrollHeight - window.innerHeight;
      const startScroll = window.scrollY, startY = e.clientY;
      const h = bar.offsetHeight;
      const move = (ev) => {
        if (!dragging || max <= 0 || h <= 0) return;
        window.scrollTo(0, startScroll + ((ev.clientY - startY) / (window.innerHeight - h)) * max);
      };
      const up = () => {
        dragging = false;
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", up);
        show();
      };
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", up);
    });
    update();
  }
  if (document.body) setupScrollIndicator();
  else document.addEventListener("DOMContentLoaded", setupScrollIndicator);

  media.addEventListener("change", apply);
  apply();
  document.addEventListener("DOMContentLoaded", () => {
    syncChrome();
    // The "open from the program" page: in our own window, just log in again.
    if (document.body.dataset.locked !== undefined) window.meowTheme.relogin();
  });
})();
