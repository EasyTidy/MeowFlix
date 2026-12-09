import 'package:material_ui/material_ui.dart';

import '../shell/placeholder.dart';

/// Search page. The query lives in the address (`/search?q=`), so a search is
/// linkable and survives a reload.
class SearchPage extends StatelessWidget {
  const SearchPage({super.key, this.query});

  final String? query;

  @override
  Widget build(BuildContext context) {
    return FeaturePlaceholder(
      titleKey: 'page.search',
      stageKey: 'placeholder.stageSearch',
      note: query == null ? null : 'q: $query',
    );
  }
}
