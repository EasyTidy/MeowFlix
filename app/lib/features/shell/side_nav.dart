import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';

/// Vertical navigation rail (`ui.nav: side`).
///
/// Layout follows the reference side bar: a search field at the top, a
/// "Library" section with the source's entries, and Settings pinned to the
/// bottom. The active entry is marked by a soft accent fill plus a short
/// accent bar on the rail's left edge.
class SideNav extends ConsumerWidget {
  const SideNav({super.key, required this.items, required this.location});

  final List<NavItem> items;
  final String location;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final mica = ref.watch(micaEnabledProvider);
    final collapsed = ref.watch(sideNavCollapsedProvider);

    // Search has its own field at the top and Settings sits at the bottom, so
    // neither stays in the scrolling list. The rail puts the recent shelf
    // right after Home (as in the reference), unlike the top bar's order.
    const preferred = ['/home', '/recent', '/movies', '/tv', '/collections'];
    final library = <NavItem>[
      for (final path in preferred)
        for (final item in items)
          if (item.path == path) item,
      for (final item in items)
        if (item.path != '/search' &&
            item.path != '/settings' &&
            !preferred.contains(item.path))
          item,
    ];
    NavItem? settings;
    for (final item in items) {
      if (item.path == '/settings') settings = item;
    }

    return AnimatedContainer(
      key: const Key('side-nav-rail'),
      // A touch longer than the other micro-interactions so the overshoot has
      // time to settle: the rail springs past its target and bounces back.
      duration: const Duration(milliseconds: 340),
      curve: Curves.easeOutBack,
      width: collapsed ? 72 : 224,
      color: mica
          ? tokens.headerBg.withValues(alpha: LumenMaterial.micaChromeAlpha)
          : tokens.headerBg,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: EdgeInsets.fromLTRB(
              collapsed ? 15 : 10,
              14,
              collapsed ? 15 : 10,
              0,
            ),
            child: _SideSearchField(collapsed: collapsed),
          ),
          if (collapsed)
            const SizedBox(height: 12)
          else
            Padding(
              // Align the section label with the icons: 4px rail padding +
              // 3px bar + 3px gap + the entry's 10px inner padding.
              padding: const EdgeInsets.fromLTRB(20, 22, 16, 8),
              child: Text(
                i18n.t('nav.library'),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: LumenType.caption.copyWith(
                  color: tokens.muted,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  letterSpacing: 0.6,
                ),
              ),
            ),
          Expanded(
            child: ListView(
              padding: const EdgeInsets.symmetric(horizontal: 4),
              children: [
                for (final item in library)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 4),
                    child: _SideItem(
                      key: ValueKey('side-nav-${item.path}'),
                      label: i18n.t(item.labelKey),
                      icon: item.icon,
                      collapsed: collapsed,
                      active: item.isActive(location),
                      onTap: () => context.go(item.path),
                    ),
                  ),
              ],
            ),
          ),
          if (settings != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 8, 4, 12),
              child: _SideItem(
                key: ValueKey('side-nav-${settings.path}'),
                label: i18n.t(settings.labelKey),
                icon: settings.icon,
                collapsed: collapsed,
                active: settings.isActive(location),
                onTap: () => context.go(settings!.path),
              ),
            ),
        ],
      ),
    );
  }
}

class _SideItem extends StatelessWidget {
  const _SideItem({
    super.key,
    required this.label,
    required this.icon,
    required this.active,
    required this.collapsed,
    required this.onTap,
  });

  final String label;
  final IconData icon;
  final bool active;

  /// Icons only: the label moves into the tooltip and the icon is centred.
  final bool collapsed;
  final VoidCallback onTap;

  static const double _height = 42;
  static const double _barWidth = 3;

  /// Space between the accent bar and the entry fill. The bar itself sits
  /// 4px from the rail's edge; the icon starts 3px + fill padding later.
  static const double _barInset = 3;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final tokens = context.tokens;
    final color = active ? p.textPrimary : tokens.headerMuted;

    final item = SizedBox(
      height: _height,
      child: Row(
        // Stretch so the selected fill spans the whole row height instead of
        // hugging the text.
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          // The selected marker lives outside the entry's rounded fill, as in
          // the reference: a short accent bar on the rail's inner edge.
          SizedBox(
            width: _barWidth,
            child: active
                ? Center(
                    child: Container(
                      key: const Key('side-nav-active-bar'),
                      width: _barWidth,
                      height: 18,
                      decoration: BoxDecoration(
                        color: p.accent,
                        borderRadius: BorderRadius.circular(_barWidth),
                      ),
                    ),
                  )
                : null,
          ),
          const SizedBox(width: _barInset),
          Expanded(
            // A transparent Material gives the InkWell its own ink layer above
            // the rail's background; without it hover/focus would be hidden.
            child: Material(
              color: Colors.transparent,
              borderRadius: LumenRadius.rSm,
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                onTap: onTap,
                hoverColor: tokens.chipHover,
                focusColor: p.accent.withValues(alpha: 0.18),
                child: AnimatedContainer(
                  key: const ValueKey('side-nav-fill'),
                  duration: LumenMotion.fast,
                  curve: LumenMotion.standard,
                  padding: EdgeInsets.symmetric(horizontal: collapsed ? 0 : 10),
                  decoration: BoxDecoration(
                    // Neutral fill, like the reference; the accent bar and
                    // icon carry the selection colour.
                    color: active ? tokens.chip : null,
                    borderRadius: LumenRadius.rSm,
                  ),
                  child: collapsed
                      ? Center(
                          child: Icon(
                            icon,
                            size: 20,
                            color: active ? p.accent : color,
                          ),
                        )
                      : Row(
                          children: [
                            Icon(
                              icon,
                              size: 19,
                              color: active ? p.accent : color,
                            ),
                            const SizedBox(width: 12),
                            Expanded(
                              child: Text(
                                label,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: LumenType.label.copyWith(
                                  color: color,
                                  fontSize: 14,
                                  fontWeight: active
                                      ? FontWeight.w600
                                      : FontWeight.w500,
                                ),
                              ),
                            ),
                          ],
                        ),
                ),
              ),
            ),
          ),
        ],
      ),
    );

    return collapsed ? Tooltip(message: label, child: item) : item;
  }
}

