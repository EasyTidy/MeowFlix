// Lumen · 流明 —— 影视 App 设计令牌
// 所有颜色、字号、间距、圆角、阴影、动效的唯一来源。
// 组件里不要写魔法数字，一律引用这里。

import 'package:material_ui/material_ui.dart';

/// ── 色板 ──────────────────────────────────────────────
/// 深色为主（影院环境），浅色为辅助（日间/无障碍）。
abstract final class LumenColors {
  // 深色
  static const void_ = Color(0xFF08090C); // 画布 / 幕布黑
  static const surface = Color(0xFF101218);
  static const surfaceRaised = Color(0xFF171A22);
  static const surfaceOverlay = Color(0xFF1F232C);
  static const hairline = Color(0x14FFFFFF); // 7% 白，1px 描边
  static const hairlineStrong = Color(0x29FFFFFF);

  static const textPrimary = Color(0xFFF4F5F7);
  static const textSecondary = Color(0xFF9AA1AF);
  static const textTertiary = Color(0xFF626878);
  static const textInverse = Color(0xFF0A0B0E);

  // 强调色：铜金。只给"播放"和主操作，一屏最多两处。
  static const accent = Color(0xFFE8B45F);
  static const accentPressed = Color(0xFFD19E48);
  static const accentSoft = Color(0x1FE8B45F); // 12% 金色底
  static const onAccent = Color(0xFF1A1305);

  // 语义色
  static const info = Color(0xFF6E9CF6);
  static const success = Color(0xFF4FC49A);
  static const warning = Color(0xFFF0B429);
  static const danger = Color(0xFFF2555A);
  static const dangerSoft = Color(0x1FF2555A);

}

/// ── 浅色映射（同一语义，换一套值）─────────────────────
/// Dart 不支持嵌套类，单独放一个顶层类；用法与深色一致。
abstract final class LumenColorsLight {
  static const void_ = Color(0xFFF6F5F2); // 米白纸感
  static const surface = Color(0xFFFFFFFF);
  static const surfaceRaised = Color(0xFFFBFAF7);
  static const surfaceOverlay = Color(0xFFFFFFFF);
  static const hairline = Color(0x14000000);
  static const hairlineStrong = Color(0x29000000);
  static const textPrimary = Color(0xFF14161B);
  static const textSecondary = Color(0xFF5C6270);
  static const textTertiary = Color(0xFF8A909E);
  static const accent = Color(0xFFB67A22);
  static const accentSoft = Color(0x1FB67A22);
  static const onAccent = Color(0xFFFFFFFF);
  static const danger = Color(0xFFD8383E);
}

/// ── 间距：4pt 网格 ────────────────────────────────────
abstract final class LumenSpace {
  static const xxs = 2.0;
  static const xs = 4.0;
  static const sm = 8.0;
  static const md = 12.0;
  static const lg = 16.0;
  static const xl = 20.0;
  static const xxl = 24.0;
  static const xxxl = 32.0;
  static const huge = 40.0;
  static const giant = 48.0;

  /// 页面左右安全边距
  static const page = 20.0;
  /// 卡片内部留白
  static const cardPad = 16.0;
}

/// ── 圆角 ──────────────────────────────────────────────
abstract final class LumenRadius {
  static const xs = 6.0;
  static const sm = 10.0;
  static const md = 14.0; // 按钮、输入框默认
  static const lg = 20.0; // 卡片、菜单
  static const xl = 28.0;
  static const full = 999.0;

  static const rSm = BorderRadius.all(Radius.circular(sm));
  static const rMd = BorderRadius.all(Radius.circular(md));
  static const rLg = BorderRadius.all(Radius.circular(lg));
  static const rFull = BorderRadius.all(Radius.circular(full));
}

/// ── 尺寸 ──────────────────────────────────────────────
abstract final class LumenSizes {
  static const buttonHeight = 48.0;
  static const buttonHeightSm = 38.0;
  static const fieldHeight = 54.0;
  static const searchHeight = 48.0;
  static const iconButton = 44.0;
  static const fabPlay = 60.0;
  static const heroPlay = 76.0;
  static const miniPlay = 40.0;
  static const touchTarget = 44.0; // 最小可点区域
  static const posterWidth = 118.0;
  static const posterRatio = 2 / 3;
}

/// ── 字阶 ──────────────────────────────────────────────
/// 中文回退 PingFang SC / Noto Sans SC，英文数字优先 Inter。
abstract final class LumenType {
  static const display = TextStyle(
      fontSize: 32, height: 1.2, fontWeight: FontWeight.w700, letterSpacing: -0.6);
  static const title = TextStyle(
      fontSize: 22, height: 1.27, fontWeight: FontWeight.w600, letterSpacing: -0.3);
  static const headline = TextStyle(
      fontSize: 17, height: 1.4, fontWeight: FontWeight.w600, letterSpacing: -0.1);
  static const body = TextStyle(
      fontSize: 15, height: 1.47, fontWeight: FontWeight.w400);
  static const label = TextStyle(
      fontSize: 13, height: 1.38, fontWeight: FontWeight.w500);
  static const caption = TextStyle(
      fontSize: 11, height: 1.45, fontWeight: FontWeight.w500, letterSpacing: 0.4);
  /// 用于时长、年份、集数等数字信息
  static const numeric = TextStyle(
      fontSize: 13,
      height: 1.3,
      fontWeight: FontWeight.w500,
      fontFeatures: [FontFeature.tabularFigures()]);
}

/// ── 阴影 / 光晕 ───────────────────────────────────────
abstract final class LumenShadow {
  static const e1 = [
    BoxShadow(color: Color(0x66000000), blurRadius: 2, offset: Offset(0, 1)),
  ];
  static const e2 = [
    BoxShadow(color: Color(0x73000000), blurRadius: 24, offset: Offset(0, 8)),
  ];
  static const e3 = [
    BoxShadow(color: Color(0x8C000000), blurRadius: 48, offset: Offset(0, 20)),
  ];
  /// 金色播放键的呼吸光晕（只用在这一处）
  static const accentGlow = [
    BoxShadow(color: Color(0x40E8B45F), blurRadius: 28, offset: Offset(0, 8)),
    BoxShadow(color: Color(0x66000000), blurRadius: 12, offset: Offset(0, 4)),
  ];
  static const focusRing = [
    BoxShadow(color: Color(0x4DE8B45F), blurRadius: 0, spreadRadius: 4),
  ];
}

/// ── 动效 ──────────────────────────────────────────────
abstract final class LumenMotion {
  static const fast = Duration(milliseconds: 120);
  static const base = Duration(milliseconds: 200);
  static const slow = Duration(milliseconds: 320);

  static const standard = Cubic(0.2, 0.0, 0.0, 1.0); // 进出场
  static const emphasized = Cubic(0.05, 0.7, 0.1, 1.0); // 播放键、弹层
}

/// ── 材质 ──────────────────────────────────────────────
/// 全屏遮罩的模糊强度分三档，避免到处都是磨砂玻璃。
abstract final class LumenMaterial {
  static const blurNav = 24.0; // 顶部/底部栏
  static const blurOverlay = 32.0; // 弹层、菜单
  static const blurCard = 12.0; // 卡面浮层
  static const scrim = Color(0xCC08090C); // 海报底部渐变遮罩起点
}