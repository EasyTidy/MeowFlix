/* Lumen 展示页交互 —— 只是让控件"能点"，不是在复刻 Flutter 引擎 */

const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

/* ── 色板 ───────────────────────────── */
const swatches = [
  ['canvas', '幕布黑', '#08090C'],
  ['surface', '面板', '#101218'],
  ['raised', '控件底', '#171A22'],
  ['overlay', '弹层', '#1F232C'],
  ['accent', '铜金', '#E8B45F'],
  ['danger', '危险', '#F2555A'],
  ['info', '信息', '#6E9CF6'],
  ['success', '成功', '#4FC49A'],
];
$('#swatches').innerHTML = swatches.map(([k, n, hex]) => `
  <div class="swatch">
    <div class="chip" style="background:${hex}"></div>
    <div class="meta"><b>${n}</b><span>${k} · ${hex}</span></div>
  </div>`).join('');

/* ── 间距 ───────────────────────────── */
const sp = [4, 8, 12, 16, 20, 24, 32, 40];
$('#spacing').innerHTML = sp.map(v => `
  <div style="display:flex;align-items:center;gap:10px">
    <span class="mono" style="width:26px;text-align:right">${v}</span>
    <span style="height:8px;width:${v * 3.2}px;border-radius:2px;background:var(--accent);opacity:${0.35 + v / 70}"></span>
  </div>`).join('');

/* ── 明暗 ───────────────────────────── */
const body = document.body;
const icon = $('#themeIcon');
$('#themeToggle').addEventListener('click', () => {
  const light = body.classList.toggle('light');
  icon.innerHTML = `<use href="#i-${light ? 'moon' : 'sun'}"/>`;
  $('#themeLabel').textContent = light ? '暗场' : '日间';
});

/* ── 分段控件 ───────────────────────── */
$$('.seg').forEach(seg => {
  const btns = $$('button', seg);
  const pill = $('.pill', seg);
  const move = b => {
    pill.style.width = b.offsetWidth + 'px';
    pill.style.transform = `translateX(${b.offsetLeft - 3}px)`;
  };
  btns.forEach(b => b.addEventListener('click', () => {
    btns.forEach(x => x.classList.remove('on'));
    b.classList.add('on');
    move(b);
  }));
  requestAnimationFrame(() => move($('button.on', seg)));
  window.addEventListener('resize', () => move($('button.on', seg)));
});

/* ── Hero 播放键 ───────────────────── */
$$('.hero-play').forEach(btn => {
  const ring = $('.prog', btn);
  const face = $('.face svg', btn);
  let p = btn.id === 'hp2' ? 0 : 0;
  let timer = null;
  const C = 221.8; // 2πr, r = 35.3
  const paint = () => {
    if (ring) ring.style.strokeDashoffset = (C * (1 - p)).toFixed(1);
    if (btn.id === 'hp1') {
      $('#hp1pct').textContent = Math.round(p * 100) + '%';
      $('#hp1bar').style.width = (p * 100) + '%';
    }
  };
  btn.addEventListener('click', () => {
    const playing = btn.classList.toggle('playing');
    face.innerHTML = `<use href="#i-${playing ? 'pause' : 'play'}"/>`;
    clearInterval(timer);
    if (playing) {
      timer = setInterval(() => {
        p = Math.min(1, p + 0.007);
        paint();
        if (p >= 1) { clearInterval(timer); }
      }, 60);
    }
  });
});

/* ── 播放条拖动 ─────────────────────── */
const track = $('#track');
if (track) {
  const setP = e => {
    const r = track.getBoundingClientRect();
    const x = Math.min(Math.max((e.clientX - r.left) / r.width, 0), 1);
    $('#trackDone').style.width = (x * 100) + '%';
    $('#trackKnob').style.left = (x * 100) + '%';
  };
  let down = false;
  track.addEventListener('pointerdown', e => { down = true; setP(e); });
  window.addEventListener('pointermove', e => { if (down) setP(e); });
  window.addEventListener('pointerup', () => { down = false; });
}

/* ── 下拉 ───────────────────────────── */
$$('.dd').forEach(dd => {
  const control = $('.control', dd);
  const val = $('.val', dd);
  const menu = $('.menu', dd);

  control.addEventListener('click', e => {
    e.stopPropagation();
    const open = dd.classList.contains('open');
    $$('.dd').forEach(d => d.classList.remove('open'));
    if (!open) dd.classList.add('open');
  });

  $$('.it', menu).forEach(it => it.addEventListener('click', e => {
    e.stopPropagation();
    if (it.classList.contains('dis')) return;
    $$('.it', menu).forEach(x => x.classList.remove('sel'));
    it.classList.add('sel');
    val.textContent = it.dataset.v;
    val.classList.remove('ph');
    const hint = $('.hint', dd);
    if (hint) hint.textContent = it.dataset.note || '';
    dd.classList.remove('open');
  }));
});
document.addEventListener('click', () => $$('.dd').forEach(d => d.classList.remove('open')));

