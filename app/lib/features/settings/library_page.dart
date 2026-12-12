import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

/// Local library settings: the home shelf list plus the artwork treatment.
/// The shelf list replaces the old "switch + comma box": each row shows the
/// shelf, its kind, how many titles it will show, and can be reordered,
/// disabled or (for genre shelves) re-pointed at a different genre.
class LibrarySettingsPage extends SettingsTab {
  const LibrarySettingsPage({super.key});

  @override
  ConsumerState<LibrarySettingsPage> createState() => _LibraryState();
}

class _LibraryState extends SettingsTabState<LibrarySettingsPage> {
  @override
  List<String> get sectionNames => const ['library'];

  /// The working copy of `library.shelves`, seeded from the draft on first
  /// build. Null until then; kept across rebuilds so reorders do not reset.
  List<Map<String, dynamic>>? _shelves;

  static const _fixedKinds = ['continue', 'recent', 'favorites', 'collections', 'top'];

  List<Map<String, dynamic>> _readShelves(SettingsDraft draft) {
    final raw = draft.get<List<dynamic>>('library', 'shelves', const []);
    if (raw.isNotEmpty) {
      return raw
          .whereType<Map>()
          .map((m) => Map<String, dynamic>.from(m))
          .toList();
    }
    // No shelves saved yet: rebuild the default order from the old keys so the
    // list is not empty the first time it is opened.
    final out = <Map<String, dynamic>>[
      {'kind': 'continue'},
      {'kind': 'recent'},
      {'kind': 'favorites'},
      {'kind': 'collections'},
    ];
    for (final g in draft.getComma('library', 'genre_rows').split(',')) {
      final t = g.trim();
      if (t.isNotEmpty) out.add({'kind': 'genre', 'genre': t});
    }
    out.add({'kind': 'top'});
    return out;
  }

  void _commit(SettingsDraft draft) {
    draft.set('library', 'shelves', _shelves);
  }