/// The rail's search input. Unlike the pill in the top bar this one is a real
/// field: typing searches after a short pause and opens `/search?q=…`, where
/// the page hides its own search bar and only draws the results.
class _SideSearchField extends ConsumerStatefulWidget {
  const _SideSearchField({required this.collapsed});

  final bool collapsed;

  @override
  ConsumerState<_SideSearchField> createState() => _SideSearchFieldState();
}

class _SideSearchFieldState extends ConsumerState<_SideSearchField> {
  final _controller = TextEditingController();
  final _focus = FocusNode();
  Timer? _debounce;
  String _last = '';
  bool _seeded = false;
  bool _hover = false;

  /// The collapsed rail shows a search icon; tapping it re-opens the rail and
  /// puts the caret in the field.
  void _expand() {
    ref.read(sideNavCollapsedProvider.notifier).expand();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _focus.requestFocus();
    });
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_seeded) return;
    _seeded = true;
    // The rail is always inside the app router, but tests and previews may
    // mount it without one; seeding is optional.
    if (GoRouter.maybeOf(context) != null) {
      final uri = GoRouterState.of(context).uri;
      if (uri.path == '/search') {
        final query = uri.queryParameters['q'] ?? '';
        _last = query;
        if (query.isNotEmpty) {
          _controller.value = TextEditingValue(
            text: query,
            selection: TextSelection.collapsed(offset: query.length),
          );
        }
      }
    }
    _controller.addListener(_onChanged);
  }

  void _onChanged() {
    // Do not navigate mid-composition; the IME would lose the pinyin/candidate
    // state when the route changes.
    final composing = _controller.value.composing;
    if (composing.isValid && !composing.isCollapsed) return;
    final value = _controller.text.trim();
    if (value == _last) return;
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 300), () => _submit(value));
  }

  void _submit(String raw) {
    _debounce?.cancel();
    if (!mounted) return;
    final router = GoRouter.maybeOf(context);
    if (router == null) return;
    final value = raw.trim();
    _last = value;

    final state = GoRouterState.of(context);
    final onSearch = state.uri.path == '/search';
    if (value.isEmpty && !onSearch) return;

    final params = <String, String>{
      // Keep the search page's filters while the query is refined from here.
      if (onSearch) ...state.uri.queryParameters,
      if (value.isNotEmpty) 'q': value,
    };
    final location = Uri(path: '/search', queryParameters: params).toString();
    if (onSearch) {
      router.replace(location);
    } else {
      router.go(location);
    }
  }

  void _clear() {
    _controller.clear();
    _submit('');
    _focus.requestFocus();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _controller.removeListener(_onChanged);
    _controller.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);

    if (widget.collapsed) {
      return Tooltip(
        message: i18n.t('nav.search'),
        child: MouseRegion(
          cursor: SystemMouseCursors.click,
          onEnter: (_) => setState(() => _hover = true),
          onExit: (_) => setState(() => _hover = false),
          child: GestureDetector(
            key: const Key('side-nav-search-icon'),
            onTap: _expand,
            child: Container(
              height: 42,
              decoration: BoxDecoration(
                color: _hover ? p.overlay : p.raised,
                borderRadius: LumenRadius.rSm,
                border: Border.all(color: p.hairline),
              ),
              child: Icon(Icons.search, size: 19, color: p.textSecondary),
            ),
          ),
        ),
      );
    }

    return ValueListenableBuilder<TextEditingValue>(
      valueListenable: _controller,
      builder: (context, value, _) {
        return TextField(
          controller: _controller,
          focusNode: _focus,
          onSubmitted: _submit,
          // Keep focus after Enter so the query can be refined.
          onEditingComplete: () {},
          textInputAction: TextInputAction.search,
          style: LumenType.label.copyWith(color: p.textPrimary, fontSize: 13.5),
          decoration: InputDecoration(
            hintText: i18n.t('search.hint'),
            hintStyle: LumenType.label.copyWith(
              color: p.textTertiary,
              fontSize: 13.5,
            ),
            isDense: true,
            filled: true,
            fillColor: p.raised,
            contentPadding: const EdgeInsets.symmetric(
              horizontal: 10,
              vertical: 9,
            ),
            prefixIcon: Icon(Icons.search, size: 17, color: p.textTertiary),
            prefixIconConstraints: const BoxConstraints(minWidth: 34),
            suffixIcon: value.text.isEmpty
                ? null
                : IconButton(
                    icon: Icon(Icons.clear, size: 16, color: p.textTertiary),
                    onPressed: _clear,
                    padding: EdgeInsets.zero,
                    splashRadius: 14,
                    constraints: const BoxConstraints(
                      minWidth: 30,
                      minHeight: 30,
                    ),
                  ),
            suffixIconConstraints: const BoxConstraints(
              minWidth: 30,
              minHeight: 30,
            ),
            border: OutlineInputBorder(
              borderRadius: BorderRadius.circular(8),
              borderSide: BorderSide(color: p.hairline),
            ),
            enabledBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(8),
              borderSide: BorderSide(color: p.hairline),
            ),
            focusedBorder: OutlineInputBorder(
              borderRadius: BorderRadius.circular(8),
              borderSide: BorderSide(color: p.accent, width: 1.2),
            ),
          ),
        );
      },
    );
  }
}
