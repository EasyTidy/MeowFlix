// Lumen 控件总览页 —— 直接 flutter run 就能看到所有控件。
// 结构刻意排得很直白：一屏一主题，方便对照 showcase/index.html。

import 'package:material_ui/material_ui.dart';

import 'theme/lumen_theme.dart';
import 'theme/lumen_tokens.dart';
import 'widgets/lumen_buttons.dart';
import 'widgets/lumen_dropdown.dart';
import 'widgets/lumen_fields.dart';
import 'widgets/lumen_misc.dart';
import 'widgets/lumen_play.dart';

void main() => runApp(const LumenDemoApp());

class LumenDemoApp extends StatefulWidget {
  const LumenDemoApp({super.key});

  @override
  State<LumenDemoApp> createState() => _LumenDemoAppState();
}

class _LumenDemoAppState extends State<LumenDemoApp> {
  ThemeMode _mode = ThemeMode.dark;

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Lumen · 流明',
      debugShowCheckedModeBanner: false,
      theme: LumenTheme.light(),
      darkTheme: LumenTheme.dark(),
      themeMode: _mode,
      home: Scaffold(
        body: SafeArea(
          child: ListView(
            padding: const EdgeInsets.fromLTRB(
                LumenSpace.page, LumenSpace.xxl, LumenSpace.page, LumenSpace.giant),
            children: [
              _Header(
                light: _mode == ThemeMode.light,
                onToggle: () => setState(() => _mode =
                    _mode == ThemeMode.dark ? ThemeMode.light : ThemeMode.dark),
              ),
              const _Section('按钮', '四种语义 · 三档尺寸'),
              const _ButtonsDemo(),
              const _Section('播放', '唯一允许发光的地方'),
              const _PlayDemo(),
              const _Section('下拉选择', '贴着输入框弹出'),
              const _DropdownDemo(),
              const _Section('输入框', '静默 → 聚焦 → 错误'),
              const _FieldDemo(),
              const _Section('搜索', '胶囊收起 · 点击展开'),
              const _SearchDemo(),
              const _Section('小件', '把海报墙缝起来'),
              const _MiscDemo(),
            ],
          ),
        ),
      ),
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({required this.light, required this.onToggle});
  final bool light;
  final VoidCallback onToggle;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            Container(
              width: 44,
              height: 44,
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(13),
                gradient: const RadialGradient(
                  center: Alignment(-0.35, -0.5),
                  colors: [Color(0xFFFFE0A8), LumenColors.accent, Color(0xFFB9862F)],
                  stops: [0, 0.58, 1],
                ),
                boxShadow: LumenShadow.accentGlow,
              ),
              child: const Icon(Icons.play_arrow_rounded,
                  color: LumenColors.onAccent, size: 26),
            ),
            const SizedBox(width: LumenSpace.md),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('Lumen · 流明',
                      style: LumenType.title.copyWith(color: p.textPrimary)),
                  Text('UI KIT FOR MOVIE APPS',
                      style: LumenType.caption.copyWith(
                          color: p.textTertiary, letterSpacing: 2.4)),
                ],
              ),
            ),
            LumenIconButton(
              icon: light ? Icons.dark_mode_outlined : Icons.light_mode_outlined,
              onTap: onToggle,
            ),
          ],
        ),
        const SizedBox(height: LumenSpace.md),
        Text('暗场为底，铜金只留给播放。',
            style: LumenType.body.copyWith(color: p.textSecondary)),
      ],
    );
  }
}

class _Section extends StatelessWidget {
  const _Section(this.title, this.sub);
  final String title;
  final String sub;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Padding(
      padding: const EdgeInsets.only(top: LumenSpace.xxxl, bottom: LumenSpace.md),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.baseline,
        textBaseline: TextBaseline.alphabetic,
        children: [
          Text(title, style: LumenType.headline.copyWith(color: p.textPrimary)),
          const SizedBox(width: LumenSpace.sm),
          Expanded(
            child: Text(sub,
                style: LumenType.caption.copyWith(color: p.textTertiary)),
          ),
        ],
      ),
    );
  }
}

class _Panel extends StatelessWidget {
  const _Panel({required this.child, this.title, this.tag});
  final Widget child;
  final String? title;
  final String? tag;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      width: double.infinity,
      margin: const EdgeInsets.only(bottom: LumenSpace.md),
      padding: const EdgeInsets.all(LumenSpace.lg),
      decoration: BoxDecoration(
        color: p.surface,
        borderRadius: LumenRadius.rLg,
        border: Border.all(color: p.hairline),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (title != null) ...[
            Row(
              children: [
                Text(title!,
                    style: LumenType.label.copyWith(color: p.textSecondary)),
                const Spacer(),
                if (tag != null)
                  Text(tag!,
                      style: LumenType.caption.copyWith(color: p.textTertiary)),
              ],
            ),
            const SizedBox(height: LumenSpace.md),
          ],
          child,
        ],
      ),
    );
  }
}

