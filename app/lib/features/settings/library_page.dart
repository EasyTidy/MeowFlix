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

  /// One shelf's identity: its kind, or kind plus genre for genre rows. Used
  /// both to dedupe the add-menu and to key the reorderable rows.
  static String _shelfKey(Map<String, dynamic> s) {
    final kind = s['kind'] as String? ?? '';
    return kind == 'genre' ? 'genre:${s['genre']}' : kind;
  }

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
      final limit = (s['limit'] as num?)?.toInt() ?? _defaultShelfLimit;
      // The design's count is what the row will actually show, not the size of
      // the library behind it: a 509-title recent list capped at 18 reads
      // "18 部". Collections have no cap, so they keep their own total.
      final shown = kind == 'collections' || count <= limit ? count : limit;
      final badge = i18n.t(isGenre ? 'settings.shelf.type' : 'settings.shelf.fixed');
      final enabled = s['enabled'] != false;

      // The design puts one optional dropdown per row: the genre for a genre
      // shelf, the row cap for 最近添加. Everything else keeps just its count.
      Widget? picker;
      if (isGenre) {
        picker = SizedBox(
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
      } else if (kind == 'recent') {
        picker = SizedBox(
          width: 132,
          child: SettingsSelect<int>(
            value: limit,
            options: [
              for (final n in {..._shelfLimits, limit})
                (n, i18n.t('settings.shelf.limitMax', {'n': n})),
            ],
            onChanged: (n) => update(() => s['limit'] = n),
          ),
        );
      }

      rows.add(
        SettingsRow(
          leading: SettingsDragHandle(
            index: i,
            tooltip: i18n.t('settings.shelf.drag'),
          ),
          label: _shelfName(i18n, s),
          badge: badge,
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (picker != null) ...[picker, const SizedBox(width: 12)],
              // Collections count in "个" (one collection holds several films),
              // every other shelf counts titles.
              _ShelfCount(
                label: i18n.t(
                  kind == 'collections'
                      ? 'settings.shelf.countItems'
                      : 'settings.shelf.count',
                  {'n': shown},
                ),
              ),
              if (isGenre)
                SizedBox(
                  width: 36,
                  child: IconButton(
                    tooltip: i18n.t('settings.shelf.remove'),
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints.tightFor(
                      width: 26,
                      height: 26,
                    ),
                    icon: const Icon(Icons.close, size: 16),
                    onPressed: () => update(() => shelves.removeAt(i)),
                  ),
                )
              else
                // Same slot as the genre rows' remove button so every switch
                // in the list lines up.
                const SizedBox(width: 36),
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

    // "添加类型货架": the fixed shelves always exist, so the only thing a shelf
    // list grows by is another genre row. Genres already on the list are not
    // offered twice.
    final present = shelves.map(_shelfKey).toSet();
    final spare = [
      for (final g in genres)
        if (!present.contains('genre:$g')) g,
    ];
    final addRow = Padding(
      padding: const EdgeInsets.only(left: 4, bottom: 2),
      child: Align(
        alignment: Alignment.centerLeft,
        child: _AddGenreButton(
          enabled: spare.isNotEmpty,
          label: i18n.t('settings.shelf.addGenre'),
          onPick: (genre) => update(
            () => shelves.add({'kind': 'genre', 'genre': genre}),
          ),
          genres: spare,
        ),
      ),
    );
    final hintRow = Padding(
      padding: const EdgeInsets.fromLTRB(12, 2, 12, 12),
      child: Text(
        i18n.t('settings.shelf.hint'),
        style: SettingsText.secondary(context),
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
      SettingsSection(
        title: i18n.t('settings.shelves'),
        body: SettingsReorder(
          itemCount: rows.length,
          itemKey: (i) => ValueKey(_shelfKey(shelves[i])),
          itemBuilder: (context, i) => rows[i],
          onReorderItem: (oldIndex, newIndex) => update(() {
            final item = shelves.removeAt(oldIndex);
            shelves.insert(newIndex, item);
          }),
          trailing: [addRow, hintRow],
        ),
      ),
    ];
  }
}

/// The row cap dropdown for 最近添加: the daemon shows 12 by default.
const _defaultShelfLimit = 12;
const _shelfLimits = [6, 12, 18, 24, 30];

/// The count at the right of a shelf row, right-aligned and tabular so the
/// numbers line up down the list even when the widths differ.
class _ShelfCount extends StatelessWidget {
  const _ShelfCount({required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: 64,
      child: Text(
        label,
        textAlign: TextAlign.right,
        style: SettingsText.secondary(context).copyWith(
          fontFeatures: const [FontFeature.tabularFigures()],
        ),
      ),
    );
  }
}

/// "+ 添加类型货架": a quiet text button that opens the list of genres not on
/// the shelf list yet.
class _AddGenreButton extends StatelessWidget {
  const _AddGenreButton({
    required this.enabled,
    required this.label,
    required this.genres,
    required this.onPick,
  });

  final bool enabled;
  final String label;
  final List<String> genres;
  final ValueChanged<String> onPick;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    final ink = enabled ? p.textSecondary : p.textTertiary;
    return LumenMenuAnchor(
      width: 200,
      trigger: (open) => MouseRegion(
        cursor: enabled ? SystemMouseCursors.click : SystemMouseCursors.basic,
        child: GestureDetector(
          onTap: enabled ? open : null,
          child: Container(
            height: 38,
            padding: const EdgeInsets.symmetric(horizontal: 12),
            alignment: Alignment.centerLeft,
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                Icon(Icons.add, size: 17, color: ink),
                const SizedBox(width: 8),
                Text(
                  label,
                  style: SettingsText.body(context).copyWith(color: ink),
                ),
              ],
            ),
          ),
        ),
      ),
      menu: (close) => Padding(
        padding: const EdgeInsets.all(LumenSpace.xs),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            for (final genre in genres)
              _GenreOption(
                label: genre,
                onTap: () {
                  close();
                  onPick(genre);
                },
              ),
          ],
        ),
      ),
    );
  }
}

class _GenreOption extends StatefulWidget {
  const _GenreOption({required this.label, required this.onTap});

  final String label;
  final VoidCallback onTap;

  @override
  State<_GenreOption> createState() => _GenreOptionState();
}

class _GenreOptionState extends State<_GenreOption> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: widget.onTap,
        child: Container(
          height: 38,
          padding: const EdgeInsets.symmetric(horizontal: LumenSpace.sm),
          alignment: Alignment.centerLeft,
          decoration: BoxDecoration(
            color: _hover ? p.hairline : null,
            borderRadius: LumenRadius.rXs,
          ),
          child: Text(
            widget.label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: SettingsText.body(context),
          ),
        ),
      ),
    );
  }
}

