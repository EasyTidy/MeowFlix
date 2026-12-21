/// The private-library lock state from `GET /api/private/status` and the
/// `private` event on `/api/events`. It never carries credentials.
class PrivateStatus {
  const PrivateStatus({
    this.enabled = false,
    this.locked = true,
    this.helloAvailable = false,
    this.helloEnabled = false,
    this.autoLockMinutes = 10,
    this.lastActivity = 0,
  });

  final bool enabled;
  final bool locked;
  final bool helloAvailable;
  final bool helloEnabled;
  final int autoLockMinutes;

  /// Unix time of the last unlock/activity while unlocked; 0 while locked.
  final int lastActivity;

  /// True only when the private library is enabled and the session is open.
  bool get unlocked => enabled && !locked;

  factory PrivateStatus.fromJson(Map<String, dynamic> json) => PrivateStatus(
        enabled: json['enabled'] == true,
        locked: json['locked'] as bool? ?? true,
        helloAvailable: json['hello_available'] == true,
        helloEnabled: json['hello_enabled'] == true,
        autoLockMinutes: (json['auto_lock_minutes'] as num?)?.toInt() ?? 0,
        lastActivity: (json['last_activity'] as num?)?.toInt() ?? 0,
      );

  PrivateStatus copyWith({
    bool? enabled,
    bool? locked,
    bool? helloAvailable,
    bool? helloEnabled,
    int? autoLockMinutes,
    int? lastActivity,
  }) =>
      PrivateStatus(
        enabled: enabled ?? this.enabled,
        locked: locked ?? this.locked,
        helloAvailable: helloAvailable ?? this.helloAvailable,
        helloEnabled: helloEnabled ?? this.helloEnabled,
        autoLockMinutes: autoLockMinutes ?? this.autoLockMinutes,
        lastActivity: lastActivity ?? this.lastActivity,
      );
}
