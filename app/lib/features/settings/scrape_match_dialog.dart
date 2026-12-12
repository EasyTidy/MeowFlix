import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/mica.dart';

/// Ask the user for a TMDB identity: pick a search result or paste a numeric
/// TMDB id. Returns the id, or null when cancelled. Shared by the scraper
/// settings list and the media card menu.
Future<int?> showScrapeMatchDialog(
  BuildContext context, {
  required String title,
}) {
  return showDialog<int>(
    context: context,
    builder: (_) => MicaDialogSurface(child: _ScrapeMatchDialog(title: title)),
  );
}

class _ScrapeMatchDialog extends ConsumerStatefulWidget {
  const _ScrapeMatchDialog({required this.title});

  final String title;

  @override
  ConsumerState<_ScrapeMatchDialog> createState() => _ScrapeMatchDialogState();
}

class _ScrapeMatchDialogState extends ConsumerState<_ScrapeMatchDialog> {
  late final TextEditingController _queryController =
      TextEditingController(text: widget.title);
  late final TextEditingController _idController = TextEditingController();
  late String _query = widget.title.trim();
  String _error = '';

  @override
  void dispose() {
    _queryController.dispose();
    _idController.dispose();
    super.dispose();
  }

  void _search() {
    final query = _queryController.text.trim();
    setState(() {
      _query = query;
      _error = '';
    });
  }

  void _applyId() {
    final raw = _idController.text.trim();
    final id = int.tryParse(raw);
    if (id == null || id <= 0) {
      setState(() => _error = ref.read(i18nProvider).t('settings.invalidTmdbId'));
      return;
    }
    Navigator.of(context).pop(id);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final results = ref.watch(scrapeSearchProvider(_query));

    return AlertDialog(
      title: Text(i18n.t('settings.match')),
      content: SizedBox(
        width: 560,
        height: 500,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: LumenTextField(
                    controller: _queryController,
                    hint: i18n.t('settings.searchTMDB'),
                    onSubmitted: (_) => _search(),
                  ),
                ),
                const SizedBox(width: LumenSpace.sm),
                LumenButton(
                  label: i18n.t('settings.search'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  icon: Icons.search,
                  onPressed: _search,
                ),
              ],
            ),
            const SizedBox(height: LumenSpace.md),
            Row(
              children: [
                Expanded(
                  child: LumenTextField(
                    controller: _idController,
                    hint: i18n.t('settings.tmdbIdHint'),
                    onChanged: (_) {
                      if (_error.isNotEmpty) setState(() => _error = '');
                    },
                    onSubmitted: (_) => _applyId(),
                  ),
                ),
                const SizedBox(width: LumenSpace.sm),
                LumenButton(
                  label: i18n.t('settings.matchById'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  onPressed: _applyId,
                ),
              ],
            ),
            if (_error.isNotEmpty) ...[
              const SizedBox(height: LumenSpace.xs),
              Text(
                _error,
                style: LumenType.caption.copyWith(color: p.danger),
              ),
            ],
            const SizedBox(height: LumenSpace.md),
            Expanded(
              child: results.when(
                loading: () => const Center(
                  child: SizedBox(
                    width: 22,
                    height: 22,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                ),
                error: (error, _) => Center(
                  child: Text(
                    '$error',
                    style: LumenType.body.copyWith(color: p.danger),
                  ),
                ),
                data: (hits) {
                  if (hits.isEmpty) {
                    return Center(
                      child: Text(
                        i18n.t('settings.noResults'),
                        style: LumenType.body.copyWith(color: p.textSecondary),
                      ),
                    );
                  }
                  return ListView.separated(
                    itemCount: hits.length,
                    separatorBuilder: (_, _) =>
                        Divider(height: 1, color: p.hairline),
                    itemBuilder: (context, index) {
                      final hit = hits[index];
                      final subtitle = [
                        if (hit.year > 0) '${hit.year}',
                        if (hit.overview.isNotEmpty) hit.overview,
                      ].join(' · ');
                      return ListTile(
                        leading: ClipRRect(
                          borderRadius: BorderRadius.circular(4),
                          child: SizedBox(
                            width: 40,
                            height: 60,
                            child: MeowImage(
                              ref: hit.poster == null || hit.poster!.isEmpty
                                  ? null
                                  : ImageRef(path: hit.poster!),
                              width: 80,
                              icon: Icons.movie_outlined,
                            ),
                          ),
                        ),
                        title: Text(
                          hit.title,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: LumenType.body.copyWith(color: p.textPrimary),
                        ),
                        subtitle: subtitle.isEmpty
                            ? null
                            : Text(
                                subtitle,
                                maxLines: 2,
                                overflow: TextOverflow.ellipsis,
                                style: LumenType.caption
                                    .copyWith(color: p.textSecondary),
                              ),
                        onTap: () => Navigator.of(context).pop(hit.id),
                      );
                    },
                  );
                },
              ),
            ),
          ],
        ),
      ),
      actions: [
        LumenButton(
          label: i18n.t('common.cancel'),
          variant: LumenButtonVariant.secondary,
          size: LumenButtonSize.medium,
          onPressed: () => Navigator.of(context).pop(),
        ),
      ],
    );
  }
}
