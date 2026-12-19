import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/image/image_cache.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';

/// Edit the metadata stored locally for a library item. Fields the scraper
/// does not fetch yet (original title, studios, tags, per-item metadata
/// settings, ...) are intentionally left out.
Future<bool?> showEditMetadataDialog(BuildContext context, MediaItem item) {
  return showDialog<bool>(
    context: context,
    builder: (_) => _EditMetadataDialog(item: item),
  );
}

class _PersonDraft {
  _PersonDraft({String name = '', String role = '', this.profile})
    : nameCtrl = TextEditingController(text: name),
      roleCtrl = TextEditingController(text: role);

  final TextEditingController nameCtrl;
  final TextEditingController roleCtrl;
  final ImageRef? profile;

  void dispose() {
    nameCtrl.dispose();
    roleCtrl.dispose();
  }
}

class _EditMetadataDialog extends ConsumerStatefulWidget {
  const _EditMetadataDialog({required this.item});

  final MediaItem item;

  @override
  ConsumerState<_EditMetadataDialog> createState() =>
      _EditMetadataDialogState();
}

class _EditMetadataDialogState extends ConsumerState<_EditMetadataDialog> {
  late final TextEditingController _title;
  late final TextEditingController _year;
  late final TextEditingController _endYear;
  late final TextEditingController _status;
  late final TextEditingController _rating;
  late final TextEditingController _userRating;
  late final TextEditingController _runtime;
  late final TextEditingController _certification;
  late final TextEditingController _overview;
  late final TextEditingController _tmdbId;
  final TextEditingController _genreInput = TextEditingController();
  final List<String> _genres = [];
  final List<_PersonDraft> _people = [];
  final List<_PersonDraft> _removed = [];
  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    final item = widget.item;
    _title = TextEditingController(text: item.title);
    _year = TextEditingController(text: item.year?.toString() ?? '');
    _endYear = TextEditingController(text: item.endYear?.toString() ?? '');
    _status = TextEditingController(text: item.status ?? '');
    _rating = TextEditingController(text: item.rating?.toString() ?? '');
    _userRating = TextEditingController(
      text: item.userRating > 0 ? '${item.userRating}' : '',
    );
    _runtime = TextEditingController(
      text: item.runtimeMinutes?.toString() ?? '',
    );
    _certification = TextEditingController(text: item.certification ?? '');
    _overview = TextEditingController(text: item.overview ?? '');
    _tmdbId = TextEditingController(
      text: (item.tmdbId ?? 0) > 0 ? '${item.tmdbId}' : '',
    );
    _genres.addAll(item.genres);
    for (final person in item.people) {
      _people.add(
        _PersonDraft(
          name: person.name,
          role: person.role ?? '',
          profile: person.profile,
        ),
      );
    }
  }

  @override
  void dispose() {
    for (final controller in [
      _title,
      _year,
      _endYear,
      _status,
      _rating,
      _userRating,
      _runtime,
      _certification,
      _overview,
      _tmdbId,
      _genreInput,
    ]) {
      controller.dispose();
    }
    for (final person in [..._people, ..._removed]) {
      person.dispose();
    }
    super.dispose();
  }

  void _addGenres() {
    final parts = _genreInput.text
        .split(RegExp(r'[,，、]'))
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty);
    if (parts.isEmpty) return;
    setState(() {
      for (final part in parts) {
        if (!_genres.contains(part)) _genres.add(part);
      }
      _genreInput.clear();
    });
  }

  void _addPerson() {
    setState(() => _people.add(_PersonDraft()));
  }

  void _removePerson(_PersonDraft person) {
    setState(() {
      _people.remove(person);
      _removed.add(person);
    });
  }

  int? _parseInt(String raw) {
    final text = raw.trim();
    if (text.isEmpty) return 0;
    return int.tryParse(text);
  }

  double? _parseDouble(String raw) {
    final text = raw.trim();
    if (text.isEmpty) return 0;
    return double.tryParse(text);
  }

  Future<void> _save() async {
    if (_saving) return;
    final i18n = ref.read(i18nProvider);
    final title = _title.text.trim();
    if (title.isEmpty) {
      setState(() => _error = i18n.t('editMetadata.titleRequired'));
      return;
    }
    final year = _parseInt(_year.text);
    final endYear = _parseInt(_endYear.text);
    final rating = _parseDouble(_rating.text);
    final userRating = _parseInt(_userRating.text);
    final runtime = _parseInt(_runtime.text);
    final tmdbId = _parseInt(_tmdbId.text);
    if (userRating == null || userRating < 0 || userRating > 10) {
      setState(() => _error = i18n.t('editMetadata.invalidUserRating'));
      return;
    }
    if (year == null ||
        endYear == null ||
        rating == null ||
        runtime == null ||
        tmdbId == null ||
        year < 0 ||
        year > 3000 ||
        endYear < 0 ||
        endYear > 3000 ||
        rating < 0 ||
        rating > 10 ||
        runtime < 0 ||
        tmdbId < 0) {
      setState(() => _error = i18n.t('editMetadata.invalidNumber'));
      return;
    }
    final people = <Map<String, String>>[];
    for (final person in _people) {
      final name = person.nameCtrl.text.trim();
      if (name.isEmpty) continue;
      people.add({'name': name, 'role': person.roleCtrl.text.trim()});
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/local/item/metadata',
            body: {
              'id': int.parse(widget.item.id),
              'title': title,
              'year': year,
              'end_year': endYear,
              'status': _status.text.trim(),
              'rating': rating,
              'user_rating': userRating,
              'runtime': runtime,
              'certification': _certification.text.trim(),
              'overview': _overview.text.trim(),
              'tmdb_id': tmdbId,
              'genres': _genres,
              'people': people,
            },
          );
      if (!mounted) return;
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(i18n.t('editMetadata.saved'))));
      Navigator.of(context).pop(true);
    } on Object catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = i18n.t(
            'editMetadata.failed',
            {'msg': friendlyError(error)},
          );
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final isSeries = widget.item.isSeries;
    return AlertDialog(
      backgroundColor: p.overlay,
      title: Text(i18n.t('editMetadata.title')),
      content: SizedBox(
        width: 680,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Flexible(
              child: SingleChildScrollView(
                padding: const EdgeInsets.only(right: 4),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    _Field(
                      label: i18n.t('editMetadata.name'),
                      child: LumenTextField(
                        controller: _title,
                        autofocus: true,
                        onSubmitted: (_) => _save(),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.lg),
                    _Field(
                      label: i18n.t('editMetadata.year'),
                      child: SizedBox(
                        width: 160,
                        child: LumenTextField(controller: _year),
                      ),
                    ),
                    if (isSeries) ...[
                      const SizedBox(height: LumenSpace.lg),
                      _Field(
                        label: i18n.t('editMetadata.endYear'),
                        child: SizedBox(
                          width: 160,
                          child: LumenTextField(controller: _endYear),
                        ),
                      ),
                      const SizedBox(height: LumenSpace.lg),
                      _Field(
                        label: i18n.t('editMetadata.status'),
                        child: LumenTextField(controller: _status),
                      ),
                    ],
                    const SizedBox(height: LumenSpace.lg),
                    _Field(
                      label: i18n.t('editMetadata.rating'),
                      child: SizedBox(
                        width: 160,
                        child: LumenTextField(
                          key: const ValueKey('edit-metadata-rating'),
                          controller: _rating,
                        ),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.lg),
                    _Field(
                      label: i18n.t('editMetadata.userRating'),
                      child: SizedBox(
                        width: 160,
                        child: LumenTextField(
                          key: const ValueKey('edit-metadata-user-rating'),
                          controller: _userRating,
                          hint: i18n.t('editMetadata.userRatingHint'),
                        ),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.lg),
                    _Field(
                      label: i18n.t('editMetadata.runtime'),
                      child: SizedBox(
                        width: 160,
                        child: LumenTextField(controller: _runtime),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.lg),
                    _Field(
                      label: i18n.t('editMetadata.certification'),
                      child: SizedBox(
                        width: 240,
                        child: LumenTextField(controller: _certification),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.lg),
                    _Field(
                      label: i18n.t('editMetadata.overview'),
                      child: LumenTextField(controller: _overview, maxLines: 6),
                    ),
                    const SizedBox(height: LumenSpace.xl),
                    _SectionTitle(i18n.t('editMetadata.externalIds')),
                    _Field(
                      label: i18n.t('editMetadata.tmdbId'),
                      child: SizedBox(
                        width: 220,
                        child: LumenTextField(controller: _tmdbId),
                      ),
                    ),
                    const SizedBox(height: LumenSpace.xl),
                    _SectionTitle(i18n.t('editMetadata.genres')),
                    if (_genres.isEmpty)
                      Text(
                        i18n.t('editMetadata.addGenre'),
                        style: LumenType.caption.copyWith(color: p.textTertiary),
                      )
                    else
                      Wrap(
                        spacing: LumenSpace.sm,
                        runSpacing: LumenSpace.sm,
                        children: [
                          for (final genre in _genres)
                            _GenreChip(
                              label: genre,
                              tooltip: i18n.t('editMetadata.removeGenre'),
                              onRemove: () =>
                                  setState(() => _genres.remove(genre)),
                            ),
                        ],
                      ),
                    const SizedBox(height: LumenSpace.sm),
                    Row(
                      children: [
                        Expanded(
                          child: LumenTextField(
                            controller: _genreInput,
                            hint: i18n.t('editMetadata.addGenre'),
                            onSubmitted: (_) => _addGenres(),
                          ),
                        ),
                        const SizedBox(width: LumenSpace.sm),
                        LumenButton(
                          label: i18n.t('common.add'),
                          icon: Icons.add,
                          variant: LumenButtonVariant.secondary,
                          size: LumenButtonSize.compact,
                          onPressed: _addGenres,
                        ),
                      ],
                    ),
                    const SizedBox(height: LumenSpace.xl),
                    Row(
                      children: [
                        Expanded(
                          child: _SectionTitle(i18n.t('editMetadata.people')),
                        ),
                        LumenButton(
                          label: i18n.t('editMetadata.addPerson'),
                          icon: Icons.add,
                          variant: LumenButtonVariant.secondary,
                          size: LumenButtonSize.compact,
                          onPressed: _addPerson,
                        ),
                      ],
                    ),
                    if (_people.isEmpty)
                      Text(
                        i18n.t('editMetadata.noPeople'),
                        style: LumenType.caption.copyWith(color: p.textTertiary),
                      )
                    else
                      for (final person in _people)
                        Padding(
                          padding: const EdgeInsets.symmetric(vertical: 4),
                          child: Row(
                            children: [
                              ClipOval(
                                child: SizedBox(
                                  width: 32,
                                  height: 32,
                                  child: MeowImage(
                                    ref: person.profile,
                                    width: 32,
                                    icon: Icons.person_outline,
                                  ),
                                ),
                              ),
                              const SizedBox(width: 10),
                              Expanded(
                                child: LumenTextField(
                                  controller: person.nameCtrl,
                                  hint: i18n.t('editMetadata.personName'),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: LumenTextField(
                                  controller: person.roleCtrl,
                                  hint: i18n.t('editMetadata.personRole'),
                                ),
                              ),
                              const SizedBox(width: 4),
                              LumenIconButton(
                                icon: Icons.close,
                                tooltip: i18n.t('editMetadata.removePerson'),
                                onTap: () => _removePerson(person),
                              ),
                            ],
                          ),
                        ),
                  ],
                ),
              ),
            ),
            if (_error case final error?) ...[
              const SizedBox(height: LumenSpace.md),
              Text(error, style: LumenType.caption.copyWith(color: p.danger)),
            ],
          ],
        ),
      ),
      actions: [
        LumenButton(
          label: i18n.t('common.cancel'),
          variant: LumenButtonVariant.secondary,
          size: LumenButtonSize.medium,
          onPressed: _saving ? null : () => Navigator.of(context).pop(false),
        ),
        LumenButton(
          label: i18n.t('editMetadata.save'),
          size: LumenButtonSize.medium,
          loading: _saving,
          onPressed: _save,
        ),
      ],
    );
  }
}

