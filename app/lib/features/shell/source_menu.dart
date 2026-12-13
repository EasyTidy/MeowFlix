import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../core/models/emby_server.dart';
import '../../core/providers.dart';
import '../../core/source/media_source.dart';
import '../../core/theme/lumen.dart';
import '../../core/theme/tokens.dart';

/// Builds the button that opens the source menu. The menu itself owns the
/// overlay and the switch, so a trigger only has to look right.
typedef SourceMenuTrigger =
    Widget Function(
      BuildContext context,
      bool open,
      VoidCallback toggle,
      bool useLib,
      EmbyServers? saved,
    );

/// The library source picker: the local index plus every saved media server.
/// Shared by the top bar's icon and the side rail's segmented control so both
/// switch sources through the same code path.
class SourceMenu extends ConsumerStatefulWidget {
  const SourceMenu({
    super.key,
    required this.trigger,
    this.alignRight = true,
    this.showAddServer = false,
  });

  final SourceMenuTrigger trigger;

  /// Anchor the menu to the trigger's right edge (top bar) or its left edge
  /// (the rail, where the trigger is full width).
  final bool alignRight;

  /// Offer "add server…" at the bottom of the menu, which opens the settings
  /// page. The rail's collapsed icon needs it because the rail has no other
  /// route to the server list.
  final bool showAddServer;

  @override
  ConsumerState<SourceMenu> createState() => _SourceMenuState();
}

class _SourceMenuState extends ConsumerState<SourceMenu> {
  static const _width = 260.0;
  static const _rowHeight = 44.0;

  final _link = LayerLink();
  final _portal = OverlayPortalController();

  bool get _open => _portal.isShowing;

  void _toggle() => _open ? _portal.hide() : _portal.show();

  void _pickLocal() {
    _portal.hide();
    ref.read(sourceModeProvider.notifier).set(SourceMode.local);
    ref.invalidate(mediaSourceProvider);
  }

  /// The daemon is connected to the media server named only in the config
  /// file (no saved-server row). It can still be read through the library
  /// API, so pin the lib source instead of leaving the entry dead.
  void _pickConfigServer() {
    _portal.hide();
    ref.read(sourceModeProvider.notifier).set(SourceMode.lib);
    ref.invalidate(mediaSourceProvider);
  }

  Future<void> _pickServer(EmbyServers saved, EmbyServer server) async {
    _portal.hide();
    final mode = ref.read(sourceModeProvider);
    // Already reading this server: only the pinned mode needs fixing.
    if (mode != SourceMode.lib) {
      ref.read(sourceModeProvider.notifier).set(SourceMode.lib);
    }
    if (saved.currentId == server.id) {
      ref.invalidate(mediaSourceProvider);
      return;
    }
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

  void _openServerSettings() {
    _portal.hide();
    GoRouter.of(context).go('/settings');
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    final useLib = ref.watch(useLibSourceProvider);
    final saved = ref.watch(embyServersProvider).value;
    final servers = saved?.servers ?? const <EmbyServer>[];
    final configLabel = (saved?.configName.isNotEmpty ?? false)
        ? saved!.configName
        : (saved?.configAddress ?? '');

    final rows = <Widget>[
      _SourceRow(
        label: i18n.t('shell.localLibrary'),
        selected: !useLib,
        onTap: _pickLocal,
      ),
      const SizedBox(height: 4),
      Container(
        height: 1,
        margin: const EdgeInsets.symmetric(horizontal: 10),
        color: tokens.border,
      ),
      const SizedBox(height: 4),
      if (servers.isEmpty)
        _SourceRow(
          label: configLabel.isNotEmpty
              ? configLabel
              : i18n.t('settings.sourceNotConnected'),
          selected: useLib && configLabel.isNotEmpty,
          // The daemon reads the config-file server through the same library
          // API, so this row can still switch the shell to it.
          onTap: (saved?.configAddress.isNotEmpty ?? false)
              ? _pickConfigServer
              : null,
        )
      else
        for (final server in servers)
          _SourceRow(
            label: server.name,
            detail: server.address,
            selected: useLib && saved?.currentId == server.id,
            onTap: () => _pickServer(saved!, server),
          ),
      if (widget.showAddServer) ...[
        const SizedBox(height: 4),
        Container(
          height: 1,
          margin: const EdgeInsets.symmetric(horizontal: 10),
          color: tokens.border,
        ),
        const SizedBox(height: 4),
        _SourceRow(
          label: i18n.t('settings.addServer'),
          selected: false,
          onTap: _openServerSettings,
        ),
      ],
    ];

    return OverlayPortal(
      controller: _portal,
      overlayLocation: OverlayChildLocation.rootOverlay,
      overlayChildBuilder: (context) => Stack(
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
            targetAnchor: widget.alignRight
                ? Alignment.bottomRight
                : Alignment.bottomLeft,
            followerAnchor: widget.alignRight
                ? Alignment.topRight
                : Alignment.topLeft,
            offset: const Offset(0, LumenSpace.sm),
            child: _SourceCard(rows: rows),
          ),
        ],
      ),
      child: CompositedTransformTarget(
        link: _link,
        child: widget.trigger(context, _open, _toggle, useLib, saved),
      ),
    );
  }
}

class _SourceCard extends StatelessWidget {
  const _SourceCard({required this.rows});

  final List<Widget> rows;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      width: _SourceMenuState._width,
      padding: const EdgeInsets.symmetric(vertical: 6),
      decoration: BoxDecoration(
        color: p.overlay,
        borderRadius: LumenRadius.rSm,
        border: Border.all(color: p.hairline),
        boxShadow: LumenShadow.e3,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: rows,
      ),
    );
  }
}

class _SourceRow extends StatefulWidget {
  const _SourceRow({
    required this.label,
    required this.selected,
    required this.onTap,
    this.detail,
  });

  final String label;
  final String? detail;
  final bool selected;
  final VoidCallback? onTap;

  @override
  State<_SourceRow> createState() => _SourceRowState();
}

class _SourceRowState extends State<_SourceRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final enabled = widget.onTap != null;
    final ink = widget.selected
        ? p.accent
        : (enabled ? p.textPrimary : p.textTertiary);
    return MouseRegion(
      cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.onTap,
        child: Container(
          height: _SourceMenuState._rowHeight,
          margin: const EdgeInsets.symmetric(horizontal: 6),
          padding: const EdgeInsets.symmetric(horizontal: LumenSpace.sm),
          decoration: BoxDecoration(
            color: _hover && enabled ? p.hairline : null,
            borderRadius: LumenRadius.rSm,
          ),
          child: Row(
            children: [
              SizedBox(
                width: 24,
                child: widget.selected
                    ? Icon(Icons.check, size: 16, color: p.accent)
                    : null,
              ),
              Expanded(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      widget.label,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: LumenType.body.copyWith(color: ink),
                    ),
                    if (widget.detail case final detail? when detail.isNotEmpty)
                      Text(
                        detail,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: LumenType.caption
                            .copyWith(color: p.textTertiary),
                      ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
