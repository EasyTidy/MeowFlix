import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

/// Navigation settings: where the bar sits, which entries the side rail shows
/// in which order, and what else the rail carries (search field, genre
/// shortcuts). The whole tab owns the `nav` section, so it never collides with
/// the general tab (`ui`) or the library tab (`library`) on save.
class NavSettingsPage extends SettingsTab {
  const NavSettingsPage({super.key});

  @override
  ConsumerState<NavSettingsPage> createState() => _NavState();
}

/// The entries `nav.items` may hold, in their default order. Home and Settings
/// are pinned to the ends and never listed.
const _paths = ['/recent', '/movies', '/tv', '/collections'];

/// The most genre shortcuts the rail can show without scrolling past its
/// comfortable height. The web sidebar allows 10; the Flutter rail is 42px a
/// row plus the section caption, so 8 is its limit.
const _maxGenres = 8;

/// Where the genre picker opens, and how much room its list may use. The
/// picker is the last field on the page, so a fixed downward anchor is
/// clipped by the window edge on shorter screens.
({bool above, double maxListHeight}) pickerPlacement({
  required double triggerTop,
  required double triggerBottom,
  required double viewportHeight,
}) {
  const gap = 6.0;
  const filterHeight = 60.0; // filter field plus its padding and border
  final below = viewportHeight - triggerBottom - gap;
  final above = triggerTop - gap;
  final openAbove = below < filterHeight + 120 && above > below;
  final room = openAbove ? above : below;
  return (
    above: openAbove,
    maxListHeight: (room - filterHeight).clamp(80.0, 260.0),
  );
}

String _pathLabelKey(String path) => switch (path) {
      '/recent' => 'nav.recent',
      '/movies' => 'nav.movies',
      '/tv' => 'nav.tv',
      '/collections' => 'nav.collections',
      _ => 'nav.home',
    };

class _NavState extends SettingsTabState<NavSettingsPage> {
  @override
  List<String> get sectionNames => const ['nav'];

  /// The working copy of `nav.items`, seeded once from the draft (or the
  /// daemon's effective order when the key is absent).
  List<Map<String, dynamic>>? _items;

  List<Map<String, dynamic>> _readItems(SettingsDraft draft) {
    final raw = draft.section('nav')['items'];
    if (raw is List && raw.isNotEmpty) {
      final out = [
        for (final e in raw.whereType<Map>()) Map<String, dynamic>.from(e),
      ];
      if (out.isNotEmpty) return out;
    }
    final status = ref.read(statusProvider);
    final entries = status?.railEntries;
    if (entries != null && entries.isNotEmpty) {
      return [
        for (final e in entries) {'path': e.path, 'on': e.on},
      ];
    }
    return [
      for (final path in _paths) {'path': path, 'on': true},
    ];
  }

