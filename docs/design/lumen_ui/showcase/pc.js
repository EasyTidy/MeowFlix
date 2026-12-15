/* PC 原型的最小交互：视图切换、明暗、搜索聚焦、剧集选中 */

const qs = (s, r = document) => r.querySelector(s);
const qsa = (s, r = document) => [...r.querySelectorAll(s)];

const titles = { home: '首页', detail: '影片详情' };

qsa('.rail-btn[data-view]').forEach(btn => {
  btn.addEventListener('click', () => {
    const target = btn.dataset.view;
    qsa('.rail-btn[data-view]').forEach(b => b.classList.toggle('on', b === btn));
    qsa('.view').forEach(v => v.classList.toggle('is-hidden', v.id !== 'view-' + target));
    qs('#topTitle').textContent = titles[target] || '';
    window.scrollTo({ top: 0, behavior: 'smooth' });
  });
});

/* 明暗：与展示页共用 body.light 的一套变量 */
const themeBtn = qs('#pcTheme');
themeBtn?.addEventListener('click', () => {
  const light = document.body.classList.toggle('light');
  themeBtn.innerHTML = `<svg viewBox="0 0 24 24"><use href="#p-${light ? 'moon' : 'sun'}"/></svg>`;
});

/* 剧集行选中 */
qsa('.ep').forEach(ep => {
  ep.addEventListener('click', () => {
    if (ep.classList.contains('on')) return;
    qsa('.ep').forEach(e => e.classList.remove('on'));
    ep.classList.add('on');
  });
});

/* 顶部搜索：⌘K 唤出 */
const searchInput = qs('.pc-search input');
document.addEventListener('keydown', e => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault();
    searchInput?.focus();
  }
  if (e.key === 'Escape') searchInput?.blur();
});

/* 横向轨道：滚轮横向滚动（触控板之外也顺手） */
qsa('.cards').forEach(row => {
  row.addEventListener('wheel', e => {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      row.scrollLeft += e.deltaY;
      e.preventDefault();
    }
  }, { passive: false });
});