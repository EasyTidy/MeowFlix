import 'package:material_ui/material_ui.dart';

/// Navigation layout, from `ui.nav`.
enum NavPosition { top, side }

/// What kind of page is showing; decides padding and the header treatment.
enum PageKind { home, list, detail, settings, search, other }

/// Everything the shell frame needs to draw itself, computed once from the
/// route and the config. Widgets read it; nothing mutates it.
///
/// This replaces the eleven `<body>` state classes of the web page: there is
/// exactly one place that decides what the frame looks like.
@immutable
class PageChrome {
  const PageChrome({
    required this.nav,
    required this.page,
    required this.brightness,
    this.navCollapsed = false,
    this.ambient,
    this.topFade = false,
  });

  final NavPosition nav;
  final PageKind page;
  final Brightness brightness;
  final bool navCollapsed;

  /// Colour sampled from the current backdrop, when the home page follows it.
  final Color? ambient;

  /// Fade the top bar into the content (library.top_fade).
  final bool topFade;

  bool get isSide => nav == NavPosition.side;

  /// The header is transparent on the home page so the billboard shows through.
  bool get transparentHeader => page == PageKind.home;

  PageChrome copyWith({
    NavPosition? nav,
    PageKind? page,
    Brightness? brightness,
    bool? navCollapsed,
    Color? ambient,
    bool? topFade,
  }) {
    return PageChrome(
      nav: nav ?? this.nav,
      page: page ?? this.page,
      brightness: brightness ?? this.brightness,
      navCollapsed: navCollapsed ?? this.navCollapsed,
      ambient: ambient ?? this.ambient,
      topFade: topFade ?? this.topFade,
    );
  }
}

/// Maps a route path to the page kind the frame draws for it.
PageKind pageKindFor(String location) {
  if (location == '/home' || location == '/') return PageKind.home;
  if (location.startsWith('/settings')) return PageKind.settings;
  if (location.startsWith('/item/')) return PageKind.detail;
  if (location.startsWith('/search')) return PageKind.search;
  if (location.startsWith('/recent') ||
      location.startsWith('/movies') ||
      location.startsWith('/tv') ||
      location.startsWith('/genre/') ||
      location.startsWith('/collections')) {
    return PageKind.list;
  }
  return PageKind.other;
}