  void _commit(SettingsDraft draft) {
    draft.set('nav', 'items', _items);
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final status = ref.watch(statusProvider);
    // Capabilities need a session; without one (tests, previews) treat the
    // local library as the source so the form stays usable.
    final caps = status == null ? null : ref.watch(sourceCapsProvider);
    final items = _items ??= _readItems(draft);
    final genres = draft.getList('nav', 'genres');
    final counts = ref.watch(localGenreCountsProvider).asData?.value ?? const [];
    final searchOn = draft.get('nav', 'search', true);

    void update(VoidCallback change) {
      setState(() {
        change();
        _commit(draft);
      });
    }

    final rows = <Widget>[];
    // Home is always first and cannot be moved or turned off.
    rows.add(
      SettingsRow(
        leading: const Icon(Icons.lock_outline, size: 16),
        label: i18n.t('nav.home'),
        helper: i18n.t('settings.navFixed'),
        child: const Icon(Icons.home_outlined, size: 18),
      ),
    );
    for (var i = 0; i < items.length; i++) {
      final item = items[i];
      final path = item['path'] as String? ?? '';
      final on = item['on'] != false;
      final supported = path != '/collections' || (caps?.collections ?? true);
      rows.add(
        SettingsRow(
          leading: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(
                Icons.drag_indicator,
                size: 16,
                color: LumenPalette.of(context).textTertiary,
              ),
              _ArrowButton(
                icon: Icons.keyboard_arrow_up,
                tooltip: i18n.t('settings.shelf.moveUp'),
                enabled: i > 0,
                onTap: () => update(() {
                  final moved = items.removeAt(i);
                  items.insert(i - 1, moved);
                }),
              ),
              _ArrowButton(
                icon: Icons.keyboard_arrow_down,
                tooltip: i18n.t('settings.shelf.moveDown'),
                enabled: i < items.length - 1,
                onTap: () => update(() {
                  final moved = items.removeAt(i);
                  items.insert(i + 1, moved);
                }),
              ),
            ],
          ),
          label: i18n.t(_pathLabelKey(path)),
          helper: supported ? null : i18n.t('settings.navUnsupported'),
          child: supported
              ? LumenSwitch(
                  value: on,
                  onChanged: (v) => update(() => item['on'] = v),
                )
              : Icon(
                  Icons.block,
                  size: 18,
                  color: LumenPalette.of(context).textTertiary,
                ),
        ),
      );
    }
    // The search entry follows the search-field switch, so it is shown for
    // context only: lock icon, no switch.
    rows.add(
      SettingsRow(
        leading: const Icon(Icons.lock_outline, size: 16),
        label: i18n.t('nav.search'),
        helper: searchOn
            ? i18n.t('settings.navSearchProvided')
            : i18n.t('settings.navSearchEntry'),
        child: Icon(Icons.search, size: 18),
      ),
    );

    return [
      SettingsSection(title: i18n.t('settings.navLayout'), children: [
        SettingsField(
          label: i18n.t('settings.nav'),
          helper: i18n.t('settings.navHint'),
          child: _Choice<String>(
            value: draft.get('nav', 'position', status?.nav ?? 'top'),
            onChanged: (v) => setState(() => draft.set('nav', 'position', v)),
            options: [
              _ChoiceOption(
                value: 'top',
                label: i18n.t('settings.navTop'),
                glyph: _LayoutGlyph(top: true),
              ),
              _ChoiceOption(
                value: 'side',
                label: i18n.t('settings.navSide'),
                glyph: _LayoutGlyph(top: false),
              ),
            ],
          ),
        ),
        SettingsField(
          label: i18n.t('settings.navStart'),
          helper: i18n.t('settings.navStartHint'),
          child: _Choice<String>(
            value: draft.get('nav', 'start', 'expanded'),
            onChanged: (v) => setState(() => draft.set('nav', 'start', v)),
            width: 240,
            options: [
              _ChoiceOption(
                value: 'expanded',
                label: i18n.t('option.expanded'),
              ),
              _ChoiceOption(
                value: 'collapsed',
                label: i18n.t('option.collapsed'),
              ),
            ],
          ),
        ),
      ]),
      SettingsSection(title: i18n.t('settings.navItems'), children: rows),
      SettingsSection(title: i18n.t('settings.navElements'), children: [
        SettingsToggle(
          label: i18n.t('settings.navSearch'),
          helper: i18n.t('settings.navSearchHint'),
          value: searchOn,
          onChanged: (v) => setState(() => draft.set('nav', 'search', v)),
        ),
        SettingsRow(
          label: i18n.t('settings.navGenres'),
          helper: caps?.genres == false
              ? i18n.t('settings.navGenresOff')
              : i18n.t('settings.navGenresHint'),
          child: _GenreMultiSelect(
            value: genres,
            counts: counts,
            enabled: caps?.genres ?? true,
            i18n: i18n,
            onChanged: (v) => setState(() => draft.set('nav', 'genres', v)),
          ),
        ),
      ]),
    ];
  }
}

/// A two-option segmented control. The layout choice carries a small diagram
/// so top and side are not distinguished by words alone.
class _ChoiceOption<T> {
  const _ChoiceOption({required this.value, required this.label, this.glyph});

