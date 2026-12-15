import 'package:material_ui/material_ui.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/models/api_error.dart';
import '../../core/providers.dart';
import '../../core/widgets/lumen.dart';
import '../../core/widgets/message_view.dart';
import 'settings_draft.dart';
import 'settings_widgets.dart';

/// Base for one settings category. Loads the config document, keeps a draft of
/// the sections the tab owns, and saves them with the revision it loaded.
abstract class SettingsTab extends ConsumerStatefulWidget {
  const SettingsTab({super.key});
}

abstract class SettingsTabState<T extends SettingsTab>
    extends ConsumerState<T> {
  /// Config sections this tab edits; only these are sent on save.
  List<String> get sectionNames;

  /// The form. Called inside a scroll view.
  List<Widget> buildFields(BuildContext context, SettingsDraft draft);

  /// Called after a save lands, so a tab whose fields own server-side state
  /// (a switch that gates a list, for instance) can refetch it.
  void onSaved() {}

  /// Called just before the draft is sent, for defaults a switch implies
  /// (an address and a token behind "enable the listener", for instance).
  void beforeSave(SettingsDraft draft) {}

  SettingsDraft? _draft;
  bool _saving = false;
  String? _saveError;

  @override
  Widget build(BuildContext context) {
    final i18n = ref.watch(i18nProvider);
    final async = ref.watch(configProvider);

    return async.when(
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
        detail: '$error',
        action: LumenButton(
          label: i18n.t('common.retry'),
          variant: LumenButtonVariant.secondary,
          size: LumenButtonSize.medium,
          onPressed: () => ref.invalidate(configProvider),
        ),
      ),
      data: (doc) {
        // A new document replaces an untouched draft; a dirty draft is kept
        // and the banner asks the user to reload before saving over it.
        if (_draft == null ||
            (!_draft!.dirty && _draft!.revision != doc.revision)) {
          _draft = SettingsDraft(doc, sectionNames);
          _saveError = null;
        }
        final draft = _draft!;
        final conflict = draft.dirty && draft.revision != doc.revision;
        return Column(
          children: [
            if (doc.parseError != null)
              SettingsColumn(
                child: SettingsNotice(
                  text: i18n.t('settings.parseError', {'msg': doc.parseError!}),
                  error: true,
                ),
              ),
            if (conflict)
              SettingsColumn(
                child: SettingsNotice(
                  text: i18n.t('settings.configChanged'),
                  error: true,
                ),
              ),
            Expanded(
              child: SettingsScroll(children: buildFields(context, draft)),
            ),
            SettingsSaveBar(
              dirty: draft.dirty,
              saving: _saving,
              error: _saveError,
              onSave: _save,
              onReload: _reload,
            ),
          ],
        );
      },
    );
  }

  Future<void> _save() => saveNow();

  /// Saves the draft right away. A control whose state must reach the daemon
  /// before the user touches the save bar (a switch that unlocks the rows
  /// below it, for instance) calls this. Returns whether the save landed.
  Future<bool> saveNow() async {
    final draft = _draft;
    if (draft == null) return false;
    beforeSave(draft);
    setState(() {
      _saving = true;
      _saveError = null;
    });
    try {
      await ref
          .read(apiClientProvider)
          .put<void>(
            'api/config',
            body: {...draft.changedSections(), 'revision': draft.revision},
          );
      draft.markSaved();
      if (mounted) setState(() {});
      // The saved file is newer than any snapshot we hold; drop it and fetch.
      ref.read(configDocProvider.notifier).apply(null);
      ref.invalidate(configProvider);
      onSaved();
      return true;
    } on ApiException catch (e) {
      if (mounted) {
        setState(() {
          _saveError = e.statusCode == 409
              ? ref.read(i18nProvider).t('settings.configChanged')
              : e.message;
        });
      }
    } on Object catch (e) {
      if (mounted) setState(() => _saveError = '$e');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
    return false;
  }

  void _reload() {
    setState(() {
      _draft = null;
      _saveError = null;
    });
    ref.read(configDocProvider.notifier).apply(null);
    ref.invalidate(configProvider);
  }
}
