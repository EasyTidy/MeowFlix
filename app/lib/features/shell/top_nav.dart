import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/brand.dart';
import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/models/status.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';
import 'nav_items.dart';
import 'source_menu.dart';
import 'title_bar.dart';

/// Ink for chrome painted directly on the stage artwork. The dark theme shows
/// dark stills, so that chrome stays white; the light theme brightens its
/// stills, so the same chrome turns dark to stay legible.
(Color, Color) _stageInk(BuildContext context) {
  final tokens = context.tokens;
  if (Theme.of(context).brightness != Brightness.light) {
    return (tokens.stageInk, tokens.stageInk2);
  }
  final p = LumenPalette.of(context);
  // Bright stills wash the chrome out at the secondary tone; near-primary
  // keeps the labels and tool icons crisp without going full black.
  return (p.textPrimary, p.textPrimary.withValues(alpha: 0.92));
}

/// The top bar (`ui.nav: top`): brand on the left, the navigation centred on
/// the window, the tool icons on the right.
///
/// The three zones are stacked on top of each other rather than laid out in a
/// row, because a row would centre the navigation in whatever space the brand
/// and the tools leave behind. Stacked `Align`s centre it on the window.
///
/// On Windows this bar is also the title bar: it carries the window buttons and
/// the drag region, so the shell no longer draws a separate title strip.
class TopNav extends ConsumerWidget {
  const TopNav({
    super.key,
    required this.items,
    required this.location,
    this.overStage = false,
    this.frosted = false,
  });

  static const height = MeowTokens.barH;

  /// Entries that live in the toolbar instead of the centre navigation.
  static const _toolbarPaths = {'/search', '/settings'};

  final List<NavItem> items;
  final String location;

  /// Transparent so home/detail artwork shows behind the bar.
  final bool overStage;

  /// Translucent on top of the shell's backdrop blur once a page scrolls.
  final bool frosted;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = ref.watch(i18nProvider);
    final status = ref.watch(statusProvider);
    final mica = ref.watch(micaEnabledProvider);
    final shell = ref.watch(windowShellProvider);
    final insets = shell.titleBarInsets;
    // nav.items decides which entries appear and in which order. nav.search
    // and nav.genres are side-rail elements, so the top bar keeps its search
    // tool icon regardless.
    final arranged = arrangedNavItems(
      items,
      status?.railEntries ?? defaultNavEntries,
    );
    final centred = [
      for (final item in arranged)
        if (!_toolbarPaths.contains(item.path)) item,
    ];

    // library.top_fade: over the artwork the bar melts into the page; off it
    // stays solid. library.ambient decides the colour it runs through.
    final topFade = status?.topFade ?? true;
    final tint = ref.watch(stageTintProvider);
    final follow = status?.ambient == 'follow';
    final gradientBase = follow && tint != null
        ? Color.lerp(tokens.headerBg, tint, 0.55)!
        : tokens.headerBg;
    final barColor = mica || frosted
        ? tokens.headerBg.withValues(alpha: LumenMaterial.micaChromeAlpha)
        : tokens.headerBg;
    return Container(
      height: height,
      decoration: topFade && overStage
          ? BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: [
                  gradientBase.withValues(alpha: 0.92),
                  gradientBase.withValues(alpha: 0.40),
                  gradientBase.withValues(alpha: 0),
                ],
                stops: const [0, 0.65, 1],
              ),
            )
          // Off means the bar is fully transparent over the artwork (the
          // original behaviour); it never turns into a solid strip.
          : BoxDecoration(
              color: overStage ? Colors.transparent : barColor,
            ),
      padding: EdgeInsets.only(left: insets.left, right: insets.right),
      child: Stack(
        children: [
          // Everything but the window buttons drags the window; the buttons sit
          // outside the drag area so a press on close never starts a drag.
          Positioned.fill(
            child: shell.dragArea(
              child: Stack(
                children: [
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: MeowTokens.spaceLg,
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          if (isInnerPage(location)) ...[
                            _ToolIcon(
                              icon: Icons.arrow_back_rounded,
                              tooltip: i18n.t('common.back'),
                              overStage: overStage,
                              onTap: () => goBack(context, ref),
                            ),
                            const SizedBox(width: MeowTokens.spaceSm),
                          ],
                          _Brand(overStage: overStage),
                        ],
                      ),
                    ),
                  ),
                  Align(
                    alignment: Alignment.center,
                    child: _NavRow(
                      key: const ValueKey('top-nav-center'),
                      items: centred,
                      location: location,
                      overStage: overStage,
                    ),
                  ),
                  Align(
                    alignment: Alignment.centerRight,
                    // Clear the window buttons: they are painted over the bar
                    // rather than laid out in it, so the tools must make room.
                    child: Padding(
                      padding: EdgeInsets.only(
                        right: MeowTokens.spaceSm +
                            (shell.drawsOwnControls ? WindowButtons.width : 0),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          _ToolIcon(
                            icon: Icons.search,
                            tooltip: i18n.t('nav.search'),
                            overStage: overStage,
                            selected: location.startsWith('/search'),
                            onTap: () => context.go('/search'),
                          ),
                          _ToolIcon(
                            icon: Icons.settings_outlined,
                            tooltip: i18n.t('nav.settings'),
                            overStage: overStage,
                            selected: location.startsWith('/settings'),
                            onTap: () => context.go('/settings'),
                          ),
                          // The switch only exists when the media server is in
                          // play; with `server.enabled: false` it has nothing
                          // to switch between.
                          if (status?.mediaServerEnabled ?? true)
                            _SourceMenu(overStage: overStage),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          if (shell.drawsOwnControls)
            // Flush with the top edge, like the system caption buttons; the
            // bar's own content stays vertically centred. The opaque backing
            // hides DWM's caption glyphs behind the translucent bar.
            Positioned(
              top: 0,
              right: 0,
              child: CaptionBackdrop(
                opaque: mica && !overStage && !frosted,
                color: tokens.headerBg,
                height: height,
                alignment: Alignment.topRight,
                child: WindowButtons(overStage: overStage, height: height),
              ),
            ),
        ],
      ),
    );
  }
}

