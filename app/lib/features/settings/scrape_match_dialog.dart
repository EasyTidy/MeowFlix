import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/image/image_cache.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';

/// Ask the user for a TMDB identity: pick a search result or paste a numeric
/// TMDB id. Returns the id, or null when cancelled. Shared by the scraper
/// settings list and the media card menu.
/// Shows [paths] when supplied; otherwise loads the files from [itemId].
Future<int?> showScrapeMatchDialog(
  BuildContext context, {
  required String title,
  String? itemId,
  List<String> paths = const [],
}) {
  return showDialog<int>(
    context: context,
    builder: (_) =>
        _ScrapeMatchDialog(title: title, itemId: itemId, paths: paths),
  );
}

class _ScrapeMatchDialog extends ConsumerStatefulWidget {
  const _ScrapeMatchDialog({
    required this.title,
    this.itemId,
    this.paths = const [],
  });

  final String title;
  final String? itemId;
  final List<String> paths;

  @override
  ConsumerState<_ScrapeMatchDialog> createState() => _ScrapeMatchDialogState();
}

class _ScrapeMatchDialogState extends ConsumerState<_ScrapeMatchDialog> {
  late final TextEditingController _queryController = TextEditingController(
    text: widget.title,
  );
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
      setState(
        () => _error = ref.read(i18nProvider).t('settings.invalidTmdbId'),
      );
      return;
    }
    Navigator.of(context).pop(id);
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    final results = ref.watch(scrapeSearchProvider(_query));
    // Grid and scraper list entries do not include file paths. Load the detail
    // while the dialog is open without delaying or blocking TMDB matching.
    final detail = widget.paths.isEmpty && widget.itemId != null
        ? ref.watch(detailProvider(widget.itemId!))
        : null;
    final paths = widget.paths.isNotEmpty
        ? widget.paths
        : detail?.asData?.value?.item.paths ?? const <String>[];

    return AlertDialog(
      title: Text(i18n.t('settings.match')),
      content: SizedBox(
        width: 560,
        height: 500,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (widget.itemId != null || widget.paths.isNotEmpty) ...[
              Text(
                i18n.t('settings.filePaths'),
                style: LumenType.caption.copyWith(color: p.textSecondary),
              ),
              const SizedBox(height: LumenSpace.xs),
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 100),
                child: SingleChildScrollView(
                  child: paths.isNotEmpty
                      ? SelectableText(
                          paths.join('\n'),
                          style: LumenType.caption.copyWith(
                            color: p.textPrimary,
                          ),
                        )
                      : Text(
                          i18n.t(
                            detail?.isLoading == true
                                ? 'settings.filePathsLoading'
                                : detail?.hasError == true
                                ? 'settings.filePathsFailed'
                                : 'settings.filePathsEmpty',
                          ),
                          style: LumenType.caption.copyWith(
                            color: p.textSecondary,
                          ),
                        ),
                ),
              ),
              const SizedBox(height: LumenSpace.md),
            ],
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
              Text(_error, style: LumenType.caption.copyWith(color: p.danger)),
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
                                style: LumenType.caption.copyWith(
                                  color: p.textSecondary,
                                ),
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
