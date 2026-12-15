import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/theme/tokens.dart';

/// A thin strip above the content that reports connection and daemon
/// problems. It replaces the old page's polling-driven status text.
class StatusBanner extends ConsumerWidget {
  const StatusBanner({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final connection = ref.watch(connectionProvider);
    final status = ref.watch(statusProvider);
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;

    final (String? text, Color color) = switch (connection) {
      StreamState.lost => (i18n.t('shell.connectionLost'), tokens.warn),
      StreamState.versionMismatch => (
          i18n.t('shell.versionMismatch'),
          tokens.err,
        ),
      _ when status?.state == 'config_error' =>
        (status?.error ?? 'config_error', tokens.err),
      _ when status?.state == 'retrying' => (status?.error ?? 'retrying', tokens.warn),
      _ => (null, tokens.ok),
    };
    if (text == null) return const SizedBox.shrink();

    return Container(
      width: double.infinity,
      color: color.withValues(alpha: 0.12),
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
      child: Row(
        children: [
          Icon(Icons.info_outline, size: 14, color: color),
          const SizedBox(width: 8),
          Expanded(
            child: Text(text, style: TextStyle(color: color, fontSize: 12)),
          ),
        ],
      ),
    );
  }
}
