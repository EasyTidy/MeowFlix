import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/i18n/i18n.dart';
import '../../core/models/api_error.dart';
import '../../core/models/private.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

/// Maps the private API's error codes to localized copy; unknown errors keep
/// the daemon's message via [friendlyError].
String _privateErrorText(I18n i18n, Object error) {
  if (error is ApiException) {
    switch (error.code) {
      case 'unlock_failed':
        return i18n.t('settings.privateErrUnlockFailed');
      case 'rate_limited':
        return i18n.t('settings.privateErrRateLimited');
      case 'hello_unavailable':
        return i18n.t('settings.privateErrHelloUnavailable');
      case 'hello_canceled':
        return i18n.t('settings.privateErrHelloCanceled');
      case 'hello_failed':
        return i18n.t('settings.privateErrHelloFailed');
      case 'private_locked':
        return i18n.t('settings.privateErrLocked');
      case 'bad_request':
        return i18n.t('settings.privateErrBadRequest');
    }
  }
  return friendlyError(error);
}

/// Settings → 私密媒体库. The page is the single control surface for the
/// private-library lock: status, unlock (password and Windows Hello when the
/// device offers it), lock now, password change, reset while unlocked, and the
/// `private` config section (enabled / auto-lock minutes).
class PrivateSettingsPage extends SettingsTab {
  const PrivateSettingsPage({super.key});

  @override
  ConsumerState<PrivateSettingsPage> createState() => _PrivateState();
}

class _PrivateState extends SettingsTabState<PrivateSettingsPage> {
  final TextEditingController _unlockController = TextEditingController();
  final TextEditingController _oldController = TextEditingController();
  final TextEditingController _newController = TextEditingController();

  /// Action currently in flight (`unlock`, `lock`, ...), so its button spins
  /// and the other actions wait.
  String? _busy;
  bool _statusLoading = true;

  /// Whether the auto-lock field currently holds an in-range value. An invalid
  /// edit keeps the old draft value, so saving is blocked until it is fixed.
  bool _autoLockValid = true;

  /// The unlock password is empty: the submit button stays disabled and the
  /// field shows a hint instead of a silent no-op.
  bool _unlockEmpty = true;

  /// One delayed status re-read after enabling the library: the daemon's
  /// Windows Hello capability probe runs asynchronously, so the first status
  /// can say "unavailable" before the probe finishes.
  Timer? _helloRetry;
  bool _helloRetried = false;

  @override
  List<String> get sectionNames => const ['private'];

  @override
  void initState() {
    super.initState();
    _unlockController.addListener(_onUnlockChanged);
    WidgetsBinding.instance.addPostFrameCallback((_) => _refreshStatus());
  }

  void _onUnlockChanged() {
    final empty = _unlockController.text.isEmpty;
    if (empty != _unlockEmpty && mounted) {
      setState(() => _unlockEmpty = empty);
    }
  }

  @override
  Future<bool> saveNow() async {
    if (!_autoLockValid) {
      _snack(ref.read(i18nProvider).t('settings.privateAutoLockInvalid'));
      return false;
    }
    return super.saveNow();
  }

  @override
  void dispose() {
    _helloRetry?.cancel();
    _unlockController.dispose();
    _oldController.dispose();
    _newController.dispose();
    super.dispose();
  }

  @override
  void onSaved() => _refreshStatus();

  @override
  void beforeSave(SettingsDraft draft) {
    // hide_when_locked is fixed at true; keep it explicit when saving a
    // config document that predates the private section.
    draft.section('private')['hide_when_locked'] = true;
  }

  Future<void> _refreshStatus() async {
    final status = await ref.read(privateStatusProvider.notifier).refresh();
    if (!mounted) return;
    setState(() => _statusLoading = false);
    if (status == null || !status.enabled || status.helloAvailable) {
      _helloRetried = false;
      return;
    }
    // Enabled but the capability probe is still running: re-read once shortly
    // after it should have finished so the Hello toggle appears without
    // leaving the page.
    if (!_helloRetried && _helloRetry == null) {
      _helloRetry = Timer(const Duration(milliseconds: 1500), () {
        _helloRetry = null;
        _helloRetried = true;
        if (mounted) _refreshStatus();
      });
    }
  }

