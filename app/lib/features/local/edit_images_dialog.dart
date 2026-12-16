import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/image/image_cache.dart';
import '../../core/models/api_error.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';

/// Pick a poster and a backdrop from TMDB's image list for a local item.
Future<bool?> showEditImagesDialog(BuildContext context, MediaItem item) {
  return showDialog<bool>(
    context: context,
    builder: (_) => _EditImagesDialog(item: item),
  );
}

/// The edit-images payload: candidates plus the item's current paths.
class _Choices {
  const _Choices({
    required this.posters,
    required this.backdrops,
    required this.poster,
    required this.backdrop,
  });

  final List<MediaImageChoice> posters;
  final List<MediaImageChoice> backdrops;
  final String poster;
  final String backdrop;

  bool get isEmpty => posters.isEmpty && backdrops.isEmpty;
}

class _EditImagesDialog extends ConsumerStatefulWidget {
  const _EditImagesDialog({required this.item});

  final MediaItem item;

  @override
  ConsumerState<_EditImagesDialog> createState() => _EditImagesDialogState();
}

class _EditImagesDialogState extends ConsumerState<_EditImagesDialog> {
  late Future<_Choices> _future;
  String? _poster;
  String? _backdrop;
  bool _saving = false;
  bool _canSave = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _reload();
  }

  void _reload() {
    setState(() {
      _future = _fetch();
      _error = null;
      _canSave = false;
    });
    _future.then(
      (choices) {
        if (!mounted) return;
        setState(() {
          _poster ??= choices.poster;
          _backdrop ??= choices.backdrop;
          _canSave = true;
        });
      },
      onError: (_) {
        // The FutureBuilder renders the error; swallow the unhandled copy.
      },
    );
  }

  Future<_Choices> _fetch() async {
    final json = await ref
        .read(apiClientProvider)
        .get<Map<String, dynamic>>('api/local/item/${widget.item.id}/images');
    List<MediaImageChoice> parse(Object? raw) {
      final out = <MediaImageChoice>[];
      for (final entry in (raw as List? ?? const [])) {
        if (entry is! Map) continue;
        final path = entry['path'] as String? ?? '';
        final url = entry['url'] as String? ?? '';
        if (path.isEmpty || url.isEmpty) continue;
        out.add(
          MediaImageChoice(
            path: path,
            image: ImageRef(path: url),
          ),
        );
      }
      return out;
    }

    return _Choices(
      posters: parse(json['posters']),
      backdrops: parse(json['backdrops']),
      poster: json['poster'] as String? ?? '',
      backdrop: json['backdrop'] as String? ?? '',
    );
  }

  Future<void> _save() async {
    if (_saving || !_canSave) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    final i18n = ref.read(i18nProvider);
    try {
      await ref
          .read(apiClientProvider)
          .post<void>(
            'api/local/item/images',
            body: {
              'id': int.parse(widget.item.id),
              'poster': _poster ?? '',
              'backdrop': _backdrop ?? '',
            },
          );
      if (!mounted) return;
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(i18n.t('editImages.saved'))));
      Navigator.of(context).pop(true);
    } on Object catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = i18n.t('editImages.failed', {'msg': friendlyError(error)});
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    return AlertDialog(
      // The image grid needs a solid sheet: the theme's translucent dialog
      // background lets the poster wall behind bleed through and fight with
      // the thumbnails.
      backgroundColor: p.overlay,
      title: Text(i18n.t('editImages.title')),
      content: SizedBox(
        width: 760,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Flexible(
              child: FutureBuilder<_Choices>(
                future: _future,
                builder: (context, snapshot) {
                  if (snapshot.connectionState != ConnectionState.done) {
                    return const SizedBox(
                      height: 220,
                      child: Center(
                        child: SizedBox(
                          width: 20,
                          height: 20,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        ),
                      ),
                    );
                  }
                  if (snapshot.hasError) {
                    final error = snapshot.error!;
                    final permanent =
                        error is ApiException && error.code == 'not_matched';
                    return SizedBox(
                      height: 220,
                      child: Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Text(
                            friendlyError(error),
                            textAlign: TextAlign.center,
                            style: LumenType.body.copyWith(color: p.danger),
                          ),
                          if (!permanent) ...[
                            const SizedBox(height: LumenSpace.md),
                            LumenButton(
                              label: i18n.t('common.reload'),
                              variant: LumenButtonVariant.secondary,
                              size: LumenButtonSize.medium,
                              onPressed: _reload,
                            ),
                          ],
                        ],
                      ),
                    );
                  }
                  final choices = snapshot.data!;
                  if (choices.isEmpty) {
                    return SizedBox(
                      height: 160,
                      child: Center(
                        child: Text(
                          i18n.t('editImages.empty'),
                          style: LumenType.body.copyWith(
                            color: p.textSecondary,
                          ),
                        ),
                      ),
                    );
                  }
                  final episode = widget.item.isEpisode;
                  return ConstrainedBox(
                    constraints: const BoxConstraints(maxHeight: 520),
                    child: SingleChildScrollView(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          if (choices.posters.isNotEmpty) ...[
                            _SectionTitle(
                              i18n.t(
                                episode
                                    ? 'editImages.stills'
                                    : 'editImages.posters',
                              ),
                            ),
                            Wrap(
                              spacing: LumenSpace.sm,
                              runSpacing: LumenSpace.sm,
                              children: [
                                for (final choice in choices.posters)
                                  _ImageTile(
                                    choice: choice,
                                    width: episode ? 224 : 92,
                                    height: episode ? 126 : 138,
                                    selected: _poster == choice.path,
                                    onTap: () =>
                                        setState(() => _poster = choice.path),
                                  ),
                              ],
                            ),
                          ],
                          if (!episode && choices.backdrops.isNotEmpty) ...[
                            const SizedBox(height: LumenSpace.xl),
                            _SectionTitle(i18n.t('editImages.backdrops')),
                            Wrap(
                              spacing: LumenSpace.sm,
                              runSpacing: LumenSpace.sm,
                              children: [
                                for (final choice in choices.backdrops)
                                  _ImageTile(
                                    choice: choice,
                                    width: 224,
                                    height: 126,
                                    selected: _backdrop == choice.path,
                                    onTap: () =>
                                        setState(() => _backdrop = choice.path),
                                  ),
                              ],
                            ),
                          ],
                        ],
                      ),
                    ),
                  );
                },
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
          onPressed: _saving || !_canSave ? null : _save,
        ),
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
        style: LumenType.label.copyWith(
          color: p.textSecondary,
          fontWeight: FontWeight.w600,
        ),
      ),
    );
  }
}

/// One selectable image. The accent border and tick mark the current pick.
class _ImageTile extends StatelessWidget {
  const _ImageTile({
    required this.choice,
    required this.width,
    required this.height,
    required this.selected,
    required this.onTap,
  });

  final MediaImageChoice choice;
  final double width;
  final double height;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: onTap,
        child: Container(
          width: width,
          height: height,
          decoration: BoxDecoration(
            borderRadius: LumenRadius.rSm,
            border: Border.all(
              color: selected ? p.accent : p.hairline,
              width: selected ? 2 : 1,
            ),
          ),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(LumenRadius.sm - 1),
            child: Stack(
              fit: StackFit.expand,
              children: [
                MeowImage(ref: choice.image, fit: BoxFit.cover),
                if (selected)
                  Positioned(
                    top: 6,
                    right: 6,
                    child: Container(
                      width: 22,
                      height: 22,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: p.accent,
                      ),
                      child: Icon(Icons.check, size: 15, color: p.onAccent),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
