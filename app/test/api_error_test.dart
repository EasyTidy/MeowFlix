import 'package:flutter_test/flutter_test.dart';
import 'package:meowflix_ui/core/models/api_error.dart';

void main() {
  test('friendlyError shows the daemon message without the wrapper', () {
    final err = ApiException(
      statusCode: 422,
      code: 'invalid',
      message: '未找到播放器「mpv」，请在 设置 → 播放 中配置可执行文件路径',
    );
    expect(friendlyError(err), contains('未找到播放器「mpv」'));
    expect(friendlyError(err), isNot(contains('ApiException')));
    expect(friendlyError(StateError('other')), contains('other'));
  });
}
