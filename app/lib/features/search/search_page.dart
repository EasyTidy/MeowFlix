import 'dart:async';

import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/emby_server.dart';
import '../../core/models/media.dart';
import '../../core/providers.dart';
import '../../core/theme/tokens.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/media_card.dart';
import '../../core/widgets/meow_grid.dart';
import '../../core/widgets/message_view.dart';

/// What a fresh search looks for: films and series. Episodes stay opt-in
/// because a keyword that matches a show also matches all of its episodes.
const defaultSearchKinds = {mediaKindMovie, mediaKindSeries};

/// Sorted so the same filter always reads the same in the address and in the
/// provider key.
String kindsParam(Set<String> kinds) => (kinds.toList()..sort()).join(',');

/// Reads `kind=movie,series`; null means "the page was opened without a filter"
/// and an empty set means the user unticked everything.
Set<String>? parseKinds(String? raw) {
  if (raw == null) return null;
  final out = <String>{};
  for (final part in raw.split(',')) {
    final kind = part.trim();
    if (allMediaKinds.contains(kind)) out.add(kind);
  }
  return out;
}

/// One search: the term, how it matches, which kinds and which library. Fields
/// are plain values so the record can key a provider (a Set has no value
/// equality).
typedef SearchRequest = ({
  String query,
  bool byPerson,
  String kinds,
  bool useServer,
});

final searchResultsProvider = FutureProvider.autoDispose
    .family<List<MediaItem>, SearchRequest>((ref, request) {
      // A scan can fill in artwork while search results are on screen.
      ref.watch(libraryRevisionProvider);
      final q = request.query.trim();
      final kinds = parseKinds(request.kinds) ?? defaultSearchKinds;
      if (q.isEmpty || kinds.isEmpty) return const <MediaItem>[];
      return ref
          .watch(searchSourceProvider(request.useServer))
          .search(q, byPerson: request.byPerson, kinds: kinds);
    }, dependencies: [searchSourceProvider, sessionProvider]);

class SearchPage extends ConsumerStatefulWidget {
  const SearchPage({
    super.key,
    this.query,
    this.byPerson = false,
    this.kinds,
    this.useServer,
    this.serverId = 0,
  });

  final String? query;

  /// Match cast/crew names instead of titles (`/search?q=…&by=person`).
  final bool byPerson;

  /// `movie,series` style type filter; null keeps [defaultSearchKinds].
  final String? kinds;

  /// Search the media server instead of the local index. Null follows the
  /// shell's source, so opening the page cold lands on whichever library the
  /// rest of the app is reading.
  final bool? useServer;

  /// Saved server to search; 0 uses the daemon's current one.
  final int serverId;

  @override
  ConsumerState<SearchPage> createState() => _SearchPageState();
}

class _SearchPageState extends ConsumerState<SearchPage> {
  late final TextEditingController _controller;
  final FocusNode _focus = FocusNode();
  Timer? _debounce;
  late String _query;
  late bool _byPerson;
  late Set<String> _kinds;
  late bool _useServer;
  late int _serverId;

