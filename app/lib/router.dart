import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import 'features/browse/browse_page.dart';
import 'features/collections/collection_page.dart';
import 'features/detail/detail_page.dart';
import 'features/home/home_page.dart';
import 'features/search/search_page.dart';
import 'features/settings/settings_page.dart';
import 'core/providers.dart';
import 'features/shell/app_shell.dart';

/// Paths follow the old hash routes, with the settings tab moved into the path
/// (fixes L32: the tab used to live outside the address).
final routerProvider = Provider<GoRouter>((ref) {
  return GoRouter(
    initialLocation: ref.watch(initialRouteProvider),
    routes: [
      ShellRoute(
        builder: (context, state, child) =>
            AppShell(location: state.uri.path, child: child),
        routes: [
          GoRoute(path: '/home', builder: (_, __) => const HomePage()),
          GoRoute(
            path: '/recent',
            builder: (_, __) =>
                const BrowsePage(titleKey: 'page.recent', kind: 'recent'),
          ),
          GoRoute(
            path: '/movies',
            builder: (_, __) =>
                const BrowsePage(titleKey: 'page.movies', kind: 'movies'),
          ),
          GoRoute(
            path: '/tv',
            builder: (_, __) =>
                const BrowsePage(titleKey: 'page.tv', kind: 'tv'),
          ),
          GoRoute(
            path: '/genre/:name',
            builder: (_, state) => BrowsePage(
              titleKey: 'page.genre',
              titleText: state.pathParameters['name'] ?? '',
              kind: 'genre',
              genre: state.pathParameters['name'],
            ),
          ),
          GoRoute(
            path: '/collections',
            builder: (_, __) =>
                const BrowsePage(titleKey: 'page.collections', kind: 'collections'),
          ),
          GoRoute(
            path: '/item/:id',
            builder: (_, state) =>
                DetailPage(id: state.pathParameters['id'] ?? ''),
          ),
          GoRoute(
            path: '/collection/:id',
            builder: (_, state) =>
                CollectionPage(id: state.pathParameters['id'] ?? ''),
          ),
          GoRoute(
            path: '/search',
            builder: (_, state) {
              final params = state.uri.queryParameters;
              return SearchPage(
                query: params['q'],
                byPerson: params['by'] == 'person',
                kinds: params['kind'],
                // Absent means "follow the shell's source", which is what a
                // link from a detail page wants.
                useServer: switch (params['src']) {
                  'server' => true,
                  'local' => false,
                  _ => null,
                },
                serverId: int.tryParse(params['server'] ?? '') ?? 0,
              );
            },
          ),
          GoRoute(
            path: '/settings',
            builder: (_, __) => const SettingsPage(tab: null),
            routes: [
              GoRoute(
                path: ':tab',
                builder: (_, state) =>
                    SettingsPage(tab: state.pathParameters['tab']),
              ),
            ],
          ),
        ],
      ),
    ],
  );
}, dependencies: [initialRouteProvider]);
