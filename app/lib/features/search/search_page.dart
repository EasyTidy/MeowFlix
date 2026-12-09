import 'dart:async';

import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/media_card.dart';

/// Keyword search over the active source. The query lives in the address
/// (`/search?q=`) so a search is linkable and survives a reload.
///
/// Uses the source's search endpoint rather than the item list: the latter
/// takes a single kind and defaults to movies, which silently dropped series
/// and episodes from results.
final searchResultsProvider =
    FutureProvider.autoDispose.family<List<MediaItem>, String>((ref, query) {
  final q = query.trim();
  if (q.isEmpty) return const <MediaItem>[];
  return ref.watch(mediaSourceProvider).search(q);
}, dependencies: [mediaSourceProvider, sessionProvider]);

class SearchPage extends ConsumerStatefulWidget {
  const SearchPage({super.key, this.query});

  final String? query;

  @override
  ConsumerState<SearchPage> createState() => _SearchPageState();
}

class _SearchPageState extends ConsumerState<SearchPage> {
  late final TextEditingController _controller;
  final FocusNode _focus = FocusNode();
  Timer? _debounce;
  late String _query;

  @override
  void initState() {
    super.initState();
    _query = widget.query?.trim() ?? '';
    _controller = TextEditingController(text: _query);
    _controller.addListener(_onChanged);
  }

  @override
  void didUpdateWidget(SearchPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    final next = widget.query?.trim() ?? '';
    if (next == _query) return;
    _query = next;
    if (_controller.text.trim() != next) {
      _controller.value = TextEditingValue(
        text: next,
        selection: TextSelection.collapsed(offset: next.length),
      );
    }
  }

  void _onChanged() {
    // Do not search mid-composition: replacing the route while the IME is
    // composing Chinese (pinyin, candidate window open) cancels the
    // composition. The listener fires again when the text is committed.
    final composing = _controller.value.composing;
    if (composing.isValid && !composing.isCollapsed) return;
    final value = _controller.text.trim();
    if (value == _query) return;
    _debounce?.cancel();
    _debounce = Timer(const Duration(milliseconds: 300), () => _submit(value));
  }

  void _submit(String value) {
    _debounce?.cancel();
    if (!mounted) return;
    final next = value.trim();
    if (next != _query) {
      setState(() => _query = next);
      // `replace`, not `go`: typing should not build an entry per keystroke.
      context.replace(
        next.isEmpty
            ? '/search'
            : '/search?q=${Uri.encodeQueryComponent(next)}',
      );
    }
    // TextInputAction.search unfocuses on submit, and replacing the route may
    // rebuild the page; keep the caret in the field so the user can refine
    // the query without clicking again.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) _focus.requestFocus();
    });
  }

  void _clear() {
    _controller.clear();
    _submit('');
    _focus.requestFocus();
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _controller.removeListener(_onChanged);
    _controller.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final tokens = context.tokens;
    final results =
        _query.isEmpty ? null : ref.watch(searchResultsProvider(_query));

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Align(
            alignment: Alignment.centerLeft,
            child: SizedBox(
              width: 440,
              child: TextField(
                controller: _controller,
                focusNode: _focus,
                autofocus: true,
                // Enter submits instead of dropping focus; the field stays
                // usable for refining the query.
                onEditingComplete: () {},
                // Desktop Flutter selects the whole field on focus, which
                // after a submit looks like the query was highlighted for
                // replacement. Keep the caret where the user left it.
                selectAllOnFocus: false,
                textInputAction: TextInputAction.search,
                onSubmitted: _submit,
                style: TextStyle(color: tokens.text, fontSize: 14),
                decoration: InputDecoration(
                  hintText: i18n.t('search.hint'),
                  hintStyle: TextStyle(color: tokens.muted, fontSize: 14),
                  prefixIcon: Icon(Icons.search, size: 20, color: tokens.muted),
                  suffixIcon: _query.isEmpty
                      ? null
                      : IconButton(
                          icon: Icon(Icons.clear, size: 18, color: tokens.muted),
                          onPressed: _clear,
                        ),
                  filled: true,
                  fillColor: tokens.card,
                  isDense: true,
                  contentPadding:
                      const EdgeInsets.symmetric(vertical: 12, horizontal: 4),
                  border: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(10),
                    borderSide: BorderSide.none,
                  ),
                ),
              ),
            ),
          ),
          const SizedBox(height: 14),
          Expanded(child: _results(results, i18n)),
        ],
      ),
    );
  }

  Widget _results(AsyncValue<List<MediaItem>>? results, I18n i18n) {
    if (results == null) {
      return _Message(
        icon: Icons.search,
        text: i18n.t('search.prompt'),
      );
    }
    return results.when(
      loading: () => const Center(
        child: SizedBox(
          width: 22,
          height: 22,
          child: CircularProgressIndicator(strokeWidth: 2),
        ),
      ),
      error: (error, _) => _Message(
        icon: Icons.cloud_off_outlined,
        text: i18n.t('common.loadFailed'),
        detail: error.toString(),
        action: TextButton(
          onPressed: () =>
              ref.invalidate(searchResultsProvider(_query)),
          child: Text(i18n.t('common.retry')),
        ),
      ),
      data: (items) {
        if (items.isEmpty) {
          return _Message(
            icon: Icons.search_off,
            text: i18n.t('search.empty'),
            detail: i18n.t('search.emptyHint'),
          );
        }
        return GridView.builder(
          padding: const EdgeInsets.only(bottom: 24),
          gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
            maxCrossAxisExtent: 180,
            mainAxisSpacing: 18,
            crossAxisSpacing: 14,
            childAspectRatio: 2 / 3.45,
          ),
          itemCount: items.length,
          itemBuilder: (context, index) => MediaCard(item: items[index]),
        );
      },
    );
  }
}

class _Message extends StatelessWidget {
  const _Message({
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
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 40, color: tokens.muted),
          const SizedBox(height: 12),
          Text(text, style: TextStyle(color: tokens.text, fontSize: 15)),
          if (detail != null) ...[
            const SizedBox(height: 6),
            Text(
              detail!,
              maxLines: 3,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: TextStyle(color: tokens.muted, fontSize: 12),
            ),
          ],
          if (action != null) ...[const SizedBox(height: 8), action!],
        ],
      ),
    );
  }
}
