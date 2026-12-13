import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/i18n/i18n.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/emby_server.dart';
import '../../core/models/media.dart';
import '../../core/models/status.dart';
import '../../core/providers.dart';
import '../../core/source/media_source.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';
import 'source_menu.dart';

/// Vertical navigation rail (`nav.position: side`).
///
/// Layout follows the reference side bar: a source switch and search field at
/// the top, a "Library" section with the configured entries, the genre
/// shortcuts and (with two or more saved servers) a server list, then Settings
/// pinned to the bottom. The active entry is marked by a soft accent fill plus
/// a short accent bar on the rail's left edge.
class SideNav extends ConsumerStatefulWidget {
  const SideNav({super.key, required this.items, required this.location});

  final List<NavItem> items;
  final String location;

  @override
  ConsumerState<SideNav> createState() => _SideNavState();
}

class _SideNavState extends ConsumerState<SideNav> {
  /// `nav.start` is applied once per session: a later status event must not
  /// re-collapse a rail the user has opened.
  bool _seeded = false;

  /// The genre the current location points at, decoded, so the type entries
  /// highlight without re-parsing the route themselves.
  String get _genreLocation {
    const prefix = '/genre/';
    if (!widget.location.startsWith(prefix)) return '';
    final name = widget.location.substring(prefix.length);
    return Uri.decodeComponent(name.split('?').first);
  }

  /// Switching to a saved server also makes it the daemon's current one, the
  /// same call the top bar's source menu makes.
  Future<void> _pickServer(EmbyServer server) async {
    ref.read(sourceModeProvider.notifier).set(SourceMode.lib);
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/emby/servers/current', body: {'id': server.id});
      ref.invalidate(embyServersProvider);
      ref.invalidate(mediaSourceProvider);
    } on Object catch (error) {
      if (!mounted) return;
      final i18n = ref.read(i18nProvider);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(i18n.t('settings.sourceSwitchFailed', {'msg': '$error'})),
        ),
      );
    }
  }

  void _pickLocal() {
    ref.read(sourceModeProvider.notifier).set(SourceMode.local);
    ref.invalidate(mediaSourceProvider);
  }

  void _pickServerSource() {
    ref.read(sourceModeProvider.notifier).set(SourceMode.lib);
    ref.invalidate(mediaSourceProvider);
  }

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final mica = ref.watch(micaEnabledProvider);
    final collapsed = ref.watch(sideNavCollapsedProvider);
    final status = ref.watch(statusProvider);
    // Capabilities come from the active source, which needs a session; the
    // rail is also mounted in tests and previews without one.
    final caps = status == null ? null : ref.watch(sourceCapsProvider);

    if (!_seeded && status != null) {
      _seeded = true;
      if (status.navStart == 'collapsed') {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted) ref.read(sideNavCollapsedProvider.notifier).collapse();
        });
      }
    }

    // Home and Settings are pinned to the ends and never come from the list;
    // the search entry moves back into the list when the field is off.
    final byPath = {for (final item in widget.items) item.path: item};
    final entries = status?.railEntries ?? defaultNavEntries;
    final showSearch = status?.navSearch ?? true;
    final library = <NavItem>[];
    for (final entry in entries) {
      if (!entry.on) continue;
      final item = byPath[entry.path];
      if (item != null && item.path != '/home' && item.path != '/settings') {
        library.add(item);
      }
    }
    // Entries a newer shell knows but the daemon does not list keep their
    // default position after the configured ones.
    for (final item in widget.items) {
      if (item.path == '/home' ||
          item.path == '/settings' ||
          item.path == '/search') {
        continue;
      }
      if (entries.any((e) => e.path == item.path)) continue;
      library.add(item);
    }
    if (!showSearch) {
      final search = byPath['/search'];
      if (search != null) library.add(search);
    }

    // Genres are a local-library feature; the media server declares none and
    // the collapsed rail has no room for the section.
    final genres = (caps?.genres ?? false) && !collapsed
        ? (status?.navGenres ?? const <String>[])
        : const <String>[];

    final serverEnabled = status?.mediaServerEnabled ?? false;
    final useLib = ref.watch(useLibSourceProvider);
    final saved = serverEnabled ? ref.watch(embyServersProvider).value : null;
    final servers = saved?.servers ?? const <EmbyServer>[];
    final currentName = saved?.selected?.name ??
        ((saved?.configName.isNotEmpty ?? false)
            ? saved!.configName
            : (saved?.configAddress ?? ''));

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
          if (showSearch)
            Padding(
              padding: EdgeInsets.fromLTRB(
                collapsed ? 15 : 10,
                14,
                collapsed ? 15 : 10,
                0,
              ),
              child: _SideSearchField(collapsed: collapsed),
            ),
          if (serverEnabled)
            Padding(
              padding: EdgeInsets.fromLTRB(
                collapsed ? 15 : 10,
                showSearch ? 8 : 14,
                collapsed ? 15 : 10,
                0,
              ),
              child: collapsed
                  ? const _CollapsedSource()
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        _SourceSwitch(
                          useLib: useLib,
                          localLabel: i18n.t('nav.sourceLocal'),
                          serverLabel: i18n.t('nav.sourceServer'),
                          onLocal: _pickLocal,
                          onServer: _pickServerSource,
                        ),
                        // With a single server the segment has no room for
                        // its name; spell out what the server segment means.
                        if (useLib &&
                            servers.length < 2 &&
                            currentName.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.fromLTRB(2, 6, 2, 0),
                            child: Text(
                              i18n.t('nav.currentServer', {
                                'name': currentName,
                              }),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: LumenType.caption.copyWith(
                                color: tokens.muted,
                                fontSize: 12,
                              ),
                            ),
                          ),
                      ],
                    ),
            ),
          if (collapsed)
            const SizedBox(height: 12)
          else
            _SectionLabel(i18n.t('nav.library')),
          Expanded(
            child: ListView(
              padding: const EdgeInsets.symmetric(horizontal: 4),
              children: [
                if (byPath['/home'] case final home?)
                  _entry(home, collapsed, i18n),
                for (final item in library) _entry(item, collapsed, i18n),
                if (genres.isNotEmpty) ...[
                  _SectionLabel(i18n.t('nav.types'), top: 18),
                  for (final genre in genres)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 4),
                      child: _SideItem(
                        key: ValueKey('side-nav-/genre/$genre'),
                        label: genre,
                        icon: Icons.label_outline,
                        collapsed: false,
                        active: _genreLocation == genre,
                        onTap: () => context.go(
                          '/genre/${Uri.encodeComponent(genre)}',
                        ),
                      ),
                    ),
                ],
                if (!collapsed && servers.length >= 2) ...[
                  _SectionLabel(i18n.t('nav.servers'), top: 18),
                  for (final server in servers)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 4),
                      child: _ServerRow(
                        key: ValueKey('side-nav-server-${server.id}'),
                        server: server,
                        current: saved?.currentId == server.id ||
                            (saved?.currentId == 0 &&
                                saved?.activeId == server.id),
                        onTap: () => _pickServer(server),
                      ),
                    ),
                ],
              ],
            ),
          ),
          if (byPath['/settings'] case final settings?)
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 8, 4, 12),
              child: _entry(settings, collapsed, i18n),
            ),
        ],
      ),
    );
  }

  Widget _entry(NavItem item, bool collapsed, I18n i18n) => Padding(
        padding: const EdgeInsets.only(bottom: 4),
        child: _SideItem(
          key: ValueKey('side-nav-${item.path}'),
          label: i18n.t(item.labelKey),
          icon: item.icon,
          collapsed: collapsed,
          active: item.isActive(widget.location),
          onTap: () => context.go(item.path),
        ),
      );
}

