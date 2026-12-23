import 'package:flutter/widgets.dart';

/// 앱이 쓰는 아이콘. Tabler Icons 3.61.0(assets/fonts/tabler-icons.ttf, MIT)의 글자 코드다.
/// release 빌드는 여기 적힌 글자만 남기고 글꼴을 줄인다. 그러려면 IconData 가 const 여야 한다.
abstract final class AppIcons {
  static const _family = 'TablerIcons';

  static const search = IconData(0xEB1C, fontFamily: _family);
  static const settings = IconData(0xEB20, fontFamily: _family);
  static const back = IconData(0xEA19, fontFamily: _family);
  static const swap = IconData(0xEB5A, fontFamily: _family);
  static const chevronDown = IconData(0xEA5F, fontFamily: _family);
  static const chevronRight = IconData(0xEA61, fontFamily: _family);
  static const add = IconData(0xEB0B, fontFamily: _family);
  static const edit = IconData(0xEB04, fontFamily: _family);
  static const close = IconData(0xEB55, fontFamily: _family);
  static const delete = IconData(0xEB41, fontFamily: _family);
  static const refresh = IconData(0xEB13, fontFamily: _family);
  static const login = IconData(0xEBA7, fontFamily: _family);
  static const alert = IconData(0xEA05, fontFamily: _family);

  static const currentLocation = IconData(0xECEF, fontFamily: _family);
  static const pin = IconData(0xEAE8, fontFamily: _family);
  static const flag = IconData(0xEAA6, fontFamily: _family);
  static const history = IconData(0xEBEA, fontFamily: _family);
  static const clock = IconData(0xEA70, fontFamily: _family);
  static const navigation = IconData(0xF2C8, fontFamily: _family);

  static const home = IconData(0xEAC1, fontFamily: _family);
  static const building = IconData(0xEA4F, fontFamily: _family);
  static const star = IconData(0xEB2E, fontFamily: _family);

  static const walk = IconData(0xEC87, fontFamily: _family);
  static const bike = IconData(0xEA36, fontFamily: _family);
  static const bus = IconData(0xEBE4, fontFamily: _family);
  static const train = IconData(0xED96, fontFamily: _family);
  static const route = IconData(0xEB17, fontFamily: _family);
  static const parking = IconData(0xEB03, fontFamily: _family);
}
