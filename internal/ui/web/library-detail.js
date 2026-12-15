"use strict";
// Movie/series/episode detail pages and media options.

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

// chapterClock is the H:MM:SS form used by the chapter cards.
function chapterClock(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
  const p = (n) => String(n).padStart(2, "0");
  return `${p(h)}:${p(m)}:${p(s)}`;
}

// chapterSection renders a movie's chapter marks as a horizontal card strip
// (title and time below a soft placeholder tile).
function chapterSection(chapters) {
  const cards = chapters.map((c, i) => {
    const art = el("div", { class: "chapter-art" });
    art.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M3 5.5c2.6-1 5.1-1 9 .7 3.9-1.7 6.4-1.7 9-.7v13c-2.6-1-5.1-1-9 .7-3.9-1.7-6.4-1.7-9-.7z"/><path d="M12 6.2v13"/><path d="M6.2 9.2c1.2-.3 2.4-.3 3.6.1M6.2 12.2c1.2-.3 2.4-.3 3.6.1M14.2 9.3c1.2-.4 2.4-.4 3.6-.1M14.2 12.3c1.2-.4 2.4-.4 3.6-.1"/></svg>';
    return el("div", { class: "chapter-card" },
      art,
      el("div", { class: "chapter-name" }, c.title || t("章节 {0}", i + 1)),
      el("div", { class: "chapter-time" }, chapterClock(c.start)));
  });
  return el("section", { class: "row chapters-row" },
    el("h2", {}, t("章节")), strip(...cards));
}

// genreChips renders the "风格" pills. Local items link to the genre grid;
// media-server items are labels only (that grid is a local-library view).
function genreChips(genres, clickable) {
  const box = el("div", { class: "style-chips" });
  for (const g of genres || []) {
    if (!g) continue;
    box.append(clickable
      ? el("a", { class: "style-chip", href: `#/genre/${encodeURIComponent(g)}` }, g)
      : el("span", { class: "style-chip" }, g));
  }
  return box;
}

// attachMediaOptions adds the 版本 / 音频 selectors to the detail hero. The
// list is probed with ffprobe; when it is unavailable the row simply stays
// hidden, and playing falls back to the player's own defaults.
async function attachMediaOptions(heroNode, itemId, chaptersSlot) {
  const body = heroNode.querySelector(".hero-copy");
  if (!body) return;
  // The slot stays in the DOM: ".chapters-slot:empty" hides it, and switching
  // a movie's file version can add or remove chapters later.
  const applyChapters = (list) => {
    if (!chaptersSlot) return;
    const chapters = list || [];
    if (chapters.length) chaptersSlot.replaceChildren(chapterSection(chapters));
    else chaptersSlot.replaceChildren();
  };
  let data;
  try { data = await api("GET", "api/local/media/" + encodeURIComponent(itemId)); } catch {
    applyChapters([]);
    return;
  }
  applyChapters(data?.chapters);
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
        applyChapters(next.chapters);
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
  document.body.classList.toggle("no-top-fade", localNoTopFade);
  document.body.classList.add("detail-art");
  document.body.classList.toggle("detail-light", localAppearance === "light");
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
  // Movie chapters sit above the cast; the probe fills this slot async.
  let chaptersSlot = null;
  if (it.type === "Movie") {
    chaptersSlot = el("div", { class: "chapters-slot" });
    nodes.push(chaptersSlot);
  }
  attachMediaOptions(heroNode, it.id, chaptersSlot);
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
      if (p.profile_url) lazyBg(art, p.profile_url, p.name);
      else art.append(el("div", { class: "fallback" }, p.name.slice(0, 1)));
      return el("div", { class: "card-item" }, art,
        el("div", { class: "title" }, p.name),
        el("div", { class: "sub" }, roleLabel(p.role) || " "));
    });
    nodes.push(el("section", { class: "row people" }, el("h2", {}, t("演职人员")), strip(...cards)));
  }
  const genres = it.genres || [];
  if (genres.length) {
    nodes.push(el("section", { class: "row style-row" }, el("h2", {}, t("风格")), genreChips(genres, true)));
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
  // This is the Emby source; the local-library appearance must not leak in.
  document.body.classList.remove("local-home", "local-home-light", "detail-light", "no-top-fade");
  document.body.classList.add("detail-art");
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
      if (p.has_image) lazyBg(art, img({ item_id: p.id, kind: "Primary" }, 200, 200), p.name);
      else art.append(el("div", { class: "fallback" }, p.name.slice(0, 1)));
      return el("div", { class: "card-item" }, art, el("div", { class: "title" }, p.name), el("div", { class: "sub" }, p.role || " "));
    });
    nodes.push(el("section", { class: "row people" }, el("h2", {}, t("演职人员")), strip(...cards)));
  }
  const genres = it.genres || [];
  if (genres.length) {
    nodes.push(el("section", { class: "row style-row" }, el("h2", {}, t("风格")), genreChips(genres, false)));
  }
  if (it.studios?.length) nodes.push(el("p", { class: "lib-pad muted small" }, t("出品：") + it.studios.join(" / ")));
  lib.replaceChildren(...nodes);
  window.scrollTo(0, 0);
}

function episodeRow(ep) {
  const art = el("div", { class: "art" });
  lazyBg(art, ep.primary_url || img(ep.primary, 440), ep.name);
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

