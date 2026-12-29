part of 'onboarding_page.dart';

class _ConnectServerStep extends ConsumerStatefulWidget {
  const _ConnectServerStep({required this.busy, required this.onSubmit});
  final bool busy;
  final void Function(Map<String, dynamic>) onSubmit;
  @override
  ConsumerState<_ConnectServerStep> createState() => _ConnectServerState();
}

class _ConnectServerState extends ConsumerState<_ConnectServerStep> {
  final _address = TextEditingController();
  final _username = TextEditingController();
  final _password = TextEditingController();
  List<DiscoveredServer>? _found;
  DiscoveredServer? _selected;
  bool _searching = false;
  String? _notice;

  @override
  void dispose() {
    _address.dispose();
    _username.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _discover() async {
    if (_searching) return;
    setState(() {
      _searching = true;
      _notice = null;
    });
    try {
      final result = await ServerConnection(ref.read(apiClientProvider))
          .discover()
          .timeout(const Duration(seconds: 12));
      if (mounted) setState(() => _found = result);
    } on Object catch (e) {
      if (mounted) {
        setState(
          () => _notice = ref.read(i18nProvider).t(
            'settings.serverDiscoverFailed',
            {'msg': friendlyError(e)},
          ),
        );
      }
    } finally {
      if (mounted) setState(() => _searching = false);
    }
  }

  void _choose(DiscoveredServer server) {
    _password.clear();
    _username.text = server.noAuthUser;
    _address.text = server.address;
    setState(() {
      _selected = server;
      _notice = null;
    });
    if (server.canConnectWithoutPassword) _submit();
  }

  void _submit() {
    if (widget.busy) return;
    final address = ServerConnection.normalize(_address.text);
    if (serverWebUri(address) == null) {
      setState(
        () => _notice = ref
            .read(i18nProvider)
            .t('settings.serverAddressRequired'),
      );
      return;
    }
    setState(() => _notice = null);
    widget.onSubmit({
      'address': address,
      'username': _username.text.trim(),
      'password': _password.text,
      'type': _selected?.type ?? '',
      'name': _selected?.name ?? '',
      'skip_tls_verify': _selected?.skipTlsVerify ?? false,
    });
  }

  @override
  Widget build(BuildContext context) {
    final i = ref.watch(i18nProvider);
    return SettingsSection(
      title: i.t('settings.serverConnectTitle'),
      body: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Align(
              alignment: Alignment.centerLeft,
              child: LumenButton(
                label: i.t('settings.serverDiscover'),
                variant: LumenButtonVariant.secondary,
                icon: Icons.radar,
                size: LumenButtonSize.medium,
                loading: _searching,
                onPressed: widget.busy ? null : _discover,
              ),
            ),
            if (_found?.isEmpty == true) Text(i.t('cast.notFound')),
            for (final s in _found ?? const <DiscoveredServer>[])
              Material(
                type: MaterialType.transparency,
                child: ListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(s.name.isEmpty ? s.type : s.name),
                  subtitle: Text(s.address),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: widget.busy ? null : () => _choose(s),
                ),
              ),
            const SizedBox(height: 8),
            SettingsField(
              label: i.t('settings.address'),
              child: LumenTextField(
                controller: _address,
                hint: 'http://192.168.1.10:8096',
                onChanged: (_) {
                  if (_selected != null) {
                    setState(() {
                      _selected = null;
                      _password.clear();
                    });
                  }
                },
              ),
            ),
            if (_selected != null)
              Wrap(
                children: [
                  for (final user in _selected!.users)
                    TextButton(
                      onPressed: () => _username.text = user.name,
                      child: Text(user.name),
                    ),
                ],
              ),
            SettingsField(
              label: i.t('settings.username'),
              child: LumenTextField(controller: _username),
            ),
            SettingsField(
              label: i.t('settings.password'),
              child: LumenTextField(
                controller: _password,
                obscure: true,
                onSubmitted: (_) => _submit(),
              ),
            ),
            if (_notice != null) SettingsNotice(text: _notice!),
            const SizedBox(height: 8),
            Align(
              alignment: Alignment.centerLeft,
              child: LumenButton(
                label: i.t('cast.connect'),
                loading: widget.busy,
                onPressed: widget.busy ? null : _submit,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
