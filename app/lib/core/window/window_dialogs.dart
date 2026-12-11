import 'package:flutter/services.dart';

const _channel = MethodChannel('meowflix/window');

/// Opens the native folder picker through the Windows runner. Returns the
/// selected directory, or null when the dialog was cancelled or the platform
/// has no runner-side picker.
Future<String?> pickFolder() async {
  try {
    return await _channel.invokeMethod<String>('pickFolder');
  } on MissingPluginException {
    return null;
  } on PlatformException {
    return null;
  }
}