/// A labelled field in the dialog body.
class _Field extends StatelessWidget {
  const _Field({required this.label, required this.child});

  final String label;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(
          label,
          style: TextStyle(
            color: p.textSecondary,
            fontSize: 13,
            height: 1.38,
            fontWeight: FontWeight.w600,
          ),
        ),
        const SizedBox(height: LumenSpace.sm),
        child,
      ],
    );
  }
}

class _SectionTitle extends StatelessWidget {
  const _SectionTitle(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Padding(
      padding: const EdgeInsets.only(bottom: LumenSpace.sm),
      child: Text(
        text,
        style: LumenType.title.copyWith(
          color: p.textPrimary,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

class _GenreChip extends StatelessWidget {
  const _GenreChip({
    required this.label,
    required this.tooltip,
    required this.onRemove,
  });

  final String label;
  final String tooltip;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Container(
      padding: const EdgeInsets.only(left: 10, top: 5, bottom: 5, right: 4),
      decoration: BoxDecoration(
        color: p.raised,
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: p.hairline),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            label,
            style: LumenType.label.copyWith(color: p.textPrimary),
          ),
          const SizedBox(width: 2),
          Tooltip(
            message: tooltip,
            child: MouseRegion(
              cursor: SystemMouseCursors.click,
              child: GestureDetector(
                onTap: onRemove,
                child: Padding(
                  padding: const EdgeInsets.all(3),
                  child: Icon(Icons.close, size: 14, color: p.textSecondary),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
