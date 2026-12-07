"use strict";
// Movie/TV grids, infinite scroll and search views.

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

