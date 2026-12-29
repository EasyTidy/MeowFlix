part of 'onboarding_page.dart';

class _CastReadyStep extends ConsumerStatefulWidget {
  const _CastReadyStep({super.key, required this.server});
  final EmbyServer server;
  @override
  ConsumerState<_CastReadyStep> createState() => _CastReadyState();
}

class _CastReadyState extends ConsumerState<_CastReadyStep> {
  late final CastVerification _verification;
  late final Timer _timer;
  bool _hint = false, _openFailed = false, _verified = false, _fresh = false;

  @override
  void initState() {
    super.initState();
    _verification = CastVerification(ref.read(statusProvider)?.cast);
    _timer = Timer(const Duration(seconds: 30), () {
      if (mounted) setState(() => _hint = true);
    });
  }

  @override
  void dispose() {
    _timer.cancel();
    super.dispose();
  }

  Future<void> _open(Uri uri) async {
    var ok = false;
    try {
      ok = await launchUrl(uri, mode: LaunchMode.externalApplication);
    } on Object {
      ok = false;
    }
    if (mounted) setState(() => _openFailed = !ok);
  }

  void _observe(CastStatus? cast) {
    _fresh = _verification.observe(cast);
    if (_fresh && cast?.result == 'started' && !_verified) {
      _verified = true;
      // The actual server is already saved; persistence must not block playback.
      unawaited(
        OnboardingController(ref.read(apiClientProvider))
            .mark('verified')
            .catchError((Object _) {}),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    ref.listen(statusProvider, (_, next) => _observe(next?.cast));
    final i = ref.watch(i18nProvider);
    final status = ref.watch(statusProvider);
    final cast = status?.cast;
    final uri = serverWebUri(widget.server.address);
    final device = cast?.device ?? '';
    final ready = cast?.ready == true && cast?.available == true;
    final connected = status?.connected == true;
    final title = widget.server.name.isEmpty
        ? widget.server.type
        : widget.server.name;
    return SettingsSection(
      title: i.t('cast.verify'),
      body: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              '$title · ${i.t(connected ? 'cast.signedIn' : 'settings.sourceNotConnected')}',
              style: LumenType.headline,
            ),
            const SizedBox(height: 10),
            Text(i.t(cast?.ready == true ? 'cast.ready' : 'cast.waiting')),
            if (device.isNotEmpty)
              Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  SelectableText(device, style: LumenType.title),
                  IconButton(
                    tooltip: i.t('cast.copy'),
                    icon: const Icon(Icons.copy_outlined),
                    onPressed: () =>
                        Clipboard.setData(ClipboardData(text: device)),
                  ),
                ],
              ),
            if (ready) ...[
              Text(i.t('cast.steps', {'device': device})),
              const SizedBox(height: 14),
              Align(
                alignment: Alignment.centerLeft,
                child: LumenButton(
                  label: i.t('cast.open'),
                  icon: Icons.open_in_new,
                  onPressed: uri == null ? null : () => _open(uri),
                ),
              ),
              if (_openFailed && uri != null) SelectableText(uri.toString()),
            ],
            const SizedBox(height: 12),
            if (_fresh && cast?.result == 'started')
              Text(
                i.t('cast.started', {'player': cast!.actualPlayer}),
                style: LumenType.headline.copyWith(
                  color: LumenPalette.of(context).success,
                ),
              )
            else if (_fresh && cast?.result == 'failed')
              SettingsNotice(
                error: true,
                text: i.t(switch (cast!.error) {
                  'resolve' => 'cast.resolveFailed',
                  'no_player' => 'cast.missing',
                  _ => 'cast.launchFailed',
                }),
              )
            else if (_hint || status?.mediaServerEnabled == false)
              SettingsNotice(text: i.t('cast.troubleshoot')),
          ],
        ),
      ),
    );
  }
}