/// Logo, wordmark and the build tag, flush left.
class _Brand extends ConsumerWidget {
  const _Brand({required this.overStage});

  final bool overStage;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final status = ref.watch(statusProvider);
    final (stageInk, stageInk2) = _stageInk(context);
    final ink = overStage ? stageInk : tokens.headerText;
    final muted = overStage ? stageInk2 : tokens.headerMuted;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: () => context.go('/home'),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            BrandLogo(size: 24, style: status?.icon ?? 'classic'),
            const SizedBox(width: 10),
            Text(
              'MeowFlix',
              style: TextStyle(
                color: ink,
                fontSize: 15,
                fontWeight: FontWeight.w700,
                letterSpacing: 0.2,
              ),
            ),
            if (status != null) ...[
              const SizedBox(width: 8),
              Text(
                status.displayVersion,
                style: TextStyle(
                  color: muted,
                  fontSize: 11,
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// The centred navigation entries.
class _NavRow extends ConsumerWidget {
  const _NavRow({
    super.key,
    required this.items,
    required this.location,
    required this.overStage,
  });

  final List<NavItem> items;
  final String location;
  final bool overStage;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        for (final item in items)
          _NavButton(
            label: i18n.t(item.labelKey),
            active: item.isActive(location),
            overStage: overStage,
            onTap: () => context.go(item.path),
          ),
      ],
    );
  }
}

class _NavButton extends StatefulWidget {
  const _NavButton({
    required this.label,
    required this.active,
    required this.overStage,
    required this.onTap,
  });

  final String label;
  final bool active;
  final bool overStage;
  final VoidCallback onTap;

  @override
  State<_NavButton> createState() => _NavButtonState();
}

class _NavButtonState extends State<_NavButton> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    // R1：选中态是四处允许用金色的场景之一。
    final (_, stageInk2) = _stageInk(context);
    final color = widget.active
        ? p.accent
        : (widget.overStage ? stageInk2 : p.textSecondary);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: AnimatedContainer(
          duration: LumenMotion.base,
          curve: LumenMotion.standard,
          height: LumenSizes.buttonHeightSm,
          margin: const EdgeInsets.symmetric(horizontal: 2),
          padding: const EdgeInsets.symmetric(horizontal: LumenSpace.md),
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: widget.active
                ? p.accentSoft
                : (_hover ? p.hairline : Colors.transparent),
            borderRadius: LumenRadius.rMd,
          ),
          child: AnimatedDefaultTextStyle(
            duration: LumenMotion.base,
            curve: LumenMotion.standard,
            style: LumenType.label.copyWith(
              color: color,
              // AnimatedDefaultTextStyle replaces the ambient default style,
              // which would drop the theme font and fall back to the system
              // face. Carry the ambient family across so the labels keep it.
              fontFamily: DefaultTextStyle.of(context).style.fontFamily,
              fontWeight: FontWeight.w500,
            ),
            child: Text(widget.label),
          ),
        ),
      ),
    );
  }
}

/// A 40×40 tool icon. Its own widget so the stage palette (white icons over
/// artwork) does not depend on the theme's secondary text colour.
class _ToolIcon extends StatefulWidget {
  const _ToolIcon({
    required this.icon,
    required this.tooltip,
    required this.overStage,
    required this.onTap,
    this.selected = false,
  });

  final IconData icon;
  final String tooltip;
  final bool overStage;
  final bool selected;
  final VoidCallback onTap;

  @override
  State<_ToolIcon> createState() => _ToolIconState();
}

