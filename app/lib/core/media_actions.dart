import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'models/api_error.dart';
import 'models/media.dart';
import 'providers.dart';

/// Plays [item] from the shell's current source and reports failures inline.
///
/// Shared by the hero and the card hover buttons so every play entry point
/// behaves the same; the daemon owns resume semantics, so a resumable item
/// continues where it left off and anything else starts over.
Future<void> playMedia(
  BuildContext context,
  WidgetRef ref,
  MediaItem item,
) async {
  try {
    await ref
        .read(mediaSourceProvider)
        .play(item.id, fromStart: !item.resumable);
  } on Object catch (error) {
    if (!context.mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(friendlyError(error))));
  }
}
