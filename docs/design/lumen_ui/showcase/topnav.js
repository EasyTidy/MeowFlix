/* 顶部导航版交互：吸顶变实、视图切换、二级 tab、⌘K */

const q = (s, r = document) => r.querySelector(s);
const qa = (s, r = document) => [...r.querySelectorAll(s)];

const nav = q('#tnav');
const onScroll = () => {
  nav.classList.toggle('scrolled', window.scrollY > 40);
  if (window.scrollY > 40) document.querySelector('.has-menu')?.classList.remove('open');
};
window.addEventListener('scroll', onScroll, { passive: true });
onScroll();

/* 一级导航切换视图 */
qa('[data-view]').forEach(el => {
  el.addEventListener('click', e => {
    e.preventDefault();
    const target = el.dataset.view;
    qa('.tnav-links > a').forEach(a => a.classList.toggle('on', a === el));
    qa('.view').forEach(v => v.classList.toggle('is-hidden', v.id !== 'view-' + target));
    window.scrollTo({ top: 0, behavior: 'smooth' });
    onScroll();
  });
});

/* 二级 tab */
qa('#subnav a').forEach(a => a.addEventListener('click', e => {
  e.preventDefault();
  qa('#subnav a').forEach(x => x.classList.toggle('on', x === a));
}));

/* 分类面板：桌面靠 hover，触屏/无 hover 环境靠点击 */
const libItem = q('.has-menu');
const libTrigger = q('.tnav-trigger');
libTrigger?.addEventListener('click', e => {
  e.stopPropagation();
  libItem.classList.toggle('open');
});
document.addEventListener('click', e => {
  if (libItem && !libItem.contains(e.target)) libItem.classList.remove('open');
});

/* 明暗 */
const themeBtn = q('#tnTheme');
themeBtn?.addEventListener('click', () => {
  const light = document.body.classList.toggle('light');
  themeBtn.innerHTML = `<svg viewBox="0 0 24 24"><use href="#t-${light ? 'moon' : 'sun'}"/></svg>`;
});

/* 剧集选中 */
qa('.ep').forEach(ep => ep.addEventListener('click', () => {
  if (ep.classList.contains('on')) return;
  qa('.ep').forEach(e => e.classList.remove('on'));
  ep.classList.add('on');
}));

/* ⌘K / Ctrl+K */
const searchInput = q('#tnSearch');
document.addEventListener('keydown', e => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault();
    searchInput?.focus();
  }
  if (e.key === 'Escape') searchInput?.blur();
});

/* 轨道滚轮横滚 */
qa('.cards').forEach(row => {
  row.addEventListener('wheel', e => {
    if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
      row.scrollLeft += e.deltaY;
      e.preventDefault();
    }
  }, { passive: false });
});
