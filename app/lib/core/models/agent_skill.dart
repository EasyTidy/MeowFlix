/// One coding assistant as `GET /api/agent/skills` reports it. The install
/// directory never leaves the daemon; only these flags reach the shell.
class AgentSkill {
  const AgentSkill({
    required this.id,
    required this.name,
    this.detected = false,
    this.installed = false,
  });

  final String id;
  final String name;
  final bool detected;
  final bool installed;

  factory AgentSkill.fromJson(Map<String, dynamic> json) => AgentSkill(
    id: json['id'] as String? ?? '',
    name: json['name'] as String? ?? '',
    detected: json['detected'] as bool? ?? false,
    installed: json['installed'] as bool? ?? false,
  );
}

/// The agent-skills switch plus the assistants found on this machine. The list
/// is empty while the switch is off, so the section can stand on the flag.
class AgentSkills {
  const AgentSkills({this.enabled = false, this.agents = const []});

  final bool enabled;
  final List<AgentSkill> agents;

  /// Assistants that are actually installed here; the rest cannot be
  /// configured and are not listed.
  List<AgentSkill> get usable =>
      agents.where((agent) => agent.detected).toList(growable: false);

  factory AgentSkills.fromJson(Map<String, dynamic> json) {
    final raw = json['agents'];
    return AgentSkills(
      enabled: json['enabled'] as bool? ?? false,
      agents: raw is List
          ? raw
                .whereType<Map<String, dynamic>>()
                .map(AgentSkill.fromJson)
                .where((agent) => agent.id.isNotEmpty)
                .toList(growable: false)
          : const [],
    );
  }
}
