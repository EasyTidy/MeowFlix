import 'dart:async';

import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/models/api_error.dart';
import '../../core/models/discovered_server.dart';
import '../../core/models/emby_server.dart';
import '../../core/models/status.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../settings/cast_player_field.dart';
import '../settings/server_connection.dart';
import '../settings/settings_widgets.dart';
import 'onboarding_controller.dart';

part 'connect_server_step.dart';
part 'cast_ready_step.dart';

class OnboardingPage extends ConsumerStatefulWidget {
  const OnboardingPage({super.key, this.fromHome = false});
  final bool fromHome;
  @override
  ConsumerState<OnboardingPage> createState() => _OnboardingPageState();
}

class _OnboardingPageState extends ConsumerState<OnboardingPage> {
  bool _busy = false;
  String? _error;
  OnboardingController get _controller =>
      OnboardingController(ref.read(apiClientProvider));

  Future<void> _run(Future<void> Function() work) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await work();
    } on Object catch (e) {
      if (mounted) setState(() => _error = friendlyError(e));
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _connect(Map<String, dynamic> body) => _run(() async {
    await _controller.connect(body);
    if (!mounted) return;
    ref.invalidate(embyServersProvider);
    ref.invalidate(mediaSourceProvider);
    ref.read(configDocProvider.notifier).apply(null);
    ref.invalidate(configProvider);
    await _controller.mark('configured');
  });

  Future<void> _leave(String action) => _run(() async {
    try {
      await _controller.mark(action);
    } finally {
      if (mounted) {
        context.go(
          action == 'local'
              ? '/settings/library'
              : widget.fromHome
              ? '/home'
              : '/settings',
        );
      }
    }
  });

  @override
  Widget build(BuildContext context) {
    final i = ref.watch(i18nProvider);
    final data = ref.watch(embyServersProvider);
    final server = data.value == null ? null : activeServer(data.value!);
    final cast = ref.watch(statusProvider)?.cast;
    final driver =
        ref.watch(configProvider).value?.section('players')['cast'] as String?;
    return SingleChildScrollView(
      padding: const EdgeInsets.all(24),
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 700),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text(i.t('cast.quick'), style: LumenType.title),
              const SizedBox(height: 6),
              Text(i.t('cast.intro'), style: SettingsText.secondary(context)),
              const SizedBox(height: 20),
              if (data.hasError) ...[
                SettingsNotice(text: friendlyError(data.error!), error: true),
                TextButton(
                  onPressed: () => ref.invalidate(embyServersProvider),
                  child: Text(i.t('common.retry')),
                ),
              ] else if (data.value == null)
                const LinearProgressIndicator()
              else if (server == null)
                _ConnectServerStep(busy: _busy, onSubmit: _connect)
              else
                _CastReadyStep(
                  key: ValueKey((server.id, server.address)),
                  server: server,
                ),
              SettingsSection(
                title: i.t('cast.player'),
                body: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 16,
                    vertical: 8,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Wrap(
                        alignment: WrapAlignment.spaceBetween,
                        crossAxisAlignment: WrapCrossAlignment.center,
                        children: [
                          Text(
                            cast?.available == true
                                ? i.t('cast.detected', {'player': cast!.player})
                                : i.t('cast.missing'),
                            style: LumenType.body,
                          ),
                          TextButton.icon(
                            icon: const Icon(Icons.refresh),
                            label: Text(i.t('cast.rescan')),
                            onPressed: _busy
                                ? null
                                : () => _run(() async {
                                    await ref
                                        .read(apiClientProvider)
                                        .get<Map<String, dynamic>>(
                                          'api/players/detect',
                                        );
                                  }),
                          ),
                        ],
                      ),
                      if (cast?.player == 'potplayer' && driver != 'potplayer')
                        SettingsNotice(text: i.t('cast.limited')),
                      IgnorePointer(
                        ignoring: _busy,
                        child: CastPlayerField(
                          value: driver ?? '',
                          onChanged: (v, path) => _run(() async {
                            await _controller.selectPlayer(v, path);
                            if (!mounted) return;
                            ref.read(configDocProvider.notifier).apply(null);
                            ref.invalidate(configProvider);
                          }),
                        ),
                      ),
                      if (cast?.available != true)
                        Text(
                          i.t('cast.fixPlayer'),
                          style: SettingsText.secondary(context),
                        ),
                    ],
                  ),
                ),
              ),
              if (_error != null) SettingsNotice(text: _error!, error: true),
              Wrap(
                spacing: 12,
                runSpacing: 8,
                children: [
                  if (server == null) ...[
                    TextButton(
                      onPressed: _busy ? null : () => _leave('local'),
                      child: Text(i.t('cast.onlyLocal')),
                    ),
                    TextButton(
                      onPressed: _busy ? null : () => _leave('skipped'),
                      child: Text(i.t('cast.later')),
                    ),
                  ] else ...[
                    LumenButton(
                      label: i.t('cast.home'),
                      onPressed: () => context.go('/home'),
                    ),
                    TextButton(
                      onPressed: () => context.go('/settings/library'),
                      child: Text(i.t('cast.addLibrary')),
                    ),
                    TextButton(
                      onPressed: () => context.go('/settings/emby'),
                      child: Text(i.t('settings.server')),
                    ),
                  ],
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
