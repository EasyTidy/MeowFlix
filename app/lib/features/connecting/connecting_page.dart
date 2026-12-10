import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';

/// Shown while the shell waits for the daemon (startup, or after the daemon
/// restarted). Mirrors step 6 of the startup sequence: wait up to 45 s, then
/// exit.
class ConnectingPage extends ConsumerWidget {
  const ConnectingPage({
    super.key,
    required this.language,
    this.reason,
    this.failed = false,
    this.onRetry,
  });

  final String language;
  final String? reason;
  final bool failed;
  final VoidCallback? onRetry;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final tokens = context.tokens;
    final i18n = I18n(language);
    return Scaffold(
      backgroundColor: tokens.bg,
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 56,
              height: 56,
              decoration: const BoxDecoration(
                gradient: MeowTokens.brandGradient,
                shape: BoxShape.circle,
              ),
            ),
            const SizedBox(height: 20),
            Text(
              i18n.t('shell.waitingDaemon'),
              style: TextStyle(color: tokens.text, fontSize: 16),
            ),
            const SizedBox(height: 8),
            if (reason != null)
              Text(reason!, style: TextStyle(color: tokens.muted, fontSize: 12)),
            const SizedBox(height: 20),
            if (!failed)
              const SizedBox(
                width: 120,
                child: LinearProgressIndicator(minHeight: 3),
              ),
            if (failed && onRetry != null) ...[
              LumenButton(
                label: i18n.t('common.retry'),
                onPressed: onRetry,
              ),
            ],
          ],
        ),
      ),
    );
  }
}