/// The section caption above a group of rail entries ("媒体库", "类型").
class _SectionLabel extends StatelessWidget {
  const _SectionLabel(this.label, {this.top = 22});

  final String label;
  final double top;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Padding(
      // Align the label with the icons: 4px rail padding + 3px bar + 3px gap
      // + the entry's 10px inner padding.
      padding: EdgeInsets.fromLTRB(20, top, 16, 8),
      child: Text(
        label,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: LumenType.caption.copyWith(
          color: tokens.muted,
          fontSize: 12,
          fontWeight: FontWeight.w600,
          letterSpacing: 0.6,
        ),
      ),
    );
  }
}

/// The local-library / media-server switch under the search field. The
/// concrete server is picked in the server list below (or, with one server,
/// the helper line names it).
class _SourceSwitch extends StatelessWidget {
  const _SourceSwitch({
    required this.useLib,
    required this.localLabel,
    required this.serverLabel,
    required this.onLocal,
    required this.onServer,
  });

  final bool useLib;
  final String localLabel;
  final String serverLabel;
  final VoidCallback onLocal;
  final VoidCallback onServer;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      height: 30,
      padding: const EdgeInsets.all(2),
      decoration: BoxDecoration(
        color: p.raised,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: p.hairline),
      ),
      child: Row(
        children: [
          _SourceSegment(
            key: const Key('side-nav-source-local'),
            label: localLabel,
            selected: !useLib,
            onTap: onLocal,
          ),
          _SourceSegment(
            key: const Key('side-nav-source-server'),
            label: serverLabel,
            selected: useLib,
            onTap: onServer,
          ),
        ],
      ),
    );
  }
}