class _ButtonsDemo extends StatelessWidget {
  const _ButtonsDemo();

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        _Panel(
          title: '主 / 次 / 文字 / 危险',
          tag: 'LumenButton',
          child: Wrap(
            spacing: LumenSpace.md,
            runSpacing: LumenSpace.md,
            children: [
              LumenButton(
                  label: '立即播放',
                  icon: Icons.play_arrow_rounded,
                  onTap: () {}),
              LumenButton(
                  label: '加入片单',
                  icon: Icons.add_rounded,
                  variant: LumenButtonVariant.secondary,
                  onTap: () {}),
              LumenButton(
                  label: '全部剧集',
                  variant: LumenButtonVariant.ghost,
                  onTap: () {}),
              LumenButton(
                  label: '从片单移除',
                  variant: LumenButtonVariant.danger,
                  onTap: () {}),
              const LumenButton(
                  label: '暂不可用', variant: LumenButtonVariant.primary),
              LumenButton(
                  label: '连接中',
                  loading: true,
                  expand: false,
                  onTap: () {}),
            ],
          ),
        ),
        _Panel(
          title: '三档尺寸 · 图标按钮',
          tag: 'lg / md / sm',
          child: Row(
            children: [
              LumenButton(label: '48', onTap: () {}),
              const SizedBox(width: LumenSpace.sm),
              LumenButton(
                  label: '38', size: LumenButtonSize.md, onTap: () {}),
              const SizedBox(width: LumenSpace.sm),
              LumenButton(
                  label: '32', size: LumenButtonSize.sm, onTap: () {}),
              const Spacer(),
              LumenIconButton(icon: Icons.bookmark_border_rounded, onTap: () {}),
              LumenIconButton(
                  icon: Icons.bookmark_rounded, active: true, onTap: () {}),
            ],
          ),
        ),
        _Panel(title: '分段控件', tag: 'LumenSegmented', child: const _SegDemo()),
      ],
    );
  }
}

class _SegDemo extends StatefulWidget {
  const _SegDemo();
  @override
  State<_SegDemo> createState() => _SegDemoState();
}

class _SegDemoState extends State<_SegDemo> {
  int i = 0;
  @override
  Widget build(BuildContext context) {
    return Align(
      alignment: Alignment.centerLeft,
      child: LumenSegmented(
        items: const ['简介', '剧集', '演员', '相似'],
        index: i,
        onChanged: (v) => setState(() => i = v),
      ),
    );
  }
}

class _PlayDemo extends StatefulWidget {
  const _PlayDemo();
  @override
  State<_PlayDemo> createState() => _PlayDemoState();
}

