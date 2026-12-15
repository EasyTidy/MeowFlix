import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:meowflix_ui/core/theme/tokens.dart';
import 'package:meowflix_ui/core/widgets/lumen.dart';

const _themes = [('auto', '自动'), ('light', '浅色'), ('dark', '深色')];

Widget _host(Widget child, {Alignment alignment = Alignment.topLeft}) {
  return MaterialApp(
    theme: meowTheme(MeowTheme.darkWarm),
    home: Scaffold(
      body: Align(
        alignment: alignment,
        child: Padding(padding: const EdgeInsets.all(40), child: child),
      ),
    ),
  );
}

Widget _select({String value = 'auto', ValueChanged<String>? onChanged}) {
  return SizedBox(
    width: 240,
    child: LumenSelect<String>(
      value: value,
      options: _themes,
      onChanged: onChanged ?? (_) {},
    ),
  );
}

/// 触发器外框的颜色：高亮时是 accent，常态是 hairline。
Color? _ringColor(WidgetTester tester) {
  final frame = tester.widget<AnimatedContainer>(
    find
        .descendant(
          of: find.byType(LumenSelect<String>),
          matching: find.byType(AnimatedContainer),
        )
        .first,
  );
  final decoration = frame.foregroundDecoration;
  if (decoration is! BoxDecoration) return null;
  final border = decoration.border;
  return border is Border ? border.top.color : null;
}

void main() {
  group('LumenSelect', () {
    testWidgets('opens its menu under the trigger at the trigger width',
        (tester) async {
      await tester.pumpWidget(_host(_select()));
      final trigger = tester.getRect(find.byType(LumenSelect<String>));

      await tester.tap(find.byType(LumenSelect<String>));
      await tester.pumpAndSettle();

      // Labels start at the trigger's left edge and the current-value check
      // ends at its right edge: the menu is exactly as wide as the trigger.
      final option = tester.getRect(find.text('深色'));
      final check = tester.getRect(find.byIcon(Icons.check_rounded));
      expect(option.top, greaterThanOrEqualTo(trigger.bottom));
      expect(option.left, inInclusiveRange(trigger.left, trigger.left + 24));
      expect(check.right, inInclusiveRange(trigger.right - 24, trigger.right));
    });

    testWidgets('picking an option reports it and closes the menu',
        (tester) async {
      String? picked;
      await tester.pumpWidget(_host(_select(onChanged: (v) => picked = v)));

      await tester.tap(find.byType(LumenSelect<String>));
      await tester.pumpAndSettle();
      await tester.tap(find.text('深色'));
      await tester.pumpAndSettle();

      expect(picked, 'dark');
      expect(find.text('浅色'), findsNothing);
    });

    testWidgets('a tap outside closes the menu and keeps the value',
        (tester) async {
      String? picked;
      await tester.pumpWidget(_host(_select(onChanged: (v) => picked = v)));

      await tester.tap(find.byType(LumenSelect<String>));
      await tester.pumpAndSettle();
      expect(find.text('深色'), findsOneWidget);
      await tester.tapAt(const Offset(700, 500));
      await tester.pumpAndSettle();

      expect(picked, isNull);
      expect(find.text('深色'), findsNothing);
    });

    testWidgets('drops the focus ring once a value is picked', (tester) async {
      await tester.pumpWidget(_host(_select(onChanged: (_) {})));

      final idle = _ringColor(tester);
      expect(idle, isNotNull);

      await tester.tap(find.byType(LumenSelect<String>));
      await tester.pumpAndSettle();
      // Open: the trigger is highlighted.
      expect(_ringColor(tester), isNot(idle));

      await tester.tap(find.text('深色'));
      await tester.pumpAndSettle();
      // Closed: the trigger keeps focus for Esc, but must stop glowing.
      expect(_ringColor(tester), idle);
    });

    testWidgets('opens upward when there is no room below', (tester) async {
      await tester.pumpWidget(
        _host(_select(), alignment: Alignment.bottomLeft),
      );
      final trigger = tester.getRect(find.byType(LumenSelect<String>));

      await tester.tap(find.byType(LumenSelect<String>));
      await tester.pumpAndSettle();

      expect(
        tester.getRect(find.text('深色')).bottom,
        lessThanOrEqualTo(trigger.top),
      );
    });
  });

  testWidgets('text field, select and medium button share one height',
      (tester) async {
    await tester.pumpWidget(
      _host(
        Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            const SizedBox(width: 200, child: LumenTextField(hint: '地址')),
            _select(),
            LumenButton(
              label: '保存',
              size: LumenButtonSize.medium,
              onPressed: () {},
            ),
          ],
        ),
      ),
    );

    final field = tester.getSize(find.byType(LumenTextField)).height;
    expect(tester.getSize(find.byType(LumenSelect<String>)).height, field);
    expect(tester.getSize(find.byType(LumenButton)).height, field);
  });

  testWidgets('an obscured field can be revealed', (tester) async {
    await tester.pumpWidget(
      _host(
        const SizedBox(width: 240, child: LumenTextField(obscure: true)),
      ),
    );
    bool obscured() =>
        tester.widget<EditableText>(find.byType(EditableText)).obscureText;
    expect(obscured(), isTrue);

    await tester.tap(
      find.descendant(
        of: find.byType(LumenTextField),
        matching: find.byType(Icon),
      ),
    );
    await tester.pump();

    expect(obscured(), isFalse);
  });
}
