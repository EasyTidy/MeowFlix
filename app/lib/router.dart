import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';

import 'features/browse/browse_page.dart';
import 'features/collections/collection_page.dart';
import 'features/detail/detail_page.dart';
import 'features/home/home_page.dart';
import 'features/search/search_page.dart';
import 'features/settings/settings_page.dart';
import 'core/providers.dart';
import 'core/theme/lumen.dart';
import 'features/shell/app_shell.dart';

/// A soft cross-fade with a small upward drift, instead of the platform zoom
/// transition. Page switches stay inside the shell, so only the content moves.
CustomTransitionPage<void> _fadePage(GoRouterState state, Widget child) {
  return CustomTransitionPage<void>(
    key: state.pageKey,
    child: child,
    transitionDuration: LumenMotion.base,
    reverseTransitionDuration: LumenMotion.fast,
    transitionsBuilder: (context, animation, secondaryAnimation, child) {
      final curved =
          CurvedAnimation(parent: animation, curve: LumenMotion.standard);
      return FadeTransition(
        opacity: curved,
        child: SlideTransition(
          position: Tween<Offset>(
            begin: const Offset(0, 0.02),
            end: Offset.zero,
          ).animate(curved),
          child: child,
        ),
      );
    },
  );
}

/// Paths follow the old hash routes, with the settings tab moved into the path
/// (fixes L32: the tab used to live outside the address).
final routerProvider = Provider<GoRouter>((ref) {
  return GoRouter(
    initialLocation: ref.watch(initialRouteProvider),
    routes: [
      ShellRoute(
        builder: (context, state, child) => AppShell(
          location: state.uri.path,
          uri: state.uri.toString(),
          child: child,
        ),
        routes: [
          GoRoute(
            path: '/home',
            pageBuilder: (_, state) => _fadePage(state, const HomePage()),
          ),
          GoRoute(
            path: '/recent',
            pageBuilder: (_, state) => _fadePage(
              state,
              const BrowsePage(titleKey: 'page.recent', kind: 'recent'),
            ),
          ),
          GoRoute(
            path: '/movies',
            pageBuilder: (_, state) => _fadePage(
              state,
              const BrowsePage(titleKey: 'page.movies', kind: 'movies'),
            ),
          ),
          GoRoute(
            path: '/tv',
            pageBuilder: (_, state) => _fadePage(
              state,
              const BrowsePage(titleKey: 'page.tv', kind: 'tv'),
            ),
          ),
          GoRoute(
            path: '/genre/:name',
            pageBuilder: (_, state) => _fadePage(
              state,
              BrowsePage(
                titleKey: 'page.genre',
                titleText: state.pathParameters['name'] ?? '',
                kind: 'genre',
                genre: state.pathParameters['name'],
              ),
            ),
          ),
          GoRoute(
            path: '/collections',
            pageBuilder: (_, state) => _fadePage(
              state,
              const BrowsePage(
                titleKey: 'page.collections',
                kind: 'collections',
              ),
            ),
          ),
          GoRoute(
            path: '/item/:id',
            pageBuilder: (_, state) => _fadePage(
              state,
              DetailPage(id: state.pathParameters['id'] ?? ''),
            ),
          ),
          GoRoute(
            path: '/collection/:id',
            pageBuilder: (_, state) => _fadePage(
              state,
              CollectionPage(id: state.pathParameters['id'] ?? ''),
            ),
          ),
          GoRoute(
            path: '/search',
            pageBuilder: (_, state) {
              final params = state.uri.queryParameters;
              // Absent means "follow the shell's source", which is what a
              // link from a detail page wants.
              return _fadePage(
                state,
                SearchPage(
                  query: params['q'],
                  byPerson: params['by'] == 'person',
                  kinds: params['kind'],
                  useServer: switch (params['src']) {
                    'server' => true,
                    'local' => false,
                    _ => null,
                  },
                  serverId: int.tryParse(params['server'] ?? '') ?? 0,
                ),
              );
            },
          ),
          GoRoute(
            path: '/settings',
            pageBuilder: (_, state) =>
                _fadePage(state, const SettingsPage(tab: null)),
            routes: [
              GoRoute(
                path: ':tab',
                pageBuilder: (_, state) => _fadePage(
                  state,
                  SettingsPage(tab: state.pathParameters['tab']),
                ),
              ),
            ],
          ),
        ],
      ),
    ],
  );
}, dependencies: [initialRouteProvider]);