  String _shelfName(I18n i18n, Map<String, dynamic> s) {
    final kind = s['kind'] as String? ?? '';
    if (kind == 'genre') {
      final g = s['genre'] as String? ?? '';
      return g.isEmpty ? i18n.t('settings.shelf.genre') : g;
    }
    return i18n.t('settings.shelf.$kind');
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final shelves = _shelves ??= _readShelves(draft);
    final counts = ref.watch(localShelvesProvider).asData?.value ?? const {};
    final genres = ref.watch(localGenresProvider).asData?.value ?? const [];

    void update(VoidCallback change) {
      setState(() {
        change();
        _commit(draft);
      });
    }

    final rows = <Widget>[];
    for (var i = 0; i < shelves.length; i++) {
      final s = shelves[i];
      final kind = s['kind'] as String? ?? '';
      final isGenre = kind == 'genre';
      final genre = s['genre'] as String? ?? '';
      final count = counts[isGenre ? 'genre:$genre' : kind] ?? 0;
      final badge = i18n.t(isGenre ? 'settings.shelf.type' : 'settings.shelf.fixed');
      final enabled = s['enabled'] != false;

      Widget? genreSelect;
      if (isGenre) {
        genreSelect = SizedBox(
          width: 150,
          child: SettingsSelect<String>(
            value: genre,
            options: [
              if (genre.isNotEmpty && !genres.contains(genre)) (genre, genre),
              for (final g in genres) (g, g),
            ],
            onChanged: (g) => update(() => s['genre'] = g),
          ),
        );
      }

      rows.add(
        SettingsRow(
          leading: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              _ArrowButton(
                icon: Icons.keyboard_arrow_up,
                tooltip: i18n.t('settings.shelf.moveUp'),
                enabled: i > 0,
                onTap: () => update(() {
                  final item = shelves.removeAt(i);
                  shelves.insert(i - 1, item);
                }),
              ),
              _ArrowButton(
                icon: Icons.keyboard_arrow_down,
                tooltip: i18n.t('settings.shelf.moveDown'),
                enabled: i < shelves.length - 1,
                onTap: () => update(() {
                  final item = shelves.removeAt(i);
                  shelves.insert(i + 1, item);
                }),
              ),
            ],
          ),
          label: _shelfName(i18n, s),
          helper: '$badge · ${i18n.t('settings.shelf.count', {'n': count})}',
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (genreSelect != null) ...[genreSelect, const SizedBox(width: 8)],
              if (isGenre)
                IconButton(
                  tooltip: i18n.t('settings.shelf.remove'),
                  icon: const Icon(Icons.close, size: 18),
                  onPressed: () => update(() => shelves.removeAt(i)),
                ),
              // Fixed shelves are hidden, never deleted: the switch writes
              // enabled: false and the row keeps its place in the list.
              LumenSwitch(
                value: enabled,
                onChanged: (v) => update(() {
                  if (v) {
                    s.remove('enabled');
                  } else {
                    s['enabled'] = false;
                  }
                }),
              ),
            ],
          ),
        ),
      );
    }

    // "Add shelf" row: fixed shelves that are not shown, plus genres that are
    // not already a shelf.
    final present = shelves.map((s) => s['kind'] == 'genre'
        ? 'genre:${s['genre']}'
        : s['kind']).toSet();
    final candidates = <(String, String)>[
      ('', i18n.t('settings.shelf.add')),
      for (final k in _fixedKinds)
        if (!present.contains(k)) (k, i18n.t('settings.shelf.$k')),
      for (final g in genres)
        if (!present.contains('genre:$g')) ('genre:$g', '${i18n.t('settings.shelf.genre')} · $g'),
    ];
    rows.add(
      SettingsRow(
        label: i18n.t('settings.shelf.add'),
        helper: i18n.t('settings.shelf.hint'),
        child: SettingsSelect<String>(
          value: '',
          options: candidates,
          onChanged: (key) {
            if (key.isEmpty) return;
            update(() {
              if (key.startsWith('genre:')) {
                shelves.add({'kind': 'genre', 'genre': key.substring(6)});
              } else {
                shelves.add({'kind': key});
              }
            });
          },
        ),
      ),
    );

    return [
      SettingsSection(title: i18n.t('settings.libraryLayout'), children: [
        SettingsField(
          label: i18n.t('settings.ambient'),
          child: SettingsSelect<String>(
            // Older configs may hold dark/light; both read as "theme".
            value: draft.get('library', 'ambient', 'follow') == 'follow'
                ? 'follow'
                : 'theme',
            options: [
              for (final v in ['follow', 'theme']) (v, i18n.t('option.$v')),
            ],
            onChanged: (v) => setState(() => draft.set('library', 'ambient', v)),
          ),
        ),
        SettingsToggle(
          label: i18n.t('settings.topFade'),
          value: draft.get('library', 'top_fade', true),
          onChanged: (v) => setState(() => draft.set('library', 'top_fade', v)),
        ),
      ]),
      SettingsSection(title: i18n.t('settings.shelves'), children: rows),
      SettingsSection(title: i18n.t('settings.navGenres'), children: [
        SettingsField(
          label: i18n.t('settings.navGenres'),
          helper: i18n.t('settings.commaHint'),
          child: SettingsTextField(
            value: draft.getComma('library', 'nav_genres'),
            hint: '动作, 剧情',
            onChanged: (v) =>
                setState(() => draft.setComma('library', 'nav_genres', v)),
          ),
        ),
      ]),
    ];
  }
}

/// A compact reorder arrow. Disabled at the ends of the list.
class _ArrowButton extends StatelessWidget {
  const _ArrowButton({
    required this.icon,
    required this.tooltip,
    required this.enabled,
    required this.onTap,
  });

  final IconData icon;
  final String tooltip;
  final bool enabled;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: enabled ? onTap : null,
        borderRadius: BorderRadius.circular(4),
        child: Padding(
          padding: const EdgeInsets.all(2),
          child: Icon(
            icon,
            size: 18,
            color: enabled ? p.textSecondary : p.textTertiary.withValues(alpha: 0.4),
          ),
        ),
      ),
    );
  }
}