  @override
  void initState() {
    super.initState();
    _query = widget.query?.trim() ?? '';
    _byPerson = widget.byPerson;
    _kinds = parseKinds(widget.kinds) ?? {...defaultSearchKinds};
    _useServer = widget.useServer ?? ref.read(useLibSourceProvider);
    _serverId = widget.serverId;
    _controller = TextEditingController(text: _query);
    _controller.addListener(_onChanged);
    // A link can point at a server that is not the current one; switch before
    // the first search so the results match the label.
    if (_useServer && _serverId != 0) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _selectServer(_serverId);
      });
    }
  }

  @override
  void didUpdateWidget(SearchPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    final next = widget.query?.trim() ?? '';
    if (next != _query) {
      _query = next;
      if (_controller.text.trim() != next) {
        _controller.value = TextEditingValue(
          text: next,
          selection: TextSelection.collapsed(offset: next.length),
        );
      }
    }
    _byPerson = widget.byPerson;
    _kinds = parseKinds(widget.kinds) ?? {...defaultSearchKinds};
    _useServer = widget.useServer ?? ref.read(useLibSourceProvider);
    _serverId = widget.serverId;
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
      _replaceLocation();
    }
    // TextInputAction.search unfocuses on submit, and replacing the route may
    // rebuild the page; keep the caret in the field so the user can refine
    // the query without clicking again.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _focus.context != null) _focus.requestFocus();
    });
  }

  /// Writes the whole search state into the address so a reload (or a shared
  /// link) restores the same filter. `replace`, not `go`: ticks and keystrokes
  /// should not build history entries.
  void _replaceLocation() {
    final kinds = kindsParam(_kinds);
    final location = Uri(
      path: '/search',
      queryParameters: {
        if (_query.isNotEmpty) 'q': _query,
        if (_byPerson) 'by': 'person',
        if (kinds != kindsParam(defaultSearchKinds)) 'kind': kinds,
        'src': _useServer ? 'server' : 'local',
        if (_useServer && _serverId != 0) 'server': '$_serverId',
      },
    ).toString();
    context.replace(location);
  }

  void _toggleKind(String kind) {
    final next = {..._kinds};
    if (!next.remove(kind)) next.add(kind);
    setState(() => _kinds = next);
    _replaceLocation();
  }

  void _togglePerson() {
    setState(() => _byPerson = !_byPerson);
    _replaceLocation();
  }

  void _toggleServer() {
    final next = !_useServer;
    setState(() => _useServer = next);
    _replaceLocation();
    // The source changed under the query, so the cached results are stale.
    ref.invalidate(searchResultsProvider);
  }

  /// Switches the daemon's current server, then reloads the results. This is
  /// the same runtime switch the settings page uses: the whole app reads the
  /// chosen server afterwards.
  Future<void> _selectServer(int id) async {
    if (id == 0) return;
    final saved = ref.read(embyServersProvider).value;
    if (saved != null && saved.currentId == id) return;
    setState(() => _serverId = id);
    _replaceLocation();
    try {
      await ref
          .read(apiClientProvider)
          .post<void>('api/emby/servers/current', body: {'id': id});
      ref.invalidate(embyServersProvider);
      ref.invalidate(mediaSourceProvider);
      ref.invalidate(searchResultsProvider);
    } on Object catch (error) {
      if (!mounted) return;
      final i18n = ref.read(i18nProvider);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            i18n.t('settings.sourceSwitchFailed', {'msg': '$error'}),
          ),
        ),
      );
    }
  }

  void _clear() {
    _controller.clear();
    _submit('');
    if (_focus.context != null) _focus.requestFocus();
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
    // In the side layout the rail owns the search input, so the page only
    // draws the filters and the results.
    final sideSearch = ref.watch(pageChromeProvider('/search')).isSide;
    final request = (
      query: _query,
      byPerson: _byPerson,
      kinds: kindsParam(_kinds),
      useServer: _useServer,
    );
    final idle = _query.isEmpty || _kinds.isEmpty;
    final results = idle ? null : ref.watch(searchResultsProvider(request));

    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 16, 24, 0),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (!sideSearch) ...[
            Align(
              alignment: Alignment.center,
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 560),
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
                    prefixIcon: Icon(
                      Icons.search,
                      size: 20,
                      color: tokens.muted,
                    ),
                    suffixIcon: _query.isEmpty
                        ? null
                        : IconButton(
                            icon: Icon(
                              Icons.clear,
                              size: 18,
                              color: tokens.muted,
                            ),
                            onPressed: _clear,
                          ),
                    filled: true,
                    fillColor: tokens.card,
                    isDense: true,
                    contentPadding: const EdgeInsets.symmetric(
                      vertical: 14,
                      horizontal: 8,
                    ),
                    border: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(999),
                      borderSide: BorderSide(color: tokens.border),
                    ),
                    enabledBorder: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(999),
                      borderSide: BorderSide(color: tokens.border),
                    ),
                    focusedBorder: OutlineInputBorder(
                      borderRadius: BorderRadius.circular(999),
                      borderSide: BorderSide(color: tokens.focus, width: 1.4),
                    ),
                  ),
                ),
              ),
            ),
            const SizedBox(height: 12),
          ],
          _filters(i18n, tokens),
          const SizedBox(height: 14),
          if (_byPerson && _query.isNotEmpty) ...[
            Text(
              i18n.t('search.people', {'name': _query}),
              style: TextStyle(color: tokens.muted, fontSize: 12),
            ),
            const SizedBox(height: 10),
          ],
          Expanded(child: _results(results, i18n, request)),
        ],
      ),
    );
  }

  /// Type chips, the person switch and the library switch. Ticked types are
  /// what the daemon is asked for; with no type ticked nothing is searched.
  Widget _filters(I18n i18n, MeowTokens tokens) {
    final saved = ref.watch(embyServersProvider).value;
    final servers = saved?.servers ?? const <EmbyServer>[];
    // A server only typed into the config file has no row to pick; the chip
    // alone then means "that server".
    final showPicker = _useServer && servers.length > 1;

    return Wrap(
      spacing: 8,
      runSpacing: 8,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: [
        _FilterChip(
          label: i18n.t('search.filter.movie'),
          selected: _kinds.contains(mediaKindMovie),
          onTap: () => _toggleKind(mediaKindMovie),
        ),
        _FilterChip(
          label: i18n.t('search.filter.series'),
          selected: _kinds.contains(mediaKindSeries),
          onTap: () => _toggleKind(mediaKindSeries),
        ),
        _FilterChip(
          label: i18n.t('search.filter.episode'),
          selected: _kinds.contains(mediaKindEpisode),
          onTap: () => _toggleKind(mediaKindEpisode),
        ),
        Container(width: 1, height: 18, color: tokens.border),
        _FilterChip(
          label: i18n.t('search.filter.person'),
          selected: _byPerson,
          onTap: _togglePerson,
        ),
        _FilterChip(
          label: i18n.t('search.filter.server'),
          selected: _useServer,
          onTap: _toggleServer,
        ),
        if (showPicker) _serverPicker(saved!),
      ],
    );
  }

  Widget _serverPicker(EmbyServers saved) {
    final options = [
      for (final server in saved.servers) (server.id, server.name),
    ];
    if (options.isEmpty) return const SizedBox.shrink();
    final current = _serverId != 0 ? _serverId : (saved.selected?.id ?? 0);
    final known = options.any((option) => option.$1 == current);
    return SizedBox(
      width: 180,
      child: LumenSelect<int>(
        value: known ? current : options.first.$1,
        options: options,
        onChanged: _selectServer,
      ),
    );
  }

  Widget _results(
    AsyncValue<List<MediaItem>>? results,
    I18n i18n,
    SearchRequest request,
  ) {
    if (results == null) {
      return MessageView(
        icon: Icons.search,
        text: _kinds.isEmpty && _query.isNotEmpty
            ? i18n.t('search.filter.emptyKinds')
            : i18n.t('search.prompt'),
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
      error: (error, _) => MessageView(
        icon: Icons.cloud_off_outlined,
        text: i18n.t('common.loadFailed'),
        detail: error.toString(),
        action: TextButton(
          onPressed: () => ref.invalidate(searchResultsProvider(request)),
          child: Text(i18n.t('common.retry')),
        ),
      ),
      data: (items) {
        if (items.isEmpty) {
          return MessageView(
            icon: Icons.search_off,
            text: i18n.t('search.empty'),
            detail: i18n.t('search.emptyHint'),
          );
        }
        return Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              i18n.t('search.loaded', {'n': items.length}),
              style: TextStyle(color: context.tokens.muted, fontSize: 12),
            ),
            const SizedBox(height: 10),
            Expanded(
              child: GridView.builder(
                padding: const EdgeInsets.only(bottom: 24),
                gridDelegate: meowGridDelegate,
                itemCount: items.length,
                itemBuilder: (context, index) => MediaCard(item: items[index]),
              ),
            ),
          ],
        );
      },
    );
  }
}

/// A pill that reads as pressed when its filter is on. Deliberately plainer
/// than a button: five of these sit in one row and none of them is primary.
class _FilterChip extends StatelessWidget {
  const _FilterChip({
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final tokens = context.tokens;
    return MouseRegion(
      cursor: SystemMouseCursors.click,
      child: GestureDetector(
        onTap: onTap,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 120),
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
          decoration: BoxDecoration(
            color: selected ? tokens.chip : Colors.transparent,
            borderRadius: BorderRadius.circular(999),
            border: Border.all(
              color: selected ? tokens.focus : tokens.border,
              width: selected ? 1.2 : 1,
            ),
          ),
          child: Text(
            label,
            style: TextStyle(
              color: selected ? tokens.focus : tokens.muted,
              fontSize: 13,
              fontWeight: selected ? FontWeight.w600 : FontWeight.w500,
            ),
          ),
        ),
      ),
    );
  }
}
