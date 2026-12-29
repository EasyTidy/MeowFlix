import 'package:file_selector/file_selector.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/providers.dart';
import 'settings_widgets.dart';

/// The native picker is offered only for a specific driver, not for "auto".
class CastPlayerField extends ConsumerWidget {
  const CastPlayerField({
    super.key,
    required this.value,
    required this.onChanged,
  });
  final String value;
  final void Function(String driver, String? path) onChanged;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final i = ref.watch(i18nProvider);
    return SettingsField(
      label: i.t('cast.player'),
      helper: value == 'potplayer' ? i.t('cast.limited') : null,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SettingsSelect<String>(
            value: value,
            options: [
              ('', i.t('cast.inherit')),
              ('auto', i.t('option.auto')),
              ('mpv', 'mpv'),
              ('vlc', 'VLC'),
              ('mpc-hc', 'MPC-HC'),
              ('potplayer', 'PotPlayer'),
            ],
            onChanged: (v) => onChanged(v, null),
          ),
          if (value.isNotEmpty && value != 'auto')
            TextButton.icon(
              icon: const Icon(Icons.folder_open_outlined),
              label: Text(i.t('cast.pick', {'player': value})),
              onPressed: () async {
                final file = await openFile();
                if (context.mounted && file != null) {
                  onChanged(value, file.path);
                }
              },
            ),
        ],
      ),
    );
  }
}