class _SourceSegment extends StatefulWidget {
  const _SourceSegment({
    super.key,
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  State<_SourceSegment> createState() => _SourceSegmentState();
}

class _SourceSegmentState extends State<_SourceSegment> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final tokens = context.tokens;
    return Expanded(
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        onEnter: (_) => setState(() => _hover = true),
        onExit: (_) => setState(() => _hover = false),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.onTap,
          child: AnimatedContainer(
            duration: LumenMotion.fast,
            curve: LumenMotion.standard,
            alignment: Alignment.center,
            decoration: BoxDecoration(
              // `tokens.chip` resolves to the segment track itself, so the
              // old highlight was invisible. An accent wash plus a hairline
              // accent border reads as "selected" against the raised track.
              color: widget.selected
                  ? p.accent.withValues(alpha: 0.16)
                  : (_hover ? p.hairline : Colors.transparent),
              borderRadius: BorderRadius.circular(6),
              border: Border.all(
                color: widget.selected
                    ? p.accent.withValues(alpha: 0.55)
                    : Colors.transparent,
              ),
            ),
            child: Text(
              widget.label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: LumenType.label.copyWith(
                color: widget.selected ? p.accent : tokens.muted,
                fontSize: 12.5,
                fontWeight: widget.selected
                    ? FontWeight.w600
                    : FontWeight.w500,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// The collapsed rail's source button: the current server's avatar (or the
/// library icon) opens the same menu the top bar uses, plus "add server…".
class _CollapsedSource extends StatelessWidget {
  const _CollapsedSource();

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return SourceMenu(
      showAddServer: true,
      alignRight: false,
      trigger: (context, open, toggle, useLib, saved) {
        final server = saved?.selected;
        final button = GestureDetector(
          key: const Key('side-nav-source-icon'),
          onTap: toggle,
          child: Container(
            height: 42,
            decoration: BoxDecoration(
              color: open ? p.overlay : p.raised,
              borderRadius: LumenRadius.rSm,
              border: Border.all(color: p.hairline),
            ),
            alignment: Alignment.center,
            child: useLib
                ? _ServerAvatar(server: server, color: p.accent)
                : Icon(
                    Icons.video_library_outlined,
                    size: 19,
                    color: p.textSecondary,
                  ),
          ),
        );
        final name = useLib ? (server?.name ?? '') : '';
        return name.isEmpty ? button : Tooltip(message: name, child: button);
      },
    );
  }
}

/// One saved server in the rail's server group. It deliberately does not use
/// the navigation selection style: the accent avatar marks the current
/// server, so "connected" cannot be mistaken for "current page".
class _ServerRow extends StatefulWidget {
  const _ServerRow({
    super.key,
    required this.server,
    required this.current,
    required this.onTap,
  });

  final EmbyServer server;
  final bool current;
  final VoidCallback onTap;

  @override
  State<_ServerRow> createState() => _ServerRowState();
}

class _ServerRowState extends State<_ServerRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final tokens = context.tokens;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.onTap,
        child: Container(
          height: 42,
          padding: const EdgeInsets.symmetric(horizontal: 10),
          decoration: BoxDecoration(
            color: _hover ? tokens.chip : null,
            borderRadius: LumenRadius.rSm,
          ),
          child: Row(
            children: [
              _ServerAvatar(
                server: widget.server,
                color: widget.current ? p.accent : p.textSecondary,
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Text(
                  widget.server.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: LumenType.label.copyWith(
                    color: widget.current ? p.textPrimary : tokens.muted,
                    fontSize: 13.5,
                    fontWeight: widget.current
                        ? FontWeight.w600
                        : FontWeight.w500,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _ServerAvatar extends StatelessWidget {
  const _ServerAvatar({required this.server, required this.color});

  final EmbyServer? server;
  final Color color;

  @override
  Widget build(BuildContext context) {
    final server = this.server;
    if (server == null) {
      return Icon(Icons.dns_outlined, size: 18, color: color);
    }
    return ClipOval(
      child: MeowImage(
        ref: ImageRef(
          path:
              '/api/emby/server/${server.id}/image'
              '?v=${Uri.encodeComponent(server.address)}',
        ),
        width: 22,
        height: 22,
        icon: Icons.dns_outlined,
        fallback: Icon(Icons.dns_outlined, size: 18, color: color),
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