/* ── 开关 ───────────────────────────── */
$$('[data-switch]').forEach(s => s.addEventListener('click', () => s.classList.toggle('on')));

/* ── 加载按钮 ───────────────────────── */
const loadBtn = $('#loadBtn');
if (loadBtn) {
  loadBtn.classList.remove('is-disabled');
  loadBtn.addEventListener('click', () => {
    loadBtn.classList.toggle('loading');
    const spin = loadBtn.querySelector('.spin');
    if (!spin) {
      loadBtn.insertAdjacentHTML('afterbegin', '<span class="spin"></span>');
      loadBtn.querySelector('.lbl').textContent = '正在连接…';
    } else {
      spin.remove();
      loadBtn.querySelector('.lbl').textContent = '连接电视';
    }
  });
}

/* ── 搜索 ───────────────────────────── */
const films = [
  ['沙丘 第二部', '2024 · 电影 · 科幻', '4K'],
  ['沙丘', '2021 · 电影 · 科幻', ''],
  ['奥本海默', '2023 · 电影 · 传记', 'IMAX'],
  ['奥丽芙·基特里奇', '2014 · 剧集 · 剧情', ''],
  ['红色天空', '2023 · 电影 · 剧情', ''],
  ['今敏：造梦机器', '2024 · 纪录片 · 传记', '4K'],
  ['海边的曼彻斯特', '2016 · 电影 · 剧情', ''],
];

const wrap = $('#searchWrap');
const input = $('#searchInput');
const field = $('#searchField');
const panel = $('#searchPanel');
const emptyBox = $('#searchEmpty');
const resultBox = $('#searchResults');

const openSearch = () => { wrap.classList.add('open'); field.classList.add('focus'); $('#searchKbd').style.display = 'none'; };
const closeSearch = () => { wrap.classList.remove('open'); field.classList.remove('focus'); $('#searchKbd').style.display = ''; };

input.addEventListener('focus', openSearch);
input.addEventListener('click', openSearch);
field.addEventListener('click', openSearch);
input.addEventListener('input', () => {
  openSearch();
  const q = input.value.trim();
  if (!q) { emptyBox.style.display = ''; resultBox.style.display = 'none'; return; }
  const hit = films.filter(f => f[0].includes(q) || f[1].includes(q));
  emptyBox.style.display = 'none';
  resultBox.style.display = '';
  resultBox.innerHTML = hit.length
    ? `<div class="sp-h"><span>结果 ${hit.length}</span></div>` + hit.map(f => `
      <div class="result">
        <div class="po"><svg viewBox="0 0 24 24"><use href="#i-movie"/></svg></div>
        <div class="tt"><b>${f[0]}</b><span>${f[1]}</span></div>
        ${f[2] ? `<span class="bdg">${f[2]}</span>` : ''}
      </div>`).join('')
    : `<div class="sp-h"><span>没有找到「${q}」</span></div>
       <div style="padding:18px 16px;font-size:12px;color:var(--t3)">试试片名、演员名，或直接说一句话。</div>`;
});
document.addEventListener('click', e => { if (!wrap.contains(e.target)) closeSearch(); });
document.addEventListener('keydown', e => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); input.focus(); }
  if (e.key === 'Escape') { closeSearch(); input.blur(); }
});
$('#clearRecent').addEventListener('click', e => {
  e.stopPropagation();
  $('#recentChips').innerHTML = '<span style="font-size:12px;color:var(--t3);padding:2px 0">还没有搜索记录</span>';
});
$$('#recentChips .chip-btn, .chips .chip-btn.gold').forEach(b =>
  b.addEventListener('click', () => { input.value = b.textContent.trim(); input.dispatchEvent(new Event('input')); }));

/* ── 滚动高亮导航 ───────────────────── */
const links = $$('.nav a');
const sections = links.map(a => $(a.getAttribute('href')));
const spy = () => {
  const y = window.scrollY + 120;
  let idx = 0;
  sections.forEach((s, i) => { if (s && s.offsetTop <= y) idx = i; });
  links.forEach((a, i) => a.classList.toggle('on', i === idx));
};
window.addEventListener('scroll', spy, { passive: true });
spy();