class _ToolIconState extends State<_ToolIcon> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final p = LumenPalette.of(context);
    final (stageInk, stageInk2) = _stageInk(context);
    final color = widget.selected
        ? p.accent
        : (_hover
            ? (widget.overStage ? stageInk : p.textPrimary)
            : (widget.overStage ? stageInk2 : tokens.muted));
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: Tooltip(
          message: widget.tooltip,
          waitDuration: const Duration(milliseconds: 500),
          child: AnimatedContainer(
            duration: LumenMotion.fast,
            curve: LumenMotion.standard,
            width: 40,
            height: 40,
            margin: const EdgeInsets.symmetric(horizontal: 2),
            alignment: Alignment.center,
            decoration: BoxDecoration(
              // Spec §3.2: a 6% white wash, translucent over both the paper
              // bar and the artwork, instead of an opaque grey disc.
              color: widget.selected
                  ? p.accentSoft
                  : (_hover ? p.hairline : Colors.transparent),
              shape: BoxShape.circle,
            ),
            child: Icon(
              widget.icon,
              size: 19,
              color: color,
            ),
          ),
        ),
      ),
    );
  }
}

/// The library button: a menu with the local index and every saved media
/// server. Picking a server also makes it the daemon's current one, which is
/// the same runtime switch the settings page performs. The menu itself is
/// shared with the side rail.
class _SourceMenu extends ConsumerWidget {
  const _SourceMenu({required this.overStage});

  final bool overStage;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i18n = ref.watch(i18nProvider);
    return SourceMenu(
      trigger: (context, open, toggle, useLib, saved) {
        final current = saved?.selected?.name ??
            ((saved?.configName.isNotEmpty ?? false)
                ? saved!.configName
                : (saved?.configAddress ?? ''));
        final label = useLib
            ? (current.isEmpty ? i18n.t('shell.mediaServer') : current)
            : i18n.t('shell.localLibrary');
        return useLib
            ? _SourceIcon(
                serverId: saved?.selected?.id ?? 0,
                version: saved?.selected?.address ?? saved?.configAddress ?? '',
                type: saved?.selected?.type ?? saved?.configType ?? 'emby',
                tooltip: label,
                overStage: overStage,
                selected: open,
                onTap: toggle,
              )
            : _ToolIcon(
                icon: Icons.video_library_outlined,
                tooltip: label,
                overStage: overStage,
                selected: open,
                onTap: toggle,
              );
      },
    );
  }
}

/// The source trigger for a media-server library: the server's avatar or
/// splashscreen, then its favicon, then a type letter badge (E/J/P).
class _SourceIcon extends ConsumerStatefulWidget {
  const _SourceIcon({
    required this.serverId,
    required this.version,
    required this.type,
    required this.tooltip,
    required this.overStage,
    required this.selected,
    required this.onTap,
  });

  final int serverId;

  /// Server address, used as a cache-busting query so editing the address (or
  /// pointing at a new avatar) refreshes the icon.
  final String version;
  final String type;
  final String tooltip;
  final bool overStage;
  final bool selected;
  final VoidCallback onTap;

  @override
  ConsumerState<_SourceIcon> createState() => _SourceIconState();
}

class _SourceIconState extends ConsumerState<_SourceIcon> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    final p = LumenPalette.of(context);
    final (stageInk, stageInk2) = _stageInk(context);
    final color = widget.selected
        ? p.accent
        : (_hover
              ? (widget.overStage ? stageInk : p.textPrimary)
              : (widget.overStage ? stageInk2 : tokens.muted));
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        onTap: widget.onTap,
        child: Tooltip(
          message: widget.tooltip,
          waitDuration: const Duration(milliseconds: 500),
          child: AnimatedContainer(
            duration: LumenMotion.fast,
            curve: LumenMotion.standard,
            width: 40,
            height: 40,
            margin: const EdgeInsets.symmetric(horizontal: 2),
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: widget.selected
                  ? p.accentSoft
                  : (_hover ? p.hairline : Colors.transparent),
              shape: BoxShape.circle,
            ),
            child: ClipOval(
              child: MeowImage(
                ref: ImageRef(
                  path:
                      '/api/emby/server/${widget.serverId}/image'
                      '?v=${Uri.encodeComponent(widget.version)}',
                ),
                width: 24,
                height: 24,
                fallback: _TypeBadge(type: widget.type, color: color),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// The letter badge shown when a server has no usable image.
class _TypeBadge extends StatelessWidget {
  const _TypeBadge({required this.type, required this.color});

  final String type;
  final Color color;

  String get _letter => switch (type.toLowerCase()) {
        'jellyfin' => 'J',
        'plex' => 'P',
        'emby' => 'E',
        _ => 'L',
      };

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      width: 20,
      height: 20,
      decoration: BoxDecoration(
        color: p.raised,
        borderRadius: BorderRadius.circular(5),
        border: Border.all(color: p.hairline),
      ),
      alignment: Alignment.center,
      child: Text(
        _letter,
        style: TextStyle(
          color: color,
          fontSize: 11,
          fontWeight: FontWeight.w700,
          height: 1,
        ),
      ),
    );
  }
}
