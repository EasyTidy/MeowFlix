import 'dart:convert';

import '../../core/models/config_doc.dart';

/// A mutable copy of the config sections one tab edits, plus the revision the
/// copy came from. Saving sends the sections with that revision so a change
/// made in another window is not silently overwritten (the daemon answers
/// 409 config_conflict).
class SettingsDraft {
  SettingsDraft(this.document, this.sectionNames) {
    for (final name in sectionNames) {
      sections[name] = Map<String, dynamic>.from(document.section(name));
    }
    _baseline = _encode();
  }

  final ConfigDocument document;
  final List<String> sectionNames;
  final Map<String, Map<String, dynamic>> sections = {};

  late String _baseline;

  String get revision => document.revision;
  bool get dirty => _encode() != _baseline;

  Map<String, dynamic> section(String name) =>
      sections[name] ??= <String, dynamic>{};

  T get<T>(String name, String key, T fallback) {
    final value = section(name)[key];
    return value is T ? value : fallback;
  }

  int getInt(String name, String key, int fallback) {
    final value = section(name)[key];
    if (value is num) return value.toInt();
    return int.tryParse('$value') ?? fallback;
  }

  List<String> getList(String name, String key) {
    final value = section(name)[key];
    return value is List ? value.whereType<String>().toList() : const [];
  }

  String getComma(String name, String key) => getList(name, key).join(', ');

  void set(String name, String key, Object? value) {
    section(name)[key] = value;
  }

  void setComma(String name, String key, String text) {
    final list = text
        .split(',')
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();
    set(name, key, list);
  }

  Map<String, dynamic> changedSections() => {
        for (final name in sectionNames) name: sections[name],
      };

  void markSaved() {
    _baseline = _encode();
  }

  String _encode() {
    final ordered = {
      for (final name in sectionNames) name: sections[name],
    };
    return jsonEncode(ordered);
  }
}
