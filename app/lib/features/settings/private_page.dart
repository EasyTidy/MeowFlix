import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../core/models/api_error.dart';
import '../../core/models/private.dart';
import '../../core/providers.dart';
import '../../core/theme/lumen.dart';
import '../../core/widgets/lumen.dart';
import 'settings_draft.dart';
import 'settings_tab.dart';
import 'settings_widgets.dart';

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

  @override
  List<String> get sectionNames => const ['private'];

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _refreshStatus());
  }

  @override
  void dispose() {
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
    await ref.read(privateStatusProvider.notifier).refresh();
    if (!mounted) return;
    setState(() => _statusLoading = false);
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
      if (mounted) _snack(friendlyError(error));
    } finally {
      if (mounted) setState(() => _busy = null);
    }
  }

  Future<void> _unlockPassword() => _act('unlock', () async {
        final password = _unlockController.text;
        if (password.isEmpty) return;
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
            if (status.helloAvailable)
              SettingsRow(
                label: i18n.t('settings.privateHelloUnlock'),
                helper: status.helloEnabled
                    ? null
                    : i18n.t('settings.privateHelloNotEnabled'),
                child: LumenButton(
                  key: const Key('private-hello-unlock'),
                  label: i18n.t('settings.privateHelloUnlockAction'),
                  variant: LumenButtonVariant.secondary,
                  size: LumenButtonSize.medium,
                  loading: _busy == 'unlock-hello',
                  onPressed: _busy == null ? _unlockHello : null,
                ),
              ),
            SettingsField(
              label: i18n.t('settings.privateUnlockPassword'),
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
                  onPressed: _busy == null ? _unlockPassword : null,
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
  });

  final int value;
  final String invalidText;
  final ValueChanged<int> onChanged;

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
    if (!_invalid && widget.value.toString() != _controller.text) {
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
