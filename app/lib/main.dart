import 'dart:async';
import 'dart:io';

import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:media_kit/media_kit.dart';

import 'bootstrap/bootstrap.dart';
import 'core/i18n/i18n.dart';
import 'core/providers.dart';
import 'core/theme/tokens.dart';
import 'core/window/backdrop.dart';
import 'core/window/window_hover.dart';
import 'core/window/window_shell_impl.dart';
import 'features/connecting/connecting_page.dart';
import 'features/onboarding/onboarding_controller.dart';
import 'router.dart';

/// Interface contract level this build speaks. Must match `ui.APIVersion` in
/// the daemon; the UI directory and the daemon are always shipped together.
const expectedApiLevel = 1;

Future<void> main(List<String> args) async {
  WidgetsFlutterBinding.ensureInitialized();
  MediaKit.ensureInitialized();
  final launch = LaunchArgs.parse(args);
  final playerWindow =
      launch.route != null && launch.route!.startsWith('/player');
  MaximizeButtonHover.bind();
  await WindowManagerShell.initialize(dev: launch.dev, playerWindow: playerWindow);
  // Registers the platform channel; the actual material is applied once the
  // daemon reports ui.backdrop.
  await WindowBackdrop.initialize();

  runApp(
    ProviderScope(
      child: _Bootstrap(
        configPath: launch.configPath,
        route: launch.route,
        dev: launch.dev,
      ),
    ),
  );

  // The native window is created hidden and revealed once Flutter has painted
  // its first frame, so no empty window flashes on startup. The timer is a
  // safety net: if the first frame never arrives the window still appears.
  var revealed = false;
  void reveal() {
    if (revealed) return;
    revealed = true;
    WindowManagerShell.instance.show();
  }

  WidgetsBinding.instance.addPostFrameCallback((_) => reveal());
  Timer(const Duration(seconds: 5), reveal);
}

/// Connects to the daemon, then hands the session to the app. Shows the
/// waiting page while it retries.
class _Bootstrap extends StatefulWidget {
  const _Bootstrap({required this.configPath, this.route, this.dev = false});

  final String configPath;
  final String? route;
  final bool dev;

  @override
  State<_Bootstrap> createState() => _BootstrapState();
}

class _BootstrapState extends State<_Bootstrap> {
  Session? _session;
  String _initialRoute = '/home';
  String? _reason;
  bool _failed = false;

  /// Language of the waiting / error pages. `auto` follows the platform until
  /// the handshake learns the daemon's ui.language, which then wins.
  String _language = 'auto';

  @override
  void initState() {
    super.initState();
    _connect();
  }

  Future<void> _connect() async {
    setState(() {
      _failed = false;
      _reason = null;
    });
    final bootstrapper = Bootstrapper(
      configPath: widget.configPath,
      expectedApiLevel: expectedApiLevel,
      language: _language,
      dev: widget.dev,
      onLanguage: (language) {
        if (mounted) setState(() => _language = language);
      },
    );
    try {
      final session = await bootstrapper.connect(
        onWaiting: (reason) {
          if (mounted) setState(() => _reason = reason);
        },
      );
      _initialRoute = await onboardingRoute(
        session.client,
        widget.route ?? '/home',
      );
      if (mounted) setState(() => _session = session);
    } on ApiLevelMismatch catch (e) {
      if (mounted) {
        setState(() {
          _failed = true;
          _reason = '${I18n(_language).t('shell.versionMismatch')} ($e)';
        });
      }
    } on TimeoutException catch (e) {
      if (mounted) {
        setState(() {
          _failed = true;
          _reason = e.message;
        });
      }
      // Step 6: the daemon is gone; do not stay on screen forever.
      await Future<void>.delayed(const Duration(seconds: 10));
      exit(0);
    }
  }

  @override
  Widget build(BuildContext context) {
    final session = _session;
    if (session == null) {
      return MaterialApp(
        debugShowCheckedModeBanner: false,
        theme: meowTheme(MeowTheme.darkGold),
        home: ConnectingPage(
          language: _language,
          reason: _reason,
          failed: _failed,
          onRetry: _connect,
        ),
      );
    }
    return ProviderScope(
      overrides: [
        sessionProvider.overrideWithValue(session),
        initialRouteProvider.overrideWithValue(_initialRoute),
      ],
      child: _App(session: session),
    );
  }
}

class _App extends ConsumerWidget {
  const _App({required this.session});

  final Session session;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    // Start the event stream as soon as the session exists.
    ref.watch(eventStreamProvider(session));
    final router = ref.watch(routerProvider);
    final scheme = ref.watch(effectiveThemeProvider);
    final font = ref.watch(appFontProvider);
    final i18n = ref.watch(i18nProvider);
    // Apply the optional Mica material when ui.backdrop or the theme changes;
    // the post-frame call covers the value that already exists on first build.
    final backdrop = ref.watch(windowBackdropProvider);
    ref.listen<(bool, bool, Color)>(windowBackdropProvider, (_, next) {
      WindowBackdrop.apply(mica: next.$1, dark: next.$2, color: next.$3);
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      WindowBackdrop.apply(
        mica: backdrop.$1,
        dark: backdrop.$2,
        color: backdrop.$3,
      );
    });
    return MaterialApp.router(
      debugShowCheckedModeBanner: false,
      title: 'MeowFlix',
      // Built-in menus (text selection, date pickers, ...) follow the app's
      // language, not the system default; the theme above is separate.
      locale: Locale(i18n.languageCode),
      localizationsDelegates: GlobalMaterialLocalizations.delegates,
      supportedLocales: const [Locale('en'), Locale('zh')],
      theme: meowTheme(
        scheme,
        fontFamily: font.family,
        fontFamilyFallback: font.fallback,
        // Dialogs become translucent sheets over Mica; the theme is rebuilt
        // when the window material or scheme changes.
        mica: backdrop.$1,
      ),
      routerConfig: router,
    );
  }
}