  final T value;
  final String label;
  final Widget? glyph;
}

class _Choice<T> extends StatelessWidget {
  const _Choice({
    required this.value,
    required this.options,
    required this.onChanged,
    this.width = 320,
  });

  final T value;
  final List<_ChoiceOption<T>> options;
  final ValueChanged<T> onChanged;
  final double width;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final tokens = context.tokens;
    return SizedBox(
      width: width,
      height: 38,
      child: Container(
        padding: const EdgeInsets.all(2),
        decoration: BoxDecoration(
          color: p.raised,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: p.hairline),
        ),
        child: Row(
          children: [
            for (final option in options)
              Expanded(
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: () => onChanged(option.value),
                  child: Container(
                    decoration: BoxDecoration(
                      color: option.value == value ? tokens.chip : null,
                      borderRadius: BorderRadius.circular(6),
                    ),
                    alignment: Alignment.center,
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (option.glyph case final glyph?) ...[
                          glyph,
                          const SizedBox(width: 6),
                        ],
                        Text(
                          option.label,
                          style: LumenType.label.copyWith(
                            color: option.value == value
                                ? p.textPrimary
                                : tokens.muted,
                            fontSize: 13,
                            fontWeight: option.value == value
                                ? FontWeight.w600
                                : FontWeight.w500,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// A 32x22 diagram of a window with the navigation on top or on the left.
class _LayoutGlyph extends StatelessWidget {
  const _LayoutGlyph({required this.top});

  final bool top;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      width: 26,
      height: 18,
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(3),
        border: Border.all(color: p.hairlineStrong),
      ),
      child: Column(
        children: [
          if (top)
            Container(height: 4, color: p.accent)
          else
            const SizedBox(height: 1),
          Expanded(
            child: Row(
              children: [
                if (!top) Container(width: 4, color: p.accent),
                const Spacer(),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _ArrowButton extends StatelessWidget {
  const _ArrowButton({
    required this.icon,
    required this.tooltip,
    required this.enabled,
    required this.onTap,
  });

  final IconData icon;
  final String tooltip;
  final bool enabled;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: enabled ? onTap : null,
        borderRadius: BorderRadius.circular(4),
        child: Padding(
          padding: const EdgeInsets.all(2),
          child: Icon(
            icon,
            size: 18,
            color: enabled
                ? p.textSecondary
                : p.textTertiary.withValues(alpha: 0.4),
          ),
        ),
      ),
    );
  }
}

/// The genre shortcuts picker: a fixed-width field that opens a checkable list
/// with per-genre counts. Selection order is the rail's order; the cap keeps
/// the section inside the rail's height.
class _GenreMultiSelect extends ConsumerStatefulWidget {
  const _GenreMultiSelect({
    required this.value,
    required this.counts,
    required this.enabled,
    required this.i18n,
    required this.onChanged,
  });

  final List<String> value;
  final List<GenreCount> counts;
  final bool enabled;
  final I18n i18n;
  final ValueChanged<List<String>> onChanged;

  @override
  ConsumerState<_GenreMultiSelect> createState() => _GenreMultiSelectState();
}

class _GenreMultiSelectState extends ConsumerState<_GenreMultiSelect> {
  static const _width = 320.0;

  final _link = LayerLink();
  final _trigger = GlobalKey();
  final _portal = OverlayPortalController();
  final _filter = TextEditingController();
  bool _hover = false;

  bool get _open => _portal.isShowing;

  @override
  void dispose() {
    _filter.dispose();
    super.dispose();
  }

  void _toggle() {
    if (!widget.enabled) return;
    if (_open) {
      _portal.hide();
      return;
    }
    _portal.show();
    _filter.clear();
  }

  void _pick(String name) {
    final selected = [...widget.value];
    if (selected.contains(name)) {
      selected.remove(name);
    } else {
      if (selected.length >= _maxGenres) return;
      selected.add(name);
    }
    widget.onChanged(selected);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final tokens = context.tokens;
    final value = widget.value;
    final label = value.isEmpty
        ? widget.i18n.t('settings.navGenresPick')
        : value.join('、');

    return SizedBox(
      key: _trigger,
      width: _width,
      child: OverlayPortal(
        controller: _portal,
        overlayLocation: OverlayChildLocation.rootOverlay,
        overlayChildBuilder: (context) {
          final query = _filter.text.trim();
          // Configured names stay listed even when the index has no counts
          // for them yet (a genre with no data must still be removable).
          final names = <String>[
            ...widget.counts.map((c) => c.name),
            for (final name in value)
              if (!widget.counts.any((c) => c.name == name)) name,
          ].where((n) => query.isEmpty || n.contains(query)).toList();
          final box = _trigger.currentContext?.findRenderObject();
          final triggerRect = box is RenderBox && box.hasSize
              ? box.localToGlobal(Offset.zero) & box.size
              : Rect.zero;
          final placement = pickerPlacement(
            triggerTop: triggerRect.top,
            triggerBottom: triggerRect.bottom,
            viewportHeight: MediaQuery.sizeOf(context).height,
          );
          return Stack(
            children: [
              Positioned.fill(
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: () => _portal.hide(),
                ),
              ),
              CompositedTransformFollower(
                link: _link,
                showWhenUnlinked: false,
                targetAnchor: placement.above
                    ? Alignment.topLeft
                    : Alignment.bottomLeft,
                followerAnchor: placement.above
                    ? Alignment.bottomLeft
                    : Alignment.topLeft,
                offset: Offset(0, placement.above ? -6 : 6),
                child: Container(
                  width: _width,
                  decoration: BoxDecoration(
                    color: p.overlay,
                    borderRadius: LumenRadius.rSm,
                    border: Border.all(color: p.hairline),
                    boxShadow: LumenShadow.e3,
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Padding(
                        padding: const EdgeInsets.all(8),
                        child: TextField(
                          controller: _filter,
                          onChanged: (_) => setState(() {}),
                          style: LumenType.label.copyWith(fontSize: 13),
                          decoration: InputDecoration(
                            isDense: true,
                            hintText: widget.i18n.t('settings.navGenresFilter'),
                            hintStyle: LumenType.label.copyWith(
                              color: p.textTertiary,
                              fontSize: 13,
                            ),
                            prefixIcon: Icon(
                              Icons.search,
                              size: 16,
                              color: p.textTertiary,
                            ),
                            prefixIconConstraints:
                                const BoxConstraints(minWidth: 32),
                            contentPadding: const EdgeInsets.symmetric(
                              horizontal: 8,
                              vertical: 8,
                            ),
                            border: OutlineInputBorder(
                              borderRadius: BorderRadius.circular(6),
                              borderSide: BorderSide(color: p.hairline),
                            ),
                            enabledBorder: OutlineInputBorder(
                              borderRadius: BorderRadius.circular(6),
                              borderSide: BorderSide(color: p.hairline),
                            ),
                          ),
                        ),
                      ),
                      ConstrainedBox(
                        constraints: BoxConstraints(
                          maxHeight: placement.maxListHeight,
                        ),
                        child: names.isEmpty
                            ? Padding(
                                padding: const EdgeInsets.all(12),
                                child: Text(
                                  widget.i18n.t('settings.navNoGenres'),
                                  style: LumenType.label.copyWith(
                                    color: tokens.muted,
                                    fontSize: 13,
                                  ),
                                ),
                              )
                            : ListView(
                                shrinkWrap: true,
                                padding: const EdgeInsets.symmetric(
                                  vertical: 4,
                                ),
                                children: [
                                  for (final name in names)
                                    _GenreOption(
                                      name: name,
                                      count: widget.counts
                                          .where((c) => c.name == name)
                                          .fold<int>(0, (_, c) => c.count),
                                      selected: value.contains(name),
                                      enabled: value.contains(name) ||
                                          value.length < _maxGenres,
                                      onTap: () => _pick(name),
                                    ),
                                ],
                              ),
                      ),
                      Container(
                        padding: const EdgeInsets.fromLTRB(12, 6, 12, 10),
                        decoration: BoxDecoration(
                          border: Border(top: BorderSide(color: p.hairline)),
                        ),
                        child: Row(
                          children: [
                            Expanded(
                              child: Text(
                                value.length >= _maxGenres
                                    ? widget.i18n
                                        .t('settings.navGenresFull')
                                    : widget.i18n.t('settings.navGenresHint'),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: LumenType.caption.copyWith(
                                  color: tokens.muted,
                                  fontSize: 12,
                                ),
                              ),
                            ),
                            Text(
                              widget.i18n.t('settings.navGenresCap', {
                                'n': value.length,
                                'max': _maxGenres,
                              }),
                              style: LumenType.caption.copyWith(
                                color: tokens.muted,
                                fontSize: 12,
                                fontFeatures: const [
                                  FontFeature.tabularFigures(),
                                ],
                              ),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ],
          );
        },
        child: CompositedTransformTarget(
          link: _link,
          child: MouseRegion(
            cursor: widget.enabled
                ? SystemMouseCursors.click
                : SystemMouseCursors.basic,
            onEnter: (_) => setState(() => _hover = true),
            onExit: (_) => setState(() => _hover = false),
            child: GestureDetector(
              onTap: _toggle,
              child: Opacity(
                opacity: widget.enabled ? 1 : 0.5,
                child: Container(
                  height: 38,
                  padding: const EdgeInsets.symmetric(horizontal: 10),
                  decoration: BoxDecoration(
                    color: p.raised,
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(
                      color: _open
                          ? p.accent
                          : (_hover ? p.hairlineStrong : p.hairline),
                    ),
                  ),
                  child: Row(
                    children: [
                      Expanded(
                        child: Text(
                          label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: LumenType.label.copyWith(
                            color: value.isEmpty
                                ? p.textTertiary
                                : p.textPrimary,
                            fontSize: 13,
                          ),
                        ),
                      ),
                      const SizedBox(width: 8),
                      Text(
                        '${value.length} / $_maxGenres',
                        style: LumenType.caption.copyWith(
                          color: tokens.muted,
                          fontSize: 12,
                          fontFeatures: const [FontFeature.tabularFigures()],
                        ),
                      ),
                      const SizedBox(width: 4),
                      Icon(
                        Icons.expand_more,
                        size: 16,
                        color: p.textTertiary,
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _GenreOption extends StatefulWidget {
  const _GenreOption({
    required this.name,
    required this.count,
    required this.selected,
    required this.enabled,
    required this.onTap,
  });

  final String name;
  final int count;
  final bool selected;
  final bool enabled;
  final VoidCallback onTap;

  @override
  State<_GenreOption> createState() => _GenreOptionState();
}

class _GenreOptionState extends State<_GenreOption> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final tokens = context.tokens;
    final ink = widget.enabled ? p.textPrimary : p.textTertiary;
    return MouseRegion(
      cursor: widget.enabled
          ? SystemMouseCursors.click
          : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.enabled ? widget.onTap : null,
        child: Container(
          height: 34,
          margin: const EdgeInsets.symmetric(horizontal: 6),
          padding: const EdgeInsets.symmetric(horizontal: 6),
          decoration: BoxDecoration(
            color: _hover && widget.enabled ? p.hairline : null,
            borderRadius: LumenRadius.rSm,
          ),
          child: Row(
            children: [
              Icon(
                widget.selected
                    ? Icons.check_box
                    : Icons.check_box_outline_blank,
                size: 18,
                color: widget.selected ? p.accent : p.textTertiary,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  widget.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.label.copyWith(color: ink, fontSize: 13),
                ),
              ),
              Text(
                '${widget.count}',
                style: LumenType.caption.copyWith(
                  color: tokens.muted,
                  fontSize: 12,
                  fontFeatures: const [FontFeature.tabularFigures()],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