  void _snack(String message) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text(message)));
  }

  void _applyStatus(Object? response) {
    if (response is Map) {
      ref
          .read(privateStatusProvider.notifier)
          .apply(PrivateStatus.fromJson(Map<String, dynamic>.from(response)));
    }
  }

  Future<void> _act(String name, Future<void> Function() action) async {
    if (_busy != null) return;
    setState(() => _busy = name);
    try {
      await action();
    } on Object catch (error) {
      if (mounted) _snack(_privateErrorText(ref.read(i18nProvider), error));
    } finally {
      if (mounted) setState(() => _busy = null);
    }
  }

  Future<void> _unlockPassword() => _act('unlock', () async {
        final password = _unlockController.text;
        if (password.isEmpty) {
          if (mounted) setState(() => _unlockEmpty = true);
          return;
        }
        final res =
            await ref.read(apiClientProvider).post<Map<String, dynamic>>(
          'api/private/unlock',
          body: {'method': 'password', 'password': password},
        );
        _applyStatus(res);
        _unlockController.clear();
      });

  Future<void> _unlockHello() => _act('unlock-hello', () async {
        final res =
            await ref.read(apiClientProvider).post<Map<String, dynamic>>(
          'api/private/unlock',
          body: {'method': 'hello'},
        );
        _applyStatus(res);
      });

  Future<void> _lockNow() => _act('lock', () async {
        final res = await ref
            .read(apiClientProvider)
            .post<Map<String, dynamic>>('api/private/lock');
        _applyStatus(res);
      });

  Future<void> _changePassword() => _act('password', () async {
        final i18n = ref.read(i18nProvider);
        final res =
            await ref.read(apiClientProvider).post<Map<String, dynamic>>(
          'api/private/password',
          body: {
            'old_password': _oldController.text,
            'new_password': _newController.text,
          },
        );
        _applyStatus(res);
        _oldController.clear();
        _newController.clear();
        _snack(i18n.t('settings.privatePasswordChanged'));
      });

  Future<void> _setHello(bool enabled) => _act('hello', () async {
        final res =
            await ref.read(apiClientProvider).post<Map<String, dynamic>>(
          'api/private/hello',
          body: {'enabled': enabled},
        );
        _applyStatus(res);
      });

  Future<void> _reset() async {
    final i18n = ref.read(i18nProvider);
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        backgroundColor: LumenPalette.of(context).overlay,
        title: Text(
          i18n.t('settings.privateResetConfirmTitle'),
          style: SettingsText.label(context),
        ),
        content: SizedBox(
          width: 360,
          child: Text(
            i18n.t('settings.privateResetConfirmBody'),
            style: SettingsText.secondary(context),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(i18n.t('common.cancel')),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(i18n.t('settings.privateResetOk')),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    await _act('reset', () async {
      final res = await ref
          .read(apiClientProvider)
          .post<Map<String, dynamic>>('api/private/reset');
      _applyStatus(res);
      _snack(i18n.t('settings.privateResetDone'));
    });
  }

  Widget _statusControl(BuildContext context, PrivateStatus? status) {
    final i18n = ref.watch(i18nProvider);
    final p = LumenPalette.of(context);
    if (status == null) {
      if (_statusLoading) {
        return const SizedBox(
          width: 22,
          height: 22,
          child: CircularProgressIndicator(strokeWidth: 2),
        );
      }
      return LumenButton(
        label: i18n.t('common.retry'),
        variant: LumenButtonVariant.secondary,
        size: LumenButtonSize.compact,
        onPressed: () {
          setState(() => _statusLoading = true);
          _refreshStatus();
        },
      );
    }
    final label = !status.enabled
        ? i18n.t('settings.privateStatusDisabled')
        : status.locked
            ? i18n.t('settings.privateStatusLocked')
            : i18n.t('settings.privateStatusUnlocked');
    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(
          status.unlocked ? Icons.lock_open_outlined : Icons.lock_outline,
          size: 18,
          color: status.unlocked ? p.accent : p.textSecondary,
        ),
        const SizedBox(width: LumenSpace.sm),
        Text(
          label,
          key: const Key('private-status-label'),
          style: SettingsText.label(context),
        ),
      ],
    );
  }

  @override
  List<Widget> buildFields(BuildContext context, SettingsDraft draft) {
    final i18n = ref.watch(i18nProvider);
    final status = ref.watch(privateStatusProvider);
    final enabled = draft.get('private', 'enabled', false);
    final lockedUnlockable = status != null && status.enabled && status.locked;
    final unlocked = status != null && status.unlocked;

    return [
      SettingsSection(
        title: i18n.t('settings.privateStatusSection'),
        children: [
          SettingsRow(
            label: i18n.t('settings.privateStatus'),
            child: _statusControl(context, status),
          ),
          if (status != null && status.enabled && status.helloAvailable)
            SettingsToggle(
              label: i18n.t('settings.privateHello'),
              helper: i18n.t('settings.privateHelloHint'),
              value: status.helloEnabled,
              onChanged: _busy == null ? _setHello : (_) {},
            ),
        ],
      ),
      if (lockedUnlockable)
        SettingsSection(
          title: i18n.t('settings.privateUnlockSection'),
          children: [
            if (status.helloAvailable && status.helloEnabled)
              SettingsRow(
                label: i18n.t('settings.privateHelloUnlock'),
                child: LumenButton(
                  key: const Key('private-hello-unlock'),
                  label: i18n.t('settings.privateHelloUnlockAction'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  loading: _busy == 'unlock-hello',
                  onPressed: _busy == null ? _unlockHello : null,
                ),
              )
            else if (status.helloAvailable)
              SettingsRow(
                label: i18n.t('settings.privateHelloUnlock'),
                helper: i18n.t('settings.privateHelloNotEnabled'),
              ),
            SettingsField(
              label: i18n.t('settings.privateUnlockPassword'),
              helper: _unlockEmpty
                  ? i18n.t('settings.privateUnlockPasswordRequired')
                  : null,
              child: LumenTextField(
                key: const Key('private-unlock-password'),
                controller: _unlockController,
                obscure: true,
                hint: i18n.t('settings.privatePasswordHint'),
                onSubmitted: (_) => _unlockPassword(),
              ),
            ),
            SettingsActions(
              children: [
                LumenButton(
                  key: const Key('private-unlock-submit'),
                  label: i18n.t('settings.privateUnlockAction'),
                  size: LumenButtonSize.medium,
                  loading: _busy == 'unlock',
                  onPressed: _busy == null && !_unlockEmpty
                      ? _unlockPassword
                      : null,
                ),
              ],
            ),
          ],
        ),
      if (unlocked)
        SettingsSection(
          title: i18n.t('settings.privateLockSection'),
          children: [
            SettingsRow(
              label: i18n.t('settings.privateLockNow'),
              helper: i18n.t('settings.privateLockHint'),
              child: LumenButton(
                key: const Key('private-lock-now'),
                label: i18n.t('settings.privateLockNowAction'),
                variant: LumenButtonVariant.secondary,
                size: LumenButtonSize.medium,
                loading: _busy == 'lock',
                onPressed: _busy == null ? _lockNow : null,
              ),
            ),
          ],
        ),
      SettingsSection(
        title: i18n.t('settings.privatePasswordSection'),
        children: [
          SettingsField(
            label: i18n.t('settings.privateOldPassword'),
            helper: i18n.t('settings.privateOldPasswordHint'),
            child: LumenTextField(
              key: const Key('private-old-password'),
              controller: _oldController,
              obscure: true,
            ),
          ),
          SettingsField(
            label: i18n.t('settings.privateNewPassword'),
            helper: i18n.t('settings.privateNewPasswordHint'),
            child: LumenTextField(
              key: const Key('private-new-password'),
              controller: _newController,
              obscure: true,
            ),
          ),
          SettingsActions(
            children: [
              LumenButton(
                key: const Key('private-change-password'),
                label: i18n.t('settings.privateChangePassword'),
                size: LumenButtonSize.medium,
                loading: _busy == 'password',
                onPressed: _busy == null ? _changePassword : null,
              ),
            ],
          ),
        ],
      ),
      if (unlocked)
        SettingsSection(
          title: i18n.t('settings.privateResetSection'),
          children: [
            SettingsRow(
              label: i18n.t('settings.privateReset'),
              helper: i18n.t('settings.privateResetHint'),
              child: LumenButton(
                key: const Key('private-reset'),
                label: i18n.t('settings.privateResetAction'),
                variant: LumenButtonVariant.danger,
                size: LumenButtonSize.medium,
                loading: _busy == 'reset',
                onPressed: _busy == null ? _reset : null,
              ),
            ),
          ],
        ),
      SettingsSection(
        title: i18n.t('settings.privateConfigSection'),
        children: [
          SettingsToggle(
            label: i18n.t('settings.privateEnable'),
            helper: i18n.t('settings.privateEnableHint'),
            value: enabled,
            onChanged: (v) =>
                setState(() => draft.set('private', 'enabled', v)),
          ),
          SettingsField(
            label: i18n.t('settings.privateAutoLock'),
            helper: i18n.t('settings.privateAutoLockHint'),
            child: _AutoLockField(
              key: const Key('private-auto-lock'),
              value: draft.getInt('private', 'auto_lock_minutes', 10),
              invalidText: i18n.t('settings.privateAutoLockInvalid'),
              onChanged: (v) =>
                  setState(() => draft.set('private', 'auto_lock_minutes', v)),
              onValidityChanged: (valid) => _autoLockValid = valid,
            ),
          ),
        ],
      ),
    ];
  }
}

