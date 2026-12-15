import 'package:material_ui/material_ui.dart';

/// The library grid from 12-ui-component-design: 168px max cell, 16px column
/// gap and 24px row gap. Shared so browse, search and collections stay equal.
const meowGridDelegate = SliverGridDelegateWithMaxCrossAxisExtent(
  maxCrossAxisExtent: 168,
  crossAxisSpacing: 16,
  mainAxisSpacing: 24,
  childAspectRatio: 2 / 3.45,
);