class _PlayDemoState extends State<_PlayDemo> {
  bool playing = false;
  double progress = 0.28;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return _Panel(
      title: 'Hero 播放键 · 继续观看',
      tag: 'HeroPlayButton',
      child: Column(
        children: [
          Row(
            children: [
              HeroPlayButton(
                playing: playing,
                progress: progress,
                onTap: () => setState(() {
                  playing = !playing;
                  progress = progress >= 0.99 ? 0 : (progress + 0.12).clamp(0, 1);
                }),
              ),
              const SizedBox(width: LumenSpace.xl),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('沙丘 第二部',
                        style: LumenType.headline.copyWith(color: p.textPrimary)),
                    const SizedBox(height: 4),
                    Text('观看到 ${(progress * 100).round()}%',
                        style: LumenType.caption.copyWith(color: p.textTertiary)),
                    const SizedBox(height: LumenSpace.md),
                    LumenProgressBar(value: progress, buffered: 0.62, showKnob: true),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: LumenSpace.xl),
          SizedBox(
            height: 150,
            child: ListView(
              scrollDirection: Axis.horizontal,
              children: const [
                ContinueWatchingCard(
                    title: '星际穿越', subtitle: '剩余 1h 42m', progress: 0.62),
                SizedBox(width: LumenSpace.md),
                ContinueWatchingCard(
                    title: '繁花 · 第 12 集', subtitle: '剩余 38m', progress: 0.24),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _DropdownDemo extends StatefulWidget {
  const _DropdownDemo();
  @override
  State<_DropdownDemo> createState() => _DropdownDemoState();
}

class _DropdownDemoState extends State<_DropdownDemo> {
  String quality = '4K HDR';

  @override
  Widget build(BuildContext context) {
    return _Panel(
      title: '画质 · 带分组与禁用项',
      tag: 'LumenSelect<String>',
      child: LumenSelect<String>(
        label: '画质',
        value: quality,
        leadingIcon: Icons.movie_outlined,
        onChanged: (v) => setState(() => quality = v ?? quality),
        items: const [
          LumenSelectItem(value: '自动', label: '自动（推荐）', hint: '1080p', group: '本机'),
          LumenSelectItem(value: '1080p', label: '1080p', hint: '6.2 Mbps'),
          LumenSelectItem(value: '4K HDR', label: '4K HDR', hint: '杜比视界'),
          LumenSelectItem(value: '720p', label: '720p', hint: '省流', group: '网络'),
          LumenSelectItem(
              value: '原盘',
              label: '原盘 60 Mbps',
              hint: '需会员',
              icon: Icons.lock_outline_rounded,
              enabled: false),
        ],
      ),
    );
  }
}

class _FieldDemo extends StatefulWidget {
  const _FieldDemo();
  @override
  State<_FieldDemo> createState() => _FieldDemoState();
}

class _FieldDemoState extends State<_FieldDemo> {
  bool obscure = true;

  @override
  Widget build(BuildContext context) {
    return _Panel(
      title: '输入框三种状态',
      tag: 'LumenTextField',
      child: Column(
        children: [
          const LumenTextField(
            label: '邮箱',
            hint: 'name@example.com',
            leadingIcon: Icons.person_outline_rounded,
            helperText: '用于同步片单与观看进度',
          ),
          const SizedBox(height: LumenSpace.lg),
          LumenTextField(
            label: '密码',
            hint: '至少 8 位',
            obscure: obscure,
            leadingIcon: Icons.lock_outline_rounded,
            trailing: IconButton(
              icon: Icon(obscure
                  ? Icons.visibility_off_outlined
                  : Icons.visibility_outlined),
              onPressed: () => setState(() => obscure = !obscure),
            ),
          ),
          const SizedBox(height: LumenSpace.lg),
          const LumenTextField(
            label: '邀请码',
            hint: 'LUMEN-XXXX',
            errorText: '邀请码无效，请检查是否输错一位',
          ),
        ],
      ),
    );
  }
}

class _SearchDemo extends StatefulWidget {
  const _SearchDemo();
  @override
  State<_SearchDemo> createState() => _SearchDemoState();
}

class _SearchDemoState extends State<_SearchDemo> {
  final _c = TextEditingController();

  static const _all = [
    LumenSearchResult(title: '沙丘 第二部', meta: '2024 · 电影 · 科幻', badge: '4K'),
    LumenSearchResult(title: '沙丘', meta: '2021 · 电影 · 科幻'),
    LumenSearchResult(title: '奥本海默', meta: '2023 · 电影 · 传记', badge: 'IMAX'),
  ];

  @override
  Widget build(BuildContext context) {
    final q = _c.text.trim();
    final hits = q.isEmpty
        ? <LumenSearchResult>[]
        : _all.where((r) => r.title.contains(q)).toList();
    return _Panel(
      title: '搜索框 + 浮层',
      tag: 'LumenSearchField',
      child: Column(
        children: [
          LumenSearchField(controller: _c, onChanged: (_) => setState(() {})),
          const SizedBox(height: LumenSpace.md),
          LumenSearchOverlay(results: hits),
        ],
      ),
    );
  }
}

class _MiscDemo extends StatelessWidget {
  const _MiscDemo();

  @override
  Widget build(BuildContext context) {
    return _Panel(
      title: '角标 · 评分 · 海报卡',
      tag: 'LumenBadge / Rating / PosterCard',
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Wrap(
            spacing: LumenSpace.sm,
            children: [
              LumenBadge('4K'),
              LumenBadge('HDR'),
              LumenBadge('新', tone: LumenBadgeTone.gold),
              LumenBadge('会员', tone: LumenBadgeTone.solid),
            ],
          ),
          const SizedBox(height: LumenSpace.md),
          const LumenRating(score: 8.7),
          const SizedBox(height: LumenSpace.lg),
          SizedBox(
            height: 220,
            child: ListView(
              scrollDirection: Axis.horizontal,
              children: const [
                LumenPosterCard(
                    title: '沙丘 第二部',
                    meta: '2024 · 科幻',
                    badges: ['4K', 'HDR'],
                    progress: 0.64),
                SizedBox(width: LumenSpace.md),
                LumenPosterCard(title: '夜行者', meta: '2025 · 悬疑'),
                SizedBox(width: LumenSpace.md),
                LumenPosterCard(title: '奥本海默', meta: '2023 · 传记', badges: ['IMAX']),
              ],
            ),
          ),
        ],
      ),
    );
  }
}