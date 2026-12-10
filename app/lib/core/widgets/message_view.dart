import 'package:material_ui/material_ui.dart';

import '../theme/tokens.dart';

/// The `.state` block from 12-ui-component-design: a paper-2 panel with the
/// icon, a 17px title, a readable detail paragraph and an optional action.
class MessageView extends StatelessWidget {
  const MessageView({
    super.key,
    required this.icon,
    required this.text,
    this.detail,
    this.action,
  });

  final IconData icon;
  final String text;
  final String? detail;
  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 560),
        child: Container(
          padding: const EdgeInsets.symmetric(
            horizontal: MeowTokens.spaceXl,
            vertical: MeowTokens.space2xl,
          ),
          decoration: BoxDecoration(
            color: tokens.card,
            borderRadius: BorderRadius.circular(MeowTokens.radiusLg),
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(icon, size: 28, color: tokens.muted),
              const SizedBox(height: MeowTokens.spaceSm),
              Text(
                text,
                style: TextStyle(
                  color: tokens.text,
                  fontSize: MeowTokens.textMd,
                  fontWeight: FontWeight.w600,
                ),
              ),
              if (detail != null) ...[
                const SizedBox(height: MeowTokens.space2xs),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 420),
                  child: Text(
                    detail!,
                    maxLines: 4,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      color: tokens.muted,
                      fontSize: MeowTokens.textSm,
                      height: 1.6,
                    ),
                  ),
                ),
              ],
              if (action != null) ...[
                const SizedBox(height: MeowTokens.spaceMd),
                action!,
              ],
            ],
          ),
        ),
      ),
    );
  }
}