/// Whole-minute auto-lock input. Only in-range integers reach the draft so an
/// invalid edit never turns into a rejected config save; the range error is
/// shown under the field while typing.
class _AutoLockField extends StatefulWidget {
  const _AutoLockField({
    super.key,
    required this.value,
    required this.invalidText,
    required this.onChanged,
    required this.onValidityChanged,
  });

  final int value;
  final String invalidText;
  final ValueChanged<int> onChanged;

  /// Reports whether the field holds a valid value so the page can block a
  /// save that would otherwise silently write the previous number back.
  final ValueChanged<bool> onValidityChanged;

  @override
  State<_AutoLockField> createState() => _AutoLockFieldState();
}

class _AutoLockFieldState extends State<_AutoLockField> {
  late final TextEditingController _controller = TextEditingController(
    text: '${widget.value}',
  );
  bool _invalid = false;

  @override
  void didUpdateWidget(_AutoLockField oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.value.toString() != _controller.text) {
      final wasInvalid = _invalid;
      _invalid = false;
      if (wasInvalid) widget.onValidityChanged(true);
      _controller.value = TextEditingValue(
        text: '${widget.value}',
        selection: TextSelection.collapsed(offset: '${widget.value}'.length),
      );
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _onChanged(String raw) {
    final value = int.tryParse(raw.trim());
    final valid = value != null && value >= 0 && value <= 1440;
    setState(() => _invalid = !valid);
    widget.onValidityChanged(valid);
    if (valid) widget.onChanged(value);
  }

  @override
  Widget build(BuildContext context) {
    final p = LumenPalette.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        LumenTextField(
          controller: _controller,
          hint: '0–1440',
          onChanged: _onChanged,
        ),
        if (_invalid)
          Padding(
            padding: const EdgeInsets.only(top: LumenSpace.xs),
            child: Text(
              widget.invalidText,
              style: SettingsText.secondary(context).copyWith(color: p.danger),
            ),
          ),
      ],
    );
  }
}
